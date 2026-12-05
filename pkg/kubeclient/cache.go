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

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
)

const (
	defaultInformerSyncTimeout = 5 * time.Second
	defaultWatchErrorCooldown  = 2 * time.Minute
	defaultWriteStaleTTL       = 2 * time.Second
	staleWildcardNamespace     = "*"
	podNodeIndexName           = "byNodeName"
)

var (
	// ErrCacheClosed 表示集群对应的 Informer 缓存已被关闭或淘汰。
	ErrCacheClosed = errors.New("cluster informer cache is closed")
	// ErrCacheSyncUnavailable 表示目标资源因 403/401/404 等权限或接口受限无法同步 Informer，应快速回落直连 APIServer。
	ErrCacheSyncUnavailable = errors.New("cluster informer cache sync unavailable")
	// ErrCacheStale 表示该资源刚执行写操作且处于短期写穿透窗口内，本次查询暂绕过本地缓存以读到实时状态。
	ErrCacheStale = errors.New("cluster informer cache temporarily stale after write")
)

// CacheResource 表示支持按需懒加载 Informer 缓存的 Kubernetes 资源类型。
type CacheResource string

// 支持按需懒加载 Informer 缓存的 Kubernetes 资源类型常量。
const (
	// CacheResourceNodes 表示 Node 资源缓存。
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
)

type staleKey struct {
	res       CacheResource
	namespace string
}

type informerEntry struct {
	ready      chan struct{}
	failedOnce sync.Once
	failedCh   chan struct{}
	informer   cache.SharedIndexInformer

	mu            sync.Mutex
	failErr       error
	cooldownUntil time.Time
}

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

func (e *informerEntry) markFailed(err error, cooldown time.Duration) {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.failErr = err
	e.cooldownUntil = time.Now().Add(cooldown)
	e.mu.Unlock()
	e.failedOnce.Do(func() {
		close(e.failedCh)
	})
}

func (e *informerEntry) cooldownErr(now time.Time) error {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.failErr == nil || !now.Before(e.cooldownUntil) {
		return nil
	}
	return e.failErr
}

func (e *informerEntry) lastFailErr() error {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.failErr
}

// ClusterCache 维护单个集群的 SharedInformerFactory 内存缓存，支持按资源懒启动、Transform 裁剪与并发同步去重。
// Secret、Event、Pod Logs 及所有单资源详情 Get / 写操作不经过该缓存，保持实时直连 APIServer。
type ClusterCache struct {
	client      kubernetes.Interface
	factory     informers.SharedInformerFactory
	syncTimeout time.Duration

	mu         sync.Mutex
	stopCh     chan struct{}
	closed     bool
	closeOnce  sync.Once
	entries    map[CacheResource]*informerEntry
	staleUntil map[staleKey]time.Time
}

// NewClusterCache 创建单集群按需懒加载 Informer 缓存实例。
func NewClusterCache(client kubernetes.Interface, resyncPeriod, syncTimeout time.Duration) *ClusterCache {
	if syncTimeout <= 0 {
		syncTimeout = defaultInformerSyncTimeout
	}
	factory := informers.NewSharedInformerFactoryWithOptions(
		client,
		resyncPeriod,
		informers.WithTransform(stripHeavyMetadata),
	)
	return &ClusterCache{
		client:      client,
		factory:     factory,
		syncTimeout: syncTimeout,
		stopCh:      make(chan struct{}),
		entries:     make(map[CacheResource]*informerEntry),
		staleUntil:  make(map[staleKey]time.Time),
	}
}

// stripHeavyMetadata 在对象进入本地 Indexer 前裁剪高内存占用的 ManagedFields、last-applied-configuration 注解与 ConfigMap 值内容。
func stripHeavyMetadata(obj any) (any, error) {
	meta, err := apimeta.Accessor(obj)
	if err != nil {
		return obj, nil
	}
	meta.SetManagedFields(nil)
	if anns := meta.GetAnnotations(); len(anns) > 0 {
		if _, exists := anns[corev1.LastAppliedConfigAnnotation]; exists {
			cleaned := make(map[string]string, len(anns)-1)
			for k, v := range anns {
				if k == corev1.LastAppliedConfigAnnotation {
					continue
				}
				cleaned[k] = v
			}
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
	return obj, nil
}

// Close 停止该集群的所有 Informer Watch Goroutine 并释放等待者。
func (c *ClusterCache) Close() {
	if c == nil {
		return
	}
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		close(c.stopCh)
		c.mu.Unlock()
	})
}

// hasSynced 检查指定资源的本地 Informer 缓存是否已完成首轮同步，未启动或未就绪均无阻塞返回 false。
func (c *ClusterCache) hasSynced(res CacheResource) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return false
	}
	entry, ok := c.entries[res]
	c.mu.Unlock()
	if !ok || entry == nil {
		return false
	}
	return entry.isReady()
}

func normalizeStaleNamespace(namespace string) string {
	trimmed := strings.TrimSpace(namespace)
	if trimmed == "" || strings.EqualFold(trimmed, "_all") {
		return metav1.NamespaceAll
	}
	return trimmed
}

// MarkStale 在写操作成功后短暂标记对应资源缓存进入写穿透窗口（默认 2s），防止 Informer Watch 异步延迟导致列表刷新回闪旧状态。
func (c *ClusterCache) MarkStale(namespace string, resources ...CacheResource) {
	if c == nil || len(resources) == 0 {
		return
	}
	ns := normalizeStaleNamespace(namespace)
	until := time.Now().Add(defaultWriteStaleTTL)

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	if c.staleUntil == nil {
		c.staleUntil = make(map[staleKey]time.Time)
	}
	for _, res := range resources {
		if !isSupportedCacheResource(res) {
			continue
		}
		c.staleUntil[staleKey{res: res, namespace: ns}] = until
		if ns == metav1.NamespaceAll {
			c.staleUntil[staleKey{res: res, namespace: staleWildcardNamespace}] = until
		} else {
			c.staleUntil[staleKey{res: res, namespace: metav1.NamespaceAll}] = until
		}
	}
}

func (c *ClusterCache) isStale(namespace string, resources ...CacheResource) bool {
	if c == nil || len(resources) == 0 {
		return false
	}
	ns := normalizeStaleNamespace(namespace)
	now := time.Now()

	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.staleUntil) == 0 {
		return false
	}
	for k, until := range c.staleUntil {
		if !now.Before(until) {
			delete(c.staleUntil, k)
		}
	}
	for _, res := range resources {
		if until, ok := c.staleUntil[staleKey{res: res, namespace: ns}]; ok && now.Before(until) {
			return true
		}
		if until, ok := c.staleUntil[staleKey{res: res, namespace: staleWildcardNamespace}]; ok && now.Before(until) {
			return true
		}
	}
	return false
}

func (c *ClusterCache) checkFresh(namespace string, resources ...CacheResource) error {
	if c.isStale(namespace, resources...) {
		return ErrCacheStale
	}
	return nil
}

func isFastFailWatchError(err error) bool {
	return apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err) || apierrors.IsNotFound(err)
}

// StartedResources 返回当前已懒启动的资源缓存列表（供观测与单元测试使用）。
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

// EnsureSynced 按需注册并启动指定资源的 Informer，等待首次 List-Watch 同步完成（受 ctx 与 syncTimeout 共同约束）。
func (c *ClusterCache) EnsureSynced(ctx context.Context, resources ...CacheResource) error {
	if c == nil {
		return ErrCacheClosed
	}
	return c.ensureSynced(ctx, c.syncTimeout, resources...)
}

// TryEnsureSynced 尝试在限定超时窗口内等待指定资源的 Informer 首轮同步（适合 ResourceQuota 等辅助缓存，避免阻塞主查询）。
func (c *ClusterCache) TryEnsureSynced(ctx context.Context, timeout time.Duration, resources ...CacheResource) error {
	if c == nil {
		return ErrCacheClosed
	}
	if timeout <= 0 {
		return c.ensureSynced(ctx, c.syncTimeout, resources...)
	}
	if c.syncTimeout > 0 && timeout > c.syncTimeout {
		timeout = c.syncTimeout
	}
	return c.ensureSynced(ctx, timeout, resources...)
}

func (c *ClusterCache) ensureSynced(ctx context.Context, waitTimeout time.Duration, resources ...CacheResource) error {
	for _, res := range resources {
		if !isSupportedCacheResource(res) {
			return fmt.Errorf("unsupported cache resource: %q", res)
		}
	}
	waiters := make([]*informerEntry, 0, len(resources))

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrCacheClosed
	}
	startedNew := false
	for _, res := range resources {
		entry, ok := c.entries[res]
		if !ok {
			inf, err := c.registerInformerLocked(res)
			if err != nil {
				if startedNew {
					c.factory.Start(c.stopCh)
				}
				c.mu.Unlock()
				return err
			}
			entry = &informerEntry{
				ready:    make(chan struct{}),
				failedCh: make(chan struct{}),
				informer: inf,
			}
			_ = inf.SetWatchErrorHandler(func(_ *cache.Reflector, watchErr error) {
				if isFastFailWatchError(watchErr) {
					entry.markFailed(watchErr, defaultWatchErrorCooldown)
				}
			})
			c.entries[res] = entry
			startedNew = true
			go func(e *informerEntry, stop <-chan struct{}) {
				if cache.WaitForCacheSync(stop, e.informer.HasSynced) {
					close(e.ready)
				}
			}(entry, c.stopCh)
		}
		waiters = append(waiters, entry)
	}
	if startedNew {
		// client-go SharedInformerFactory.Start 是幂等的，仅会启动新注册的 Informer
		c.factory.Start(c.stopCh)
	}
	stopCh := c.stopCh
	c.mu.Unlock()

	waitCtx := ctx
	var cancel context.CancelFunc
	if waitTimeout > 0 {
		waitCtx, cancel = context.WithTimeout(ctx, waitTimeout)
		defer cancel()
	}

	now := time.Now()
	for _, w := range waiters {
		if w.isReady() {
			continue
		}
		if failErr := w.cooldownErr(now); failErr != nil {
			return fmt.Errorf("%w: %w", ErrCacheSyncUnavailable, failErr)
		}
		select {
		case <-w.ready:
		case <-w.failedCh:
			return fmt.Errorf("%w: %w", ErrCacheSyncUnavailable, w.lastFailErr())
		case <-stopCh:
			return ErrCacheClosed
		case <-waitCtx.Done():
			return fmt.Errorf("wait for informer cache sync: %w", waitCtx.Err())
		}
	}
	return nil
}

func isSupportedCacheResource(res CacheResource) bool {
	switch res {
	case CacheResourceNodes,
		CacheResourceNamespaces,
		CacheResourceResourceQuotas,
		CacheResourcePods,
		CacheResourceDeployments,
		CacheResourceReplicaSets,
		CacheResourceStatefulSets,
		CacheResourceDaemonSets,
		CacheResourceJobs,
		CacheResourceCronJobs,
		CacheResourceServices,
		CacheResourceConfigMaps,
		CacheResourceIngresses,
		CacheResourcePVCs,
		CacheResourceStorageClasses:
		return true
	default:
		return false
	}
}

func podByNodeIndexFunc(obj any) ([]string, error) {
	pod, ok := obj.(*corev1.Pod)
	if !ok || pod == nil || pod.Spec.NodeName == "" {
		return nil, nil
	}
	return []string{strings.ToLower(pod.Spec.NodeName)}, nil
}

func (c *ClusterCache) registerInformerLocked(res CacheResource) (cache.SharedIndexInformer, error) {
	switch res {
	case CacheResourceNodes:
		return c.factory.Core().V1().Nodes().Informer(), nil
	case CacheResourceNamespaces:
		return c.factory.Core().V1().Namespaces().Informer(), nil
	case CacheResourceResourceQuotas:
		return c.factory.Core().V1().ResourceQuotas().Informer(), nil
	case CacheResourcePods:
		inf := c.factory.Core().V1().Pods().Informer()
		if _, exists := inf.GetIndexer().GetIndexers()[podNodeIndexName]; !exists {
			if err := inf.AddIndexers(cache.Indexers{
				podNodeIndexName: podByNodeIndexFunc,
			}); err != nil {
				return nil, fmt.Errorf("register pod node indexer: %w", err)
			}
		}
		return inf, nil
	case CacheResourceDeployments:
		return c.factory.Apps().V1().Deployments().Informer(), nil
	case CacheResourceReplicaSets:
		return c.factory.Apps().V1().ReplicaSets().Informer(), nil
	case CacheResourceStatefulSets:
		return c.factory.Apps().V1().StatefulSets().Informer(), nil
	case CacheResourceDaemonSets:
		return c.factory.Apps().V1().DaemonSets().Informer(), nil
	case CacheResourceJobs:
		return c.factory.Batch().V1().Jobs().Informer(), nil
	case CacheResourceCronJobs:
		return c.factory.Batch().V1().CronJobs().Informer(), nil
	case CacheResourceServices:
		return c.factory.Core().V1().Services().Informer(), nil
	case CacheResourceConfigMaps:
		return c.factory.Core().V1().ConfigMaps().Informer(), nil
	case CacheResourceIngresses:
		return c.factory.Networking().V1().Ingresses().Informer(), nil
	case CacheResourcePVCs:
		return c.factory.Core().V1().PersistentVolumeClaims().Informer(), nil
	case CacheResourceStorageClasses:
		return c.factory.Storage().V1().StorageClasses().Informer(), nil
	default:
		return nil, fmt.Errorf("unsupported cache resource: %q", res)
	}
}

// ListNodes 从本地 Informer 缓存聚合节点列表与各节点活跃 Pod 资源请求水位。
func (c *ClusterCache) ListNodes(ctx context.Context) ([]NodeSummary, error) {
	if err := c.checkFresh(metav1.NamespaceAll, CacheResourceNodes, CacheResourcePods); err != nil {
		return nil, err
	}
	if err := c.EnsureSynced(ctx, CacheResourceNodes, CacheResourcePods); err != nil {
		return nil, err
	}
	nodeList, err := c.factory.Core().V1().Nodes().Lister().List(labels.Everything())
	if err != nil {
		return nil, err
	}
	podList, err := c.factory.Core().V1().Pods().Lister().List(labels.Everything())
	if err != nil {
		return nil, err
	}
	return buildNodeSummaries(nodeList, podList), nil
}

// ListNamespaces 从本地 Informer 缓存查询命名空间列表与 ResourceQuota 实时使用率。
func (c *ClusterCache) ListNamespaces(ctx context.Context) ([]NamespaceSummary, error) {
	if err := c.checkFresh(metav1.NamespaceAll, CacheResourceNamespaces, CacheResourceResourceQuotas); err != nil {
		return nil, err
	}
	if err := c.EnsureSynced(ctx, CacheResourceNamespaces); err != nil {
		return nil, err
	}
	nsList, err := c.factory.Core().V1().Namespaces().Lister().List(labels.Everything())
	if err != nil {
		return nil, err
	}
	var quotaList []*corev1.ResourceQuota
	// ResourceQuota 为辅助配额统计，首次访问仅短暂等待 150ms，超时则后台继续首轮同步并先返回命名空间列表。
	if quotaSyncErr := c.TryEnsureSynced(ctx, 150*time.Millisecond, CacheResourceResourceQuotas); quotaSyncErr == nil {
		quotaList, _ = c.factory.Core().V1().ResourceQuotas().Lister().List(labels.Everything())
	}

	quotasByNS := make(map[string][]corev1.ResourceQuota)
	for _, q := range quotaList {
		quotasByNS[q.Namespace] = append(quotasByNS[q.Namespace], *q)
	}
	items := make([]NamespaceSummary, 0, len(nsList))
	for _, ns := range nsList {
		items = append(items, toNamespaceSummary(ns, quotasByNS[ns.Name]))
	}
	slices.SortFunc(items, func(a, b NamespaceSummary) int {
		if a.IsSystem != b.IsSystem {
			if a.IsSystem {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return items, nil
}

// ListWorkloads 从本地 Informer 缓存查询命名空间（或 _all）下指定类型的工作负载列表。
func (c *ClusterCache) ListWorkloads(ctx context.Context, kind WorkloadKind, namespace string) ([]WorkloadSummary, error) {
	targetNS, err := resolveListNamespace(namespace)
	if err != nil {
		return nil, err
	}

	var items []WorkloadSummary
	switch kind {
	case WorkloadKindDeployments:
		if err := c.checkFresh(targetNS, CacheResourceDeployments); err != nil {
			return nil, err
		}
		if err := c.EnsureSynced(ctx, CacheResourceDeployments); err != nil {
			return nil, err
		}
		var list []*appsv1.Deployment
		if targetNS == metav1.NamespaceAll {
			list, err = c.factory.Apps().V1().Deployments().Lister().List(labels.Everything())
		} else {
			list, err = c.factory.Apps().V1().Deployments().Lister().Deployments(targetNS).List(labels.Everything())
		}
		if err != nil {
			return nil, err
		}
		items = make([]WorkloadSummary, 0, len(list))
		for _, item := range list {
			items = append(items, deploymentSummary(item))
		}
	case WorkloadKindStatefulSets:
		if err := c.checkFresh(targetNS, CacheResourceStatefulSets); err != nil {
			return nil, err
		}
		if err := c.EnsureSynced(ctx, CacheResourceStatefulSets); err != nil {
			return nil, err
		}
		var list []*appsv1.StatefulSet
		if targetNS == metav1.NamespaceAll {
			list, err = c.factory.Apps().V1().StatefulSets().Lister().List(labels.Everything())
		} else {
			list, err = c.factory.Apps().V1().StatefulSets().Lister().StatefulSets(targetNS).List(labels.Everything())
		}
		if err != nil {
			return nil, err
		}
		items = make([]WorkloadSummary, 0, len(list))
		for _, item := range list {
			items = append(items, statefulSetSummary(item))
		}
	case WorkloadKindDaemonSets:
		if err := c.checkFresh(targetNS, CacheResourceDaemonSets); err != nil {
			return nil, err
		}
		if err := c.EnsureSynced(ctx, CacheResourceDaemonSets); err != nil {
			return nil, err
		}
		var list []*appsv1.DaemonSet
		if targetNS == metav1.NamespaceAll {
			list, err = c.factory.Apps().V1().DaemonSets().Lister().List(labels.Everything())
		} else {
			list, err = c.factory.Apps().V1().DaemonSets().Lister().DaemonSets(targetNS).List(labels.Everything())
		}
		if err != nil {
			return nil, err
		}
		items = make([]WorkloadSummary, 0, len(list))
		for _, item := range list {
			items = append(items, daemonSetSummary(item))
		}
	case WorkloadKindJobs:
		if err := c.checkFresh(targetNS, CacheResourceJobs); err != nil {
			return nil, err
		}
		if err := c.EnsureSynced(ctx, CacheResourceJobs); err != nil {
			return nil, err
		}
		var list []*batchv1.Job
		if targetNS == metav1.NamespaceAll {
			list, err = c.factory.Batch().V1().Jobs().Lister().List(labels.Everything())
		} else {
			list, err = c.factory.Batch().V1().Jobs().Lister().Jobs(targetNS).List(labels.Everything())
		}
		if err != nil {
			return nil, err
		}
		items = make([]WorkloadSummary, 0, len(list))
		for _, item := range list {
			items = append(items, jobSummary(item))
		}
	case WorkloadKindCronJobs:
		if err := c.checkFresh(targetNS, CacheResourceCronJobs); err != nil {
			return nil, err
		}
		if err := c.EnsureSynced(ctx, CacheResourceCronJobs); err != nil {
			return nil, err
		}
		var list []*batchv1.CronJob
		if targetNS == metav1.NamespaceAll {
			list, err = c.factory.Batch().V1().CronJobs().Lister().List(labels.Everything())
		} else {
			list, err = c.factory.Batch().V1().CronJobs().Lister().CronJobs(targetNS).List(labels.Everything())
		}
		if err != nil {
			return nil, err
		}
		items = make([]WorkloadSummary, 0, len(list))
		for _, item := range list {
			items = append(items, cronJobSummary(item))
		}
	default:
		return nil, fmt.Errorf("%w: %q", ErrInvalidWorkloadKind, kind)
	}

	slices.SortFunc(items, func(a, b WorkloadSummary) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Namespace, b.Namespace); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return items, nil
}

func parseNamespaceAndSelector(namespace, labelSelector string) (string, labels.Selector, error) {
	targetNS, err := resolveListNamespace(namespace)
	if err != nil {
		return "", nil, err
	}
	sel := labels.Everything()
	if raw := strings.TrimSpace(labelSelector); raw != "" {
		parsed, parseErr := labels.Parse(raw)
		if parseErr != nil {
			return "", nil, fmt.Errorf("invalid label selector %q: %w", raw, parseErr)
		}
		sel = parsed
	}
	return targetNS, sel, nil
}

func sortPodSummaries(items []PodSummary) {
	slices.SortFunc(items, func(a, b PodSummary) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Namespace, b.Namespace); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
}

// ListPods 从本地 Informer 缓存查询命名空间（或 _all）下符合 labelSelector 的 Pod 列表。
func (c *ClusterCache) ListPods(ctx context.Context, namespace, labelSelector string) ([]PodSummary, error) {
	targetNS, sel, err := parseNamespaceAndSelector(namespace, labelSelector)
	if err != nil {
		return nil, err
	}
	if err := c.checkFresh(targetNS, CacheResourcePods); err != nil {
		return nil, err
	}
	if err := c.EnsureSynced(ctx, CacheResourcePods); err != nil {
		return nil, err
	}
	var list []*corev1.Pod
	if targetNS == metav1.NamespaceAll {
		list, err = c.factory.Core().V1().Pods().Lister().List(sel)
	} else {
		list, err = c.factory.Core().V1().Pods().Lister().Pods(targetNS).List(sel)
	}
	if err != nil {
		return nil, err
	}
	items := make([]PodSummary, 0, len(list))
	for _, pod := range list {
		items = append(items, toPodSummary(pod))
	}
	sortPodSummaries(items)
	return items, nil
}

// ListPodsByNode 通过 Informer 的 byNodeName 二级索引 O(Pods_on_node) 查询节点上的 Pod，避免全集群线性扫描。
func (c *ClusterCache) ListPodsByNode(ctx context.Context, namespace, nodeName, labelSelector string) ([]PodSummary, error) {
	trimmedNode := strings.TrimSpace(nodeName)
	if trimmedNode == "" {
		return c.ListPods(ctx, namespace, labelSelector)
	}
	targetNS, sel, err := parseNamespaceAndSelector(namespace, labelSelector)
	if err != nil {
		return nil, err
	}
	if err := c.checkFresh(targetNS, CacheResourcePods); err != nil {
		return nil, err
	}
	if err := c.EnsureSynced(ctx, CacheResourcePods); err != nil {
		return nil, err
	}
	objs, err := c.factory.Core().V1().Pods().Informer().GetIndexer().ByIndex(podNodeIndexName, strings.ToLower(trimmedNode))
	if err != nil {
		return nil, err
	}
	items := make([]PodSummary, 0, len(objs))
	for _, obj := range objs {
		pod, ok := obj.(*corev1.Pod)
		if !ok || pod == nil {
			continue
		}
		if targetNS != metav1.NamespaceAll && pod.Namespace != targetNS {
			continue
		}
		if !sel.Matches(labels.Set(pod.Labels)) {
			continue
		}
		items = append(items, toPodSummary(pod))
	}
	sortPodSummaries(items)
	return items, nil
}

// ListServices 从本地 Informer 缓存查询命名空间（或 _all）下的 Service 列表。
func (c *ClusterCache) ListServices(ctx context.Context, namespace string) ([]ServiceSummary, error) {
	targetNS, err := resolveListNamespace(namespace)
	if err != nil {
		return nil, err
	}
	if err := c.checkFresh(targetNS, CacheResourceServices); err != nil {
		return nil, err
	}
	if err := c.EnsureSynced(ctx, CacheResourceServices); err != nil {
		return nil, err
	}
	var list []*corev1.Service
	if targetNS == metav1.NamespaceAll {
		list, err = c.factory.Core().V1().Services().Lister().List(labels.Everything())
	} else {
		list, err = c.factory.Core().V1().Services().Lister().Services(targetNS).List(labels.Everything())
	}
	if err != nil {
		return nil, err
	}
	items := make([]ServiceSummary, 0, len(list))
	for _, svc := range list {
		items = append(items, toServiceSummary(svc))
	}
	slices.SortFunc(items, func(a, b ServiceSummary) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Namespace, b.Namespace); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return items, nil
}

// ListConfigMaps 从本地 Informer 缓存查询命名空间（或 _all）下的 ConfigMap 列表。
func (c *ClusterCache) ListConfigMaps(ctx context.Context, namespace string) ([]ConfigMapSummary, error) {
	targetNS, err := resolveListNamespace(namespace)
	if err != nil {
		return nil, err
	}
	if err := c.checkFresh(targetNS, CacheResourceConfigMaps); err != nil {
		return nil, err
	}
	if err := c.EnsureSynced(ctx, CacheResourceConfigMaps); err != nil {
		return nil, err
	}
	var list []*corev1.ConfigMap
	if targetNS == metav1.NamespaceAll {
		list, err = c.factory.Core().V1().ConfigMaps().Lister().List(labels.Everything())
	} else {
		list, err = c.factory.Core().V1().ConfigMaps().Lister().ConfigMaps(targetNS).List(labels.Everything())
	}
	if err != nil {
		return nil, err
	}
	items := make([]ConfigMapSummary, 0, len(list))
	for _, cm := range list {
		items = append(items, toConfigMapSummary(cm))
	}
	slices.SortFunc(items, func(a, b ConfigMapSummary) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Namespace, b.Namespace); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return items, nil
}

// ListIngresses 从本地 Informer 缓存查询命名空间（或 _all）下的 Ingress 列表。
func (c *ClusterCache) ListIngresses(ctx context.Context, namespace string) ([]IngressSummary, error) {
	targetNS, err := resolveListNamespace(namespace)
	if err != nil {
		return nil, err
	}
	if err := c.checkFresh(targetNS, CacheResourceIngresses); err != nil {
		return nil, err
	}
	if err := c.EnsureSynced(ctx, CacheResourceIngresses); err != nil {
		return nil, err
	}
	var list []*networkingv1.Ingress
	if targetNS == metav1.NamespaceAll {
		list, err = c.factory.Networking().V1().Ingresses().Lister().List(labels.Everything())
	} else {
		list, err = c.factory.Networking().V1().Ingresses().Lister().Ingresses(targetNS).List(labels.Everything())
	}
	if err != nil {
		return nil, err
	}
	items := make([]IngressSummary, 0, len(list))
	for _, ing := range list {
		items = append(items, toIngressSummary(ing))
	}
	sortIngresses(items)
	return items, nil
}

// ListPVCs 从本地 Informer 缓存查询命名空间（或 _all）下的 PVC 列表并关联挂载的活跃 Pod。
func (c *ClusterCache) ListPVCs(ctx context.Context, namespace string) ([]PVCSummary, error) {
	targetNS, err := resolveListNamespace(namespace)
	if err != nil {
		return nil, err
	}
	if err := c.checkFresh(targetNS, CacheResourcePVCs, CacheResourcePods); err != nil {
		return nil, err
	}
	if err := c.EnsureSynced(ctx, CacheResourcePVCs); err != nil {
		return nil, err
	}
	var list []*corev1.PersistentVolumeClaim
	if targetNS == metav1.NamespaceAll {
		list, err = c.factory.Core().V1().PersistentVolumeClaims().Lister().List(labels.Everything())
	} else {
		list, err = c.factory.Core().V1().PersistentVolumeClaims().Lister().PersistentVolumeClaims(targetNS).List(labels.Everything())
	}
	if err != nil {
		return nil, err
	}
	var pods []*corev1.Pod
	if podSyncErr := c.EnsureSynced(ctx, CacheResourcePods); podSyncErr == nil {
		if targetNS == metav1.NamespaceAll {
			pods, _ = c.factory.Core().V1().Pods().Lister().List(labels.Everything())
		} else {
			pods, _ = c.factory.Core().V1().Pods().Lister().Pods(targetNS).List(labels.Everything())
		}
	}
	mountedBy := mapMountedPodsByPVCPtrs(pods)
	items := make([]PVCSummary, 0, len(list))
	for _, pvc := range list {
		items = append(items, toPVCSummary(pvc, mountedBy[pvc.Namespace+"/"+pvc.Name]))
	}
	sortPVCs(items)
	return items, nil
}

// ListStorageClasses 从本地 Informer 缓存查询集群级 StorageClass 列表。
func (c *ClusterCache) ListStorageClasses(ctx context.Context) ([]StorageClassSummary, error) {
	if err := c.checkFresh(metav1.NamespaceAll, CacheResourceStorageClasses); err != nil {
		return nil, err
	}
	if err := c.EnsureSynced(ctx, CacheResourceStorageClasses); err != nil {
		return nil, err
	}
	list, err := c.factory.Storage().V1().StorageClasses().Lister().List(labels.Everything())
	if err != nil {
		return nil, err
	}
	items := make([]StorageClassSummary, 0, len(list))
	for _, sc := range list {
		items = append(items, toStorageClassSummary(sc))
	}
	sortStorageClasses(items)
	return items, nil
}

func buildNodeSummaries(nodes []*corev1.Node, pods []*corev1.Pod) []NodeSummary {
	type nodeUsage struct {
		pods int32
		cpu  int64
		mem  int64
	}
	usageByNode := make(map[string]nodeUsage, len(nodes))
	for _, pod := range pods {
		if pod.Spec.NodeName == "" || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		u := usageByNode[pod.Spec.NodeName]
		pCPU, pMem := podResourceRequests(pod)
		u.pods++
		u.cpu += pCPU
		u.mem += pMem
		usageByNode[pod.Spec.NodeName] = u
	}

	result := make([]NodeSummary, 0, len(nodes))
	for _, node := range nodes {
		u := usageByNode[node.Name]
		status := "NotReady"
		if isNodeReady(node) {
			status = "Ready"
		}
		labelsCopy := make(map[string]string, len(node.Labels))
		for k, v := range node.Labels {
			labelsCopy[k] = v
		}
		result = append(result, NodeSummary{
			Name:                   node.Name,
			Roles:                  extractNodeRoles(node.Labels),
			Status:                 status,
			Unschedulable:          node.Spec.Unschedulable,
			Taints:                 extractNodeTaints(node.Spec.Taints),
			InternalIP:             extractNodeInternalIP(node.Status.Addresses),
			KubeletVersion:         node.Status.NodeInfo.KubeletVersion,
			ContainerRuntime:       node.Status.NodeInfo.ContainerRuntimeVersion,
			OSImage:                node.Status.NodeInfo.OSImage,
			KernelVersion:          node.Status.NodeInfo.KernelVersion,
			Architecture:           node.Status.NodeInfo.Architecture,
			PodCount:               u.pods,
			PodCapacity:            node.Status.Allocatable.Pods().Value(),
			CPUCapacityMilli:       node.Status.Capacity.Cpu().MilliValue(),
			CPUAllocatableMilli:    node.Status.Allocatable.Cpu().MilliValue(),
			CPURequestedMilli:      u.cpu,
			MemoryCapacityBytes:    node.Status.Capacity.Memory().Value(),
			MemoryAllocatableBytes: node.Status.Allocatable.Memory().Value(),
			MemoryRequestedBytes:   u.mem,
			Labels:                 labelsCopy,
			CreatedAt:              node.CreationTimestamp.Time,
		})
	}
	slices.SortFunc(result, func(a, b NodeSummary) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return result
}
