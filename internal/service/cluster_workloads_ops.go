package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"
	"aero-kube/pkg/sshclient"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/kubernetes"
)

func toModelPodVolumes(vols []kubeclient.PodVolumeSpec) []model.PodVolumeSpec {
	return mapSlice(vols, func(v kubeclient.PodVolumeSpec) model.PodVolumeSpec {
		return model.PodVolumeSpec{
			Name:     v.Name,
			Type:     v.Type,
			Source:   v.Source,
			ReadOnly: v.ReadOnly,
			Mounts: mapSlice(v.Mounts, func(m kubeclient.PodVolumeMountRef) model.PodVolumeMountRef {
				return model.PodVolumeMountRef(m)
			}),
		}
	})
}

func mapWorkloadOpsErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, kubeclient.ErrRevisionUnsupported):
		return response.BadRequest("仅 Deployment、StatefulSet 与 DaemonSet 支持历史版本查询与回滚", err)
	case errors.Is(err, kubeclient.ErrQuickUpdateUnsupported):
		return response.BadRequest("当前工作负载类型不支持该快捷更新字段", err)
	case apierrors.IsTooManyRequests(err):
		return response.New(http.StatusConflict, "PDB_BLOCKED", fmt.Sprintf("Pod 驱逐受 PodDisruptionBudget (PDB) 保护限制: %v", err), err)
	default:
		return mapResourceErr(err)
	}
}

// ToModelWorkloadDetail 将 kubeclient.WorkloadDetail 映射为 API DTO（供共享与扩展接口复用）。
func ToModelWorkloadDetail(d kubeclient.WorkloadDetail) model.WorkloadDetail {
	return model.WorkloadDetail{
		WorkloadItem: toModelWorkloadItem(d.WorkloadSummary),
		Annotations:  nonNilMap(d.Annotations),
		Containers: mapSlice(d.Containers, func(c kubeclient.WorkloadContainerSpec) model.WorkloadContainerSpec {
			var liveProbe, readyProbe, startProbe *model.ContainerProbeSpec
			if c.LivenessProbe != nil {
				p := model.ContainerProbeSpec(*c.LivenessProbe)
				liveProbe = &p
			}
			if c.ReadinessProbe != nil {
				p := model.ContainerProbeSpec(*c.ReadinessProbe)
				readyProbe = &p
			}
			if c.StartupProbe != nil {
				p := model.ContainerProbeSpec(*c.StartupProbe)
				startProbe = &p
			}
			var secCtx *model.ContainerSecuritySummary
			if c.SecurityContext != nil {
				secCtx = &model.ContainerSecuritySummary{
					Privileged:               c.SecurityContext.Privileged,
					RunAsUser:                c.SecurityContext.RunAsUser,
					RunAsNonRoot:             c.SecurityContext.RunAsNonRoot,
					ReadOnlyRootFilesystem:   c.SecurityContext.ReadOnlyRootFilesystem,
					AllowPrivilegeEscalation: c.SecurityContext.AllowPrivilegeEscalation,
					CapabilitiesAdd:          nonNilSlice(c.SecurityContext.CapabilitiesAdd),
					CapabilitiesDrop:         nonNilSlice(c.SecurityContext.CapabilitiesDrop),
				}
			}
			return model.WorkloadContainerSpec{
				Name:            c.Name,
				Image:           c.Image,
				ImagePullPolicy: c.ImagePullPolicy,
				Ports:           nonNilSlice(c.Ports),
				Init:            c.Init,
				Sidecar:         c.Sidecar,
				Command:         c.Command,
				Args:            c.Args,
				Env: mapSlice(c.Env, func(e kubeclient.ContainerEnvVar) model.ContainerEnvVar {
					return model.ContainerEnvVar(e)
				}),
				EnvFrom: mapSlice(c.EnvFrom, func(ef kubeclient.ContainerEnvFromSource) model.ContainerEnvFromSource {
					return model.ContainerEnvFromSource(ef)
				}),
				LivenessProbe:           liveProbe,
				ReadinessProbe:          readyProbe,
				StartupProbe:            startProbe,
				VolumeMounts:            mapSlice(c.VolumeMounts, func(vm kubeclient.ContainerVolumeMount) model.ContainerVolumeMount { return model.ContainerVolumeMount(vm) }),
				SecurityContext:         secCtx,
				CPURequest:              c.CPURequest,
				CPULimit:                c.CPULimit,
				MemoryRequest:           c.MemoryRequest,
				MemoryLimit:             c.MemoryLimit,
				EphemeralStorageRequest: c.EphemeralStorageRequest,
				EphemeralStorageLimit:   c.EphemeralStorageLimit,
				GPULimit:                c.GPULimit,
				ExtendedRequests:        c.ExtendedRequests,
				ExtendedLimits:          c.ExtendedLimits,
			}
		}),
		Conditions: toModelConditions(d.Conditions),
		Volumes:    toModelPodVolumes(d.Volumes),
		MaxSurge:   d.MaxSurge,
		MaxUnavailable:      d.MaxUnavailable,
		PodManagementPolicy: d.PodManagementPolicy,
		Partition:           d.Partition,
		VolumeClaimTemplates: mapSlice(d.VolumeClaimTemplates, func(v kubeclient.VolumeClaimTemplateSpec) model.VolumeClaimTemplateSpec {
			return model.VolumeClaimTemplateSpec{
				Name:         v.Name,
				StorageClass: v.StorageClass,
				AccessModes:  nonNilSlice(v.AccessModes),
				Storage:      v.Storage,
				BoundPVCs:    nonNilSlice(v.BoundPVCs),
			}
		}),
		NumberMisscheduled:         d.NumberMisscheduled,
		NumberUnavailable:          d.NumberUnavailable,
		Parallelism:                d.Parallelism,
		BackoffLimit:               d.BackoffLimit,
		ActiveDeadlineSeconds:      d.ActiveDeadlineSeconds,
		TTLSecondsAfterFinished:    d.TTLSecondsAfterFinished,
		OwnerCronJob:               d.OwnerCronJob,
		TimeZone:                   d.TimeZone,
		SuccessfulJobsHistoryLimit: d.SuccessfulJobsHistoryLimit,
		FailedJobsHistoryLimit:     d.FailedJobsHistoryLimit,
		NextScheduleTime:           d.NextScheduleTime,
		NodeSelector:               d.NodeSelector,
		AffinitySummary:            d.AffinitySummary,
		Tolerations: mapSlice(d.Tolerations, func(t kubeclient.PodTolerationSpec) model.PodTolerationSpec {
			return model.PodTolerationSpec(t)
		}),
		ServiceAccountName: d.ServiceAccountName,
		YAML:               d.YAML,
	}
}

// ToModelPodContainerStatus 将 kubeclient.PodContainerStatus 映射为 API DTO。
func ToModelPodContainerStatus(c kubeclient.PodContainerStatus) model.PodContainerStatus {
	var lastTerm *model.ContainerTerminationInfo
	if c.LastTerminationState != nil {
		lt := model.ContainerTerminationInfo(*c.LastTerminationState)
		lastTerm = &lt
	}
	return model.PodContainerStatus{
		Name:                 c.Name,
		Image:                c.Image,
		Ready:                c.Ready,
		RestartCount:         c.RestartCount,
		State:                c.State,
		Reason:               c.Reason,
		Message:              c.Message,
		Init:                 c.Init,
		Ephemeral:            c.Ephemeral,
		ExitCode:             c.ExitCode,
		StartedAt:            c.StartedAt,
		ContainerID:          c.ContainerID,
		LastTerminationState: lastTerm,
		CPURequestMilli:         c.CPURequestMilli,
		CPULimitMilli:           c.CPULimitMilli,
		MemoryRequestBytes:      c.MemoryRequestBytes,
		MemoryLimitBytes:        c.MemoryLimitBytes,
		EphemeralStorageRequest: c.EphemeralStorageRequest,
		EphemeralStorageLimit:   c.EphemeralStorageLimit,
		ExtendedRequests:        c.ExtendedRequests,
		ExtendedLimits:          c.ExtendedLimits,
	}
}

func toModelPodNetworkInfo(n *kubeclient.PodNetworkInfo) *model.PodNetworkInfo {
	if n == nil {
		return nil
	}
	return &model.PodNetworkInfo{
		HostNetwork:       n.HostNetwork,
		DNSPolicy:         n.DNSPolicy,
		IngressBandwidth:  n.IngressBandwidth,
		EgressBandwidth:   n.EgressBandwidth,
		RequestedNetworks: n.RequestedNetworks,
		Interfaces: mapSlice(n.Interfaces, func(i kubeclient.PodNetworkInterface) model.PodNetworkInterface {
			return model.PodNetworkInterface(i)
		}),
	}
}

// ToModelPodDetail 将 kubeclient.PodDetail 映射为 API DTO。
func ToModelPodDetail(d kubeclient.PodDetail) model.PodDetail {
	base := toModelPodItem(d.PodSummary)
	base.Containers = mapSlice(d.Containers, ToModelPodContainerStatus)
	return model.PodDetail{
		PodItem:             base,
		Annotations:         nonNilMap(d.Annotations),
		Conditions:          toModelConditions(d.Conditions),
		Reason:              d.Reason,
		Message:             d.Message,
		PodIPs:              d.PodIPs,
		HostIPs:             d.HostIPs,
		NetworkInfo:         toModelPodNetworkInfo(d.NetworkInfo),
		StartTime:           d.StartTime,
		DeletionTimestamp:   d.DeletionTimestamp,
		Finalizers:          d.Finalizers,
		ServiceAccountName:  d.ServiceAccountName,
		NodeSelector:        d.NodeSelector,
		Tolerations:         mapSlice(d.Tolerations, func(t kubeclient.PodTolerationSpec) model.PodTolerationSpec { return model.PodTolerationSpec(t) }),
		Volumes:             toModelPodVolumes(d.Volumes),
		EphemeralContainers: mapSlice(d.EphemeralContainers, ToModelPodContainerStatus),
		YAML:                d.YAML,
	}
}

// ToModelDeploymentRevisionItem 将 kubeclient.DeploymentRevision 映射为 API DTO。
func ToModelDeploymentRevisionItem(r kubeclient.DeploymentRevision) model.DeploymentRevisionItem {
	return model.DeploymentRevisionItem{
		Revision:           r.Revision,
		ReplicaSet:         r.ReplicaSet,
		ControllerRevision: r.ControllerRevision,
		Kind:               r.Kind,
		Images:             nonNilSlice(r.Images),
		Replicas:           r.Replicas,
		Ready:              r.Ready,
		Current:            r.Current,
		ChangeCause:        r.ChangeCause,
		PodTemplateYAML:    r.PodTemplateYAML,
		CreatedAt:          r.CreatedAt,
	}
}

// ToModelWorkloadTopology 将 kubeclient.WorkloadTopology 映射为 API DTO（含 Truncated 字段）。
func ToModelWorkloadTopology(topo kubeclient.WorkloadTopology) model.WorkloadTopology {
	return model.WorkloadTopology{
		RootID:    topo.RootID,
		Nodes:     mapSlice(topo.Nodes, func(n kubeclient.TopologyNode) model.TopologyNode { return model.TopologyNode(n) }),
		Edges:     mapSlice(topo.Edges, func(e kubeclient.TopologyEdge) model.TopologyEdge { return model.TopologyEdge(e) }),
		Truncated: topo.Truncated,
	}
}

// ListWorkloadPods 基于精准 OwnerReference / UID 链路查询工作负载关联的 Pod 列表。
func (s *ClusterService) ListWorkloadPods(ctx context.Context, clusterID, namespace, kindRaw, name string, query model.PodQuery) (model.RBACPage[model.PodItem], error) {
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.RBACPage[model.PodItem]{}, mapWorkloadOpsErr(err)
	}
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return model.RBACPage[model.PodItem]{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.RBACPage[model.PodItem]{}, err
	}
	raw, err := kubeclient.ListWorkloadPods(ctx, client, kind, namespace, name)
	if err != nil {
		return model.RBACPage[model.PodItem]{}, mapWorkloadOpsErr(err)
	}
	nodeFilter := strings.ToLower(strings.TrimSpace(query.NodeName))
	search, statusFilter := strings.ToLower(strings.TrimSpace(query.Search)), strings.ToLower(strings.TrimSpace(query.Status))
	filtered := make([]model.PodItem, 0, len(raw))
	for i := range raw {
		it := toModelPodItem(raw[i])
		it.Containers = mapSlice(raw[i].Containers, ToModelPodContainerStatus)
		if matchesPodStatusFilter(it, statusFilter) && (nodeFilter == "" || strings.ToLower(it.NodeName) == nodeFilter) &&
			containsAnyFold(search, it.Name, it.PodIP, it.NodeName, it.OwnerName) {
			filtered = append(filtered, it)
		}
	}
	return paginateSortedItems(filtered, query.Page, query.PageSize, 50, query.SortBy, query.SortOrder), nil
}

// ListWorkloadEvents 聚合查询工作负载及其关联子资源（ReplicaSet/Job/Pod）的事件流。
func (s *ClusterService) ListWorkloadEvents(ctx context.Context, clusterID, namespace, kindRaw, name string, query model.EventQuery) (model.RBACPage[model.K8sEventItem], error) {
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.RBACPage[model.K8sEventItem]{}, mapWorkloadOpsErr(err)
	}
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return model.RBACPage[model.K8sEventItem]{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.RBACPage[model.K8sEventItem]{}, err
	}
	raw, err := kubeclient.ListWorkloadEvents(ctx, client, kind, namespace, name)
	if err != nil {
		return model.RBACPage[model.K8sEventItem]{}, mapWorkloadOpsErr(err)
	}
	typeFilter := strings.ToLower(strings.TrimSpace(query.Type))
	kindFilter := strings.ToLower(strings.TrimSpace(query.InvolvedKind))
	nameFilter := strings.ToLower(strings.TrimSpace(query.InvolvedName))
	search := strings.ToLower(strings.TrimSpace(query.Search))
	filtered := make([]model.K8sEventItem, 0, len(raw))
	for i := range raw {
		ev := model.K8sEventItem(raw[i])
		if (typeFilter == "" || strings.ToLower(ev.Type) == typeFilter) &&
			(kindFilter == "" || strings.ToLower(ev.InvolvedKind) == kindFilter) &&
			(nameFilter == "" || strings.ToLower(ev.InvolvedName) == nameFilter) &&
			containsAnyFold(search, ev.Reason, ev.Message, ev.InvolvedKind, ev.InvolvedName, ev.Source) {
			filtered = append(filtered, ev)
		}
	}
	return paginateSortedItems(filtered, query.Page, query.PageSize, 50, query.SortBy, query.SortOrder), nil
}

// ListCronJobJobs 查询指定 CronJob 执行过的历史 Job 分页列表。
func (s *ClusterService) ListCronJobJobs(ctx context.Context, clusterID, namespace, name string, query model.ResourceListQuery) (model.RBACPage[model.WorkloadItem], error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return model.RBACPage[model.WorkloadItem]{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.RBACPage[model.WorkloadItem]{}, err
	}
	raw, err := kubeclient.ListCronJobJobs(ctx, client, namespace, name)
	if err != nil {
		return model.RBACPage[model.WorkloadItem]{}, mapWorkloadOpsErr(err)
	}
	search, statusFilter := strings.ToLower(strings.TrimSpace(query.Search)), strings.ToLower(strings.TrimSpace(query.Status))
	filtered := make([]model.WorkloadItem, 0, len(raw))
	for i := range raw {
		it := toModelWorkloadItem(raw[i])
		if (statusFilter == "" || strings.ToLower(it.Status) == statusFilter) && containsAnyFold(search, it.Name, it.Status) {
			filtered = append(filtered, it)
		}
	}
	return paginateSortedItems(filtered, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder), nil
}

// ListWorkloadRevisions 查询 Deployment / StatefulSet / DaemonSet 的历史版本列表。
func (s *ClusterService) ListWorkloadRevisions(ctx context.Context, clusterID, namespace, kindRaw, name string) ([]model.DeploymentRevisionItem, error) {
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return nil, mapWorkloadOpsErr(err)
	}
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return nil, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	raw, err := kubeclient.ListWorkloadRevisions(ctx, client, kind, namespace, name)
	if err != nil {
		return nil, mapWorkloadOpsErr(err)
	}
	return mapSlice(raw, ToModelDeploymentRevisionItem), nil
}

// RollbackWorkload 将 Deployment / StatefulSet / DaemonSet 回滚到指定历史版本并写入审计日志。
func (s *ClusterService) RollbackWorkload(ctx context.Context, clusterID, namespace, kindRaw, name string, input model.WorkloadRollbackInput) (model.WorkloadItem, error) {
	return s.mutateWorkload(ctx, clusterID, namespace, kindRaw, name, "workloads.rollback",
		func(c kubernetes.Interface, k kubeclient.WorkloadKind) (kubeclient.WorkloadSummary, map[string]any, error) {
			u, err := kubeclient.RollbackWorkload(ctx, c, k, namespace, name, input.Revision)
			if err != nil {
				return kubeclient.WorkloadSummary{}, nil, mapWorkloadOpsErr(err)
			}
			return u, map[string]any{"revision": input.Revision}, nil
		})
}

// ApplyWorkloadYAMLWithDryRun 支持 Dry-Run 预检的工作负载 YAML 在线应用（DryRun 时跳过缓存失效与审计）。
func (s *ClusterService) ApplyWorkloadYAMLWithDryRun(ctx context.Context, clusterID, namespace, kindRaw, name string, input model.ResourceYAMLInput) (model.WorkloadDetail, error) {
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.WorkloadDetail{}, mapWorkloadOpsErr(err)
	}
	if !input.DryRun {
		return applyScopedResource(ctx, s, clusterID, namespace, name, string(kind), string(kind), "workloads.yaml.apply",
			func(c kubernetes.Interface) (kubeclient.WorkloadDetail, map[string]any, error) {
				d, err := kubeclient.ApplyWorkloadYAMLWithOptions(ctx, c, kind, namespace, name, input.YAML, false)
				return d, nil, err
			}, ToModelWorkloadDetail, workloadCacheResources(kind)...)
	}
	if err := s.requireScopeWrite(ctx, clusterID, namespace); err != nil {
		return model.WorkloadDetail{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.WorkloadDetail{}, err
	}
	d, err := kubeclient.ApplyWorkloadYAMLWithOptions(ctx, client, kind, namespace, name, input.YAML, true)
	if err != nil {
		return model.WorkloadDetail{}, mapWorkloadOpsErr(err)
	}
	return ToModelWorkloadDetail(d), nil
}

// RerunJob 基于已有 Job 模板创建一次性重跑 Job 并写入审计日志。
func (s *ClusterService) RerunJob(ctx context.Context, clusterID, namespace, name string) (model.WorkloadItem, error) {
	return applyScopedResource(ctx, s, clusterID, namespace, name, string(kubeclient.WorkloadKindJobs), string(kubeclient.WorkloadKindJobs), "workloads.job.rerun",
		func(c kubernetes.Interface) (kubeclient.WorkloadSummary, map[string]any, error) {
			u, err := kubeclient.RerunJob(ctx, c, namespace, name)
			return u, map[string]any{"source_job": name, "new_job": u.Name}, err
		}, toModelWorkloadItem, kubeclient.CacheResourceJobs, kubeclient.CacheResourcePods)
}

// CleanupJobs 批量清理命名空间内 Completed / Failed 状态的 Job 并写入审计日志。
func (s *ClusterService) CleanupJobs(ctx context.Context, clusterID, namespace string, input model.JobCleanupInput) (model.JobCleanupResult, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.JobCleanupResult{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.JobCleanupResult{}, err
	}
	res, err := kubeclient.CleanupJobs(ctx, client, namespace, input.Statuses)
	if err != nil {
		return model.JobCleanupResult{}, mapWorkloadOpsErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, kubeclient.CacheResourceJobs, kubeclient.CacheResourcePods)
	s.auditResource(ctx, "workloads.job.cleanup", cluster.Code, namespace, "jobs", "Job", "*", map[string]any{
		"deleted_count": res.DeletedCount,
		"deleted_jobs":  res.DeletedJobs,
	})
	return model.JobCleanupResult{
		DeletedCount: res.DeletedCount,
		DeletedJobs:  nonNilSlice(res.DeletedJobs),
		FailedJobs:   res.FailedJobs,
	}, nil
}

// QuickUpdateWorkload 快捷更新工作负载镜像、资源配额、环境变量、副本数或暂停状态并写入审计日志。
func (s *ClusterService) QuickUpdateWorkload(ctx context.Context, clusterID, namespace, kindRaw, name string, input model.QuickUpdateWorkloadInput) (model.WorkloadDetail, error) {
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.WorkloadDetail{}, mapWorkloadOpsErr(err)
	}
	params := kubeclient.QuickUpdateWorkloadParams{
		Replicas: input.Replicas,
		Paused:   input.Paused,
		Containers: mapSlice(input.Containers, func(c model.WorkloadQuickContainerUpdate) kubeclient.QuickContainerUpdate {
			var envPtr *[]kubeclient.QuickEnvVar
			if c.Env != nil {
				list := mapSlice(*c.Env, func(e model.WorkloadQuickEnvVar) kubeclient.QuickEnvVar {
					return kubeclient.QuickEnvVar(e)
				})
				envPtr = &list
			}
			return kubeclient.QuickContainerUpdate{
				Name:            c.Name,
				Image:           c.Image,
				ImagePullPolicy: c.ImagePullPolicy,
				CPURequest:      c.CPURequest,
				CPULimit:        c.CPULimit,
				MemoryRequest:   c.MemoryRequest,
				MemoryLimit:     c.MemoryLimit,
				Env:             envPtr,
			}
		}),
	}
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.WorkloadDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.WorkloadDetail{}, err
	}
	detail, err := kubeclient.QuickUpdateWorkload(ctx, client, kind, namespace, name, params)
	if err != nil {
		return model.WorkloadDetail{}, mapWorkloadOpsErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, workloadCacheResources(kind)...)
	s.auditResource(ctx, "workloads.quick_update", cluster.Code, namespace, string(kind), string(kind), name, map[string]any{
		"replicas":   input.Replicas,
		"paused":     input.Paused,
		"containers": len(input.Containers),
	})
	return ToModelWorkloadDetail(detail), nil
}

// GetWorkloadLogs 聚合工作负载关联多个 Pod 的容器日志。
func (s *ClusterService) GetWorkloadLogs(ctx context.Context, clusterID, namespace, kindRaw, name string, q model.WorkloadLogsQuery) (model.WorkloadLogsResult, error) {
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.WorkloadLogsResult{}, mapWorkloadOpsErr(err)
	}
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return model.WorkloadLogsResult{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.WorkloadLogsResult{}, err
	}
	res, err := kubeclient.GetWorkloadLogs(ctx, client, kind, namespace, name, kubeclient.PodLogsParams{
		Container:    q.Container,
		TailLines:    q.TailLines,
		Timestamps:   q.Timestamps,
		Previous:     q.Previous,
		SinceSeconds: q.SinceSeconds,
	})
	if err != nil {
		return model.WorkloadLogsResult{}, mapWorkloadOpsErr(err)
	}
	return model.WorkloadLogsResult{
		Kind:      string(res.Kind),
		Name:      res.Name,
		Namespace: res.Namespace,
		TailLines: res.TailLines,
		TotalPods: res.TotalPods,
		Truncated: res.Truncated,
		Content:   res.Content,
		Items: mapSlice(res.Items, func(it kubeclient.WorkloadLogItem) model.WorkloadLogItem {
			return model.WorkloadLogItem(it)
		}),
	}, nil
}

// EvictPod 使用 Kubernetes Eviction API（遵循 PDB）安全驱逐指定 Pod 并写入审计日志。
func (s *ClusterService) EvictPod(ctx context.Context, clusterID, namespace, podName string) (model.PodEvictResult, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.PodEvictResult{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.PodEvictResult{}, err
	}
	if err := kubeclient.EvictPod(ctx, client, namespace, podName); err != nil {
		return model.PodEvictResult{}, mapWorkloadOpsErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, kubeclient.CacheResourcePods)
	s.auditResource(ctx, "pods.evict", cluster.Code, namespace, "pods", "Pod", podName, nil)
	return model.PodEvictResult{Namespace: namespace, PodName: podName, Evicted: true}, nil
}

// ForceDeletePod 以 GracePeriodSeconds=0 强制立即删除 Pod 并写入审计日志。
func (s *ClusterService) ForceDeletePod(ctx context.Context, clusterID, namespace, podName string) error {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return err
	}
	if err := kubeclient.ForceDeletePod(ctx, client, namespace, podName); err != nil {
		return mapWorkloadOpsErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, kubeclient.CacheResourcePods)
	s.auditResource(ctx, "pods.force_delete", cluster.Code, namespace, "pods", "Pod", podName, nil)
	return nil
}

// ApplyPodYAML 解析并应用 Pod YAML（支持 Dry-Run 预检）。
func (s *ClusterService) ApplyPodYAML(ctx context.Context, clusterID, namespace, podName string, input model.ResourceYAMLInput) (model.PodDetail, error) {
	if !input.DryRun {
		return applyScopedResource(ctx, s, clusterID, namespace, podName, "pods", "Pod", "pods.yaml.apply",
			func(c kubernetes.Interface) (kubeclient.PodDetail, map[string]any, error) {
				d, err := kubeclient.ApplyPodYAML(ctx, c, namespace, podName, input.YAML, false)
				return d, nil, err
			}, ToModelPodDetail, kubeclient.CacheResourcePods)
	}
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.PodDetail{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.PodDetail{}, err
	}
	d, err := kubeclient.ApplyPodYAML(ctx, client, namespace, podName, input.YAML, true)
	if err != nil {
		return model.PodDetail{}, mapWorkloadOpsErr(err)
	}
	return ToModelPodDetail(d), nil
}

// CreatePodEphemeralContainer 向运行中 Pod 注入临时调试容器并记录审计日志。
func (s *ClusterService) CreatePodEphemeralContainer(ctx context.Context, clusterID, namespace, podName string, input model.EphemeralContainerInput) (model.PodDetail, error) {
	return applyScopedResource(ctx, s, clusterID, namespace, podName, "pods", "Pod", "pods.ephemeral_container.create",
		func(c kubernetes.Interface) (kubeclient.PodDetail, map[string]any, error) {
			d, err := kubeclient.CreatePodEphemeralContainer(ctx, c, namespace, podName, kubeclient.EphemeralContainerParams{
				Name:            input.Name,
				Image:           input.Image,
				TargetContainer: input.TargetContainer,
				Command:         input.Command,
				Args:            input.Args,
				ImagePullPolicy: input.ImagePullPolicy,
				Stdin:           input.Stdin,
				TTY:             input.TTY,
			})
			return d, map[string]any{"image": input.Image, "target_container": input.TargetContainer}, err
		}, ToModelPodDetail, kubeclient.CacheResourcePods)
}

// PortForwardPod 建立 Pod 指定端口的 SPDY Port-Forward 双向隧道并写入审计日志。
func (s *ClusterService) PortForwardPod(ctx context.Context, clusterID, namespace, podName string, port int, stream io.ReadWriteCloser) error {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	cluster, restCfg, client, err := s.activeClusterWatchClients(ctx, clusterID, "目标集群已停用，无法打开 Pod Port-Forward 隧道")
	if err != nil {
		return err
	}
	s.auditResource(ctx, "pods.port_forward", cluster.Code, namespace, "pods", "Pod", podName, map[string]any{"port": port})
	if err := kubeclient.PortForwardPod(ctx, restCfg, client, namespace, podName, port, stream); err != nil {
		return mapWorkloadOpsErr(err)
	}
	return nil
}

// ProbePodPortForwardHTTP 通过临时 SPDY Port-Forward 隧道向 Pod 端口发起一次 HTTP 探测并写入审计日志。
func (s *ClusterService) ProbePodPortForwardHTTP(ctx context.Context, clusterID, namespace, podName string, input model.PortForwardHTTPInput) (model.PortForwardHTTPResponse, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.PortForwardHTTPResponse{}, err
	}
	cluster, restCfg, client, err := s.activeClusterWatchClients(ctx, clusterID, "目标集群已停用，无法执行 Pod Port-Forward 探测")
	if err != nil {
		return model.PortForwardHTTPResponse{}, err
	}
	res, err := kubeclient.ProbePodPortForwardHTTP(ctx, restCfg, client, namespace, podName, kubeclient.PortForwardHTTPParams{
		Port:    input.Port,
		Method:  input.Method,
		Path:    input.Path,
		Headers: input.Headers,
		Body:    input.Body,
	})
	if err != nil {
		return model.PortForwardHTTPResponse{}, response.BadRequest("Pod Port-Forward HTTP 探测失败: "+err.Error(), err)
	}
	s.auditResource(ctx, "pods.port_forward.http", cluster.Code, namespace, "pods", "Pod", podName, map[string]any{
		"port": input.Port, "method": input.Method, "path": input.Path, "status_code": res.StatusCode,
	})
	return model.PortForwardHTTPResponse{
		StatusCode: res.StatusCode,
		Headers:    res.Headers,
		Body:       res.Body,
		Truncated:  res.Truncated,
		LatencyMs:  res.LatencyMs,
	}, nil
}

// DownloadPodLogs 流式下载 Pod 容器全量日志。
func (s *ClusterService) DownloadPodLogs(ctx context.Context, clusterID, namespace, podName string, q model.PodLogsQuery, writer io.Writer) (string, error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return "", err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return "", err
	}
	_, container, err := kubeclient.DownloadPodLogs(ctx, client, namespace, podName, q.Container, q.Previous, q.Timestamps, q.SinceSeconds, writer)
	if err != nil {
		return "", mapWorkloadOpsErr(err)
	}
	return fmt.Sprintf("%s-%s.log", podName, container), nil
}

// ---- Pod Container Extended File Ops ----

// MkdirPodFile 在指定 Pod 容器中创建目录。
func (s *ClusterService) MkdirPodFile(ctx context.Context, clusterID, namespace, podName, container, dirPath string) (model.RemoteFileActionResult, error) {
	cluster, restCfg, client, err := s.resolvePodExecClient(ctx, clusterID, namespace)
	if err != nil {
		return model.RemoteFileActionResult{}, err
	}
	cleaned, err := kubeclient.MkdirPodFile(ctx, restCfg, client, namespace, podName, container, dirPath)
	if err != nil {
		return model.RemoteFileActionResult{}, response.BadRequest(err.Error(), nil)
	}
	s.auditResource(ctx, "pods.file.mkdir", cluster.Code, namespace, "pods", "Pod", podName, map[string]any{"container": container, "path": cleaned})
	return model.RemoteFileActionResult{Path: cleaned}, nil
}

// DeletePodFile 删除指定 Pod 容器中的文件或目录。
func (s *ClusterService) DeletePodFile(ctx context.Context, clusterID, namespace, podName, container, targetPath string) error {
	cluster, restCfg, client, err := s.resolvePodExecClient(ctx, clusterID, namespace)
	if err != nil {
		return err
	}
	if err := kubeclient.DeletePodFile(ctx, restCfg, client, namespace, podName, container, targetPath); err != nil {
		return response.BadRequest(err.Error(), nil)
	}
	s.auditResource(ctx, "pods.file.delete", cluster.Code, namespace, "pods", "Pod", podName, map[string]any{"container": container, "path": targetPath})
	return nil
}

// RenamePodFile 重命名或移动 Pod 容器中的文件或目录。
func (s *ClusterService) RenamePodFile(ctx context.Context, clusterID, namespace, podName, container, oldPath, newPath string) (model.RemoteFileActionResult, error) {
	cluster, restCfg, client, err := s.resolvePodExecClient(ctx, clusterID, namespace)
	if err != nil {
		return model.RemoteFileActionResult{}, err
	}
	cleaned, err := kubeclient.RenamePodFile(ctx, restCfg, client, namespace, podName, container, oldPath, newPath)
	if err != nil {
		return model.RemoteFileActionResult{}, response.BadRequest(err.Error(), nil)
	}
	s.auditResource(ctx, "pods.file.rename", cluster.Code, namespace, "pods", "Pod", podName, map[string]any{"container": container, "old_path": oldPath, "new_path": cleaned})
	return model.RemoteFileActionResult{Path: cleaned}, nil
}

// ReadPodFile 读取 Pod 容器中的小文本文件（<= 1 MiB）。
func (s *ClusterService) ReadPodFile(ctx context.Context, clusterID, namespace, podName, container, filePath string) (model.RemoteFileContent, error) {
	_, restCfg, client, err := s.resolvePodExecClient(ctx, clusterID, namespace)
	if err != nil {
		return model.RemoteFileContent{}, err
	}
	fc, err := kubeclient.ReadPodFile(ctx, restCfg, client, namespace, podName, container, filePath)
	if err != nil {
		return model.RemoteFileContent{}, response.BadRequest(err.Error(), nil)
	}
	return model.RemoteFileContent{Path: fc.Path, Content: fc.Content, Size: fc.Size, Container: container}, nil
}

// WritePodFile 在线编辑写入 Pod 容器中的小文本文件（<= 1 MiB）。
func (s *ClusterService) WritePodFile(ctx context.Context, clusterID, namespace, podName, container, filePath, content string) (model.RemoteFileContent, error) {
	cluster, restCfg, client, err := s.resolvePodExecClient(ctx, clusterID, namespace)
	if err != nil {
		return model.RemoteFileContent{}, err
	}
	fc, err := kubeclient.WritePodFile(ctx, restCfg, client, namespace, podName, container, filePath, content)
	if err != nil {
		return model.RemoteFileContent{}, response.BadRequest(err.Error(), nil)
	}
	s.auditResource(ctx, "pods.file.write", cluster.Code, namespace, "pods", "Pod", podName, map[string]any{"container": container, "path": fc.Path, "size": fc.Size})
	return model.RemoteFileContent{Path: fc.Path, Content: fc.Content, Size: fc.Size, Container: container}, nil
}

// ArchivePodDir 打包下载 Pod 容器内指定目录（tar.gz）。
func (s *ClusterService) ArchivePodDir(ctx context.Context, clusterID, namespace, podName, container, dirPath string, writer io.Writer) (string, error) {
	cluster, restCfg, client, err := s.resolvePodExecClient(ctx, clusterID, namespace)
	if err != nil {
		return "", err
	}
	name, err := kubeclient.ArchivePodDir(ctx, restCfg, client, namespace, podName, container, dirPath, writer)
	if err != nil {
		return "", response.BadRequest(err.Error(), nil)
	}
	s.auditResource(ctx, "pods.file.archive", cluster.Code, namespace, "pods", "Pod", podName, map[string]any{"container": container, "path": dirPath})
	return name, nil
}

// ---- Node SSH Extended File Ops ----

// MkdirNodeSSH 通过已保存的节点 SSH 配置创建目录。
func (s *ClusterService) MkdirNodeSSH(ctx context.Context, clusterID, nodeName, dirPath string) (model.RemoteFileActionResult, error) {
	cluster, cfg, err := s.resolveSavedNodeSSHConfig(ctx, clusterID, nodeName)
	if err != nil {
		return model.RemoteFileActionResult{}, err
	}
	cleaned, err := sshclient.Mkdir(ctx, cfg, dirPath)
	if err != nil {
		return model.RemoteFileActionResult{}, response.BadRequest(err.Error(), nil)
	}
	_ = s.store.RecordAudit(ctx, "nodes.ssh.file.mkdir", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "node": nodeName, "path": cleaned},
	})
	return model.RemoteFileActionResult{Path: cleaned}, nil
}

// DeleteNodeSSHFile 通过已保存的节点 SSH 配置删除文件或目录。
func (s *ClusterService) DeleteNodeSSHFile(ctx context.Context, clusterID, nodeName, targetPath string) error {
	cluster, cfg, err := s.resolveSavedNodeSSHConfig(ctx, clusterID, nodeName)
	if err != nil {
		return err
	}
	if err := sshclient.DeleteFile(ctx, cfg, targetPath); err != nil {
		return response.BadRequest(err.Error(), nil)
	}
	_ = s.store.RecordAudit(ctx, "nodes.ssh.file.delete", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "node": nodeName, "path": targetPath},
	})
	return nil
}

// RenameNodeSSHFile 通过已保存的节点 SSH 配置重命名或移动文件/目录。
func (s *ClusterService) RenameNodeSSHFile(ctx context.Context, clusterID, nodeName, oldPath, newPath string) (model.RemoteFileActionResult, error) {
	cluster, cfg, err := s.resolveSavedNodeSSHConfig(ctx, clusterID, nodeName)
	if err != nil {
		return model.RemoteFileActionResult{}, err
	}
	cleaned, err := sshclient.RenameFile(ctx, cfg, oldPath, newPath)
	if err != nil {
		return model.RemoteFileActionResult{}, response.BadRequest(err.Error(), nil)
	}
	_ = s.store.RecordAudit(ctx, "nodes.ssh.file.rename", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "node": nodeName, "old_path": oldPath, "new_path": cleaned},
	})
	return model.RemoteFileActionResult{Path: cleaned}, nil
}

// ReadNodeSSHFile 通过已保存的节点 SSH 配置读取小文本文件（<= 1 MiB）。
func (s *ClusterService) ReadNodeSSHFile(ctx context.Context, clusterID, nodeName, filePath string) (model.RemoteFileContent, error) {
	_, cfg, err := s.resolveSavedNodeSSHConfig(ctx, clusterID, nodeName)
	if err != nil {
		return model.RemoteFileContent{}, err
	}
	fc, err := sshclient.ReadFile(ctx, cfg, filePath)
	if err != nil {
		return model.RemoteFileContent{}, response.BadRequest(err.Error(), nil)
	}
	return model.RemoteFileContent{Path: fc.Path, Content: fc.Content, Size: fc.Size}, nil
}

// WriteNodeSSHFile 通过已保存的节点 SSH 配置在线写入小文本文件（<= 1 MiB）。
func (s *ClusterService) WriteNodeSSHFile(ctx context.Context, clusterID, nodeName, filePath, content string) (model.RemoteFileContent, error) {
	cluster, cfg, err := s.resolveSavedNodeSSHConfig(ctx, clusterID, nodeName)
	if err != nil {
		return model.RemoteFileContent{}, err
	}
	fc, err := sshclient.WriteFile(ctx, cfg, filePath, content)
	if err != nil {
		return model.RemoteFileContent{}, response.BadRequest(err.Error(), nil)
	}
	_ = s.store.RecordAudit(ctx, "nodes.ssh.file.write", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "node": nodeName, "path": fc.Path, "size": fc.Size},
	})
	return model.RemoteFileContent{Path: fc.Path, Content: fc.Content, Size: fc.Size}, nil
}

// ArchiveNodeSSHDir 通过已保存的节点 SSH 配置打包下载指定目录（tar.gz）。
func (s *ClusterService) ArchiveNodeSSHDir(ctx context.Context, clusterID, nodeName, dirPath string, writer io.Writer) (string, error) {
	cluster, cfg, err := s.resolveSavedNodeSSHConfig(ctx, clusterID, nodeName)
	if err != nil {
		return "", err
	}
	name, err := sshclient.ArchiveDir(ctx, cfg, dirPath, writer)
	if err != nil {
		return "", response.BadRequest(err.Error(), nil)
	}
	_ = s.store.RecordAudit(ctx, "nodes.ssh.file.archive", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "node": nodeName, "path": dirPath},
	})
	return name, nil
}
