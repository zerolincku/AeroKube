package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"
)

// ListWorkloads 查询命名空间下指定类型的工作负载分页列表。
func (s *ClusterService) ListWorkloads(ctx context.Context, clusterID, namespace, kindRaw string, query model.ResourceListQuery) (model.RBACPage[model.WorkloadItem], error) {
	var page model.RBACPage[model.WorkloadItem]
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return page, err
	}
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return page, mapResourceErr(err)
	}
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return page, err
	}
	raw, err := handle.Cache().ListWorkloads(ctx, kind, namespace)
	if err != nil && shouldFallbackFromCache(ctx, err) {
		raw, err = kubeclient.ListWorkloads(ctx, handle.Client(), kind, namespace)
	}
	if err != nil {
		return page, mapResourceErr(err)
	}

	search := strings.ToLower(strings.TrimSpace(query.Search))
	statusFilter := strings.ToLower(strings.TrimSpace(query.Status))
	filtered := make([]model.WorkloadItem, 0, len(raw))
	for i := range raw {
		item := toModelWorkloadItem(raw[i])
		if !scope.CanReadNamespace(clusterID, item.Namespace) {
			continue
		}
		if statusFilter != "" && strings.ToLower(item.Status) != statusFilter {
			continue
		}
		if search != "" {
			matched := strings.Contains(strings.ToLower(item.Name), search) ||
				strings.Contains(strings.ToLower(item.Namespace), search) ||
				slicesContainsFold(item.Images, search)
			if !matched {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// GetWorkload 获取工作负载详情、容器配置及干净 YAML。
func (s *ClusterService) GetWorkload(ctx context.Context, clusterID, namespace, kindRaw, name string) (model.WorkloadDetail, error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return model.WorkloadDetail{}, err
	}
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.WorkloadDetail{}, mapResourceErr(err)
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.WorkloadDetail{}, err
	}
	detail, err := kubeclient.GetWorkload(ctx, client, kind, namespace, name)
	if err != nil {
		return model.WorkloadDetail{}, mapResourceErr(err)
	}

	containers := make([]model.WorkloadContainerSpec, 0, len(detail.Containers))
	for _, c := range detail.Containers {
		containers = append(containers, model.WorkloadContainerSpec{
			Name:          c.Name,
			Image:         c.Image,
			Ports:         nonNilSlice(c.Ports),
			Init:          c.Init,
			CPURequest:    c.CPURequest,
			CPULimit:      c.CPULimit,
			MemoryRequest: c.MemoryRequest,
			MemoryLimit:   c.MemoryLimit,
		})
	}
	return model.WorkloadDetail{
		WorkloadItem: toModelWorkloadItem(detail.WorkloadSummary),
		Annotations:  nonNilMap(detail.Annotations),
		Containers:   containers,
		Conditions:   toModelConditions(detail.Conditions),
		YAML:         detail.YAML,
	}, nil
}

// GetWorkloadTopology 构建以指定工作负载为中心的多层资源关系拓扑图（优先走集群 Informer 缓存）。
func (s *ClusterService) GetWorkloadTopology(ctx context.Context, clusterID, namespace, kindRaw, name string) (model.WorkloadTopology, error) {
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.WorkloadTopology{}, mapResourceErr(err)
	}
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	_, dynClient, _ := s.activeClusterDynamicClient(ctx, clusterID)
	topo, err := kubeclient.GetWorkloadTopologyWithCache(ctx, handle.Client(), handle.Cache(), namespace, kind, name, dynClient)
	if err != nil {
		return model.WorkloadTopology{}, mapResourceErr(err)
	}
	return filterTopologyByScope(toModelTopology(topo), clusterID, scope), nil
}

// GetPodTopology 构建以指定 Pod 为中心的多层资源关系拓扑图（优先走集群 Informer 缓存）。
func (s *ClusterService) GetPodTopology(ctx context.Context, clusterID, namespace, podName string) (model.WorkloadTopology, error) {
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	_, dynClient, _ := s.activeClusterDynamicClient(ctx, clusterID)
	topo, err := kubeclient.GetPodTopologyWithCache(ctx, handle.Client(), handle.Cache(), namespace, podName, dynClient)
	if err != nil {
		return model.WorkloadTopology{}, mapResourceErr(err)
	}
	return filterTopologyByScope(toModelTopology(topo), clusterID, scope), nil
}

func filterTopologyByScope(result model.WorkloadTopology, clusterID string, scope UserDataScope) model.WorkloadTopology {
	if scope.Unrestricted {
		return result
	}
	allowedIDs := make(map[string]bool, len(result.Nodes))
	filteredNodes := make([]model.TopologyNode, 0, len(result.Nodes))
	for _, n := range result.Nodes {
		if n.Namespace != "" && !scope.CanReadNamespace(clusterID, n.Namespace) {
			continue
		}
		allowedIDs[n.ID] = true
		filteredNodes = append(filteredNodes, n)
	}
	filteredEdges := make([]model.TopologyEdge, 0, len(result.Edges))
	for _, e := range result.Edges {
		if allowedIDs[e.Source] && allowedIDs[e.Target] {
			filteredEdges = append(filteredEdges, e)
		}
	}
	result.Nodes = filteredNodes
	result.Edges = filteredEdges
	return result
}

func toModelTopology(topo kubeclient.WorkloadTopology) model.WorkloadTopology {
	nodes := make([]model.TopologyNode, 0, len(topo.Nodes))
	for _, n := range topo.Nodes {
		nodes = append(nodes, model.TopologyNode{
			ID:         n.ID,
			Kind:       n.Kind,
			Name:       n.Name,
			Namespace:  n.Namespace,
			Status:     n.Status,
			Subtitle:   n.Subtitle,
			Layer:      n.Layer,
			CRDName:    n.CRDName,
			CRDVersion: n.CRDVersion,
		})
	}
	edges := make([]model.TopologyEdge, 0, len(topo.Edges))
	for _, e := range topo.Edges {
		edges = append(edges, model.TopologyEdge{
			Source: e.Source,
			Target: e.Target,
			Label:  e.Label,
		})
	}
	return model.WorkloadTopology{
		RootID: topo.RootID,
		Nodes:  nodes,
		Edges:  edges,
	}
}

// ScaleWorkload 调整工作负载副本数并记录审计日志。
func (s *ClusterService) ScaleWorkload(ctx context.Context, clusterID, namespace, kindRaw, name string, input model.WorkloadScaleInput) (model.WorkloadItem, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.WorkloadItem{}, err
	}
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.WorkloadItem{}, mapResourceErr(err)
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.WorkloadItem{}, err
	}
	updated, err := kubeclient.ScaleWorkload(ctx, client, kind, namespace, name, input.Replicas)
	if err != nil {
		return model.WorkloadItem{}, mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, workloadCacheResources(kind)...)

	targetCode := fmt.Sprintf("%s/%s/%s/%s", cluster.Code, namespace, kind, updated.Name)
	_ = s.store.RecordAudit(ctx, "workloads.scale", targetCode, map[string]any{
		"target_snapshot": map[string]any{
			"cluster":   cluster.Code,
			"namespace": namespace,
			"kind":      string(kind),
			"name":      updated.Name,
			"replicas":  input.Replicas,
		},
	})
	return toModelWorkloadItem(updated), nil
}

// RestartWorkload 触发工作负载滚动重启并记录审计日志。
func (s *ClusterService) RestartWorkload(ctx context.Context, clusterID, namespace, kindRaw, name string) (model.WorkloadItem, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.WorkloadItem{}, err
	}
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.WorkloadItem{}, mapResourceErr(err)
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.WorkloadItem{}, err
	}
	updated, err := kubeclient.RestartWorkload(ctx, client, kind, namespace, name)
	if err != nil {
		return model.WorkloadItem{}, mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, workloadCacheResources(kind)...)

	targetCode := fmt.Sprintf("%s/%s/%s/%s", cluster.Code, namespace, kind, updated.Name)
	_ = s.store.RecordAudit(ctx, "workloads.restart", targetCode, map[string]any{
		"target_snapshot": map[string]any{
			"cluster":      cluster.Code,
			"namespace":    namespace,
			"kind":         string(kind),
			"name":         updated.Name,
			"restarted_at": updated.RestartedAt,
		},
	})
	return toModelWorkloadItem(updated), nil
}

// TriggerCronJob 手动触发 CronJob 立即创建并执行一次 Job，同时记录审计日志。
func (s *ClusterService) TriggerCronJob(ctx context.Context, clusterID, namespace, kindRaw, name string) (model.WorkloadItem, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.WorkloadItem{}, err
	}
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.WorkloadItem{}, mapResourceErr(err)
	}
	if kind != kubeclient.WorkloadKindCronJobs {
		return model.WorkloadItem{}, mapResourceErr(kubeclient.ErrTriggerUnsupported)
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.WorkloadItem{}, err
	}
	created, err := kubeclient.TriggerCronJob(ctx, client, namespace, name)
	if err != nil {
		return model.WorkloadItem{}, mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, kubeclient.CacheResourceCronJobs, kubeclient.CacheResourceJobs, kubeclient.CacheResourcePods)

	targetCode := fmt.Sprintf("%s/%s/%s/%s", cluster.Code, namespace, kind, name)
	_ = s.store.RecordAudit(ctx, "workloads.trigger", targetCode, map[string]any{
		"target_snapshot": map[string]any{
			"cluster":   cluster.Code,
			"namespace": namespace,
			"kind":      string(kind),
			"name":      name,
			"job_name":  created.Name,
		},
	})
	return toModelWorkloadItem(created), nil
}

// SetWorkloadSuspended 暂停或恢复 CronJob / Job / Deployment 的调度并记录审计日志。
func (s *ClusterService) SetWorkloadSuspended(ctx context.Context, clusterID, namespace, kindRaw, name string, input model.WorkloadSuspendInput) (model.WorkloadItem, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.WorkloadItem{}, err
	}
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.WorkloadItem{}, mapResourceErr(err)
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.WorkloadItem{}, err
	}
	updated, err := kubeclient.SetWorkloadSuspended(ctx, client, kind, namespace, name, input.Suspended)
	if err != nil {
		return model.WorkloadItem{}, mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, workloadCacheResources(kind)...)

	targetCode := fmt.Sprintf("%s/%s/%s/%s", cluster.Code, namespace, kind, updated.Name)
	_ = s.store.RecordAudit(ctx, "workloads.suspend", targetCode, map[string]any{
		"target_snapshot": map[string]any{
			"cluster":   cluster.Code,
			"namespace": namespace,
			"kind":      string(kind),
			"name":      updated.Name,
			"suspended": input.Suspended,
		},
	})
	return toModelWorkloadItem(updated), nil
}

// ListPods 优先从 Per-Cluster Informer 缓存查询命名空间下符合条件的 Pod 分页列表。
func (s *ClusterService) ListPods(ctx context.Context, clusterID, namespace string, query model.PodQuery) (model.RBACPage[model.PodItem], error) {
	var page model.RBACPage[model.PodItem]
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return page, err
	}
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return page, err
	}
	var raw []kubeclient.PodSummary
	nodeFilter := strings.ToLower(strings.TrimSpace(query.NodeName))
	if nodeFilter != "" {
		raw, err = handle.Cache().ListPodsByNode(ctx, namespace, nodeFilter, query.LabelSelector)
	} else {
		raw, err = handle.Cache().ListPods(ctx, namespace, query.LabelSelector)
	}
	if err != nil && shouldFallbackFromCache(ctx, err) {
		raw, err = kubeclient.ListPods(ctx, handle.Client(), namespace, query.LabelSelector)
	}
	if err != nil {
		return page, mapResourceErr(err)
	}

	search := strings.ToLower(strings.TrimSpace(query.Search))
	statusFilter := strings.ToLower(strings.TrimSpace(query.Status))
	filtered := make([]model.PodItem, 0, len(raw))
	for i := range raw {
		item := toModelPodItem(raw[i])
		if !scope.CanReadNamespace(clusterID, item.Namespace) {
			continue
		}
		if !matchesPodStatusFilter(item, statusFilter) {
			continue
		}
		if nodeFilter != "" && strings.ToLower(item.NodeName) != nodeFilter {
			continue
		}
		if search != "" {
			matched := strings.Contains(strings.ToLower(item.Name), search) ||
				strings.Contains(strings.ToLower(item.Namespace), search) ||
				strings.Contains(strings.ToLower(item.PodIP), search) ||
				strings.Contains(strings.ToLower(item.NodeName), search) ||
				strings.Contains(strings.ToLower(item.OwnerName), search)
			if !matched {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// GetPod 获取单个 Pod 的详情与干净 YAML。
func (s *ClusterService) GetPod(ctx context.Context, clusterID, namespace, podName string) (model.PodDetail, error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return model.PodDetail{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.PodDetail{}, err
	}
	detail, err := kubeclient.GetPod(ctx, client, namespace, podName)
	if err != nil {
		return model.PodDetail{}, mapResourceErr(err)
	}
	return model.PodDetail{
		PodItem:     toModelPodItem(detail.PodSummary),
		Annotations: nonNilMap(detail.Annotations),
		Conditions:  toModelConditions(detail.Conditions),
		Reason:      detail.Reason,
		Message:     detail.Message,
		YAML:        detail.YAML,
	}, nil
}

// GetPodLogs 拉取 Pod 容器日志。
func (s *ClusterService) GetPodLogs(ctx context.Context, clusterID, namespace, podName string, query model.PodLogsQuery) (model.PodLogsResult, error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return model.PodLogsResult{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.PodLogsResult{}, err
	}
	res, err := kubeclient.GetPodLogs(ctx, client, namespace, podName, kubeclient.PodLogsParams{
		Container:    query.Container,
		TailLines:    query.TailLines,
		Timestamps:   query.Timestamps,
		Previous:     query.Previous,
		SinceSeconds: query.SinceSeconds,
	})
	if err != nil {
		return model.PodLogsResult{}, mapResourceErr(err)
	}
	return model.PodLogsResult{
		PodName:   res.PodName,
		Namespace: res.Namespace,
		Container: res.Container,
		TailLines: res.TailLines,
		Truncated: res.Truncated,
		Content:   res.Content,
	}, nil
}

// ListEvents 查询命名空间或特定对象的 Kubernetes Events 流。
func (s *ClusterService) ListEvents(ctx context.Context, clusterID, namespace string, query model.EventQuery) (model.RBACPage[model.K8sEventItem], error) {
	var page model.RBACPage[model.K8sEventItem]
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return page, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return page, err
	}
	raw, err := kubeclient.ListEvents(ctx, client, namespace, query.InvolvedKind, query.InvolvedName)
	if err != nil {
		return page, mapResourceErr(err)
	}

	typeFilter := strings.ToLower(strings.TrimSpace(query.Type))
	search := strings.ToLower(strings.TrimSpace(query.Search))
	filtered := make([]model.K8sEventItem, 0, len(raw))
	for i := range raw {
		ev := raw[i]
		if !scope.CanReadNamespace(clusterID, ev.Namespace) {
			continue
		}
		if typeFilter != "" && strings.ToLower(ev.Type) != typeFilter {
			continue
		}
		if search != "" {
			matched := strings.Contains(strings.ToLower(ev.Reason), search) ||
				strings.Contains(strings.ToLower(ev.Message), search) ||
				strings.Contains(strings.ToLower(ev.Namespace), search) ||
				strings.Contains(strings.ToLower(ev.InvolvedName), search) ||
				strings.Contains(strings.ToLower(ev.Source), search)
			if !matched {
				continue
			}
		}
		filtered = append(filtered, model.K8sEventItem{
			Name:         ev.Name,
			Namespace:    ev.Namespace,
			Type:         ev.Type,
			Reason:       ev.Reason,
			Message:      ev.Message,
			Count:        ev.Count,
			Source:       ev.Source,
			InvolvedKind: ev.InvolvedKind,
			InvolvedName: ev.InvolvedName,
			FirstSeen:    ev.FirstSeen,
			LastSeen:     ev.LastSeen,
		})
	}
	return paginateItems(filtered, query.Page, query.PageSize, 50), nil
}

// ListServices 优先从 Per-Cluster Informer 缓存查询命名空间下的 Service 列表。
func (s *ClusterService) ListServices(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ServiceItem], error) {
	var page model.RBACPage[model.ServiceItem]
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return page, err
	}
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return page, err
	}
	raw, err := handle.Cache().ListServices(ctx, namespace)
	if err != nil && shouldFallbackFromCache(ctx, err) {
		raw, err = kubeclient.ListServices(ctx, handle.Client(), namespace)
	}
	if err != nil {
		return page, mapResourceErr(err)
	}
	search := strings.ToLower(strings.TrimSpace(query.Search))
	typeFilter := strings.ToLower(strings.TrimSpace(query.Status))
	filtered := make([]model.ServiceItem, 0, len(raw))
	for i := range raw {
		item := toModelServiceItem(raw[i])
		if !scope.CanReadNamespace(clusterID, item.Namespace) {
			continue
		}
		if typeFilter != "" && strings.ToLower(item.Type) != typeFilter {
			continue
		}
		if search != "" {
			matched := strings.Contains(strings.ToLower(item.Name), search) ||
				strings.Contains(strings.ToLower(item.Namespace), search) ||
				strings.Contains(strings.ToLower(item.ClusterIP), search)
			if !matched {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// GetService 获取 Service 详情与 Endpoints。
func (s *ClusterService) GetService(ctx context.Context, clusterID, namespace, name string) (model.ServiceDetail, error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return model.ServiceDetail{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ServiceDetail{}, err
	}
	detail, err := kubeclient.GetService(ctx, client, namespace, name)
	if err != nil {
		return model.ServiceDetail{}, mapResourceErr(err)
	}
	endpoints := make([]model.ServiceEndpointAddress, 0, len(detail.Endpoints))
	for _, ep := range detail.Endpoints {
		endpoints = append(endpoints, model.ServiceEndpointAddress{
			IP:       ep.IP,
			NodeName: ep.NodeName,
			PodName:  ep.PodName,
			Ready:    ep.Ready,
		})
	}
	return model.ServiceDetail{
		ServiceItem:     toModelServiceItem(detail.ServiceSummary),
		SessionAffinity: detail.SessionAffinity,
		Annotations:     nonNilMap(detail.Annotations),
		Endpoints:       endpoints,
		YAML:            detail.YAML,
	}, nil
}

// ListConfigMaps 优先从 Per-Cluster Informer 缓存查询命名空间下的 ConfigMap 列表。
func (s *ClusterService) ListConfigMaps(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ConfigMapItem], error) {
	var page model.RBACPage[model.ConfigMapItem]
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return page, err
	}
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return page, err
	}
	raw, err := handle.Cache().ListConfigMaps(ctx, namespace)
	if err != nil && shouldFallbackFromCache(ctx, err) {
		raw, err = kubeclient.ListConfigMaps(ctx, handle.Client(), namespace)
	}
	if err != nil {
		return page, mapResourceErr(err)
	}
	search := strings.ToLower(strings.TrimSpace(query.Search))
	filtered := make([]model.ConfigMapItem, 0, len(raw))
	for i := range raw {
		item := toModelConfigMapItem(raw[i])
		if !scope.CanReadNamespace(clusterID, item.Namespace) {
			continue
		}
		if search != "" {
			matched := strings.Contains(strings.ToLower(item.Name), search) ||
				strings.Contains(strings.ToLower(item.Namespace), search) ||
				slicesContainsFold(item.Keys, search)
			if !matched {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// GetConfigMap 获取 ConfigMap 详情与数据内容。
func (s *ClusterService) GetConfigMap(ctx context.Context, clusterID, namespace, name string) (model.ConfigMapDetail, error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return model.ConfigMapDetail{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ConfigMapDetail{}, err
	}
	detail, err := kubeclient.GetConfigMap(ctx, client, namespace, name)
	if err != nil {
		return model.ConfigMapDetail{}, mapResourceErr(err)
	}
	return model.ConfigMapDetail{
		ConfigMapItem: toModelConfigMapItem(detail.ConfigMapSummary),
		Annotations:   nonNilMap(detail.Annotations),
		Data:          nonNilMap(detail.Data),
		YAML:          detail.YAML,
	}, nil
}

// ListSecrets 查询命名空间下的 Secret 脱敏列表。
func (s *ClusterService) ListSecrets(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.SecretItem], error) {
	var page model.RBACPage[model.SecretItem]
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return page, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return page, err
	}
	raw, err := kubeclient.ListSecrets(ctx, client, namespace)
	if err != nil {
		return page, mapResourceErr(err)
	}
	search := strings.ToLower(strings.TrimSpace(query.Search))
	typeFilter := strings.ToLower(strings.TrimSpace(query.Status))
	filtered := make([]model.SecretItem, 0, len(raw))
	for i := range raw {
		item := toModelSecretItem(raw[i])
		if !scope.CanReadNamespace(clusterID, item.Namespace) {
			continue
		}
		if typeFilter != "" && strings.ToLower(item.Type) != typeFilter {
			continue
		}
		if search != "" {
			matched := strings.Contains(strings.ToLower(item.Name), search) ||
				strings.Contains(strings.ToLower(item.Namespace), search) ||
				strings.Contains(strings.ToLower(item.Type), search) ||
				slicesContainsFold(item.Keys, search)
			if !matched {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// GetSecretMasked 获取默认脱敏的 Secret 详情。
func (s *ClusterService) GetSecretMasked(ctx context.Context, clusterID, namespace, name string) (model.SecretDetail, error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return model.SecretDetail{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.SecretDetail{}, err
	}
	detail, err := kubeclient.GetSecretMasked(ctx, client, namespace, name)
	if err != nil {
		return model.SecretDetail{}, mapResourceErr(err)
	}
	return model.SecretDetail{
		SecretItem:  toModelSecretItem(detail.SecretSummary),
		Annotations: nonNilMap(detail.Annotations),
		YAML:        detail.YAML,
	}, nil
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

	entries := make([]model.SecretRevealEntry, 0, len(res.Entries))
	for _, entry := range res.Entries {
		entries = append(entries, model.SecretRevealEntry{
			Key:    entry.Key,
			Value:  entry.Value,
			Binary: entry.Binary,
		})
	}

	targetCode := fmt.Sprintf("%s/%s/%s", cluster.Code, namespace, res.Name)
	_ = s.store.RecordAudit(ctx, "resources.secret.reveal", targetCode, map[string]any{
		"target_snapshot": map[string]any{
			"cluster":    cluster.Code,
			"namespace":  namespace,
			"name":       res.Name,
			"type":       res.Type,
			"keys_count": len(entries),
		},
	})
	return model.SecretRevealResult{
		Name:      res.Name,
		Namespace: res.Namespace,
		Type:      res.Type,
		Entries:   entries,
	}, nil
}

func paginateItems[T any](filtered []T, reqPage, reqPageSize, defaultSize int) model.RBACPage[T] {
	pageNum := max(reqPage, 1)
	if pageNum > 1_000_000 {
		pageNum = 1_000_000
	}
	pageSize := reqPageSize
	if pageSize <= 0 {
		pageSize = defaultSize
	} else if pageSize > 200 {
		pageSize = 200
	}
	total := len(filtered)
	offset := int64(pageNum-1) * int64(pageSize)
	start := total
	if offset >= 0 && offset < int64(total) {
		start = int(offset)
	}
	end := min(start+pageSize, total)
	return model.RBACPage[T]{
		Items:    filtered[start:end],
		Total:    int64(total),
		Page:     pageNum,
		PageSize: pageSize,
	}
}

func toModelWorkloadItem(w kubeclient.WorkloadSummary) model.WorkloadItem {
	return model.WorkloadItem{
		Kind:               string(w.Kind),
		Name:               w.Name,
		Namespace:          w.Namespace,
		Status:             w.Status,
		DesiredReplicas:    w.DesiredReplicas,
		ReadyReplicas:      w.ReadyReplicas,
		UpdatedReplicas:    w.UpdatedReplicas,
		AvailableReplicas:  w.AvailableReplicas,
		Images:             nonNilSlice(w.Images),
		Labels:             nonNilMap(w.Labels),
		Selector:           w.Selector,
		Strategy:           w.Strategy,
		ServiceName:        w.ServiceName,
		Paused:             w.Paused,
		RestartedAt:        w.RestartedAt,
		Schedule:           w.Schedule,
		ConcurrencyPolicy:  w.ConcurrencyPolicy,
		ActiveJobs:         w.ActiveJobs,
		Succeeded:          w.Succeeded,
		Failed:             w.Failed,
		StartTime:          w.StartTime,
		CompletionTime:     w.CompletionTime,
		LastScheduleTime:   w.LastScheduleTime,
		LastSuccessfulTime: w.LastSuccessfulTime,
		CreatedAt:          w.CreatedAt,
	}
}

func toModelPodItem(p kubeclient.PodSummary) model.PodItem {
	containers := make([]model.PodContainerStatus, 0, len(p.Containers))
	for _, c := range p.Containers {
		containers = append(containers, model.PodContainerStatus{
			Name:               c.Name,
			Image:              c.Image,
			Ready:              c.Ready,
			RestartCount:       c.RestartCount,
			State:              c.State,
			Reason:             c.Reason,
			Message:            c.Message,
			Init:               c.Init,
			CPURequestMilli:    c.CPURequestMilli,
			CPULimitMilli:      c.CPULimitMilli,
			MemoryRequestBytes: c.MemoryRequestBytes,
			MemoryLimitBytes:   c.MemoryLimitBytes,
		})
	}
	return model.PodItem{
		Name:               p.Name,
		Namespace:          p.Namespace,
		Status:             p.Status,
		Phase:              p.Phase,
		ReadyContainers:    p.ReadyContainers,
		TotalContainers:    p.TotalContainers,
		Restarts:           p.Restarts,
		PodIP:              p.PodIP,
		HostIP:             p.HostIP,
		NodeName:           p.NodeName,
		QoSClass:           p.QoSClass,
		OwnerKind:          p.OwnerKind,
		OwnerName:          p.OwnerName,
		CPURequestMilli:    p.CPURequestMilli,
		CPULimitMilli:      p.CPULimitMilli,
		MemoryRequestBytes: p.MemoryRequestBytes,
		MemoryLimitBytes:   p.MemoryLimitBytes,
		Containers:         containers,
		Labels:             nonNilMap(p.Labels),
		CreatedAt:          p.CreatedAt,
	}
}

func toModelConditions(in []kubeclient.WorkloadCondition) []model.K8sCondition {
	out := make([]model.K8sCondition, 0, len(in))
	for _, c := range in {
		out = append(out, model.K8sCondition{
			Type:    c.Type,
			Status:  c.Status,
			Reason:  c.Reason,
			Message: c.Message,
		})
	}
	return out
}

func toModelServiceItem(svc kubeclient.ServiceSummary) model.ServiceItem {
	ports := make([]model.ServicePortItem, 0, len(svc.Ports))
	for _, p := range svc.Ports {
		ports = append(ports, model.ServicePortItem{
			Name:       p.Name,
			Protocol:   p.Protocol,
			Port:       p.Port,
			TargetPort: p.TargetPort,
			NodePort:   p.NodePort,
		})
	}
	return model.ServiceItem{
		Name:        svc.Name,
		Namespace:   svc.Namespace,
		Type:        svc.Type,
		ClusterIP:   svc.ClusterIP,
		ExternalIPs: nonNilSlice(svc.ExternalIPs),
		Ports:       ports,
		Selector:    nonNilMap(svc.Selector),
		Labels:      nonNilMap(svc.Labels),
		CreatedAt:   svc.CreatedAt,
	}
}

func toModelConfigMapItem(cm kubeclient.ConfigMapSummary) model.ConfigMapItem {
	return model.ConfigMapItem{
		Name:       cm.Name,
		Namespace:  cm.Namespace,
		Keys:       nonNilSlice(cm.Keys),
		BinaryKeys: nonNilSlice(cm.BinaryKeys),
		DataCount:  cm.DataCount,
		Immutable:  cm.Immutable,
		Labels:     nonNilMap(cm.Labels),
		CreatedAt:  cm.CreatedAt,
	}
}

func toModelSecretItem(sec kubeclient.SecretSummary) model.SecretItem {
	return model.SecretItem{
		Name:      sec.Name,
		Namespace: sec.Namespace,
		Type:      sec.Type,
		Keys:      nonNilSlice(sec.Keys),
		DataCount: sec.DataCount,
		Immutable: sec.Immutable,
		Labels:    nonNilMap(sec.Labels),
		CreatedAt: sec.CreatedAt,
	}
}

func mapResourceErr(err error) error {
	var appErr *response.AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	if errors.Is(err, kubeclient.ErrInvalidWorkloadKind) {
		return response.BadRequest("不支持的工作负载类型，仅支持 deployments、statefulsets、daemonsets、jobs 或 cronjobs", err)
	}
	if errors.Is(err, kubeclient.ErrScaleUnsupported) {
		return response.BadRequest("仅 Deployment 与 StatefulSet 支持手动调整副本数", err)
	}
	if errors.Is(err, kubeclient.ErrInvalidReplicas) {
		return response.BadRequest("副本数必须在 0 到 1000 之间", err)
	}
	if errors.Is(err, kubeclient.ErrRestartPausedDeployment) {
		return response.BadRequest("Deployment 当前处于暂停状态，请先恢复后再执行滚动重启", err)
	}
	if errors.Is(err, kubeclient.ErrRestartUnsupported) {
		return response.BadRequest("仅 Deployment、StatefulSet 与 DaemonSet 支持滚动重启", err)
	}
	if errors.Is(err, kubeclient.ErrTriggerUnsupported) {
		return response.BadRequest("仅 CronJob 支持手动立即触发执行", err)
	}
	if errors.Is(err, kubeclient.ErrSuspendUnsupported) {
		return response.BadRequest("仅 CronJob、Job 与 Deployment 支持暂停或恢复", err)
	}
	if errors.Is(err, kubeclient.ErrRevisionNotFound) {
		return response.NotFound("未找到可回滚的目标历史版本")
	}
	if errors.Is(err, kubeclient.ErrRollbackSameRevision) {
		return response.BadRequest("目标版本已是当前生效版本，无需回滚", err)
	}
	if errors.Is(err, kubeclient.ErrInvalidYAMLPayload) {
		return response.BadRequest("YAML 格式不合法、包含未知字段或与当前资源类型/名称/命名空间不匹配", err)
	}
	if errors.Is(err, kubeclient.ErrDrainBlocked) {
		return response.BadRequest(err.Error(), err)
	}
	if errors.Is(err, kubeclient.ErrInvalidNodeTaint) {
		return response.BadRequest("节点污点配置不合法（Key 不能为空，Effect 须为 NoSchedule/PreferNoSchedule/NoExecute）", err)
	}
	return mapK8sAPIErr(err)
}

func slicesContainsFold(list []string, target string) bool {
	for _, item := range list {
		if strings.Contains(strings.ToLower(item), target) {
			return true
		}
	}
	return false
}

func nonNilSlice[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}

// matchesPodStatusFilter 按展示状态与 K8s Phase 匹配 Pod 状态筛选条件，
// 避免 Completed（Phase=Succeeded）、ContainerCreating（Phase=Pending）、ErrImagePull 等细粒度展示状态被漏筛。
func matchesPodStatusFilter(item model.PodItem, statusFilter string) bool {
	if statusFilter == "" {
		return true
	}
	status := strings.ToLower(strings.TrimSpace(item.Status))
	if status == statusFilter {
		return true
	}
	// 删除中的 Pod 仅归类到 Terminating，不按其底层残留 Phase 误归入其他状态
	if status == "terminating" {
		return false
	}
	switch statusFilter {
	case "succeeded", "completed":
		return status == "completed" || status == "succeeded" || strings.EqualFold(item.Phase, "Succeeded")
	case "pending":
		return strings.EqualFold(item.Phase, "Pending")
	case "failed":
		return strings.EqualFold(item.Phase, "Failed") ||
			status == "error" ||
			status == "oomkilled" ||
			status == "evicted" ||
			strings.HasPrefix(status, "exitcode:") ||
			strings.HasPrefix(status, "init:error") ||
			strings.HasPrefix(status, "init:exitcode:") ||
			strings.HasPrefix(status, "init:oom")
	case "imagepullbackoff":
		return status == "errimagepull" ||
			status == "init:imagepullbackoff" ||
			status == "init:errimagepull"
	case "crashloopbackoff":
		return status == "init:crashloopbackoff"
	default:
		return false
	}
}
