package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"

	apimeta "k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
)

func mapSlice[A, B any](in []A, fn func(A) B) []B {
	out := make([]B, 0, len(in))
	for i := range in {
		out = append(out, fn(in[i]))
	}
	return out
}

func nonNilSlice[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}

func containsAnyFold(search string, fields ...string) bool {
	if search == "" {
		return true
	}
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), search) {
			return true
		}
	}
	return false
}

func slicesContainsFold(list []string, target string) bool {
	return containsAnyFold(target, list...)
}

func fetchWithCache[T any](ctx context.Context, cached, direct func() ([]T, error)) ([]T, error) {
	raw, err := cached()
	if err != nil && shouldFallbackFromCache(ctx, err) {
		return direct()
	}
	return raw, err
}

func paginateItems[T any](filtered []T, reqPage, reqPageSize, defaultSize int) model.RBACPage[T] {
	pageNum := min(max(reqPage, 1), 1_000_000)
	pageSize := reqPageSize
	if pageSize <= 0 {
		pageSize = defaultSize
	} else if pageSize > 200 {
		pageSize = 200
	}
	total := len(filtered)
	start := total
	if offset := int64(pageNum-1) * int64(pageSize); offset >= 0 && offset < int64(total) {
		start = int(offset)
	}
	return model.RBACPage[T]{Items: filtered[start:min(start+pageSize, total)], Total: int64(total), Page: pageNum, PageSize: pageSize}
}

func (s *ClusterService) requireScopeRead(ctx context.Context, clusterID, namespace string) (UserDataScope, error) {
	if namespace == "" {
		return s.requireClusterRead(ctx, clusterID)
	}
	return s.requireNamespaceRead(ctx, clusterID, namespace)
}

func (s *ClusterService) requireScopeWrite(ctx context.Context, clusterID, namespace string) error {
	if namespace == "" {
		return s.requireClusterWrite(ctx, clusterID)
	}
	return s.requireNamespaceWrite(ctx, clusterID, namespace)
}

func listNSResource[Raw, Out any](
	ctx context.Context, s *ClusterService, clusterID, namespace string, page, pageSize, defaultSize int,
	fetch func(*kubeclient.ClusterHandle) ([]Raw, error), conv func(Raw) Out, nsOf func(Out) string, keep func(Out) bool,
) (model.RBACPage[Out], error) {
	scope, err := s.requireScopeRead(ctx, clusterID, namespace)
	if err != nil {
		return model.RBACPage[Out]{}, err
	}
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return model.RBACPage[Out]{}, err
	}
	raw, err := fetch(handle)
	if err != nil {
		return model.RBACPage[Out]{}, mapResourceErr(err)
	}
	filtered := make([]Out, 0, len(raw))
	for i := range raw {
		item := conv(raw[i])
		if (nsOf == nil || scope.CanReadNamespace(clusterID, nsOf(item))) && (keep == nil || keep(item)) {
			filtered = append(filtered, item)
		}
	}
	return paginateItems(filtered, page, pageSize, defaultSize), nil
}

func listCachedNS[Raw, Out any](
	ctx context.Context, s *ClusterService, clusterID, namespace string, q model.ResourceListQuery,
	cached func(*kubeclient.ClusterCache) ([]Raw, error), direct func(kubernetes.Interface) ([]Raw, error),
	conv func(Raw) Out, nsOf func(Out) string, keep func(Out) bool,
) (model.RBACPage[Out], error) {
	return listNSResource(ctx, s, clusterID, namespace, q.Page, q.PageSize, 20,
		func(h *kubeclient.ClusterHandle) ([]Raw, error) {
			return fetchWithCache(ctx, func() ([]Raw, error) { return cached(h.Cache()) }, func() ([]Raw, error) { return direct(h.Client()) })
		}, conv, nsOf, keep)
}

func getScopedResource[Raw, Out any](
	ctx context.Context, s *ClusterService, clusterID, namespace string,
	fetch func(kubernetes.Interface) (Raw, error), conv func(Raw) Out,
) (Out, error) {
	var zero Out
	if namespace != "" {
		if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
			return zero, err
		}
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return zero, err
	}
	detail, err := fetch(client)
	if err != nil {
		return zero, mapResourceErr(err)
	}
	return conv(detail), nil
}

func (s *ClusterService) auditResource(ctx context.Context, action, code, namespace, plural, kind, name string, extra map[string]any) {
	target, snap := fmt.Sprintf("%s/%s/%s", code, plural, name), map[string]any{"cluster": code, "kind": kind, "name": name}
	if namespace != "" {
		target, snap["namespace"] = fmt.Sprintf("%s/%s/%s/%s", code, namespace, plural, name), namespace
	}
	for k, v := range extra {
		snap[k] = v
	}
	_ = s.store.RecordAudit(ctx, action, target, map[string]any{"target_snapshot": snap})
}

func (s *ClusterService) deleteScopedResource(ctx context.Context, clusterID, namespace, name, plural, kind, auditAction string, delFn func(kubernetes.Interface) error, cacheRes ...kubeclient.CacheResource) error {
	if err := s.requireScopeWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return err
	}
	if err := delFn(client); err != nil {
		return mapResourceErr(err)
	}
	if len(cacheRes) > 0 {
		s.invalidateHandleCache(cluster, namespace, cacheRes...)
	}
	s.auditResource(ctx, auditAction, cluster.Code, namespace, plural, kind, name, nil)
	return nil
}

func applyScopedResource[Raw, Out any](
	ctx context.Context, s *ClusterService, clusterID, namespace, name, plural, kind, auditAction string,
	op func(kubernetes.Interface) (Raw, map[string]any, error), conv func(Raw) Out, cacheRes ...kubeclient.CacheResource,
) (Out, error) {
	var zero Out
	if err := s.requireScopeWrite(ctx, clusterID, namespace); err != nil {
		return zero, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return zero, err
	}
	detail, extraSnap, err := op(client)
	if err != nil {
		return zero, mapResourceErr(err)
	}
	if len(cacheRes) > 0 {
		s.invalidateHandleCache(cluster, namespace, cacheRes...)
	}
	s.auditResource(ctx, auditAction, cluster.Code, namespace, plural, kind, name, extraSnap)
	return conv(detail), nil
}

func applyYAMLResource[Raw, Out any](
	ctx context.Context, s *ClusterService, clusterID, namespace, name, plural, kind string,
	op func(kubernetes.Interface) (Raw, error), conv func(Raw) Out, cacheRes ...kubeclient.CacheResource,
) (Out, error) {
	return applyScopedResource(ctx, s, clusterID, namespace, name, plural, kind, "resources.yaml.apply",
		func(c kubernetes.Interface) (Raw, map[string]any, error) { d, err := op(c); return d, nil, err }, conv, cacheRes...)
}

// ListWorkloads 查询命名空间下指定类型的工作负载分页列表。
func (s *ClusterService) ListWorkloads(ctx context.Context, clusterID, namespace, kindRaw string, query model.ResourceListQuery) (model.RBACPage[model.WorkloadItem], error) {
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.RBACPage[model.WorkloadItem]{}, mapResourceErr(err)
	}
	search, statusFilter := strings.ToLower(strings.TrimSpace(query.Search)), strings.ToLower(strings.TrimSpace(query.Status))
	return listCachedNS(ctx, s, clusterID, namespace, query,
		func(c *kubeclient.ClusterCache) ([]kubeclient.WorkloadSummary, error) {
			return c.ListWorkloads(ctx, kind, namespace)
		},
		func(c kubernetes.Interface) ([]kubeclient.WorkloadSummary, error) {
			return kubeclient.ListWorkloads(ctx, c, kind, namespace)
		},
		toModelWorkloadItem, func(it model.WorkloadItem) string { return it.Namespace },
		func(it model.WorkloadItem) bool {
			return (statusFilter == "" || strings.ToLower(it.Status) == statusFilter) && (containsAnyFold(search, it.Name, it.Namespace) || slicesContainsFold(it.Images, search))
		})
}

// GetWorkload 获取工作负载详情、容器配置及干净 YAML。
func (s *ClusterService) GetWorkload(ctx context.Context, clusterID, namespace, kindRaw, name string) (model.WorkloadDetail, error) {
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.WorkloadDetail{}, mapResourceErr(err)
	}
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.WorkloadDetail, error) {
			return kubeclient.GetWorkload(ctx, c, kind, namespace, name)
		}, toModelWorkloadDetail)
}

// GetWorkloadTopology 构建以指定工作负载为中心的多层资源关系拓扑图（优先走集群 Informer 缓存）。
func (s *ClusterService) GetWorkloadTopology(ctx context.Context, clusterID, namespace, kindRaw, name string) (model.WorkloadTopology, error) {
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.WorkloadTopology{}, mapResourceErr(err)
	}
	return s.getScopedTopology(ctx, clusterID, namespace, func(h *kubeclient.ClusterHandle) (kubeclient.WorkloadTopology, error) {
		_, dyn, _ := s.activeClusterDynamicClient(ctx, clusterID)
		return kubeclient.GetWorkloadTopologyWithCache(ctx, h.Client(), h.Cache(), namespace, kind, name, dyn)
	})
}

// GetPodTopology 构建以指定 Pod 为中心的多层资源关系拓扑图（优先走集群 Informer 缓存）。
func (s *ClusterService) GetPodTopology(ctx context.Context, clusterID, namespace, podName string) (model.WorkloadTopology, error) {
	return s.getScopedTopology(ctx, clusterID, namespace, func(h *kubeclient.ClusterHandle) (kubeclient.WorkloadTopology, error) {
		_, dyn, _ := s.activeClusterDynamicClient(ctx, clusterID)
		return kubeclient.GetPodTopologyWithCache(ctx, h.Client(), h.Cache(), namespace, podName, dyn)
	})
}

func (s *ClusterService) getScopedTopology(ctx context.Context, clusterID, namespace string, build func(*kubeclient.ClusterHandle) (kubeclient.WorkloadTopology, error)) (model.WorkloadTopology, error) {
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	topo, err := build(handle)
	if err != nil {
		return model.WorkloadTopology{}, mapResourceErr(err)
	}
	return filterTopologyByScope(toModelTopology(topo), clusterID, scope), nil
}

func filterTopologyByScope(result model.WorkloadTopology, clusterID string, scope UserDataScope) model.WorkloadTopology {
	if scope.Unrestricted {
		return result
	}
	allowed := make(map[string]bool, len(result.Nodes))
	nodes := make([]model.TopologyNode, 0, len(result.Nodes))
	for _, n := range result.Nodes {
		if n.Namespace == "" || scope.CanReadNamespace(clusterID, n.Namespace) {
			allowed[n.ID] = true
			nodes = append(nodes, n)
		}
	}
	edges := make([]model.TopologyEdge, 0, len(result.Edges))
	for _, e := range result.Edges {
		if allowed[e.Source] && allowed[e.Target] {
			edges = append(edges, e)
		}
	}
	result.Nodes, result.Edges = nodes, edges
	return result
}

func toModelTopology(topo kubeclient.WorkloadTopology) model.WorkloadTopology {
	return model.WorkloadTopology{
		RootID: topo.RootID,
		Nodes:  mapSlice(topo.Nodes, func(n kubeclient.TopologyNode) model.TopologyNode { return model.TopologyNode(n) }),
		Edges:  mapSlice(topo.Edges, func(e kubeclient.TopologyEdge) model.TopologyEdge { return model.TopologyEdge(e) }),
	}
}

func (s *ClusterService) mutateWorkload(
	ctx context.Context, clusterID, namespace, kindRaw, name, auditAction string,
	op func(kubernetes.Interface, kubeclient.WorkloadKind) (kubeclient.WorkloadSummary, map[string]any, error),
	extraCache ...kubeclient.CacheResource,
) (model.WorkloadItem, error) {
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.WorkloadItem{}, mapResourceErr(err)
	}
	return applyScopedResource(ctx, s, clusterID, namespace, name, string(kind), string(kind), auditAction,
		func(c kubernetes.Interface) (kubeclient.WorkloadSummary, map[string]any, error) { return op(c, kind) },
		toModelWorkloadItem, append(workloadCacheResources(kind), extraCache...)...)
}

// ScaleWorkload 调整工作负载副本数并记录审计日志。
func (s *ClusterService) ScaleWorkload(ctx context.Context, clusterID, namespace, kindRaw, name string, input model.WorkloadScaleInput) (model.WorkloadItem, error) {
	return s.mutateWorkload(ctx, clusterID, namespace, kindRaw, name, "workloads.scale",
		func(c kubernetes.Interface, k kubeclient.WorkloadKind) (kubeclient.WorkloadSummary, map[string]any, error) {
			u, err := kubeclient.ScaleWorkload(ctx, c, k, namespace, name, input.Replicas)
			return u, map[string]any{"name": u.Name, "replicas": input.Replicas}, err
		})
}

// RestartWorkload 触发工作负载滚动重启并记录审计日志。
func (s *ClusterService) RestartWorkload(ctx context.Context, clusterID, namespace, kindRaw, name string) (model.WorkloadItem, error) {
	return s.mutateWorkload(ctx, clusterID, namespace, kindRaw, name, "workloads.restart",
		func(c kubernetes.Interface, k kubeclient.WorkloadKind) (kubeclient.WorkloadSummary, map[string]any, error) {
			u, err := kubeclient.RestartWorkload(ctx, c, k, namespace, name)
			return u, map[string]any{"name": u.Name, "restarted_at": u.RestartedAt}, err
		})
}

// TriggerCronJob 手动触发 CronJob 立即创建并执行一次 Job，同时记录审计日志。
func (s *ClusterService) TriggerCronJob(ctx context.Context, clusterID, namespace, kindRaw, name string) (model.WorkloadItem, error) {
	return s.mutateWorkload(ctx, clusterID, namespace, kindRaw, name, "workloads.trigger",
		func(c kubernetes.Interface, k kubeclient.WorkloadKind) (kubeclient.WorkloadSummary, map[string]any, error) {
			if k != kubeclient.WorkloadKindCronJobs {
				return kubeclient.WorkloadSummary{}, nil, kubeclient.ErrTriggerUnsupported
			}
			u, err := kubeclient.TriggerCronJob(ctx, c, namespace, name)
			return u, map[string]any{"job_name": u.Name}, err
		}, kubeclient.CacheResourceJobs, kubeclient.CacheResourcePods)
}

// SetWorkloadSuspended 暂停或恢复 CronJob / Job / Deployment 的调度并记录审计日志。
func (s *ClusterService) SetWorkloadSuspended(ctx context.Context, clusterID, namespace, kindRaw, name string, input model.WorkloadSuspendInput) (model.WorkloadItem, error) {
	return s.mutateWorkload(ctx, clusterID, namespace, kindRaw, name, "workloads.suspend",
		func(c kubernetes.Interface, k kubeclient.WorkloadKind) (kubeclient.WorkloadSummary, map[string]any, error) {
			u, err := kubeclient.SetWorkloadSuspended(ctx, c, k, namespace, name, input.Suspended)
			return u, map[string]any{"name": u.Name, "suspended": input.Suspended}, err
		})
}

// DeleteWorkload 删除指定工作负载并记录审计日志。
func (s *ClusterService) DeleteWorkload(ctx context.Context, clusterID, namespace, kindRaw, name string) error {
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return mapResourceErr(err)
	}
	return s.deleteScopedResource(ctx, clusterID, namespace, name, string(kind), string(kind), "workloads.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteWorkload(ctx, c, kind, namespace, name) }, workloadCacheResources(kind)...)
}

// ListPods 优先从 Per-Cluster Informer 缓存查询命名空间下符合条件的 Pod 分页列表。
func (s *ClusterService) ListPods(ctx context.Context, clusterID, namespace string, query model.PodQuery) (model.RBACPage[model.PodItem], error) {
	nodeFilter := strings.ToLower(strings.TrimSpace(query.NodeName))
	search, statusFilter := strings.ToLower(strings.TrimSpace(query.Search)), strings.ToLower(strings.TrimSpace(query.Status))
	return listNSResource(ctx, s, clusterID, namespace, query.Page, query.PageSize, 20,
		func(h *kubeclient.ClusterHandle) ([]kubeclient.PodSummary, error) {
			return fetchWithCache(ctx, func() ([]kubeclient.PodSummary, error) {
				if nodeFilter != "" {
					return h.Cache().ListPodsByNode(ctx, namespace, nodeFilter, query.LabelSelector)
				}
				return h.Cache().ListPods(ctx, namespace, query.LabelSelector)
			}, func() ([]kubeclient.PodSummary, error) {
				return kubeclient.ListPods(ctx, h.Client(), namespace, query.LabelSelector)
			})
		},
		toModelPodItem, func(it model.PodItem) string { return it.Namespace },
		func(it model.PodItem) bool {
			return matchesPodStatusFilter(it, statusFilter) && (nodeFilter == "" || strings.ToLower(it.NodeName) == nodeFilter) &&
				containsAnyFold(search, it.Name, it.Namespace, it.PodIP, it.NodeName, it.OwnerName)
		})
}

// GetPod 获取单个 Pod 的详情与干净 YAML。
func (s *ClusterService) GetPod(ctx context.Context, clusterID, namespace, podName string) (model.PodDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.PodDetail, error) {
			return kubeclient.GetPod(ctx, c, namespace, podName)
		},
		func(d kubeclient.PodDetail) model.PodDetail {
			return model.PodDetail{
				PodItem: toModelPodItem(d.PodSummary), Annotations: nonNilMap(d.Annotations),
				Conditions: toModelConditions(d.Conditions), Reason: d.Reason, Message: d.Message, YAML: d.YAML,
			}
		})
}

// GetPodLogs 拉取 Pod 容器日志。
func (s *ClusterService) GetPodLogs(ctx context.Context, clusterID, namespace, podName string, q model.PodLogsQuery) (model.PodLogsResult, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.PodLogsResult, error) {
			return kubeclient.GetPodLogs(ctx, c, namespace, podName, kubeclient.PodLogsParams{
				Container: q.Container, TailLines: q.TailLines, Timestamps: q.Timestamps, Previous: q.Previous, SinceSeconds: q.SinceSeconds,
			})
		}, func(r kubeclient.PodLogsResult) model.PodLogsResult { return model.PodLogsResult(r) })
}

// ListEvents 查询命名空间或特定对象的 Kubernetes Events 流。
func (s *ClusterService) ListEvents(ctx context.Context, clusterID, namespace string, query model.EventQuery) (model.RBACPage[model.K8sEventItem], error) {
	typeFilter, search := strings.ToLower(strings.TrimSpace(query.Type)), strings.ToLower(strings.TrimSpace(query.Search))
	return listNSResource(ctx, s, clusterID, namespace, query.Page, query.PageSize, 50,
		func(h *kubeclient.ClusterHandle) ([]kubeclient.K8sEventItem, error) {
			return kubeclient.ListEvents(ctx, h.Client(), namespace, query.InvolvedKind, query.InvolvedName)
		},
		func(ev kubeclient.K8sEventItem) model.K8sEventItem { return model.K8sEventItem(ev) },
		func(it model.K8sEventItem) string { return it.Namespace },
		func(it model.K8sEventItem) bool {
			return (typeFilter == "" || strings.ToLower(it.Type) == typeFilter) && containsAnyFold(search, it.Reason, it.Message, it.Namespace, it.InvolvedName, it.Source)
		})
}

// ListServices 优先从 Per-Cluster Informer 缓存查询命名空间下的 Service 列表。
func (s *ClusterService) ListServices(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ServiceItem], error) {
	search, typeFilter := strings.ToLower(strings.TrimSpace(query.Search)), strings.ToLower(strings.TrimSpace(query.Status))
	return listCachedNS(ctx, s, clusterID, namespace, query,
		func(c *kubeclient.ClusterCache) ([]kubeclient.ServiceSummary, error) {
			return c.ListServices(ctx, namespace)
		},
		func(c kubernetes.Interface) ([]kubeclient.ServiceSummary, error) {
			return kubeclient.ListServices(ctx, c, namespace)
		},
		toModelServiceItem, func(it model.ServiceItem) string { return it.Namespace },
		func(it model.ServiceItem) bool {
			return (typeFilter == "" || strings.ToLower(it.Type) == typeFilter) && containsAnyFold(search, it.Name, it.Namespace, it.ClusterIP)
		})
}

// GetService 获取 Service 详情与 Endpoints。
func (s *ClusterService) GetService(ctx context.Context, clusterID, namespace, name string) (model.ServiceDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.ServiceDetail, error) {
			return kubeclient.GetService(ctx, c, namespace, name)
		}, toModelServiceDetail)
}

// ListConfigMaps 优先从 Per-Cluster Informer 缓存查询命名空间下的 ConfigMap 列表。
func (s *ClusterService) ListConfigMaps(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ConfigMapItem], error) {
	search := strings.ToLower(strings.TrimSpace(query.Search))
	return listCachedNS(ctx, s, clusterID, namespace, query,
		func(c *kubeclient.ClusterCache) ([]kubeclient.ConfigMapSummary, error) {
			return c.ListConfigMaps(ctx, namespace)
		},
		func(c kubernetes.Interface) ([]kubeclient.ConfigMapSummary, error) {
			return kubeclient.ListConfigMaps(ctx, c, namespace)
		},
		toModelConfigMapItem, func(it model.ConfigMapItem) string { return it.Namespace },
		func(it model.ConfigMapItem) bool {
			return containsAnyFold(search, it.Name, it.Namespace) || slicesContainsFold(it.Keys, search)
		})
}

// GetConfigMap 获取 ConfigMap 详情与数据内容。
func (s *ClusterService) GetConfigMap(ctx context.Context, clusterID, namespace, name string) (model.ConfigMapDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.ConfigMapDetail, error) {
			return kubeclient.GetConfigMap(ctx, c, namespace, name)
		}, toModelConfigMapDetail)
}

// ListSecrets 查询命名空间下的 Secret 脱敏列表。
func (s *ClusterService) ListSecrets(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.SecretItem], error) {
	search, typeFilter := strings.ToLower(strings.TrimSpace(query.Search)), strings.ToLower(strings.TrimSpace(query.Status))
	return listNSResource(ctx, s, clusterID, namespace, query.Page, query.PageSize, 20,
		func(h *kubeclient.ClusterHandle) ([]kubeclient.SecretSummary, error) {
			return kubeclient.ListSecrets(ctx, h.Client(), namespace)
		},
		toModelSecretItem, func(it model.SecretItem) string { return it.Namespace },
		func(it model.SecretItem) bool {
			return (typeFilter == "" || strings.ToLower(it.Type) == typeFilter) && (containsAnyFold(search, it.Name, it.Namespace, it.Type) || slicesContainsFold(it.Keys, search))
		})
}

// GetSecretMasked 获取默认脱敏的 Secret 详情。
func (s *ClusterService) GetSecretMasked(ctx context.Context, clusterID, namespace, name string) (model.SecretDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.SecretDetail, error) {
			return kubeclient.GetSecretMasked(ctx, c, namespace, name)
		}, toModelSecretDetail)
}

// RevealSecretValues 按需解密读取 Secret 明文条目并写入审计日志（审计仅记录资源标识，不记录明文值）。
func (s *ClusterService) RevealSecretValues(ctx context.Context, clusterID, namespace, name string) (model.SecretRevealResult, error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return model.SecretRevealResult{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.SecretRevealResult{}, err
	}
	res, err := kubeclient.RevealSecretValues(ctx, client, namespace, name)
	if err != nil {
		return model.SecretRevealResult{}, mapResourceErr(err)
	}
	entries := mapSlice(res.Entries, func(e kubeclient.SecretRevealEntry) model.SecretRevealEntry { return model.SecretRevealEntry(e) })
	_ = s.store.RecordAudit(ctx, "resources.secret.reveal", fmt.Sprintf("%s/%s/%s", cluster.Code, namespace, res.Name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "name": res.Name, "type": res.Type, "keys_count": len(entries)},
	})
	return model.SecretRevealResult{Name: res.Name, Namespace: res.Namespace, Type: res.Type, Entries: entries}, nil
}

// ListIngresses 优先从 Per-Cluster Informer 缓存查询命名空间（或 _all）下的 Ingress 列表。
func (s *ClusterService) ListIngresses(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.IngressItem], error) {
	search := strings.ToLower(strings.TrimSpace(query.Search))
	return listCachedNS(ctx, s, clusterID, namespace, query,
		func(c *kubeclient.ClusterCache) ([]kubeclient.IngressSummary, error) {
			return c.ListIngresses(ctx, namespace)
		},
		func(c kubernetes.Interface) ([]kubeclient.IngressSummary, error) {
			return kubeclient.ListIngresses(ctx, c, namespace)
		},
		toModelIngressItem, func(it model.IngressItem) string { return it.Namespace },
		func(it model.IngressItem) bool {
			return containsAnyFold(search, it.Name, it.Namespace, it.IngressClass) || slicesContainsFold(it.Hosts, search)
		})
}

// GetIngress 获取单个 Ingress 详情与 YAML。
func (s *ClusterService) GetIngress(ctx context.Context, clusterID, namespace, name string) (model.IngressDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.IngressDetail, error) {
			return kubeclient.GetIngress(ctx, c, namespace, name)
		}, toModelIngressDetail)
}

// ListPVCs 优先从 Per-Cluster Informer 缓存查询命名空间（或 _all）下的 PVC 列表。
func (s *ClusterService) ListPVCs(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.PVCItem], error) {
	search, statusFilter := strings.ToLower(strings.TrimSpace(query.Search)), strings.ToLower(strings.TrimSpace(query.Status))
	return listCachedNS(ctx, s, clusterID, namespace, query,
		func(c *kubeclient.ClusterCache) ([]kubeclient.PVCSummary, error) { return c.ListPVCs(ctx, namespace) },
		func(c kubernetes.Interface) ([]kubeclient.PVCSummary, error) {
			return kubeclient.ListPVCs(ctx, c, namespace)
		},
		toModelPVCItem, func(it model.PVCItem) string { return it.Namespace },
		func(it model.PVCItem) bool {
			return (statusFilter == "" || strings.ToLower(it.Status) == statusFilter) && containsAnyFold(search, it.Name, it.Namespace, it.StorageClass, it.VolumeName)
		})
}

// GetPVC 获取单个 PVC 详情与 YAML。
func (s *ClusterService) GetPVC(ctx context.Context, clusterID, namespace, name string) (model.PVCDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.PVCDetail, error) {
			return kubeclient.GetPVC(ctx, c, namespace, name)
		}, toModelPVCDetail)
}

// ListStorageClasses 优先从 Per-Cluster Informer 缓存查询集群级 StorageClass 列表。
func (s *ClusterService) ListStorageClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.StorageClassItem], error) {
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return model.RBACPage[model.StorageClassItem]{}, err
	}
	raw, err := fetchWithCache(ctx,
		func() ([]kubeclient.StorageClassSummary, error) { return handle.Cache().ListStorageClasses(ctx) },
		func() ([]kubeclient.StorageClassSummary, error) {
			return kubeclient.ListStorageClasses(ctx, handle.Client())
		})
	if err != nil {
		return model.RBACPage[model.StorageClassItem]{}, mapResourceErr(err)
	}
	search := strings.ToLower(strings.TrimSpace(query.Search))
	filtered := make([]model.StorageClassItem, 0, len(raw))
	for i := range raw {
		if item := toModelStorageClassItem(raw[i]); containsAnyFold(search, item.Name, item.Provisioner) {
			filtered = append(filtered, item)
		}
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// GetStorageClass 获取单个 StorageClass 详情与 YAML。
func (s *ClusterService) GetStorageClass(ctx context.Context, clusterID, name string) (model.StorageClassDetail, error) {
	return getScopedResource(ctx, s, clusterID, "",
		func(c kubernetes.Interface) (kubeclient.StorageClassDetail, error) {
			return kubeclient.GetStorageClass(ctx, c, name)
		}, toModelStorageClassDetail)
}

// DeleteService 删除指定 Service 并记录审计。
func (s *ClusterService) DeleteService(ctx context.Context, clusterID, namespace, name string) error {
	return s.deleteScopedResource(ctx, clusterID, namespace, name, "services", "Service", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteService(ctx, c, namespace, name) }, kubeclient.CacheResourceServices)
}

// DeleteIngress 删除指定 Ingress 并记录审计。
func (s *ClusterService) DeleteIngress(ctx context.Context, clusterID, namespace, name string) error {
	return s.deleteScopedResource(ctx, clusterID, namespace, name, "ingresses", "Ingress", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteIngress(ctx, c, namespace, name) }, kubeclient.CacheResourceIngresses)
}

// DeleteConfigMap 删除指定 ConfigMap 并记录审计。
func (s *ClusterService) DeleteConfigMap(ctx context.Context, clusterID, namespace, name string) error {
	return s.deleteScopedResource(ctx, clusterID, namespace, name, "configmaps", "ConfigMap", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteConfigMap(ctx, c, namespace, name) }, kubeclient.CacheResourceConfigMaps)
}

// DeleteSecret 删除指定 Secret 并记录审计。
func (s *ClusterService) DeleteSecret(ctx context.Context, clusterID, namespace, name string) error {
	return s.deleteScopedResource(ctx, clusterID, namespace, name, "secrets", "Secret", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteSecret(ctx, c, namespace, name) })
}

// DeletePVC 删除指定 PVC 并记录审计。
func (s *ClusterService) DeletePVC(ctx context.Context, clusterID, namespace, name string) error {
	return s.deleteScopedResource(ctx, clusterID, namespace, name, "pvcs", "PVC", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeletePVC(ctx, c, namespace, name) }, kubeclient.CacheResourcePVCs)
}

// DeleteStorageClass 删除指定 StorageClass 并记录审计。
func (s *ClusterService) DeleteStorageClass(ctx context.Context, clusterID, name string) error {
	return s.deleteScopedResource(ctx, clusterID, "", name, "storageclasses", "StorageClass", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteStorageClass(ctx, c, name) }, kubeclient.CacheResourceStorageClasses)
}

// ApplyServiceYAML 在线更新 Service YAML 并记录审计。
func (s *ClusterService) ApplyServiceYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.ServiceDetail, error) {
	return applyYAMLResource(ctx, s, clusterID, namespace, name, "services", "Service",
		func(c kubernetes.Interface) (kubeclient.ServiceDetail, error) {
			return kubeclient.ApplyServiceYAML(ctx, c, namespace, name, in.YAML)
		},
		toModelServiceDetail, kubeclient.CacheResourceServices)
}

// ApplyIngressYAML 在线更新 Ingress YAML 并记录审计。
func (s *ClusterService) ApplyIngressYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.IngressDetail, error) {
	return applyYAMLResource(ctx, s, clusterID, namespace, name, "ingresses", "Ingress",
		func(c kubernetes.Interface) (kubeclient.IngressDetail, error) {
			return kubeclient.ApplyIngressYAML(ctx, c, namespace, name, in.YAML)
		},
		toModelIngressDetail, kubeclient.CacheResourceIngresses)
}

// ApplyConfigMapYAML 在线更新 ConfigMap YAML 并记录审计。
func (s *ClusterService) ApplyConfigMapYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.ConfigMapDetail, error) {
	return applyYAMLResource(ctx, s, clusterID, namespace, name, "configmaps", "ConfigMap",
		func(c kubernetes.Interface) (kubeclient.ConfigMapDetail, error) {
			return kubeclient.ApplyConfigMapYAML(ctx, c, namespace, name, in.YAML)
		},
		toModelConfigMapDetail, kubeclient.CacheResourceConfigMaps)
}

// UpdateConfigMapData 可视化更新 ConfigMap 键值对并记录审计。
func (s *ClusterService) UpdateConfigMapData(ctx context.Context, clusterID, namespace, name string, in model.ResourceDataInput) (model.ConfigMapDetail, error) {
	return applyScopedResource(ctx, s, clusterID, namespace, name, "configmaps", "ConfigMap", "resources.config.update",
		func(c kubernetes.Interface) (kubeclient.ConfigMapDetail, map[string]any, error) {
			d, err := kubeclient.UpdateConfigMapData(ctx, c, namespace, name, in.Data)
			return d, map[string]any{"keys_count": len(d.Data)}, err
		}, toModelConfigMapDetail, kubeclient.CacheResourceConfigMaps)
}

// ApplySecretYAML 在线更新 Secret YAML 并记录审计。
func (s *ClusterService) ApplySecretYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.SecretDetail, error) {
	return applyYAMLResource(ctx, s, clusterID, namespace, name, "secrets", "Secret",
		func(c kubernetes.Interface) (kubeclient.SecretDetail, error) {
			return kubeclient.ApplySecretYAML(ctx, c, namespace, name, in.YAML)
		},
		toModelSecretDetail)
}

// UpdateSecretData 可视化更新 Secret 明文键值对并记录审计（不记录明文值）。
func (s *ClusterService) UpdateSecretData(ctx context.Context, clusterID, namespace, name string, in model.ResourceDataInput) (model.SecretDetail, error) {
	return applyScopedResource(ctx, s, clusterID, namespace, name, "secrets", "Secret", "resources.config.update",
		func(c kubernetes.Interface) (kubeclient.SecretDetail, map[string]any, error) {
			d, err := kubeclient.UpdateSecretData(ctx, c, namespace, name, in.Data)
			return d, map[string]any{"keys_count": d.DataCount}, err
		}, toModelSecretDetail)
}

// ApplyPVCYAML 在线更新 PVC YAML 并记录审计。
func (s *ClusterService) ApplyPVCYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.PVCDetail, error) {
	return applyYAMLResource(ctx, s, clusterID, namespace, name, "pvcs", "PVC",
		func(c kubernetes.Interface) (kubeclient.PVCDetail, error) {
			return kubeclient.ApplyPVCYAML(ctx, c, namespace, name, in.YAML)
		},
		toModelPVCDetail, kubeclient.CacheResourcePVCs)
}

// ApplyStorageClassYAML 在线更新 StorageClass YAML 并记录审计。
func (s *ClusterService) ApplyStorageClassYAML(ctx context.Context, clusterID, name string, in model.ResourceYAMLInput) (model.StorageClassDetail, error) {
	return applyYAMLResource(ctx, s, clusterID, "", name, "storageclasses", "StorageClass",
		func(c kubernetes.Interface) (kubeclient.StorageClassDetail, error) {
			return kubeclient.ApplyStorageClassYAML(ctx, c, name, in.YAML)
		},
		toModelStorageClassDetail, kubeclient.CacheResourceStorageClasses)
}

// DrainNode 执行节点安全排空（先 Cordon，再通过 Eviction API 逐一驱逐 Pod）并写入审计日志。
func (s *ClusterService) DrainNode(ctx context.Context, clusterID, nodeName string, in model.NodeDrainInput) (model.NodeDrainResult, error) {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return model.NodeDrainResult{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.NodeDrainResult{}, err
	}
	res, err := kubeclient.DrainNode(ctx, client, nodeName, kubeclient.DrainNodeOptions(in))
	if err != nil {
		return model.NodeDrainResult{}, mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceNodes, kubeclient.CacheResourcePods)
	_ = s.store.RecordAudit(ctx, "clusters.node.drain", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
		"target_snapshot": map[string]any{
			"cluster": cluster.Code, "node": nodeName,
			"evicted_count": len(res.EvictedPods), "skipped_count": len(res.SkippedPods), "failed_count": len(res.FailedPods),
		},
	})
	return model.NodeDrainResult{
		Node: res.Node, Cordoned: res.Cordoned, EvictedPods: nonNilSlice(res.EvictedPods), SkippedPods: nonNilSlice(res.SkippedPods),
		FailedPods: mapSlice(res.FailedPods, func(f kubeclient.DrainPodFailure) model.NodeDrainPodFailure { return model.NodeDrainPodFailure(f) }),
	}, nil
}

// UpdateNodeMetadata 在线更新节点的 Labels 与 Taints 并写入审计日志。
func (s *ClusterService) UpdateNodeMetadata(ctx context.Context, clusterID, nodeName string, in model.NodeMetadataInput) (model.ClusterNode, error) {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return model.ClusterNode{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ClusterNode{}, err
	}
	var kubeTaints *[]kubeclient.NodeTaint
	if in.Taints != nil {
		list := mapSlice(*in.Taints, func(t model.NodeTaint) kubeclient.NodeTaint { return kubeclient.NodeTaint(t) })
		kubeTaints = &list
	}
	updated, err := kubeclient.UpdateNodeMetadata(ctx, client, nodeName, in.Labels, kubeTaints)
	if err != nil {
		return model.ClusterNode{}, mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceNodes)
	_ = s.store.RecordAudit(ctx, "clusters.node.update", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "node": nodeName, "taints_count": len(updated.Taints), "labels_count": len(updated.Labels)},
	})
	return toModelClusterNode(updated), nil
}

func requiredApplyPermission(gvk schema.GroupVersionKind, isClusterScoped bool) string {
	group, kind := strings.ToLower(strings.TrimSpace(gvk.Group)), strings.ToLower(strings.TrimSpace(gvk.Kind))
	if group == "" {
		switch kind {
		case "secret":
			return "resources.secrets.write"
		case "namespace":
			return "namespaces.write"
		case "node", "persistentvolume", "serviceaccount":
			return "clusters.write"
		case "pod", "replicationcontroller":
			return "workloads.write"
		case "service", "configmap", "persistentvolumeclaim":
			return "resources.write"
		}
	}
	if group == "rbac.authorization.k8s.io" {
		return "clusters.write"
	}
	if isClusterScoped {
		if group == "storage.k8s.io" && kind == "storageclass" {
			return "resources.write"
		}
		return "clusters.write"
	}
	if group == "apps" || group == "batch" || group == "autoscaling" || (group == "policy" && kind == "poddisruptionbudget") {
		return "workloads.write"
	}
	return "resources.write"
}

// ApplyClusterYAML 通过 Server-Side Apply 执行多文档 YAML 创建/更新或 Dry-Run 预检（复用集群级 Discovery 缓存）。
func (s *ClusterService) ApplyClusterYAML(ctx context.Context, clusterID string, input model.ApplyYAMLInput) (model.ApplyYAMLResult, error) {
	scope, err := s.requireClusterRead(ctx, clusterID)
	if err != nil {
		return model.ApplyYAMLResult{}, err
	}
	cluster, handle, restCfg, err := s.activeClusterRestConfig(ctx, clusterID)
	if err != nil {
		return model.ApplyYAMLResult{}, err
	}
	actor, hasActor := model.UserFromContext(ctx)
	checkRBAC := s.authorizer != nil && hasActor && strings.TrimSpace(actor.UserID) != ""
	checkedPerms := make(map[string]bool)
	type userPermAuth interface {
		AuthorizeUser(context.Context, string, string) error
	}

	validator := func(gvk schema.GroupVersionKind, mapping *apimeta.RESTMapping, ns string, _ *unstructured.Unstructured) error {
		isClusterScoped := mapping.Scope.Name() != apimeta.RESTScopeNameNamespace
		if !scope.Unrestricted {
			if isClusterScoped && !scope.CanWriteCluster(clusterID) {
				return response.Forbidden("无权应用集群级资源 " + gvk.Kind)
			}
			if !isClusterScoped && !scope.CanWriteNamespace(clusterID, ns) {
				return response.Forbidden(fmt.Sprintf("无权向命名空间 %q 应用资源 %s", ns, gvk.Kind))
			}
		}
		if perm := requiredApplyPermission(gvk, isClusterScoped); checkRBAC && !checkedPerms[perm] {
			var authErr error
			if ua, ok := s.authorizer.(userPermAuth); strings.TrimSpace(actor.SessionHash) == "" && ok {
				authErr = ua.AuthorizeUser(ctx, actor.UserID, perm)
			} else {
				authErr = s.authorizer.Authorize(ctx, perm)
			}
			if authErr != nil {
				return response.Forbidden(fmt.Sprintf("应用资源 %s 缺少所需权限 %s", gvk.Kind, perm))
			}
			checkedPerms[perm] = true
		}
		return nil
	}

	res, err := handle.ApplyMultiDocYAMLWithValidator(ctx, restCfg, input.YAML, input.DefaultNamespace, input.DryRun, validator)
	if err != nil {
		return model.ApplyYAMLResult{}, mapResourceErr(err)
	}
	items := make([]model.ApplyYAMLItemResult, 0, len(res.Items))
	refs := make([]string, 0, len(res.Items))
	for _, it := range res.Items {
		items = append(items, model.ApplyYAMLItemResult(it))
		ref := fmt.Sprintf("%s/%s", it.Kind, it.Name)
		if it.Namespace != "" {
			ref = fmt.Sprintf("%s/%s/%s", it.Kind, it.Namespace, it.Name)
		}
		refs = append(refs, ref)
	}
	if !input.DryRun {
		for _, it := range res.Items {
			if cacheRes := appliedCacheResources(it.Kind); len(cacheRes) > 0 {
				s.invalidateHandleCache(cluster, it.Namespace, cacheRes...)
			}
		}
		_ = s.store.RecordAudit(ctx, "resources.yaml.apply", cluster.Code, map[string]any{"target_snapshot": map[string]any{"cluster": cluster.Code, "resources": refs}})
	}
	return model.ApplyYAMLResult{DryRun: res.DryRun, Items: items}, nil
}

// GetNodeMetrics 读取集群内全部节点的实时 CPU / 内存用量（Metrics Server 不可用时优雅降级返回 available=false）。
func (s *ClusterService) GetNodeMetrics(ctx context.Context, clusterID string) (model.NodeMetricsSnapshot, error) {
	_, dyn, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return model.NodeMetricsSnapshot{}, err
	}
	snap, err := kubeclient.GetNodeMetrics(ctx, dyn)
	if err != nil {
		return model.NodeMetricsSnapshot{}, mapResourceErr(err)
	}
	items := make(map[string]model.NodeUsageMetric, len(snap.Items))
	for k, v := range snap.Items {
		items[k] = model.NodeUsageMetric(v)
	}
	return model.NodeMetricsSnapshot{Available: snap.Available, Items: items}, nil
}

// GetPodMetrics 读取指定命名空间（或 _all）下全部 Pod 的实时 CPU / 内存用量。
func (s *ClusterService) GetPodMetrics(ctx context.Context, clusterID, namespace string) (model.PodMetricsSnapshot, error) {
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return model.PodMetricsSnapshot{}, err
	}
	_, dyn, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return model.PodMetricsSnapshot{}, err
	}
	snap, err := kubeclient.GetPodMetrics(ctx, dyn, namespace)
	if err != nil {
		return model.PodMetricsSnapshot{}, mapResourceErr(err)
	}
	items := make(map[string]model.PodUsageMetric, len(snap.Items))
	for k, v := range snap.Items {
		if !scope.CanReadNamespace(clusterID, v.Namespace) {
			continue
		}
		items[k] = model.PodUsageMetric{
			Name: v.Name, Namespace: v.Namespace, CPUMilli: v.CPUMilli, MemoryBytes: v.MemoryBytes, Timestamp: v.Timestamp,
			Containers: mapSlice(v.Containers, func(c kubeclient.ContainerUsageMetric) model.ContainerUsageMetric {
				return model.ContainerUsageMetric(c)
			}),
		}
	}
	return model.PodMetricsSnapshot{Available: snap.Available, Items: items}, nil
}

func toModelWorkloadItem(w kubeclient.WorkloadSummary) model.WorkloadItem {
	return model.WorkloadItem{
		Kind: string(w.Kind), Name: w.Name, Namespace: w.Namespace, Status: w.Status,
		DesiredReplicas: w.DesiredReplicas, ReadyReplicas: w.ReadyReplicas, UpdatedReplicas: w.UpdatedReplicas, AvailableReplicas: w.AvailableReplicas,
		Images: nonNilSlice(w.Images), Labels: nonNilMap(w.Labels), Selector: w.Selector, Strategy: w.Strategy,
		ServiceName: w.ServiceName, Paused: w.Paused, RestartedAt: w.RestartedAt, Schedule: w.Schedule,
		ConcurrencyPolicy: w.ConcurrencyPolicy, ActiveJobs: w.ActiveJobs, Succeeded: w.Succeeded, Failed: w.Failed,
		StartTime: w.StartTime, CompletionTime: w.CompletionTime, LastScheduleTime: w.LastScheduleTime, LastSuccessfulTime: w.LastSuccessfulTime, CreatedAt: w.CreatedAt,
	}
}

func toModelWorkloadDetail(d kubeclient.WorkloadDetail) model.WorkloadDetail {
	return model.WorkloadDetail{
		WorkloadItem: toModelWorkloadItem(d.WorkloadSummary), Annotations: nonNilMap(d.Annotations),
		Containers: mapSlice(d.Containers, func(c kubeclient.WorkloadContainerSpec) model.WorkloadContainerSpec {
			m := model.WorkloadContainerSpec(c)
			m.Ports = nonNilSlice(m.Ports)
			return m
		}),
		Conditions: toModelConditions(d.Conditions), YAML: d.YAML,
	}
}

func toModelPodItem(p kubeclient.PodSummary) model.PodItem {
	return model.PodItem{
		Name: p.Name, Namespace: p.Namespace, Status: p.Status, Phase: p.Phase,
		ReadyContainers: p.ReadyContainers, TotalContainers: p.TotalContainers, Restarts: p.Restarts,
		PodIP: p.PodIP, HostIP: p.HostIP, NodeName: p.NodeName, QoSClass: p.QoSClass, OwnerKind: p.OwnerKind, OwnerName: p.OwnerName,
		CPURequestMilli: p.CPURequestMilli, CPULimitMilli: p.CPULimitMilli, MemoryRequestBytes: p.MemoryRequestBytes, MemoryLimitBytes: p.MemoryLimitBytes,
		Containers: mapSlice(p.Containers, func(c kubeclient.PodContainerStatus) model.PodContainerStatus { return model.PodContainerStatus(c) }),
		Labels:     nonNilMap(p.Labels), CreatedAt: p.CreatedAt,
	}
}

func toModelConditions(in []kubeclient.WorkloadCondition) []model.K8sCondition {
	return mapSlice(in, func(c kubeclient.WorkloadCondition) model.K8sCondition { return model.K8sCondition(c) })
}

func toModelServiceItem(svc kubeclient.ServiceSummary) model.ServiceItem {
	return model.ServiceItem{
		Name: svc.Name, Namespace: svc.Namespace, Type: svc.Type, ClusterIP: svc.ClusterIP,
		ExternalIPs: nonNilSlice(svc.ExternalIPs), Selector: nonNilMap(svc.Selector), Labels: nonNilMap(svc.Labels), CreatedAt: svc.CreatedAt,
		Ports: mapSlice(svc.Ports, func(p kubeclient.ServicePortItem) model.ServicePortItem { return model.ServicePortItem(p) }),
	}
}

func toModelServiceDetail(d kubeclient.ServiceDetail) model.ServiceDetail {
	return model.ServiceDetail{
		ServiceItem: toModelServiceItem(d.ServiceSummary), SessionAffinity: d.SessionAffinity, Annotations: nonNilMap(d.Annotations), YAML: d.YAML,
		Endpoints: mapSlice(d.Endpoints, func(ep kubeclient.ServiceEndpointAddress) model.ServiceEndpointAddress {
			return model.ServiceEndpointAddress(ep)
		}),
	}
}

func toModelConfigMapItem(cm kubeclient.ConfigMapSummary) model.ConfigMapItem {
	m := model.ConfigMapItem(cm)
	m.Keys, m.BinaryKeys, m.Labels = nonNilSlice(m.Keys), nonNilSlice(m.BinaryKeys), nonNilMap(m.Labels)
	return m
}

func toModelConfigMapDetail(d kubeclient.ConfigMapDetail) model.ConfigMapDetail {
	return model.ConfigMapDetail{ConfigMapItem: toModelConfigMapItem(d.ConfigMapSummary), Annotations: nonNilMap(d.Annotations), Data: nonNilMap(d.Data), YAML: d.YAML}
}

func toModelSecretItem(sec kubeclient.SecretSummary) model.SecretItem {
	m := model.SecretItem(sec)
	m.Keys, m.Labels = nonNilSlice(m.Keys), nonNilMap(m.Labels)
	return m
}

func toModelSecretDetail(d kubeclient.SecretDetail) model.SecretDetail {
	return model.SecretDetail{SecretItem: toModelSecretItem(d.SecretSummary), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}

func toModelIngressItem(ing kubeclient.IngressSummary) model.IngressItem {
	return model.IngressItem{
		Name: ing.Name, Namespace: ing.Namespace, IngressClass: ing.IngressClass, Hosts: nonNilSlice(ing.Hosts),
		Addresses: nonNilSlice(ing.Addresses), TLS: ing.TLS, Labels: nonNilMap(ing.Labels), CreatedAt: ing.CreatedAt,
		Rules: mapSlice(ing.Rules, func(r kubeclient.IngressRuleItem) model.IngressRuleItem { return model.IngressRuleItem(r) }),
	}
}

func toModelIngressDetail(d kubeclient.IngressDetail) model.IngressDetail {
	return model.IngressDetail{IngressItem: toModelIngressItem(d.IngressSummary), TLSHosts: nonNilSlice(d.TLSHosts), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}

func toModelPVCItem(pvc kubeclient.PVCSummary) model.PVCItem {
	m := model.PVCItem(pvc)
	m.AccessModes, m.MountedBy, m.Labels = nonNilSlice(m.AccessModes), nonNilSlice(m.MountedBy), nonNilMap(m.Labels)
	return m
}

func toModelPVCDetail(d kubeclient.PVCDetail) model.PVCDetail {
	return model.PVCDetail{PVCItem: toModelPVCItem(d.PVCSummary), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}

func toModelStorageClassItem(sc kubeclient.StorageClassSummary) model.StorageClassItem {
	m := model.StorageClassItem(sc)
	m.Labels = nonNilMap(m.Labels)
	return m
}

func toModelStorageClassDetail(d kubeclient.StorageClassDetail) model.StorageClassDetail {
	return model.StorageClassDetail{
		StorageClassItem: toModelStorageClassItem(d.StorageClassSummary), Parameters: nonNilMap(d.Parameters),
		MountOptions: nonNilSlice(d.MountOptions), Annotations: nonNilMap(d.Annotations), YAML: d.YAML,
	}
}

func toModelClusterNode(n kubeclient.NodeSummary) model.ClusterNode {
	return model.ClusterNode{
		Name: n.Name, Roles: nonNilSlice(n.Roles), Status: n.Status, Unschedulable: n.Unschedulable,
		Taints:           mapSlice(n.Taints, func(t kubeclient.NodeTaint) model.NodeTaint { return model.NodeTaint(t) }),
		InternalIP:       n.InternalIP,
		KubeletVersion:   n.KubeletVersion,
		KubeProxyVersion: n.KubeProxyVersion,
		ContainerRuntime: n.ContainerRuntime,
		OSImage:          n.OSImage,
		OperatingSystem:  n.OperatingSystem,
		KernelVersion:    n.KernelVersion,
		Architecture:     n.Architecture,
		PodCount:         n.PodCount, PodCapacity: n.PodCapacity,
		CPUCapacityMilli: n.CPUCapacityMilli, CPUAllocatableMilli: n.CPUAllocatableMilli, CPURequestedMilli: n.CPURequestedMilli,
		MemoryCapacityBytes: n.MemoryCapacityBytes, MemoryAllocatableBytes: n.MemoryAllocatableBytes, MemoryRequestedBytes: n.MemoryRequestedBytes,
		Labels: nonNilMap(n.Labels), CreatedAt: n.CreatedAt,
	}
}

func toModelClusterNodeDetail(d kubeclient.NodeDetail) model.ClusterNodeDetail {
	return model.ClusterNodeDetail{
		ClusterNode:                   toModelClusterNode(d.NodeSummary),
		ExternalIP:                    d.ExternalIP,
		Hostname:                      d.Hostname,
		Addresses:                     mapSlice(d.Addresses, func(a kubeclient.NodeAddress) model.NodeAddress { return model.NodeAddress(a) }),
		PodCIDR:                       d.PodCIDR,
		PodCIDRs:                      nonNilSlice(d.PodCIDRs),
		ProviderID:                    d.ProviderID,
		MachineID:                     d.MachineID,
		SystemUUID:                    d.SystemUUID,
		BootID:                        d.BootID,
		EphemeralStorageCapacityBytes: d.EphemeralStorageCapacityBytes,
		EphemeralStorageAllocBytes:    d.EphemeralStorageAllocBytes,
		CPULimitMilli:                 d.CPULimitMilli,
		MemoryLimitBytes:              d.MemoryLimitBytes,
		Conditions:                    mapSlice(d.Conditions, func(c kubeclient.NodeCondition) model.NodeCondition { return model.NodeCondition(c) }),
		Annotations:                   nonNilMap(d.Annotations),
		YAML:                          d.YAML,
	}
}

var resourceErrMessages = []struct {
	target   error
	notFound bool
	msg      string
}{
	{kubeclient.ErrInvalidWorkloadKind, false, "不支持的工作负载类型，仅支持 deployments、statefulsets、daemonsets、jobs 或 cronjobs"},
	{kubeclient.ErrScaleUnsupported, false, "仅 Deployment 与 StatefulSet 支持手动调整副本数"},
	{kubeclient.ErrInvalidReplicas, false, "副本数必须在 0 到 1000 之间"},
	{kubeclient.ErrRestartPausedDeployment, false, "Deployment 当前处于暂停状态，请先恢复后再执行滚动重启"},
	{kubeclient.ErrRestartUnsupported, false, "仅 Deployment、StatefulSet 与 DaemonSet 支持滚动重启"},
	{kubeclient.ErrTriggerUnsupported, false, "仅 CronJob 支持手动立即触发执行"},
	{kubeclient.ErrSuspendUnsupported, false, "仅 CronJob、Job 与 Deployment 支持暂停或恢复"},
	{kubeclient.ErrRevisionNotFound, true, "未找到可回滚的目标历史版本"},
	{kubeclient.ErrRollbackSameRevision, false, "目标版本已是当前生效版本，无需回滚"},
	{kubeclient.ErrInvalidYAMLPayload, false, "YAML 格式不合法、包含未知字段或与当前资源类型/名称/命名空间不匹配"},
	{kubeclient.ErrInvalidNodeTaint, false, "节点污点配置不合法（Key 不能为空，Effect 须为 NoSchedule/PreferNoSchedule/NoExecute）"},
}

func mapResourceErr(err error) error {
	var appErr *response.AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	if errors.Is(err, kubeclient.ErrDrainBlocked) {
		return response.BadRequest(err.Error(), err)
	}
	for _, e := range resourceErrMessages {
		if errors.Is(err, e.target) {
			if e.notFound {
				return response.NotFound(e.msg)
			}
			return response.BadRequest(e.msg, err)
		}
	}
	return mapK8sAPIErr(err)
}

func matchesPodStatusFilter(item model.PodItem, statusFilter string) bool {
	if statusFilter == "" {
		return true
	}
	status := strings.ToLower(strings.TrimSpace(item.Status))
	if status == statusFilter {
		return true
	}
	if status == "terminating" {
		return false
	}
	switch statusFilter {
	case "succeeded", "completed":
		return status == "completed" || status == "succeeded" || strings.EqualFold(item.Phase, "Succeeded")
	case "pending":
		return strings.EqualFold(item.Phase, "Pending")
	case "failed":
		return strings.EqualFold(item.Phase, "Failed") || status == "error" || status == "oomkilled" || status == "evicted" ||
			strings.HasPrefix(status, "exitcode:") || strings.HasPrefix(status, "init:error") || strings.HasPrefix(status, "init:exitcode:") || strings.HasPrefix(status, "init:oom")
	case "imagepullbackoff":
		return status == "errimagepull" || status == "init:imagepullbackoff" || status == "init:errimagepull"
	case "crashloopbackoff":
		return status == "init:crashloopbackoff"
	default:
		return false
	}
}
