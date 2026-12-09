package kubeclient

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
)

// 支持按需懒加载 Informer 缓存的 Kubernetes 资源类型及内部超时常量。
const (
	CacheResourceNodes          CacheResource = "nodes"
	CacheResourceNamespaces     CacheResource = "namespaces"
	CacheResourceResourceQuotas CacheResource = "resourcequotas"
	CacheResourcePods           CacheResource = "pods"
	CacheResourceDeployments    CacheResource = "deployments"
	CacheResourceReplicaSets    CacheResource = "replicasets"
	CacheResourceStatefulSets   CacheResource = "statefulsets"
	CacheResourceDaemonSets     CacheResource = "daemonsets"
	CacheResourceJobs           CacheResource = "jobs"
	CacheResourceCronJobs       CacheResource = "cronjobs"
	CacheResourceServices       CacheResource = "services"
	CacheResourceConfigMaps     CacheResource = "configmaps"
	CacheResourceIngresses      CacheResource = "ingresses"
	CacheResourcePVCs           CacheResource = "pvcs"
	CacheResourceStorageClasses CacheResource = "storageclasses"
	defaultInformerSyncTimeout                = 5 * time.Second
	defaultWatchErrorCooldown                 = 2 * time.Minute
	defaultWriteStaleTTL                      = 2 * time.Second
	staleWildcardNamespace                    = "*"
	podNodeIndexName                          = "byNodeName"
)

// Informer 缓存状态哨兵错误及 GVR 映射。
var (
	ErrCacheClosed          = errors.New("cluster informer cache is closed")
	ErrCacheSyncUnavailable = errors.New("cluster informer cache sync unavailable")
	ErrCacheStale           = errors.New("cluster informer cache temporarily stale after write")
	cacheResourceGVRs       = map[CacheResource]schema.GroupVersionResource{
		CacheResourceNodes: {Version: "v1", Resource: "nodes"}, CacheResourceNamespaces: {Version: "v1", Resource: "namespaces"},
		CacheResourceResourceQuotas: {Version: "v1", Resource: "resourcequotas"}, CacheResourcePods: {Version: "v1", Resource: "pods"},
		CacheResourceDeployments: {Group: "apps", Version: "v1", Resource: "deployments"}, CacheResourceReplicaSets: {Group: "apps", Version: "v1", Resource: "replicasets"},
		CacheResourceStatefulSets: {Group: "apps", Version: "v1", Resource: "statefulsets"}, CacheResourceDaemonSets: {Group: "apps", Version: "v1", Resource: "daemonsets"},
		CacheResourceJobs: {Group: "batch", Version: "v1", Resource: "jobs"}, CacheResourceCronJobs: {Group: "batch", Version: "v1", Resource: "cronjobs"},
		CacheResourceServices: {Version: "v1", Resource: "services"}, CacheResourceConfigMaps: {Version: "v1", Resource: "configmaps"},
		CacheResourceIngresses: {Group: "networking.k8s.io", Version: "v1", Resource: "ingresses"}, CacheResourcePVCs: {Version: "v1", Resource: "persistentvolumeclaims"},
		CacheResourceStorageClasses: {Group: "storage.k8s.io", Version: "v1", Resource: "storageclasses"},
	}
)

type (
	// CacheResource 表示支持按需懒加载 Informer 缓存的 Kubernetes 资源类型。
	CacheResource string
	// ClusterCache 维护单个集群的 SharedInformerFactory 内存缓存，支持按资源懒启动、Transform 裁剪与并发同步去重。
	ClusterCache struct {
		client      kubernetes.Interface
		factory     informers.SharedInformerFactory
		syncTimeout time.Duration
		mu          sync.Mutex
		stopCh      chan struct{}
		closed      bool
		closeOnce   sync.Once
		entries     map[CacheResource]*informerEntry
		staleUntil  map[staleKey]time.Time
	}
	staleKey struct {
		res       CacheResource
		namespace string
	}
	informerEntry struct {
		ready, failedCh chan struct{}
		failedOnce      sync.Once
		informer        cache.SharedIndexInformer
		mu              sync.Mutex
		failErr         error
		cooldownUntil   time.Time
	}
)

func (e *informerEntry) isReady() bool {
	if e == nil {
		return false
	}
	select {
	case <-e.ready:
		return true
	default:
		return false
	}
}
func (e *informerEntry) failState(now time.Time) (cdErr, lastErr error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return cond(e.failErr != nil && now.Before(e.cooldownUntil), e.failErr, nil), e.failErr
}

// NewClusterCache 创建单集群按需懒加载 Informer 缓存实例。
func NewClusterCache(client kubernetes.Interface, resyncPeriod, syncTimeout time.Duration) *ClusterCache {
	return &ClusterCache{
		client: client, syncTimeout: cmp.Or(max(syncTimeout, 0), defaultInformerSyncTimeout), stopCh: make(chan struct{}),
		factory: informers.NewSharedInformerFactoryWithOptions(client, resyncPeriod, informers.WithTransform(func(obj any) (any, error) {
			if meta, err := apimeta.Accessor(obj); err == nil {
				meta.SetManagedFields(nil)
				if anns := meta.GetAnnotations(); anns != nil {
					if _, ok := anns[corev1.LastAppliedConfigAnnotation]; ok {
						cleaned := copyStringMap(anns)
						delete(cleaned, corev1.LastAppliedConfigAnnotation)
						meta.SetAnnotations(cleaned)
					}
				}
				if cm, ok := obj.(*corev1.ConfigMap); ok {
					for k := range cm.Data {
						cm.Data[k] = ""
					}
					for k := range cm.BinaryData {
						cm.BinaryData[k] = nil
					}
				}
			}
			return obj, nil
		})),
		entries: make(map[CacheResource]*informerEntry), staleUntil: make(map[staleKey]time.Time),
	}
}

// Close 停止该集群的所有 Informer Watch Goroutine 并释放等待者。
func (c *ClusterCache) Close() {
	if c != nil {
		c.closeOnce.Do(func() { c.mu.Lock(); c.closed = true; close(c.stopCh); c.mu.Unlock() })
	}
}
func (c *ClusterCache) hasSynced(res CacheResource) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	closed, entry := c.closed, c.entries[res]
	c.mu.Unlock()
	return !closed && entry.isReady()
}
func normalizeStaleNamespace(ns string) string {
	t := strings.TrimSpace(ns)
	return cond(t != "" && !strings.EqualFold(t, AllNamespaces), t, metav1.NamespaceAll)
}

// MarkStale 在写操作成功后短暂标记对应资源缓存进入写穿透窗口（默认 2s）。
func (c *ClusterCache) MarkStale(namespace string, resources ...CacheResource) {
	if c == nil || len(resources) == 0 {
		return
	}
	ns, until := normalizeStaleNamespace(namespace), time.Now().Add(defaultWriteStaleTTL)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	if c.staleUntil == nil {
		c.staleUntil = make(map[staleKey]time.Time)
	}
	peerNS := cond(ns == metav1.NamespaceAll, staleWildcardNamespace, metav1.NamespaceAll)
	for _, res := range resources {
		if _, ok := cacheResourceGVRs[res]; ok {
			c.staleUntil[staleKey{res, ns}], c.staleUntil[staleKey{res, peerNS}] = until, until
		}
	}
}
func (c *ClusterCache) isStale(namespace string, resources ...CacheResource) bool {
	if c == nil || len(resources) == 0 {
		return false
	}
	ns, now := normalizeStaleNamespace(namespace), time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, until := range c.staleUntil {
		if !now.Before(until) {
			delete(c.staleUntil, k)
		}
	}
	return slices.ContainsFunc(resources, func(res CacheResource) bool {
		return now.Before(c.staleUntil[staleKey{res, ns}]) || now.Before(c.staleUntil[staleKey{res, staleWildcardNamespace}])
	})
}
func (c *ClusterCache) ensureFresh(ctx context.Context, ns string, checkRes []CacheResource, syncRes ...CacheResource) error {
	if c.isStale(ns, checkRes...) {
		return ErrCacheStale
	}
	return c.EnsureSynced(ctx, syncRes...)
}

// StartedResources 返回当前已懒启动的资源缓存列表。
func (c *ClusterCache) StartedResources() []CacheResource {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]CacheResource, 0, len(c.entries))
	for k := range c.entries {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// EnsureSynced 按需注册并启动指定资源的 Informer，等待首次 List-Watch 同步完成。
func (c *ClusterCache) EnsureSynced(ctx context.Context, resources ...CacheResource) error {
	return c.TryEnsureSynced(ctx, 0, resources...)
}

// TryEnsureSynced 尝试在限定超时窗口内等待指定资源的 Informer 首轮同步。
func (c *ClusterCache) TryEnsureSynced(ctx context.Context, timeout time.Duration, resources ...CacheResource) error {
	if c == nil {
		return ErrCacheClosed
	}
	if timeout <= 0 || (c.syncTimeout > 0 && timeout > c.syncTimeout) {
		timeout = c.syncTimeout
	}
	waiters, stopCh, err := c.startResources(resources)
	if err != nil {
		return err
	}
	waitCtx, cancel := ctx, context.CancelFunc(func() {})
	if timeout > 0 {
		waitCtx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()
	now := time.Now()
	for _, w := range waiters {
		if w.isReady() {
			continue
		}
		if cdErr, _ := w.failState(now); cdErr != nil {
			return fmt.Errorf("%w: %w", ErrCacheSyncUnavailable, cdErr)
		}
		select {
		case <-w.ready:
		case <-w.failedCh:
			_, lastErr := w.failState(now)
			return fmt.Errorf("%w: %w", ErrCacheSyncUnavailable, lastErr)
		case <-stopCh:
			return ErrCacheClosed
		case <-waitCtx.Done():
			return fmt.Errorf("wait for informer cache sync: %w", waitCtx.Err())
		}
	}
	return nil
}
func (c *ClusterCache) startResources(resources []CacheResource) ([]*informerEntry, <-chan struct{}, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, nil, ErrCacheClosed
	}
	for _, res := range resources {
		if _, ok := cacheResourceGVRs[res]; !ok {
			return nil, nil, fmt.Errorf("unsupported cache resource: %q", res)
		}
	}
	waiters, startedNew := make([]*informerEntry, 0, len(resources)), false
	defer func() {
		if startedNew {
			c.factory.Start(c.stopCh)
		}
	}()
	for _, res := range resources {
		entry, ok := c.entries[res]
		if !ok {
			gi, err := c.factory.ForResource(cacheResourceGVRs[res])
			if err != nil {
				return nil, nil, err
			}
			inf := gi.Informer()
			if res == CacheResourcePods && inf.GetIndexer().GetIndexers()[podNodeIndexName] == nil {
				if err := inf.AddIndexers(cache.Indexers{podNodeIndexName: func(obj any) ([]string, error) {
					if pod, ok := obj.(*corev1.Pod); ok && pod != nil && pod.Spec.NodeName != "" {
						return []string{strings.ToLower(pod.Spec.NodeName)}, nil
					}
					return nil, nil
				}}); err != nil {
					return nil, nil, fmt.Errorf("register pod node indexer: %w", err)
				}
			}
			entry = &informerEntry{ready: make(chan struct{}), failedCh: make(chan struct{}), informer: inf}
			_ = inf.SetWatchErrorHandler(func(_ *cache.Reflector, watchErr error) {
				if apierrors.IsForbidden(watchErr) || apierrors.IsUnauthorized(watchErr) || apierrors.IsNotFound(watchErr) {
					entry.mu.Lock()
					entry.failErr, entry.cooldownUntil = watchErr, time.Now().Add(defaultWatchErrorCooldown)
					entry.mu.Unlock()
					entry.failedOnce.Do(func() { close(entry.failedCh) })
				}
			})
			c.entries[res], startedNew = entry, true
			go func(e *informerEntry, stop <-chan struct{}) {
				if cache.WaitForCacheSync(stop, e.informer.HasSynced) {
					close(e.ready)
				}
			}(entry, c.stopCh)
		}
		waiters = append(waiters, entry)
	}
	return waiters, c.stopCh, nil
}
func (c *ClusterCache) indexer(res CacheResource) cache.Indexer {
	c.mu.Lock()
	entry := c.entries[res]
	c.mu.Unlock()
	if entry == nil {
		return nil
	}
	return entry.informer.GetIndexer()
}
func listFromCache[T any](c *ClusterCache, res CacheResource, ns string, sel labels.Selector) ([]*T, error) {
	idx := c.indexer(res)
	if idx == nil {
		return nil, ErrCacheSyncUnavailable
	}
	var out []*T
	err := cache.ListAllByNamespace(idx, ns, sel, func(m any) {
		if obj, ok := m.(*T); ok {
			out = append(out, obj)
		}
	})
	return out, err
}
func listAllFromCache[T any](c *ClusterCache, res CacheResource) ([]*T, error) {
	return listFromCache[T](c, res, metav1.NamespaceAll, labels.Everything())
}
func getFromCache[T any](c *ClusterCache, res CacheResource, ns, name string) (*T, bool) {
	if idx := c.indexer(res); idx != nil {
		if obj, exists, err := idx.GetByKey(cond(ns != "", ns+"/"+name, name)); err == nil && exists {
			typed, ok := obj.(*T)
			return typed, ok
		}
	}
	return nil, false
}
func listCached[Obj, Out any](ctx context.Context, c *ClusterCache, res CacheResource, targetNS string, sel labels.Selector, convert func(*Obj) Out, sortFn func([]Out)) ([]Out, error) {
	if err := c.ensureFresh(ctx, targetNS, []CacheResource{res}, res); err != nil {
		return nil, err
	}
	list, err := listFromCache[Obj](c, res, targetNS, sel)
	return mapErr(list, err, func(l []*Obj) []Out {
		items := mapPtrSlice(l, convert)
		if sortFn != nil {
			sortFn(items)
		}
		return items
	})
}
func listCachedNS[Obj any, Out createdNSNamed](ctx context.Context, c *ClusterCache, res CacheResource, ns string, convert func(*Obj) Out) ([]Out, error) {
	targetNS, err := resolveListNamespace(ns)
	return flatMapErr(targetNS, err, func(t string) ([]Out, error) {
		return listCached(ctx, c, res, t, labels.Everything(), convert, sortCreatedNSName[Out])
	})
}

// ListNodes 从本地 Informer 缓存聚合节点列表与各节点活跃 Pod 资源请求水位。
func (c *ClusterCache) ListNodes(ctx context.Context) ([]NodeSummary, error) {
	if err := c.ensureFresh(ctx, metav1.NamespaceAll, []CacheResource{CacheResourceNodes, CacheResourcePods}, CacheResourceNodes, CacheResourcePods); err != nil {
		return nil, err
	}
	nodes, err := listAllFromCache[corev1.Node](c, CacheResourceNodes)
	return flatMapErr(nodes, err, func(ns []*corev1.Node) ([]NodeSummary, error) {
		pods, err := listAllFromCache[corev1.Pod](c, CacheResourcePods)
		return mapErr(pods, err, func(ps []*corev1.Pod) []NodeSummary { return buildNodeSummaries(ns, ps) })
	})
}

// ListNamespaces 从本地 Informer 缓存查询命名空间列表与 ResourceQuota 实时使用率。
func (c *ClusterCache) ListNamespaces(ctx context.Context) ([]NamespaceSummary, error) {
	if err := c.ensureFresh(ctx, metav1.NamespaceAll, []CacheResource{CacheResourceNamespaces, CacheResourceResourceQuotas}, CacheResourceNamespaces); err != nil {
		return nil, err
	}
	nsList, err := listAllFromCache[corev1.Namespace](c, CacheResourceNamespaces)
	return mapErr(nsList, err, func(ns []*corev1.Namespace) []NamespaceSummary {
		var quotas []*corev1.ResourceQuota
		if c.TryEnsureSynced(ctx, 150*time.Millisecond, CacheResourceResourceQuotas) == nil {
			quotas, _ = listAllFromCache[corev1.ResourceQuota](c, CacheResourceResourceQuotas)
		}
		return buildNamespaceSummaries(ns, quotas)
	})
}

// ListWorkloads 从本地 Informer 缓存查询命名空间（或 _all）下指定类型的工作负载列表。
func (c *ClusterCache) ListWorkloads(ctx context.Context, kind WorkloadKind, ns string) ([]WorkloadSummary, error) {
	if _, err := resolveListNamespace(ns); err != nil {
		return nil, err
	}
	ops, err := getWorkloadOps(kind)
	return flatMapErr(ops, err, func(o workloadOps) ([]WorkloadSummary, error) { return o.listC(ctx, c, ns) })
}
func parseNamespaceAndSelector(namespace, labelSelector string) (string, labels.Selector, error) {
	targetNS, err := resolveListNamespace(namespace)
	if err != nil {
		return "", nil, err
	}
	sel := labels.Everything()
	if raw := strings.TrimSpace(labelSelector); raw != "" {
		if sel, err = labels.Parse(raw); err != nil {
			return "", nil, fmt.Errorf("invalid label selector %q: %w", raw, err)
		}
	}
	return targetNS, sel, nil
}

// ListPods 从本地 Informer 缓存查询命名空间（或 _all）下符合 labelSelector 的 Pod 列表。
func (c *ClusterCache) ListPods(ctx context.Context, namespace, labelSelector string) ([]PodSummary, error) {
	targetNS, sel, err := parseNamespaceAndSelector(namespace, labelSelector)
	if err != nil {
		return nil, err
	}
	return listCached(ctx, c, CacheResourcePods, targetNS, sel, toPodSummary, sortCreatedNSName[PodSummary])
}

// ListPodsByNode 通过 Informer 的 byNodeName 二级索引查询节点上的 Pod。
func (c *ClusterCache) ListPodsByNode(ctx context.Context, namespace, nodeName, labelSelector string) ([]PodSummary, error) {
	if nodeName = strings.TrimSpace(nodeName); nodeName == "" {
		return c.ListPods(ctx, namespace, labelSelector)
	}
	targetNS, sel, err := parseNamespaceAndSelector(namespace, labelSelector)
	if err != nil {
		return nil, err
	}
	if err := c.ensureFresh(ctx, targetNS, []CacheResource{CacheResourcePods}, CacheResourcePods); err != nil {
		return nil, err
	}
	objs, err := c.indexer(CacheResourcePods).ByIndex(podNodeIndexName, strings.ToLower(nodeName))
	return mapErr(objs, err, func(raw []any) []PodSummary {
		items := make([]PodSummary, 0, len(raw))
		for _, obj := range raw {
			if pod, ok := obj.(*corev1.Pod); ok && pod != nil && (targetNS == metav1.NamespaceAll || pod.Namespace == targetNS) && sel.Matches(labels.Set(pod.Labels)) {
				items = append(items, toPodSummary(pod))
			}
		}
		sortCreatedNSName(items)
		return items
	})
}

// ListServices 从本地 Informer 缓存查询命名空间（或 _all）下的 Service 列表。
func (c *ClusterCache) ListServices(ctx context.Context, ns string) ([]ServiceSummary, error) {
	return listCachedNS(ctx, c, CacheResourceServices, ns, toServiceSummary)
}

// ListConfigMaps 从本地 Informer 缓存查询命名空间（或 _all）下的 ConfigMap 列表。
func (c *ClusterCache) ListConfigMaps(ctx context.Context, ns string) ([]ConfigMapSummary, error) {
	return listCachedNS(ctx, c, CacheResourceConfigMaps, ns, toConfigMapSummary)
}

// ListIngresses 从本地 Informer 缓存查询命名空间（或 _all）下的 Ingress 列表。
func (c *ClusterCache) ListIngresses(ctx context.Context, ns string) ([]IngressSummary, error) {
	return listCachedNS(ctx, c, CacheResourceIngresses, ns, toIngressSummary)
}

// ListPVCs 从本地 Informer 缓存查询命名空间（或 _all）下的 PVC 列表并关联挂载的活跃 Pod。
func (c *ClusterCache) ListPVCs(ctx context.Context, ns string) ([]PVCSummary, error) {
	targetNS, err := resolveListNamespace(ns)
	if err != nil {
		return nil, err
	}
	if err := c.ensureFresh(ctx, targetNS, []CacheResource{CacheResourcePVCs, CacheResourcePods}, CacheResourcePVCs); err != nil {
		return nil, err
	}
	list, err := listFromCache[corev1.PersistentVolumeClaim](c, CacheResourcePVCs, targetNS, labels.Everything())
	return mapErr(list, err, func(pvcs []*corev1.PersistentVolumeClaim) []PVCSummary {
		var pods []*corev1.Pod
		if c.EnsureSynced(ctx, CacheResourcePods) == nil {
			pods, _ = listFromCache[corev1.Pod](c, CacheResourcePods, targetNS, labels.Everything())
		}
		return buildPVCSummaries(pvcs, pods)
	})
}

// ListStorageClasses 从本地 Informer 缓存查询集群级 StorageClass 列表。
func (c *ClusterCache) ListStorageClasses(ctx context.Context) ([]StorageClassSummary, error) {
	return listCached(ctx, c, CacheResourceStorageClasses, metav1.NamespaceAll, labels.Everything(), toStorageClassSummary, sortStorageClasses)
}
