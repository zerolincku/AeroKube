package service

import (
	"context"

	"aero-kube/internal/model"
	"aero-kube/pkg/kubeclient"
)

// GetNodeMetrics 读取集群内全部节点的实时 CPU / 内存用量（Metrics Server 不可用时优雅降级返回 available=false）。
func (s *ClusterService) GetNodeMetrics(ctx context.Context, clusterID string) (model.NodeMetricsSnapshot, error) {
	_, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return model.NodeMetricsSnapshot{}, err
	}
	snap, err := kubeclient.GetNodeMetrics(ctx, dynClient)
	if err != nil {
		return model.NodeMetricsSnapshot{}, mapResourceErr(err)
	}
	items := make(map[string]model.NodeUsageMetric, len(snap.Items))
	for k, v := range snap.Items {
		items[k] = model.NodeUsageMetric{
			Name:        v.Name,
			CPUMilli:    v.CPUMilli,
			MemoryBytes: v.MemoryBytes,
			Timestamp:   v.Timestamp,
			Window:      v.Window,
		}
	}
	return model.NodeMetricsSnapshot{
		Available: snap.Available,
		Items:     items,
	}, nil
}

// GetPodMetrics 读取指定命名空间（或 _all）下全部 Pod 的实时 CPU / 内存用量。
func (s *ClusterService) GetPodMetrics(ctx context.Context, clusterID, namespace string) (model.PodMetricsSnapshot, error) {
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return model.PodMetricsSnapshot{}, err
	}
	_, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return model.PodMetricsSnapshot{}, err
	}
	snap, err := kubeclient.GetPodMetrics(ctx, dynClient, namespace)
	if err != nil {
		return model.PodMetricsSnapshot{}, mapResourceErr(err)
	}
	items := make(map[string]model.PodUsageMetric, len(snap.Items))
	for k, v := range snap.Items {
		if !scope.CanReadNamespace(clusterID, v.Namespace) {
			continue
		}
		containers := make([]model.ContainerUsageMetric, 0, len(v.Containers))
		for _, c := range v.Containers {
			containers = append(containers, model.ContainerUsageMetric{
				Name:        c.Name,
				CPUMilli:    c.CPUMilli,
				MemoryBytes: c.MemoryBytes,
			})
		}
		items[k] = model.PodUsageMetric{
			Name:        v.Name,
			Namespace:   v.Namespace,
			CPUMilli:    v.CPUMilli,
			MemoryBytes: v.MemoryBytes,
			Containers:  containers,
			Timestamp:   v.Timestamp,
		}
	}
	return model.PodMetricsSnapshot{
		Available: snap.Available,
		Items:     items,
	}, nil
}
