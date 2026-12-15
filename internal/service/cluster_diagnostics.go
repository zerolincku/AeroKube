package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"

	"k8s.io/client-go/dynamic"
)

// NodeSSHHostKeyResetter 定义直接清除节点 SSH HostKey 指纹的可选持久化接口。
type NodeSSHHostKeyResetter interface {
	ResetNodeSSHHostKey(ctx context.Context, clusterID, nodeName string) error
}

// ToModelClusterNode 将 kubeclient.NodeSummary 映射为完整的 model.ClusterNode（含压力状态、Limits、扩展资源、挂接卷与注解）。
func ToModelClusterNode(n kubeclient.NodeSummary) model.ClusterNode {
	var attached []model.NodeAttachedVolume
	if len(n.VolumesAttached) > 0 {
		attached = mapSlice(n.VolumesAttached, func(v kubeclient.NodeAttachedVolume) model.NodeAttachedVolume {
			return model.NodeAttachedVolume(v)
		})
	}
	var inUse []string
	if len(n.VolumesInUse) > 0 {
		inUse = append([]string(nil), n.VolumesInUse...)
	}
	return model.ClusterNode{
		Name:                   n.Name,
		Roles:                  nonNilSlice(n.Roles),
		Status:                 n.Status,
		Unschedulable:          n.Unschedulable,
		MemoryPressure:         n.MemoryPressure,
		DiskPressure:           n.DiskPressure,
		PIDPressure:            n.PIDPressure,
		NetworkUnavailable:     n.NetworkUnavailable,
		Taints:                 mapSlice(n.Taints, func(t kubeclient.NodeTaint) model.NodeTaint { return model.NodeTaint(t) }),
		InternalIP:             n.InternalIP,
		KubeletVersion:         n.KubeletVersion,
		KubeProxyVersion:       n.KubeProxyVersion,
		ContainerRuntime:       n.ContainerRuntime,
		OSImage:                n.OSImage,
		OperatingSystem:        n.OperatingSystem,
		KernelVersion:          n.KernelVersion,
		Architecture:           n.Architecture,
		PodCount:               n.PodCount,
		PodCapacity:            n.PodCapacity,
		CPUCapacityMilli:       n.CPUCapacityMilli,
		CPUAllocatableMilli:    n.CPUAllocatableMilli,
		CPURequestedMilli:      n.CPURequestedMilli,
		CPULimitMilli:          n.CPULimitMilli,
		MemoryCapacityBytes:    n.MemoryCapacityBytes,
		MemoryAllocatableBytes: n.MemoryAllocatableBytes,
		MemoryRequestedBytes:   n.MemoryRequestedBytes,
		MemoryLimitBytes:       n.MemoryLimitBytes,
		ExtendedCapacity:       n.ExtendedCapacity,
		ExtendedAllocatable:    n.ExtendedAllocatable,
		ExtendedRequested:      n.ExtendedRequested,
		VolumesAttached:        attached,
		VolumesInUse:           inUse,
		Labels:                 nonNilMap(n.Labels),
		Annotations:            n.Annotations,
		CreatedAt:              n.CreatedAt,
	}
}

// ToModelClusterNodeDetail 将 kubeclient.NodeDetail 映射为 model.ClusterNodeDetail。
func ToModelClusterNodeDetail(d kubeclient.NodeDetail) model.ClusterNodeDetail {
	out := model.ClusterNodeDetail{
		ClusterNode:                   ToModelClusterNode(d.NodeSummary),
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
		Conditions:                    mapSlice(d.Conditions, func(c kubeclient.NodeCondition) model.NodeCondition { return model.NodeCondition(c) }),
		Images: mapSlice(d.Images, func(img kubeclient.NodeImage) model.NodeImage {
			return model.NodeImage{Names: nonNilSlice(img.Names), SizeBytes: img.SizeBytes}
		}),
		YAML: d.YAML,
	}
	out.Annotations = nonNilMap(d.Annotations)
	return out
}

// ToModelNamespaceResourceSummary 将 kubeclient.NamespaceResourceSummary 映射为 model.NamespaceResourceSummary。
func ToModelNamespaceResourceSummary(s kubeclient.NamespaceResourceSummary) model.NamespaceResourceSummary {
	return model.NamespaceResourceSummary{
		Deployments:  model.NamespaceResourceCount(s.Deployments),
		StatefulSets: model.NamespaceResourceCount(s.StatefulSets),
		DaemonSets:   model.NamespaceResourceCount(s.DaemonSets),
		Jobs:         model.NamespaceResourceCount(s.Jobs),
		CronJobs:     model.NamespaceResourceCount(s.CronJobs),
		Pods:         model.NamespaceResourceCount(s.Pods),
		Services:     model.NamespaceResourceCount(s.Services),
		PVCs:         model.NamespaceResourceCount(s.PVCs),
		Secrets:      model.NamespaceResourceCount(s.Secrets),
		ConfigMaps:   model.NamespaceResourceCount(s.ConfigMaps),
	}
}

// ToModelNamespaceExtended 将 kubeclient.NamespaceExtendedDetail 映射为完整的 model.ClusterNamespaceDetail。
func ToModelNamespaceExtended(d kubeclient.NamespaceExtendedDetail) model.ClusterNamespaceDetail {
	base := toModelNamespace(d.NamespaceSummary)
	base.PSALabels = d.PSALabels
	var conditions []model.NamespaceCondition
	if len(d.Conditions) > 0 {
		conditions = mapSlice(d.Conditions, func(c kubeclient.NamespaceCondition) model.NamespaceCondition {
			return model.NamespaceCondition(c)
		})
	}
	var objCounts []model.NamespaceObjectCountQuota
	if len(d.ObjectCounts) > 0 {
		objCounts = mapSlice(d.ObjectCounts, func(o kubeclient.NamespaceObjectCountQuota) model.NamespaceObjectCountQuota {
			return model.NamespaceObjectCountQuota(o)
		})
	}
	var limitRanges []model.LimitRangeItem
	if len(d.LimitRanges) > 0 {
		limitRanges = mapSlice(d.LimitRanges, func(lr kubeclient.LimitRangeItem) model.LimitRangeItem {
			return model.LimitRangeItem(lr)
		})
	}
	var summaryPtr *model.NamespaceResourceSummary
	if d.ResourceSummary != nil {
		m := ToModelNamespaceResourceSummary(*d.ResourceSummary)
		summaryPtr = &m
	}
	return model.ClusterNamespaceDetail{
		ClusterNamespace:  base,
		Annotations:       nonNilMap(d.Annotations),
		ManagedQuota:      model.NamespaceQuotaConfig(d.ManagedQuota),
		Finalizers:        d.Finalizers,
		Conditions:        conditions,
		StorageLimit:      d.StorageLimit,
		StorageUsed:       d.StorageUsed,
		StorageLimitBytes: d.StorageLimitBytes,
		StorageUsedBytes:  d.StorageUsedBytes,
		ObjectCounts:      objCounts,
		ExtendedQuotas:    mapSlice(d.ExtendedQuotas, func(x kubeclient.NamespaceExtendedQuota) model.NamespaceExtendedQuota { return model.NamespaceExtendedQuota(x) }),
		GPULimit:          d.GPULimit,
		GPUUsed:           d.GPUUsed,
		QuotaScopes:       d.QuotaScopes,
		LimitRanges:       limitRanges,
		ResourceSummary:   summaryPtr,
		YAML:              d.YAML,
	}
}

func mapDiagnosticsErr(err error) error {
	if errors.Is(err, kubeclient.ErrInvalidPSAConfig) {
		return response.BadRequest(err.Error(), err)
	}
	return mapResourceErr(err)
}

// GetClusterDiagnostics 执行集群连通性分项诊断、控制面 /readyz?verbose 探测、核心组件健康汇总、实时资源聚合、证书过期及 Kubelet 版本偏差检查。
func (s *ClusterService) GetClusterDiagnostics(ctx context.Context, clusterID string) (model.ClusterDiagnostics, error) {
	cluster, handle, restCfg, err := s.activeClusterRestConfig(ctx, clusterID)
	if err != nil {
		return model.ClusterDiagnostics{}, err
	}
	var dyn dynamic.Interface
	if restCfg != nil {
		dyn, _ = handle.DynamicClient(restCfg)
	}
	raw, err := kubeclient.GetClusterDiagnosticsWithDynamic(ctx, handle.Client(), dyn, restCfg)
	if err != nil {
		return model.ClusterDiagnostics{}, mapDiagnosticsErr(err)
	}
	return model.ClusterDiagnostics{
		ClusterID:              cluster.ID,
		ClusterName:            cluster.Name,
		CheckedAt:              raw.CheckedAt,
		OverallStatus:          raw.OverallStatus,
		APIServerURL:           firstNonEmpty(raw.APIServerURL, cluster.APIServerURL),
		KubernetesVersion:      raw.KubernetesVersion,
		ReadyzStatus:           raw.ReadyzStatus,
		ReadyzMessage:          raw.ReadyzMessage,
		Checks:                 mapSlice(raw.Checks, func(c kubeclient.ConnectivityCheck) model.ConnectivityCheck { return model.ConnectivityCheck(c) }),
		ControlPlane:           mapSlice(raw.ControlPlane, func(c kubeclient.ControlPlaneCheck) model.ControlPlaneCheck { return model.ControlPlaneCheck(c) }),
		CoreComponents:         mapSlice(raw.CoreComponents, func(c kubeclient.CoreComponentStatus) model.CoreComponentStatus { return model.CoreComponentStatus(c) }),
		CertExpiry:             model.CertExpiryInfo(raw.CertExpiry),
		KubeletSkew:            model.KubeletSkewInfo(raw.KubeletSkew),
		MetricsAvailable:       raw.MetricsAvailable,
		NodeCount:              raw.NodeCount,
		NodeReadyCount:         raw.NodeReadyCount,
		UnreadyNodeCount:       raw.UnreadyNodeCount,
		CordonedNodeCount:      raw.CordonedNodeCount,
		PodCount:               raw.PodCount,
		PodCapacity:            raw.PodCapacity,
		PodPhaseCounts:         raw.PodPhaseCounts,
		CPUCapacityMilli:       raw.CPUCapacityMilli,
		CPUAllocatableMilli:    raw.CPUAllocatableMilli,
		CPURequestedMilli:      raw.CPURequestedMilli,
		CPULimitMilli:          raw.CPULimitMilli,
		CPUUsedMilli:           raw.CPUUsedMilli,
		MemoryCapacityBytes:    raw.MemoryCapacityBytes,
		MemoryAllocatableBytes: raw.MemoryAllocatableBytes,
		MemoryRequestedBytes:   raw.MemoryRequestedBytes,
		MemoryLimitBytes:       raw.MemoryLimitBytes,
		MemoryUsedBytes:        raw.MemoryUsedBytes,
		ExtendedCapacity:       raw.ExtendedCapacity,
		ExtendedAllocatable:    raw.ExtendedAllocatable,
		ExtendedRequested:      raw.ExtendedRequested,
	}, nil
}

// ListNodeEvents 查询指定节点关联的 Kubernetes 事件（受 clusters.read 权限保护，不要求全命名空间数据权限）。
func (s *ClusterService) ListNodeEvents(ctx context.Context, clusterID, nodeName string, query model.EventQuery) (model.ClusterEventList, error) {
	trimmedNode := strings.TrimSpace(nodeName)
	if trimmedNode == "" {
		return model.ClusterEventList{}, response.BadRequest("节点名称不能为空", nil)
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ClusterEventList{}, err
	}
	rawEvents, err := kubeclient.ListEvents(ctx, client, kubeclient.AllNamespaces, "Node", trimmedNode)
	if err != nil {
		return model.ClusterEventList{}, mapResourceErr(err)
	}
	typeFilter := strings.ToLower(strings.TrimSpace(query.Type))
	search := strings.ToLower(strings.TrimSpace(query.Search))
	filtered := make([]model.K8sEventItem, 0, len(rawEvents))
	for _, ev := range rawEvents {
		if !strings.EqualFold(ev.InvolvedKind, "Node") || ev.InvolvedName != trimmedNode {
			continue
		}
		item := model.K8sEventItem(ev)
		if (typeFilter == "" || strings.ToLower(item.Type) == typeFilter) &&
			containsAnyFold(search, item.Reason, item.Message, item.InvolvedName, item.Source, item.Name) {
			filtered = append(filtered, item)
		}
	}
	return paginateSortedItems(filtered, query.Page, query.PageSize, 50, query.SortBy, query.SortOrder), nil
}

// ListClusterEvents 查询跨命名空间集群事件中心列表（对命名空间受限用户自动过滤，保留授权命名空间事件及 Node/集群级事件）。
func (s *ClusterService) ListClusterEvents(ctx context.Context, clusterID string, query model.ClusterEventQuery) (model.ClusterEventList, error) {
	scope, err := s.requireClusterRead(ctx, clusterID)
	if err != nil {
		return model.ClusterEventList{}, err
	}
	targetNS := kubeclient.AllNamespaces
	if ns := strings.TrimSpace(query.Namespace); ns != "" && ns != kubeclient.AllNamespaces {
		if err := kubeclient.ValidateNamespaceName(ns); err != nil {
			return model.ClusterEventList{}, mapK8sAPIErr(err)
		}
		if !scope.CanReadNamespace(clusterID, ns) {
			return model.ClusterEventList{}, response.Forbidden(fmt.Sprintf("无权读取命名空间 %q 的事件数据", ns))
		}
		targetNS = ns
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ClusterEventList{}, err
	}
	involvedKind := strings.TrimSpace(query.InvolvedKind)
	involvedName := strings.TrimSpace(query.InvolvedName)
	rawEvents, err := kubeclient.ListEvents(ctx, client, targetNS, involvedKind, involvedName)
	if err != nil {
		return model.ClusterEventList{}, mapResourceErr(err)
	}
	typeFilter := strings.ToLower(strings.TrimSpace(query.Type))
	kindFilter := strings.ToLower(involvedKind)
	nameFilter := strings.ToLower(involvedName)
	search := strings.ToLower(strings.TrimSpace(query.Search))
	canAllNS := scope.Unrestricted || scope.CanReadAllNamespaces(clusterID)

	filtered := make([]model.K8sEventItem, 0, len(rawEvents))
	for _, ev := range rawEvents {
		if !canAllNS && ev.Namespace != "" && !strings.EqualFold(ev.InvolvedKind, "Node") && !scope.CanReadNamespace(clusterID, ev.Namespace) {
			continue
		}
		if kindFilter != "" && strings.ToLower(ev.InvolvedKind) != kindFilter {
			continue
		}
		if nameFilter != "" && !strings.Contains(strings.ToLower(ev.InvolvedName), nameFilter) {
			continue
		}
		item := model.K8sEventItem(ev)
		if (typeFilter == "" || strings.ToLower(item.Type) == typeFilter) &&
			containsAnyFold(search, item.Reason, item.Message, item.Namespace, item.InvolvedKind, item.InvolvedName, item.Source, item.Name) {
			filtered = append(filtered, item)
		}
	}
	return paginateSortedItems(filtered, query.Page, query.PageSize, 50, query.SortBy, query.SortOrder), nil
}

// ApplyNodeYAML 在线编辑并更新 Node YAML（支持 dry_run 预检）。
func (s *ClusterService) ApplyNodeYAML(ctx context.Context, clusterID, nodeName string, input model.ResourceYAMLInput) (model.ClusterNodeDetail, error) {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return model.ClusterNodeDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ClusterNodeDetail{}, err
	}
	detail, err := kubeclient.ApplyNodeYAML(ctx, client, nodeName, input.YAML, input.DryRun)
	if err != nil {
		return model.ClusterNodeDetail{}, mapDiagnosticsErr(err)
	}
	if !input.DryRun {
		s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceNodes)
		_ = s.store.RecordAudit(ctx, "clusters.node.yaml.apply", fmt.Sprintf("%s/%s", cluster.Code, detail.Name), map[string]any{
			"target_snapshot": map[string]any{"cluster": cluster.Code, "node": detail.Name},
		})
	}
	return ToModelClusterNodeDetail(detail), nil
}

// PreviewNodeDrain 预检节点排空受影响的 Pod 与匹配的 PodDisruptionBudget。
func (s *ClusterService) PreviewNodeDrain(ctx context.Context, clusterID, nodeName string) (model.NodeDrainPreview, error) {
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.NodeDrainPreview{}, err
	}
	raw, err := kubeclient.PreviewNodeDrain(ctx, client, nodeName)
	if err != nil {
		return model.NodeDrainPreview{}, mapDiagnosticsErr(err)
	}
	return model.NodeDrainPreview{
		Node:           raw.Node,
		Unschedulable:  raw.Unschedulable,
		TotalPods:      raw.TotalPods,
		EvictablePods:  raw.EvictablePods,
		DaemonSetPods:  raw.DaemonSetPods,
		EmptyDirPods:   raw.EmptyDirPods,
		UnmanagedPods:  raw.UnmanagedPods,
		MirrorPods:     raw.MirrorPods,
		PDBBlockedPods: raw.PDBBlockedPods,
		MatchingPDBs:   mapSlice(raw.MatchingPDBs, func(p kubeclient.NodeDrainPDBInfo) model.NodeDrainPDBInfo { return model.NodeDrainPDBInfo(p) }),
		Pods: mapSlice(raw.Pods, func(p kubeclient.NodeDrainPodImpact) model.NodeDrainPodImpact {
			return model.NodeDrainPodImpact{
				Namespace:                p.Namespace,
				Name:                     p.Name,
				Phase:                    p.Phase,
				OwnerKind:                p.OwnerKind,
				OwnerName:                p.OwnerName,
				Category:                 p.Category,
				WillEvict:                p.WillEvict,
				IsDaemonSet:              p.IsDaemonSet,
				IsMirror:                 p.IsMirror,
				IsUnmanaged:              p.IsUnmanaged,
				UsesEmptyDir:             p.UsesEmptyDir,
				RequiresIgnoreDaemonSets: p.RequiresIgnoreDaemonSets,
				RequiresDeleteEmptyDir:   p.RequiresDeleteEmptyDir,
				RequiresForce:            p.RequiresForce,
				PDBBlocked:               p.PDBBlocked,
				MatchingPDBs:             nonNilSlice(p.MatchingPDBs),
				Note:                     p.Note,
			}
		}),
		Warnings: nonNilSlice(raw.Warnings),
	}, nil
}

// ResetNodeSSHHostKey 清除指定节点已保存的 SSH HostKey 指纹以允许重新建立 TOFU 信任。
func (s *ClusterService) ResetNodeSSHHostKey(ctx context.Context, clusterID, nodeName string) (model.NodeSSHProfile, error) {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return model.NodeSSHProfile{}, err
	}
	trimmedNode := strings.TrimSpace(nodeName)
	if trimmedNode == "" {
		return model.NodeSSHProfile{}, response.BadRequest("节点名称不能为空", nil)
	}
	cluster, _, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.NodeSSHProfile{}, err
	}
	def := model.NodeSSHProfile{Port: 22, Username: "root", AuthType: "password"}
	profileStore, ok := s.store.(NodeSSHProfileStore)
	if !ok {
		return def, nil
	}
	rec, err := profileStore.GetNodeSSHProfile(ctx, clusterID, trimmedNode)
	if errors.Is(err, repository.ErrNodeSSHProfileNotFound) {
		return def, nil
	}
	if err != nil {
		return model.NodeSSHProfile{}, response.Internal("读取节点 SSH 配置失败", err)
	}
	if rec.HostKeyFingerprint != "" {
		if resetter, ok := s.store.(NodeSSHHostKeyResetter); ok {
			if rErr := resetter.ResetNodeSSHHostKey(ctx, clusterID, trimmedNode); rErr != nil {
				return model.NodeSSHProfile{}, response.Internal("重置节点 SSH HostKey 指纹失败", rErr)
			}
		} else {
			if dErr := profileStore.DeleteNodeSSHProfile(ctx, clusterID, trimmedNode); dErr != nil {
				return model.NodeSSHProfile{}, response.Internal("重置节点 SSH HostKey 指纹失败", dErr)
			}
			rec.HostKeyFingerprint = ""
			if uErr := profileStore.UpsertNodeSSHProfile(ctx, rec); uErr != nil {
				return model.NodeSSHProfile{}, response.Internal("恢复节点 SSH 凭证配置失败", uErr)
			}
		}
	}
	_ = s.store.RecordAudit(ctx, "clusters.node.ssh.host_key.reset", fmt.Sprintf("%s/%s", cluster.Code, trimmedNode), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "node": trimmedNode},
	})
	return model.NodeSSHProfile{
		Saved:              true,
		Host:               rec.Host,
		Port:               rec.Port,
		Username:           rec.Username,
		AuthType:           rec.AuthType,
		HasSecret:          rec.SecretEncrypted != "",
		HasPassphrase:      rec.PassphraseEncrypted != "",
		HostKeyFingerprint: "",
	}, nil
}

// GetNamespaceSummary 查询命名空间内各类资源的计数及异常数量统计。
func (s *ClusterService) GetNamespaceSummary(ctx context.Context, clusterID, name string) (model.NamespaceResourceSummary, error) {
	nsName := strings.TrimSpace(name)
	if _, err := s.requireNamespaceRead(ctx, clusterID, nsName); err != nil {
		return model.NamespaceResourceSummary{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.NamespaceResourceSummary{}, err
	}
	sum, err := kubeclient.BuildNamespaceResourceSummary(ctx, client, nsName)
	if err != nil {
		return model.NamespaceResourceSummary{}, mapDiagnosticsErr(err)
	}
	return ToModelNamespaceResourceSummary(sum), nil
}

// ApplyNamespaceYAML 在线编辑并更新 Namespace YAML（支持 dry_run 预检）。
func (s *ClusterService) ApplyNamespaceYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.ClusterNamespaceDetail, error) {
	nsName := strings.TrimSpace(name)
	if err := s.requireNamespaceWrite(ctx, clusterID, nsName); err != nil {
		return model.ClusterNamespaceDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ClusterNamespaceDetail{}, err
	}
	detail, err := kubeclient.ApplyNamespaceYAML(ctx, client, nsName, input.YAML, input.DryRun)
	if err != nil {
		return model.ClusterNamespaceDetail{}, mapDiagnosticsErr(err)
	}
	if !input.DryRun {
		s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceNamespaces)
		s.auditNamespace(ctx, "namespaces.yaml.apply", cluster.Code, detail.Name, detail.DisplayName, nil, nil)
	}
	return ToModelNamespaceExtended(detail), nil
}

// UpdateNamespacePSA 安全更新命名空间的 Pod Security Admission (enforce/audit/warn) 标签及版本。
func (s *ClusterService) UpdateNamespacePSA(ctx context.Context, clusterID, name string, input model.NamespacePSAInput) (model.ClusterNamespaceDetail, error) {
	nsName := strings.TrimSpace(name)
	if err := s.requireNamespaceWrite(ctx, clusterID, nsName); err != nil {
		return model.ClusterNamespaceDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ClusterNamespaceDetail{}, err
	}
	detail, err := kubeclient.UpdateNamespacePSA(ctx, client, nsName, kubeclient.NamespacePSAConfig(input))
	if err != nil {
		return model.ClusterNamespaceDetail{}, mapDiagnosticsErr(err)
	}
	s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceNamespaces)
	s.auditNamespace(ctx, "namespaces.psa.update", cluster.Code, detail.Name, detail.DisplayName, nil, map[string]any{"psa_labels": detail.PSALabels})
	return ToModelNamespaceExtended(detail), nil
}
