package kubeclient

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv1 "k8s.io/api/autoscaling/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/yaml"
)

// 受支持的工作负载类型与保留命名空间常量定义。
const (
	WorkloadKindDeployments      WorkloadKind = "deployments"
	WorkloadKindStatefulSets     WorkloadKind = "statefulsets"
	WorkloadKindDaemonSets       WorkloadKind = "daemonsets"
	WorkloadKindJobs             WorkloadKind = "jobs"
	WorkloadKindCronJobs         WorkloadKind = "cronjobs"
	AllNamespaces                             = "_all"
	restartTimestampAnnotation                = "kubectl.kubernetes.io/restartedAt"
	deploymentRevisionAnnotation              = "deployment.kubernetes.io/revision"
	changeCauseAnnotation                     = "kubernetes.io/change-cause"
)

// 工作负载操作与 YAML 校验哨兵错误及内部注册表。
var (
	ErrInvalidWorkloadKind     = errors.New("unsupported workload kind; expected deployments, statefulsets, daemonsets, jobs, or cronjobs")
	ErrScaleUnsupported        = errors.New("only deployments and statefulsets support manual scaling")
	ErrInvalidReplicas         = errors.New("replicas must be between 0 and 1000")
	ErrRestartPausedDeployment = errors.New("deployment is paused; resume it before restarting")
	ErrRestartUnsupported      = errors.New("rollout restart is only supported for deployments, statefulsets, and daemonsets")
	ErrTriggerUnsupported      = errors.New("manual trigger is only supported for cronjobs")
	ErrSuspendUnsupported      = errors.New("suspend toggle is only supported for cronjobs, jobs, and deployments")
	ErrRevisionNotFound        = errors.New("target deployment revision not found")
	ErrRevisionUnsupported     = errors.New("revision history and rollback are only supported for deployments, statefulsets, and daemonsets")
	ErrQuickUpdateUnsupported  = errors.New("quick update is not supported for this workload kind or field")
	ErrRollbackSameRevision    = errors.New("target revision is already the current active revision")
	ErrInvalidYAMLPayload      = errors.New("invalid YAML payload or resource identity mismatch")
	workloadKindAliases        = map[string]WorkloadKind{"deployment": WorkloadKindDeployments, "deployments": WorkloadKindDeployments, "statefulset": WorkloadKindStatefulSets, "statefulsets": WorkloadKindStatefulSets, "daemonset": WorkloadKindDaemonSets, "daemonsets": WorkloadKindDaemonSets, "job": WorkloadKindJobs, "jobs": WorkloadKindJobs, "cronjob": WorkloadKindCronJobs, "cronjobs": WorkloadKindCronJobs}
	workloadOpsTable           = map[WorkloadKind]workloadOps{
		WorkloadKindDeployments: newWorkloadOps[appsv1.Deployment, appsv1.DeploymentList](CacheResourceDeployments, "apps/v1", "Deployment", func(c kubernetes.Interface, ns string) k8sWorkloadClient[appsv1.Deployment, appsv1.DeploymentList] {
			return c.AppsV1().Deployments(ns)
		}),
		WorkloadKindStatefulSets: newWorkloadOps[appsv1.StatefulSet, appsv1.StatefulSetList](CacheResourceStatefulSets, "apps/v1", "StatefulSet", func(c kubernetes.Interface, ns string) k8sWorkloadClient[appsv1.StatefulSet, appsv1.StatefulSetList] {
			return c.AppsV1().StatefulSets(ns)
		}),
		WorkloadKindDaemonSets: newWorkloadOps[appsv1.DaemonSet, appsv1.DaemonSetList](CacheResourceDaemonSets, "apps/v1", "DaemonSet", func(c kubernetes.Interface, ns string) k8sWorkloadClient[appsv1.DaemonSet, appsv1.DaemonSetList] {
			return c.AppsV1().DaemonSets(ns)
		}),
		WorkloadKindJobs: newWorkloadOps[batchv1.Job, batchv1.JobList](CacheResourceJobs, "batch/v1", "Job", func(c kubernetes.Interface, ns string) k8sWorkloadClient[batchv1.Job, batchv1.JobList] {
			return c.BatchV1().Jobs(ns)
		}),
		WorkloadKindCronJobs: newWorkloadOps[batchv1.CronJob, batchv1.CronJobList](CacheResourceCronJobs, "batch/v1", "CronJob", func(c kubernetes.Interface, ns string) k8sWorkloadClient[batchv1.CronJob, batchv1.CronJobList] {
			return c.BatchV1().CronJobs(ns)
		}),
	}
)

type (
	// WorkloadKind 表示受支持的 Kubernetes 控制器类型（统一复数路由标识）。
	WorkloadKind string
	// ContainerEnvVar 描述容器环境变量（支持直填值或 ConfigMap/Secret/FieldRef 来源）。
	ContainerEnvVar struct {
		Name      string `json:"name"`
		Value     string `json:"value,omitempty"`
		ValueFrom string `json:"value_from,omitempty"`
	}
	// ContainerEnvFromSource 描述容器批量引入环境变量的 ConfigMap/Secret 来源。
	ContainerEnvFromSource struct {
		Kind     string `json:"kind"`
		Name     string `json:"name"`
		Prefix   string `json:"prefix,omitempty"`
		Optional bool   `json:"optional,omitempty"`
	}
	// ContainerProbeSpec 描述容器存活性、就绪性或启动探针摘要。
	ContainerProbeSpec struct {
		Type                string `json:"type"`
		Summary             string `json:"summary"`
		InitialDelaySeconds int32  `json:"initial_delay_seconds,omitempty"`
		PeriodSeconds       int32  `json:"period_seconds,omitempty"`
		TimeoutSeconds      int32  `json:"timeout_seconds,omitempty"`
		FailureThreshold    int32  `json:"failure_threshold,omitempty"`
		SuccessThreshold    int32  `json:"success_threshold,omitempty"`
	}
	// ContainerVolumeMount 描述容器挂载卷路径配置。
	ContainerVolumeMount struct {
		Name      string `json:"name"`
		MountPath string `json:"mount_path"`
		SubPath   string `json:"sub_path,omitempty"`
		ReadOnly  bool   `json:"read_only,omitempty"`
	}
	// ContainerSecuritySummary 描述容器安全上下文摘要。
	ContainerSecuritySummary struct {
		Privileged               *bool    `json:"privileged,omitempty"`
		RunAsUser                *int64   `json:"run_as_user,omitempty"`
		RunAsNonRoot             *bool    `json:"run_as_non_root,omitempty"`
		ReadOnlyRootFilesystem   *bool    `json:"read_only_root_filesystem,omitempty"`
		AllowPrivilegeEscalation *bool    `json:"allow_privilege_escalation,omitempty"`
		CapabilitiesAdd          []string `json:"capabilities_add,omitempty"`
		CapabilitiesDrop         []string `json:"capabilities_drop,omitempty"`
	}
	// PodVolumeMountRef 描述数据卷在具体容器内的挂载目录与权限。
	PodVolumeMountRef struct {
		Container string `json:"container"`
		MountPath string `json:"mount_path"`
		SubPath   string `json:"sub_path,omitempty"`
		ReadOnly  bool   `json:"read_only,omitempty"`
	}
	// PodVolumeSpec 描述 Pod 模板或 Pod 声明的数据卷摘要。
	PodVolumeSpec struct {
		Name     string              `json:"name"`
		Type     string              `json:"type"`
		Source   string              `json:"source,omitempty"`
		ReadOnly bool                `json:"read_only,omitempty"`
		Mounts   []PodVolumeMountRef `json:"mounts,omitempty"`
	}
	// PodTolerationSpec 描述 Pod 容忍调度规则。
	PodTolerationSpec struct {
		Key               string `json:"key,omitempty"`
		Operator          string `json:"operator,omitempty"`
		Value             string `json:"value,omitempty"`
		Effect            string `json:"effect,omitempty"`
		TolerationSeconds *int64 `json:"toleration_seconds,omitempty"`
	}
	// VolumeClaimTemplateSpec 描述 StatefulSet 的 PVC 模板摘要。
	VolumeClaimTemplateSpec struct {
		Name         string   `json:"name"`
		StorageClass string   `json:"storage_class,omitempty"`
		AccessModes  []string `json:"access_modes,omitempty"`
		Storage      string   `json:"storage,omitempty"`
		BoundPVCs    []string `json:"bound_pvcs,omitempty"`
	}
	// WorkloadContainerSpec 描述工作负载模板中容器的核心配置摘要。
	WorkloadContainerSpec struct {
		Name                    string                    `json:"name"`
		Image                   string                    `json:"image"`
		ImagePullPolicy         string                    `json:"image_pull_policy,omitempty"`
		Ports                   []string                  `json:"ports"`
		Init                    bool                      `json:"init,omitempty"`
		Sidecar                 bool                      `json:"sidecar,omitempty"`
		Command                 []string                  `json:"command,omitempty"`
		Args                    []string                  `json:"args,omitempty"`
		Env                     []ContainerEnvVar         `json:"env,omitempty"`
		EnvFrom                 []ContainerEnvFromSource  `json:"env_from,omitempty"`
		LivenessProbe           *ContainerProbeSpec       `json:"liveness_probe,omitempty"`
		ReadinessProbe          *ContainerProbeSpec       `json:"readiness_probe,omitempty"`
		StartupProbe            *ContainerProbeSpec       `json:"startup_probe,omitempty"`
		VolumeMounts            []ContainerVolumeMount    `json:"volume_mounts,omitempty"`
		SecurityContext         *ContainerSecuritySummary `json:"security_context,omitempty"`
		CPURequest              string                    `json:"cpu_request,omitempty"`
		CPULimit                string                    `json:"cpu_limit,omitempty"`
		MemoryRequest           string                    `json:"memory_request,omitempty"`
		MemoryLimit             string                    `json:"memory_limit,omitempty"`
		EphemeralStorageRequest string                    `json:"ephemeral_storage_request,omitempty"`
		EphemeralStorageLimit   string                    `json:"ephemeral_storage_limit,omitempty"`
		GPULimit                string                    `json:"gpu_limit,omitempty"`
		ExtendedRequests        map[string]string         `json:"extended_requests,omitempty"`
		ExtendedLimits          map[string]string         `json:"extended_limits,omitempty"`
	}
	// WorkloadCondition 描述控制器最新的状态条件。
	WorkloadCondition struct {
		Type    string `json:"type"`
		Status  string `json:"status"`
		Reason  string `json:"reason,omitempty"`
		Message string `json:"message,omitempty"`
	}
	// WorkloadSummary 表示工作负载列表页使用的统一摘要结构。
	WorkloadSummary struct {
		Kind               WorkloadKind      `json:"kind"`
		Name               string            `json:"name"`
		Namespace          string            `json:"namespace"`
		Status             string            `json:"status"`
		DesiredReplicas    int32             `json:"desired_replicas"`
		ReadyReplicas      int32             `json:"ready_replicas"`
		UpdatedReplicas    int32             `json:"updated_replicas"`
		AvailableReplicas  int32             `json:"available_replicas"`
		Images             []string          `json:"images"`
		Labels             map[string]string `json:"labels"`
		Selector           string            `json:"selector"`
		Strategy           string            `json:"strategy"`
		ServiceName        string            `json:"service_name,omitempty"`
		Paused             bool              `json:"paused,omitempty"`
		RestartedAt        string            `json:"restarted_at,omitempty"`
		Schedule           string            `json:"schedule,omitempty"`
		ConcurrencyPolicy  string            `json:"concurrency_policy,omitempty"`
		ActiveJobs         int32             `json:"active_jobs,omitempty"`
		Succeeded          int32             `json:"succeeded,omitempty"`
		Failed             int32             `json:"failed,omitempty"`
		StartTime          *time.Time        `json:"start_time,omitempty"`
		CompletionTime     *time.Time        `json:"completion_time,omitempty"`
		LastScheduleTime   *time.Time        `json:"last_schedule_time,omitempty"`
		LastSuccessfulTime *time.Time        `json:"last_successful_time,omitempty"`
		CreatedAt          time.Time         `json:"created_at"`
	}
	// WorkloadDetail 表示工作负载完整详情，含容器规格、条件和干净 YAML。
	WorkloadDetail struct {
		WorkloadSummary
		Annotations                map[string]string         `json:"annotations"`
		Containers                 []WorkloadContainerSpec   `json:"containers"`
		Conditions                 []WorkloadCondition       `json:"conditions"`
		Volumes                    []PodVolumeSpec           `json:"volumes,omitempty"`
		MaxSurge                   string                    `json:"max_surge,omitempty"`
		MaxUnavailable             string                    `json:"max_unavailable,omitempty"`
		PodManagementPolicy        string                    `json:"pod_management_policy,omitempty"`
		Partition                  *int32                    `json:"partition,omitempty"`
		VolumeClaimTemplates       []VolumeClaimTemplateSpec `json:"volume_claim_templates,omitempty"`
		NumberMisscheduled         int32                     `json:"number_misscheduled,omitempty"`
		NumberUnavailable          int32                     `json:"number_unavailable,omitempty"`
		Parallelism                *int32                    `json:"parallelism,omitempty"`
		BackoffLimit               *int32                    `json:"backoff_limit,omitempty"`
		ActiveDeadlineSeconds      *int64                    `json:"active_deadline_seconds,omitempty"`
		TTLSecondsAfterFinished    *int32                    `json:"ttl_seconds_after_finished,omitempty"`
		OwnerCronJob               string                    `json:"owner_cronjob,omitempty"`
		TimeZone                   string                    `json:"timezone,omitempty"`
		SuccessfulJobsHistoryLimit *int32                    `json:"successful_jobs_history_limit,omitempty"`
		FailedJobsHistoryLimit     *int32                    `json:"failed_jobs_history_limit,omitempty"`
		NextScheduleTime           *time.Time                `json:"next_schedule_time,omitempty"`
		NodeSelector               map[string]string         `json:"node_selector,omitempty"`
		AffinitySummary            []string                  `json:"affinity_summary,omitempty"`
		Tolerations                []PodTolerationSpec       `json:"tolerations,omitempty"`
		ServiceAccountName         string                    `json:"service_account_name,omitempty"`
		YAML                       string                    `json:"yaml"`
	}
	// DeploymentRevision 描述 Deployment / StatefulSet / DaemonSet 关联的历史版本摘要。
	DeploymentRevision struct {
		Revision           int64     `json:"revision"`
		ReplicaSet         string    `json:"replica_set"`
		ControllerRevision string    `json:"controller_revision,omitempty"`
		Kind               string    `json:"kind,omitempty"`
		Images             []string  `json:"images"`
		Replicas           int32     `json:"replicas"`
		Ready              int32     `json:"ready"`
		Current            bool      `json:"current"`
		ChangeCause        string    `json:"change_cause,omitempty"`
		PodTemplateYAML    string    `json:"pod_template_yaml,omitempty"`
		CreatedAt          time.Time `json:"created_at"`
	}
	// JobCleanupResult 描述批量清理 Job 的执行结果。
	JobCleanupResult struct {
		DeletedCount int      `json:"deleted_count"`
		DeletedJobs  []string `json:"deleted_jobs"`
		FailedJobs   []string `json:"failed_jobs,omitempty"`
	}
	// QuickEnvVar 描述快捷更新的环境变量键值对。
	QuickEnvVar struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	// QuickContainerUpdate 描述单个容器的快捷更新字段。
	QuickContainerUpdate struct {
		Name            string         `json:"name"`
		Image           string         `json:"image,omitempty"`
		ImagePullPolicy string         `json:"image_pull_policy,omitempty"`
		CPURequest      *string        `json:"cpu_request,omitempty"`
		CPULimit        *string        `json:"cpu_limit,omitempty"`
		MemoryRequest   *string        `json:"memory_request,omitempty"`
		MemoryLimit     *string        `json:"memory_limit,omitempty"`
		Env             *[]QuickEnvVar `json:"env,omitempty"`
	}
	// QuickUpdateWorkloadParams 定义工作负载快捷更新请求。
	QuickUpdateWorkloadParams struct {
		Replicas   *int32                 `json:"replicas,omitempty"`
		Paused     *bool                  `json:"paused,omitempty"`
		Containers []QuickContainerUpdate `json:"containers,omitempty"`
	}
	k8sWorkloadClient[T, L any] interface {
		k8sLister[L]
		k8sGetUpdater[T]
		k8sPatcher[T]
		k8sDeleter
	}
	k8sScalable[T any] interface {
		k8sGetter[T]
		GetScale(context.Context, string, metav1.GetOptions) (*autoscalingv1.Scale, error)
		UpdateScale(context.Context, string, *autoscalingv1.Scale, metav1.UpdateOptions) (*autoscalingv1.Scale, error)
	}
	workloadOps struct {
		list        func(context.Context, kubernetes.Interface, string) ([]WorkloadSummary, error)
		listC       func(context.Context, *ClusterCache, string) ([]WorkloadSummary, error)
		get         func(context.Context, kubernetes.Interface, string, string) (WorkloadDetail, error)
		patch       func(context.Context, kubernetes.Interface, string, string, []byte) (WorkloadSummary, error)
		apply       func(context.Context, kubernetes.Interface, string, string, string, func() (WorkloadDetail, error)) (WorkloadDetail, error)
		applyDryRun func(context.Context, kubernetes.Interface, string, string, string) (WorkloadDetail, error)
		del         func(kubernetes.Interface, string) k8sDeleter
	}
	deploymentRSRevision struct {
		rs  *appsv1.ReplicaSet
		rev int64
	}
	controllerRevisionEntry struct {
		cr  *appsv1.ControllerRevision
		tpl corev1.PodTemplateSpec
		ok  bool
	}
)

func newWorkloadOps[T, L any, PT k8sObjPtr[T], PL interface {
	*L
	runtime.Object
}](cacheRes CacheResource, api, kind string, clientOf func(kubernetes.Interface, string) k8sWorkloadClient[T, L]) workloadOps {
	sumT := func(o *T) WorkloadSummary { return summarizeWorkload(o) }
	return workloadOps{
		list: func(ctx context.Context, c kubernetes.Interface, ns string) ([]WorkloadSummary, error) {
			targetNS, err := resolveListNamespace(ns)
			if err != nil {
				return nil, err
			}
			list, err := clientOf(c, targetNS).List(ctx, metav1.ListOptions{})
			return mapErr(list, err, func(l *L) []WorkloadSummary {
				objs, _ := apimeta.ExtractList(PL(l))
				items := make([]WorkloadSummary, len(objs))
				for i, o := range objs {
					items[i] = summarizeWorkload(o)
				}
				sortCreatedNSName(items)
				return items
			})
		},
		listC: func(ctx context.Context, cc *ClusterCache, ns string) ([]WorkloadSummary, error) {
			return listCachedNS(ctx, cc, cacheRes, ns, sumT)
		},
		get: func(ctx context.Context, c kubernetes.Interface, ns, name string) (WorkloadDetail, error) {
			return getTypedDetail[T, PT](ctx, ns, name, api, kind, false, false, clientOf(c, ns), func(o PT, y string) (WorkloadDetail, error) {
				return buildWorkloadDetail(ctx, c, ns, o, y), nil
			})
		},
		patch: func(ctx context.Context, c kubernetes.Interface, ns, name string, payload []byte) (WorkloadSummary, error) {
			u, err := clientOf(c, ns).Patch(ctx, name, types.StrategicMergePatchType, payload, metav1.PatchOptions{})
			return mapErr(u, err, sumT)
		},
		apply: func(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, fetch func() (WorkloadDetail, error)) (WorkloadDetail, error) {
			return applyTypedYAML[T, PT](ctx, ns, name, rawYAML, kind, true, clientOf(c, ns), nil, nil, fetch)
		},
		applyDryRun: func(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string) (WorkloadDetail, error) {
			return applyWorkloadDryRun[T, PT](ctx, c, ns, name, api, kind, rawYAML, clientOf(c, ns))
		},
		del: func(c kubernetes.Interface, ns string) k8sDeleter { return clientOf(c, ns) },
	}
}
func getWorkloadOps(kind WorkloadKind) (workloadOps, error) {
	if ops, ok := workloadOpsTable[kind]; ok {
		return ops, nil
	}
	return workloadOps{}, fmt.Errorf("%w: %q", ErrInvalidWorkloadKind, kind)
}
func (s WorkloadSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func resolveListNamespace(namespace string) (string, error) {
	ns := strings.TrimSpace(namespace)
	if ns == AllNamespaces {
		return metav1.NamespaceAll, nil
	}
	return ns, ValidateNamespaceName(ns)
}

// NormalizeWorkloadKind 将单复数或大小写混用的工作负载类型规范为标准类型。
func NormalizeWorkloadKind(raw string) (WorkloadKind, error) {
	if k, ok := workloadKindAliases[strings.ToLower(strings.TrimSpace(raw))]; ok {
		return k, nil
	}
	return "", fmt.Errorf("%w: %q", ErrInvalidWorkloadKind, raw)
}

// ListWorkloads 查询命名空间（或 _all）下指定类型的工作负载列表。
func ListWorkloads(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns string) ([]WorkloadSummary, error) {
	if _, err := resolveListNamespace(ns); err != nil {
		return nil, err
	}
	ops, err := getWorkloadOps(kind)
	return flatMapErr(ops, err, func(o workloadOps) ([]WorkloadSummary, error) { return o.list(ctx, c, ns) })
}

// GetWorkload 获取单个工作负载的详细信息与 YAML。
func GetWorkload(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name string) (WorkloadDetail, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return WorkloadDetail{}, err
	}
	ops, err := getWorkloadOps(kind)
	return flatMapErr(ops, err, func(o workloadOps) (WorkloadDetail, error) { return o.get(ctx, c, ns, name) })
}
func scaleWithRetry[T any](ctx context.Context, name string, replicas int32, c k8sScalable[T]) (WorkloadSummary, error) {
	if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		scale, err := c.GetScale(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		scale.Spec.Replicas = replicas
		_, err = c.UpdateScale(ctx, name, scale, metav1.UpdateOptions{})
		return err
	}); err != nil {
		return WorkloadSummary{}, err
	}
	u, err := c.Get(ctx, name, metav1.GetOptions{})
	return mapErr(u, err, func(o *T) WorkloadSummary { return summarizeWorkload(o) })
}

// ScaleWorkload 通过 scale 子资源调整 Deployment 或 StatefulSet 的目标副本数。
func ScaleWorkload(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name string, replicas int32) (WorkloadSummary, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return WorkloadSummary{}, err
	}
	if replicas < 0 || replicas > 1000 {
		return WorkloadSummary{}, ErrInvalidReplicas
	}
	switch kind {
	case WorkloadKindDeployments:
		return scaleWithRetry(ctx, strings.TrimSpace(name), replicas, c.AppsV1().Deployments(ns))
	case WorkloadKindStatefulSets:
		return scaleWithRetry(ctx, strings.TrimSpace(name), replicas, c.AppsV1().StatefulSets(ns))
	case WorkloadKindDaemonSets, WorkloadKindJobs, WorkloadKindCronJobs:
		return WorkloadSummary{}, ErrScaleUnsupported
	default:
		return WorkloadSummary{}, fmt.Errorf("%w: %q", ErrInvalidWorkloadKind, kind)
	}
}
func patchWorkloadByKind(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name string, patchObj any) (WorkloadSummary, error) {
	payload, err := json.Marshal(patchObj)
	return flatMapErr(payload, err, func(p []byte) (WorkloadSummary, error) {
		ops, err := getWorkloadOps(kind)
		return flatMapErr(ops, err, func(o workloadOps) (WorkloadSummary, error) { return o.patch(ctx, c, ns, name, p) })
	})
}

// RestartWorkload 更新 Pod 模板注解触发滚动重建。
func RestartWorkload(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name string) (WorkloadSummary, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return WorkloadSummary{}, err
	}
	name = strings.TrimSpace(name)
	if kind == WorkloadKindJobs || kind == WorkloadKindCronJobs {
		return WorkloadSummary{}, ErrRestartUnsupported
	}
	if kind == WorkloadKindDeployments {
		if existing, err := c.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{}); err != nil {
			return WorkloadSummary{}, err
		} else if existing.Spec.Paused {
			return WorkloadSummary{}, ErrRestartPausedDeployment
		}
	}
	return patchWorkloadByKind(ctx, c, kind, ns, name, map[string]any{"spec": map[string]any{"template": map[string]any{"metadata": map[string]any{"annotations": map[string]string{restartTimestampAnnotation: time.Now().UTC().Format(time.RFC3339)}}}}})
}

// TriggerCronJob 基于 CronJob 模板立即创建一次性 Job。
func TriggerCronJob(ctx context.Context, c kubernetes.Interface, ns, name string) (WorkloadSummary, error) {
	cj, err := getNSObj(ctx, ns, name, c.BatchV1().CronJobs(ns))
	return flatMapErr(cj, err, func(cj *batchv1.CronJob) (WorkloadSummary, error) {
		const manualSuffix, maxBase = "-manual-", 63 - len("-manual-") - 5
		base := strings.TrimSpace(name)
		if len(base) > maxBase {
			base = strings.TrimRight(base[:maxBase], "-")
		}
		anns, t := copyStringMap(cj.Spec.JobTemplate.Annotations), true
		anns["cronjob.kubernetes.io/instantiate"] = "manual"
		created, err := c.BatchV1().Jobs(ns).Create(ctx, &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{GenerateName: base + manualSuffix, Namespace: ns, Labels: copyStringMap(cj.Spec.JobTemplate.Labels), Annotations: anns, OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "CronJob", Name: cj.Name, UID: cj.UID, Controller: &t, BlockOwnerDeletion: &t}}},
			Spec:       *cj.Spec.JobTemplate.Spec.DeepCopy(),
		}, metav1.CreateOptions{})
		return mapErr(created, err, func(j *batchv1.Job) WorkloadSummary { return summarizeWorkload(j) })
	})
}

// SetWorkloadSuspended 暂停或恢复 CronJob / Job / Deployment 的调度或推进状态。
func SetWorkloadSuspended(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name string, suspended bool) (WorkloadSummary, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return WorkloadSummary{}, err
	}
	if kind == WorkloadKindStatefulSets || kind == WorkloadKindDaemonSets {
		return WorkloadSummary{}, ErrSuspendUnsupported
	}
	return patchWorkloadByKind(ctx, c, kind, ns, strings.TrimSpace(name), map[string]any{"spec": map[string]any{cond(kind == WorkloadKindDeployments, "paused", "suspend"): suspended}})
}

// DeletePod 删除指定命名空间下的 Pod。
func DeletePod(ctx context.Context, c kubernetes.Interface, ns, podName string) error {
	return deleteNSObj(ctx, ns, podName, c.CoreV1().Pods(ns))
}
func listDeploymentReplicaSets(ctx context.Context, c kubernetes.Interface, ns string, deploy *appsv1.Deployment) ([]deploymentRSRevision, int64, error) {
	sel := metav1.FormatLabelSelector(deploy.Spec.Selector)
	rsList, err := c.AppsV1().ReplicaSets(ns).List(ctx, metav1.ListOptions{LabelSelector: cond(sel == "<none>" || sel == "<error>", "", sel)})
	if err != nil {
		return nil, 0, err
	}
	curRev, _ := strconv.ParseInt(deploy.Annotations[deploymentRevisionAnnotation], 10, 64)
	out := make([]deploymentRSRevision, 0, len(rsList.Items))
	for i := range rsList.Items {
		if rs := &rsList.Items[i]; metav1.IsControlledBy(rs, deploy) {
			if rev, err := strconv.ParseInt(rs.Annotations[deploymentRevisionAnnotation], 10, 64); err == nil && rev > 0 {
				out = append(out, deploymentRSRevision{rs, rev})
			}
		}
	}
	slices.SortFunc(out, func(a, b deploymentRSRevision) int { return cmp.Compare(b.rev, a.rev) })
	return out, curRev, nil
}

// ListDeploymentRevisions 列出 Deployment 的 ReplicaSet 历史版本。
func ListDeploymentRevisions(ctx context.Context, c kubernetes.Interface, ns, deploymentName string) ([]DeploymentRevision, error) {
	deploy, err := getNSObj(ctx, ns, deploymentName, c.AppsV1().Deployments(ns))
	return flatMapErr(deploy, err, func(d *appsv1.Deployment) ([]DeploymentRevision, error) {
		entries, curRev, err := listDeploymentReplicaSets(ctx, c, ns, d)
		return mapErr(entries, err, func(es []deploymentRSRevision) []DeploymentRevision {
			return mapSlice(es, func(e *deploymentRSRevision) DeploymentRevision {
				return DeploymentRevision{
					Revision:        e.rev,
					ReplicaSet:      e.rs.Name,
					Kind:            string(WorkloadKindDeployments),
					Images:          extractImages(e.rs.Spec.Template.Spec.Containers),
					Replicas:        e.rs.Status.Replicas,
					Ready:           e.rs.Status.ReadyReplicas,
					Current:         curRev > 0 && e.rev == curRev,
					ChangeCause:     e.rs.Annotations[changeCauseAnnotation],
					PodTemplateYAML: marshalPodTemplateYAML(e.rs.Spec.Template),
					CreatedAt:       e.rs.CreationTimestamp.Time,
				}
			})
		})
	})
}

func extractPodTemplateFromControllerRevision(cr *appsv1.ControllerRevision) (corev1.PodTemplateSpec, bool) {
	if cr == nil {
		return corev1.PodTemplateSpec{}, false
	}
	var rawBytes []byte
	if len(cr.Data.Raw) > 0 {
		rawBytes = cr.Data.Raw
	} else if cr.Data.Object != nil {
		rawBytes, _ = json.Marshal(cr.Data.Object)
	}
	if len(rawBytes) == 0 {
		return corev1.PodTemplateSpec{}, false
	}
	var wrapper struct {
		Spec struct {
			Template *corev1.PodTemplateSpec `json:"template"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(rawBytes, &wrapper); err == nil && wrapper.Spec.Template != nil {
		return *wrapper.Spec.Template, true
	}
	return corev1.PodTemplateSpec{}, false
}

func listControllerRevisionEntries(ctx context.Context, c kubernetes.Interface, ns string, owner metav1.Object, ownerKind string) ([]controllerRevisionEntry, error) {
	list, err := c.AppsV1().ControllerRevisions(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	entries := make([]controllerRevisionEntry, 0, len(list.Items))
	for i := range list.Items {
		cr := &list.Items[i]
		if isOwnedByWorkload(cr.OwnerReferences, owner, ownerKind) {
			tpl, ok := extractPodTemplateFromControllerRevision(cr)
			entries = append(entries, controllerRevisionEntry{cr: cr, tpl: tpl, ok: ok})
		}
	}
	slices.SortFunc(entries, func(a, b controllerRevisionEntry) int {
		return cmp.Or(cmp.Compare(b.cr.Revision, a.cr.Revision), b.cr.CreationTimestamp.Compare(a.cr.CreationTimestamp.Time))
	})
	return entries, nil
}

// ListWorkloadRevisions 列出 Deployment / StatefulSet / DaemonSet 的历史版本及 PodTemplate YAML。
func ListWorkloadRevisions(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name string) ([]DeploymentRevision, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	switch kind {
	case WorkloadKindDeployments:
		return ListDeploymentRevisions(ctx, c, ns, name)
	case WorkloadKindStatefulSets:
		sts, err := getNSObj(ctx, ns, name, c.AppsV1().StatefulSets(ns))
		if err != nil {
			return nil, err
		}
		entries, err := listControllerRevisionEntries(ctx, c, ns, sts, "StatefulSet")
		if err != nil {
			return nil, err
		}
		curName := cmp.Or(sts.Status.UpdateRevision, sts.Status.CurrentRevision)
		if sts.Status.CurrentRevision != "" {
			curName = sts.Status.CurrentRevision
		}
		return mapSlice(entries, func(e *controllerRevisionEntry) DeploymentRevision {
			isCurrent := cond(curName != "", e.cr.Name == curName, len(entries) > 0 && e.cr.Revision == entries[0].cr.Revision)
			var images []string
			var tplYAML string
			if e.ok {
				images = extractImages(e.tpl.Spec.Containers)
				tplYAML = marshalPodTemplateYAML(e.tpl)
			}
			return DeploymentRevision{
				Revision:           e.cr.Revision,
				ReplicaSet:         e.cr.Name,
				ControllerRevision: e.cr.Name,
				Kind:               string(WorkloadKindStatefulSets),
				Images:             images,
				Current:            isCurrent,
				ChangeCause:        e.cr.Annotations[changeCauseAnnotation],
				PodTemplateYAML:    tplYAML,
				CreatedAt:          e.cr.CreationTimestamp.Time,
			}
		}), nil
	case WorkloadKindDaemonSets:
		ds, err := getNSObj(ctx, ns, name, c.AppsV1().DaemonSets(ns))
		if err != nil {
			return nil, err
		}
		entries, err := listControllerRevisionEntries(ctx, c, ns, ds, "DaemonSet")
		if err != nil {
			return nil, err
		}
		curGen, _ := strconv.ParseInt(ds.Annotations["deprecated.daemonset.template.generation"], 10, 64)
		curTplYAML := marshalPodTemplateYAML(ds.Spec.Template)
		currentIdx := -1
		for i, e := range entries {
			if curGen > 0 && e.cr.Revision == curGen {
				currentIdx = i
				break
			}
			if currentIdx < 0 && e.ok && curTplYAML != "" && marshalPodTemplateYAML(e.tpl) == curTplYAML {
				currentIdx = i
			}
		}
		if currentIdx < 0 && len(entries) > 0 {
			currentIdx = 0
		}
		out := make([]DeploymentRevision, 0, len(entries))
		for i, e := range entries {
			var images []string
			var tplYAML string
			if e.ok {
				images = extractImages(e.tpl.Spec.Containers)
				tplYAML = marshalPodTemplateYAML(e.tpl)
			}
			out = append(out, DeploymentRevision{
				Revision:           e.cr.Revision,
				ReplicaSet:         e.cr.Name,
				ControllerRevision: e.cr.Name,
				Kind:               string(WorkloadKindDaemonSets),
				Images:             images,
				Current:            i == currentIdx,
				ChangeCause:        e.cr.Annotations[changeCauseAnnotation],
				PodTemplateYAML:    tplYAML,
				CreatedAt:          e.cr.CreationTimestamp.Time,
			})
		}
		return out, nil
	default:
		return nil, fmt.Errorf("%w: %q", ErrRevisionUnsupported, kind)
	}
}

// RollbackDeployment 恢复目标历史 ReplicaSet 的 PodTemplate，revision <= 0 时默认回滚到上一版本。
func RollbackDeployment(ctx context.Context, c kubernetes.Interface, ns, deploymentName string, targetRev int64) (WorkloadSummary, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return WorkloadSummary{}, err
	}
	saved, err := retryUpdate(ctx, strings.TrimSpace(deploymentName), c.AppsV1().Deployments(ns), func(deploy *appsv1.Deployment) (*appsv1.Deployment, error) {
		if deploy.Spec.Paused {
			return nil, ErrRestartPausedDeployment
		}
		entries, curRev, err := listDeploymentReplicaSets(ctx, c, ns, deploy)
		if err != nil {
			return nil, err
		}
		if targetRev > 0 && curRev > 0 && targetRev == curRev {
			return nil, ErrRollbackSameRevision
		}
		idx := slices.IndexFunc(entries, func(e deploymentRSRevision) bool {
			return (targetRev > 0 && e.rev == targetRev) || (targetRev <= 0 && curRev > 0 && e.rev < curRev)
		})
		if idx < 0 && targetRev <= 0 && curRev == 0 && len(entries) >= 2 {
			idx = 1
		}
		if idx < 0 {
			return nil, ErrRevisionNotFound
		}
		chosen, updated := &entries[idx], deploy.DeepCopy()
		tpl := chosen.rs.Spec.Template.DeepCopy()
		delete(tpl.Labels, appsv1.DefaultDeploymentUniqueLabelKey)
		updated.Spec.Template = *tpl
		if updated.Annotations == nil {
			updated.Annotations = make(map[string]string)
		}
		cause, prev := fmt.Sprintf("rollback to revision %d", chosen.rev), strings.TrimSpace(chosen.rs.Annotations[changeCauseAnnotation])
		updated.Annotations[changeCauseAnnotation] = cond(prev != "", fmt.Sprintf("%s (%s)", cause, prev), cause)
		return updated, nil
	})
	return mapErr(saved, err, func(d *appsv1.Deployment) WorkloadSummary { return summarizeWorkload(d) })
}

func pickControllerRevisionTarget(entries []controllerRevisionEntry, curRev, targetRev int64) (*controllerRevisionEntry, error) {
	if targetRev > 0 && curRev > 0 && targetRev == curRev {
		return nil, ErrRollbackSameRevision
	}
	idx := slices.IndexFunc(entries, func(e controllerRevisionEntry) bool {
		return (targetRev > 0 && e.cr.Revision == targetRev) || (targetRev <= 0 && curRev > 0 && e.cr.Revision < curRev)
	})
	if idx < 0 && targetRev <= 0 && curRev == 0 && len(entries) >= 2 {
		idx = 1
	}
	if idx < 0 || !entries[idx].ok {
		return nil, ErrRevisionNotFound
	}
	return &entries[idx], nil
}

// RollbackWorkload 将 Deployment / StatefulSet / DaemonSet 回滚到指定历史版本（targetRev <= 0 回滚到上一版本）。
func RollbackWorkload(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name string, targetRev int64) (WorkloadSummary, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return WorkloadSummary{}, err
	}
	name = strings.TrimSpace(name)
	switch kind {
	case WorkloadKindDeployments:
		return RollbackDeployment(ctx, c, ns, name, targetRev)
	case WorkloadKindStatefulSets:
		saved, err := retryUpdate(ctx, name, c.AppsV1().StatefulSets(ns), func(sts *appsv1.StatefulSet) (*appsv1.StatefulSet, error) {
			entries, err := listControllerRevisionEntries(ctx, c, ns, sts, "StatefulSet")
			if err != nil {
				return nil, err
			}
			var curRev int64
			curName := cmp.Or(sts.Status.CurrentRevision, sts.Status.UpdateRevision)
			for _, e := range entries {
				if e.cr.Name == curName {
					curRev = e.cr.Revision
					break
				}
			}
			if curRev == 0 && len(entries) > 0 {
				curRev = entries[0].cr.Revision
			}
			chosen, err := pickControllerRevisionTarget(entries, curRev, targetRev)
			if err != nil {
				return nil, err
			}
			updated := sts.DeepCopy()
			updated.Spec.Template = *chosen.tpl.DeepCopy()
			if updated.Annotations == nil {
				updated.Annotations = make(map[string]string)
			}
			cause, prev := fmt.Sprintf("rollback to revision %d", chosen.cr.Revision), strings.TrimSpace(chosen.cr.Annotations[changeCauseAnnotation])
			updated.Annotations[changeCauseAnnotation] = cond(prev != "", fmt.Sprintf("%s (%s)", cause, prev), cause)
			return updated, nil
		})
		return mapErr(saved, err, func(s *appsv1.StatefulSet) WorkloadSummary { return summarizeWorkload(s) })
	case WorkloadKindDaemonSets:
		saved, err := retryUpdate(ctx, name, c.AppsV1().DaemonSets(ns), func(ds *appsv1.DaemonSet) (*appsv1.DaemonSet, error) {
			entries, err := listControllerRevisionEntries(ctx, c, ns, ds, "DaemonSet")
			if err != nil {
				return nil, err
			}
			curRev, _ := strconv.ParseInt(ds.Annotations["deprecated.daemonset.template.generation"], 10, 64)
			if curRev == 0 {
				curTplYAML := marshalPodTemplateYAML(ds.Spec.Template)
				for _, e := range entries {
					if e.ok && curTplYAML != "" && marshalPodTemplateYAML(e.tpl) == curTplYAML {
						curRev = e.cr.Revision
						break
					}
				}
			}
			if curRev == 0 && len(entries) > 0 {
				curRev = entries[0].cr.Revision
			}
			chosen, err := pickControllerRevisionTarget(entries, curRev, targetRev)
			if err != nil {
				return nil, err
			}
			updated := ds.DeepCopy()
			updated.Spec.Template = *chosen.tpl.DeepCopy()
			if updated.Annotations == nil {
				updated.Annotations = make(map[string]string)
			}
			cause, prev := fmt.Sprintf("rollback to revision %d", chosen.cr.Revision), strings.TrimSpace(chosen.cr.Annotations[changeCauseAnnotation])
			updated.Annotations[changeCauseAnnotation] = cond(prev != "", fmt.Sprintf("%s (%s)", cause, prev), cause)
			return updated, nil
		})
		return mapErr(saved, err, func(d *appsv1.DaemonSet) WorkloadSummary { return summarizeWorkload(d) })
	default:
		return WorkloadSummary{}, fmt.Errorf("%w: %q", ErrRevisionUnsupported, kind)
	}
}

func applyWorkloadDryRun[T any, PT k8sObjPtr[T]](ctx context.Context, c kubernetes.Interface, ns, name, apiVer, expectedKind, rawYAML string, rc k8sGetUpdater[T]) (WorkloadDetail, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return WorkloadDetail{}, err
	}
	trimmed, name := strings.TrimSpace(rawYAML), strings.TrimSpace(name)
	if trimmed == "" {
		return WorkloadDetail{}, ErrInvalidYAMLPayload
	}
	var raw T
	if err := yaml.UnmarshalStrict([]byte(trimmed), &raw); err != nil {
		return WorkloadDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
	}
	obj := PT(&raw)
	if err := verifyTargetIdentity(obj.GroupVersionKind().Kind, expectedKind, obj.GetName(), obj.GetNamespace(), name, ns); err != nil {
		return WorkloadDetail{}, err
	}
	obj.SetNamespace(ns)
	obj.SetManagedFields(nil)
	if obj.GetResourceVersion() == "" {
		cur, err := rc.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return WorkloadDetail{}, err
		}
		if cur != nil {
			obj.SetResourceVersion(PT(cur).GetResourceVersion())
		}
	}
	u, err := rc.Update(ctx, (*T)(obj), metav1.UpdateOptions{DryRun: []string{metav1.DryRunAll}})
	if err != nil {
		return WorkloadDetail{}, err
	}
	cleanYAML, err := marshalCleanYAML(PT(u), apiVer, expectedKind)
	if err != nil {
		cleanYAML = trimmed
	}
	return buildWorkloadDetail(ctx, c, ns, PT(u), cleanYAML), nil
}

// ApplyWorkloadYAML 严格解析并更新指定工作负载的 YAML。
func ApplyWorkloadYAML(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name, rawYAML string) (WorkloadDetail, error) {
	return ApplyWorkloadYAMLWithOptions(ctx, c, kind, ns, name, rawYAML, false)
}

// ApplyWorkloadYAMLWithOptions 解析并更新工作负载 YAML，支持 Dry-Run 预检。
func ApplyWorkloadYAMLWithOptions(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name, rawYAML string, dryRun bool) (WorkloadDetail, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return WorkloadDetail{}, err
	}
	if strings.TrimSpace(rawYAML) == "" {
		return WorkloadDetail{}, ErrInvalidYAMLPayload
	}
	ops, err := getWorkloadOps(kind)
	return flatMapErr(ops, err, func(o workloadOps) (WorkloadDetail, error) {
		if dryRun {
			return o.applyDryRun(ctx, c, ns, name, rawYAML)
		}
		return o.apply(ctx, c, ns, name, rawYAML, func() (WorkloadDetail, error) { return GetWorkload(ctx, c, kind, ns, name) })
	})
}

func isOwnedByWorkload(refs []metav1.OwnerReference, owner metav1.Object, ownerKind string) bool {
	if owner == nil {
		return false
	}
	if metav1.IsControlledBy(ownerObjectRef{refs}, owner) {
		return true
	}
	uid, name := owner.GetUID(), owner.GetName()
	for _, ref := range refs {
		if uid != "" {
			if ref.UID == uid {
				return true
			}
		} else if ref.Kind == ownerKind && ref.Name == name {
			return true
		}
	}
	return false
}

type ownerObjectRef struct{ refs []metav1.OwnerReference }

func (o ownerObjectRef) GetOwnerReferences() []metav1.OwnerReference { return o.refs }
func (o ownerObjectRef) SetOwnerReferences([]metav1.OwnerReference)   {}
func (o ownerObjectRef) GetNamespace() string                        { return "" }
func (o ownerObjectRef) SetNamespace(string)                         {}
func (o ownerObjectRef) GetName() string                             { return "" }
func (o ownerObjectRef) SetName(string)                              {}
func (o ownerObjectRef) GetGenerateName() string                     { return "" }
func (o ownerObjectRef) SetGenerateName(string)                      {}
func (o ownerObjectRef) GetUID() types.UID                           { return "" }
func (o ownerObjectRef) SetUID(types.UID)                            {}
func (o ownerObjectRef) GetResourceVersion() string                  { return "" }
func (o ownerObjectRef) SetResourceVersion(string)                   {}
func (o ownerObjectRef) GetGeneration() int64                        { return 0 }
func (o ownerObjectRef) SetGeneration(int64)                         {}
func (o ownerObjectRef) GetSelfLink() string                         { return "" }
func (o ownerObjectRef) SetSelfLink(string)                          {}
func (o ownerObjectRef) GetCreationTimestamp() metav1.Time           { return metav1.Time{} }
func (o ownerObjectRef) SetCreationTimestamp(metav1.Time)            {}
func (o ownerObjectRef) GetDeletionTimestamp() *metav1.Time          { return nil }
func (o ownerObjectRef) SetDeletionTimestamp(*metav1.Time)           {}
func (o ownerObjectRef) GetDeletionGracePeriodSeconds() *int64       { return nil }
func (o ownerObjectRef) SetDeletionGracePeriodSeconds(*int64)        {}
func (o ownerObjectRef) GetLabels() map[string]string                { return nil }
func (o ownerObjectRef) SetLabels(map[string]string)                 {}
func (o ownerObjectRef) GetAnnotations() map[string]string           { return nil }
func (o ownerObjectRef) SetAnnotations(map[string]string)            {}
func (o ownerObjectRef) GetFinalizers() []string                     { return nil }
func (o ownerObjectRef) SetFinalizers([]string)                      {}
func (o ownerObjectRef) GetManagedFields() []metav1.ManagedFieldsEntry {
	return nil
}
func (o ownerObjectRef) SetManagedFields([]metav1.ManagedFieldsEntry) {}

type ownerTuple struct {
	kind, name string
	uid        types.UID
}

func resolveWorkloadOwnershipChain(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name string) (owners []ownerTuple, directPods []corev1.Pod, err error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return nil, nil, err
	}
	name = strings.TrimSpace(name)
	var listSel string
	var matchers []ownerTuple
	switch kind {
	case WorkloadKindDeployments:
		deploy, err := c.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, nil, err
		}
		owners = append(owners, ownerTuple{"Deployment", deploy.Name, deploy.UID})
		rsList, err := c.AppsV1().ReplicaSets(ns).List(ctx, metav1.ListOptions{LabelSelector: formatLabelSelector(deploy.Spec.Selector)})
		if err != nil {
			return nil, nil, err
		}
		for i := range rsList.Items {
			rs := &rsList.Items[i]
			if isOwnedByWorkload(rs.OwnerReferences, deploy, "Deployment") {
				t := ownerTuple{"ReplicaSet", rs.Name, rs.UID}
				owners = append(owners, t)
				matchers = append(matchers, t)
			}
		}
		listSel = formatLabelSelector(deploy.Spec.Selector)
	case WorkloadKindStatefulSets:
		sts, err := c.AppsV1().StatefulSets(ns).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, nil, err
		}
		t := ownerTuple{"StatefulSet", sts.Name, sts.UID}
		owners, matchers = append(owners, t), append(matchers, t)
		listSel = formatLabelSelector(sts.Spec.Selector)
	case WorkloadKindDaemonSets:
		ds, err := c.AppsV1().DaemonSets(ns).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, nil, err
		}
		t := ownerTuple{"DaemonSet", ds.Name, ds.UID}
		owners, matchers = append(owners, t), append(matchers, t)
		listSel = formatLabelSelector(ds.Spec.Selector)
	case WorkloadKindJobs:
		job, err := c.BatchV1().Jobs(ns).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, nil, err
		}
		t := ownerTuple{"Job", job.Name, job.UID}
		owners, matchers = append(owners, t), append(matchers, t)
		listSel = formatLabelSelector(job.Spec.Selector)
	case WorkloadKindCronJobs:
		cj, err := c.BatchV1().CronJobs(ns).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, nil, err
		}
		owners = append(owners, ownerTuple{"CronJob", cj.Name, cj.UID})
		jobList, err := c.BatchV1().Jobs(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, nil, err
		}
		for i := range jobList.Items {
			j := &jobList.Items[i]
			if isOwnedByWorkload(j.OwnerReferences, cj, "CronJob") {
				t := ownerTuple{"Job", j.Name, j.UID}
				owners = append(owners, t)
				matchers = append(matchers, t)
			}
		}
	default:
		return nil, nil, fmt.Errorf("%w: %q", ErrInvalidWorkloadKind, kind)
	}
	if len(matchers) == 0 {
		return owners, nil, nil
	}
	podList, err := c.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{LabelSelector: listSel})
	if err != nil {
		return nil, nil, err
	}
	for i := range podList.Items {
		pod := &podList.Items[i]
		matched := false
		for _, ref := range pod.OwnerReferences {
			for _, m := range matchers {
				if (m.uid != "" && ref.UID == m.uid) || (m.uid == "" && ref.Kind == m.kind && ref.Name == m.name) {
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if matched {
			directPods = append(directPods, *pod)
		}
	}
	return owners, directPods, nil
}

// ListWorkloadPods 使用精确的 OwnerReference / UID 关联链路查询指定工作负载关联的 Pod 列表。
func ListWorkloadPods(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name string) ([]PodSummary, error) {
	_, pods, err := resolveWorkloadOwnershipChain(ctx, c, kind, ns, name)
	if err != nil {
		return nil, err
	}
	out := make([]PodSummary, len(pods))
	for i := range pods {
		out[i] = toPodSummary(&pods[i])
	}
	sortCreatedNSName(out)
	return out, nil
}

func toWorkloadEventItem(ev *corev1.Event) K8sEventItem {
	firstSeen := firstNonZeroTime(ev.FirstTimestamp.Time, ev.EventTime.Time, ev.CreationTimestamp.Time)
	count := ev.Count
	if count <= 0 && ev.Series != nil {
		count = ev.Series.Count
	}
	src := cond(ev.Source.Component != "" && ev.Source.Host != "", fmt.Sprintf("%s (%s)", ev.Source.Component, ev.Source.Host), cmp.Or(ev.Source.Component, ev.ReportingController))
	var seriesLastObserved time.Time
	if ev.Series != nil {
		seriesLastObserved = ev.Series.LastObservedTime.Time
	}
	return K8sEventItem{
		Name:         ev.Name,
		Namespace:    ev.Namespace,
		Type:         ev.Type,
		Reason:       ev.Reason,
		Message:      ev.Message,
		Count:        max(count, 1),
		Source:       src,
		InvolvedKind: ev.InvolvedObject.Kind,
		InvolvedName: ev.InvolvedObject.Name,
		FirstSeen:    firstSeen,
		LastSeen:     firstNonZeroTime(ev.LastTimestamp.Time, seriesLastObserved, ev.EventTime.Time, firstSeen),
	}
}

// ListWorkloadEvents 聚合指定工作负载及其关联子资源（ReplicaSet/Job/Pod）的 Kubernetes Events。
func ListWorkloadEvents(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name string) ([]K8sEventItem, error) {
	owners, pods, err := resolveWorkloadOwnershipChain(ctx, c, kind, ns, name)
	if err != nil {
		return nil, err
	}
	type key struct{ kind, name string }
	involved := make(map[key]bool, len(owners)+len(pods))
	uids := make(map[types.UID]bool, len(owners)+len(pods))
	for _, o := range owners {
		involved[key{o.kind, o.name}] = true
		if o.uid != "" {
			uids[o.uid] = true
		}
	}
	for i := range pods {
		involved[key{"Pod", pods[i].Name}] = true
		if pods[i].UID != "" {
			uids[pods[i].UID] = true
		}
	}
	evList, err := c.CoreV1().Events(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]K8sEventItem, 0)
	for i := range evList.Items {
		ev := &evList.Items[i]
		ref := ev.InvolvedObject
		if involved[key{ref.Kind, ref.Name}] || (ref.UID != "" && uids[ref.UID]) {
			out = append(out, toWorkloadEventItem(ev))
		}
	}
	sortByCreatedNSName(out, func(e K8sEventItem) (time.Time, string, string) { return e.LastSeen, e.Namespace, e.Name })
	return out, nil
}

// ListCronJobJobs 查询指定 CronJob 历史创建的所有 Job 列表（按创建时间倒序）。
func ListCronJobJobs(ctx context.Context, c kubernetes.Interface, ns, cronJobName string) ([]WorkloadSummary, error) {
	cj, err := getNSObj(ctx, ns, cronJobName, c.BatchV1().CronJobs(ns))
	if err != nil {
		return nil, err
	}
	jobs, err := c.BatchV1().Jobs(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]WorkloadSummary, 0)
	for i := range jobs.Items {
		j := &jobs.Items[i]
		if isOwnedByWorkload(j.OwnerReferences, cj, "CronJob") {
			out = append(out, summarizeWorkload(j))
		}
	}
	sortCreatedNSName(out)
	return out, nil
}

// RerunJob 基于已有 Job 的模板重新创建一次性的新 Job（清理不可变的自动生成 selector 与 controller-uid 标签）。
func RerunJob(ctx context.Context, c kubernetes.Interface, ns, jobName string) (WorkloadSummary, error) {
	orig, err := getNSObj(ctx, ns, jobName, c.BatchV1().Jobs(ns))
	if err != nil {
		return WorkloadSummary{}, err
	}
	const rerunSuffix, maxBase = "-rerun-", 63 - len("-rerun-") - 5
	base := strings.TrimSpace(orig.Name)
	if len(base) > maxBase {
		base = strings.TrimRight(base[:maxBase], "-")
	}
	stripAutoLabels := func(src map[string]string) map[string]string {
		out := copyStringMap(src)
		delete(out, "controller-uid")
		delete(out, "batch.kubernetes.io/controller-uid")
		delete(out, "job-name")
		delete(out, "batch.kubernetes.io/job-name")
		return out
	}
	spec := orig.Spec.DeepCopy()
	spec.Selector = nil
	spec.ManualSelector = nil
	spec.Suspend = nil
	spec.Template.Labels = stripAutoLabels(spec.Template.Labels)

	anns := copyStringMap(orig.Annotations)
	delete(anns, "batch.kubernetes.io/cronjob-scheduled-timestamp")
	var owners []metav1.OwnerReference
	for _, ref := range orig.OwnerReferences {
		if ref.Kind == "CronJob" {
			owners = append(owners, ref)
		}
	}
	created, err := c.BatchV1().Jobs(ns).Create(ctx, &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName:    base + rerunSuffix,
			Namespace:       ns,
			Labels:          stripAutoLabels(orig.Labels),
			Annotations:     anns,
			OwnerReferences: owners,
		},
		Spec: *spec,
	}, metav1.CreateOptions{})
	return mapErr(created, err, func(j *batchv1.Job) WorkloadSummary { return summarizeWorkload(j) })
}

// CleanupJobs 批量清理命名空间下处于 Completed 或 Failed 状态的 Job。
func CleanupJobs(ctx context.Context, c kubernetes.Interface, ns string, statuses []string) (JobCleanupResult, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return JobCleanupResult{}, err
	}
	targetStatuses := make(map[string]bool, 2)
	for _, s := range statuses {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "completed", "succeeded":
			targetStatuses["completed"] = true
		case "failed":
			targetStatuses["failed"] = true
		}
	}
	if len(targetStatuses) == 0 {
		targetStatuses["completed"] = true
		targetStatuses["failed"] = true
	}
	list, err := c.BatchV1().Jobs(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return JobCleanupResult{}, err
	}
	policy := metav1.DeletePropagationBackground
	deleted, failed := make([]string, 0), make([]string, 0)
	for i := range list.Items {
		j := &list.Items[i]
		sum := summarizeWorkload(j)
		if !targetStatuses[strings.ToLower(sum.Status)] {
			continue
		}
		if delErr := c.BatchV1().Jobs(ns).Delete(ctx, j.Name, metav1.DeleteOptions{PropagationPolicy: &policy}); delErr != nil && !apierrors.IsNotFound(delErr) {
			failed = append(failed, j.Name+": "+delErr.Error())
		} else {
			deleted = append(deleted, j.Name)
		}
	}
	slices.Sort(deleted)
	return JobCleanupResult{DeletedCount: len(deleted), DeletedJobs: deleted, FailedJobs: failed}, nil
}

func applyQuickContainerUpdates(podSpec *corev1.PodSpec, updates []QuickContainerUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	byName := make(map[string]QuickContainerUpdate, len(updates))
	for _, u := range updates {
		if n := strings.TrimSpace(u.Name); n != "" {
			byName[n] = u
		}
	}
	applyToList := func(list []corev1.Container) error {
		for i := range list {
			c := &list[i]
			u, ok := byName[c.Name]
			if !ok {
				continue
			}
			if img := strings.TrimSpace(u.Image); img != "" {
				c.Image = img
			}
			if pol := strings.TrimSpace(u.ImagePullPolicy); pol != "" {
				switch corev1.PullPolicy(pol) {
				case corev1.PullAlways, corev1.PullIfNotPresent, corev1.PullNever:
					c.ImagePullPolicy = corev1.PullPolicy(pol)
				default:
					return fmt.Errorf("%w: unsupported imagePullPolicy %q", ErrInvalidYAMLPayload, pol)
				}
			}
			applyRes := func(dst *corev1.ResourceList, key corev1.ResourceName, val *string) error {
				if val == nil {
					return nil
				}
				trimmed := strings.TrimSpace(*val)
				if trimmed == "" {
					delete(*dst, key)
					return nil
				}
				q, err := resource.ParseQuantity(trimmed)
				if err != nil || q.Sign() < 0 {
					return fmt.Errorf("%w: %s=%q", ErrInvalidResourceQuantity, key, trimmed)
				}
				if *dst == nil {
					*dst = corev1.ResourceList{}
				}
				(*dst)[key] = q
				return nil
			}
			for _, pair := range []struct {
				dst *corev1.ResourceList
				key corev1.ResourceName
				val *string
			}{
				{&c.Resources.Requests, corev1.ResourceCPU, u.CPURequest},
				{&c.Resources.Limits, corev1.ResourceCPU, u.CPULimit},
				{&c.Resources.Requests, corev1.ResourceMemory, u.MemoryRequest},
				{&c.Resources.Limits, corev1.ResourceMemory, u.MemoryLimit},
			} {
				if err := applyRes(pair.dst, pair.key, pair.val); err != nil {
					return err
				}
			}
			if u.Env != nil {
				incoming := make(map[string]bool, len(*u.Env))
				nextEnv := make([]corev1.EnvVar, 0, len(c.Env)+len(*u.Env))
				for _, ev := range *u.Env {
					if n := strings.TrimSpace(ev.Name); n != "" {
						incoming[n] = true
					}
				}
				for _, old := range c.Env {
					if old.ValueFrom != nil && !incoming[old.Name] {
						nextEnv = append(nextEnv, old)
					}
				}
				for _, ev := range *u.Env {
					if n := strings.TrimSpace(ev.Name); n != "" {
						nextEnv = append(nextEnv, corev1.EnvVar{Name: n, Value: ev.Value})
					}
				}
				c.Env = nextEnv
			}
		}
		return nil
	}
	if err := applyToList(podSpec.Containers); err != nil {
		return err
	}
	return applyToList(podSpec.InitContainers)
}

// QuickUpdateWorkload 快捷更新工作负载的镜像、资源配额、环境变量、副本数或暂停状态。
func QuickUpdateWorkload(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name string, input QuickUpdateWorkloadParams) (WorkloadDetail, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return WorkloadDetail{}, err
	}
	if input.Replicas != nil && (*input.Replicas < 0 || *input.Replicas > 1000) {
		return WorkloadDetail{}, ErrInvalidReplicas
	}
	name = strings.TrimSpace(name)
	switch kind {
	case WorkloadKindDeployments:
		if _, err := retryUpdate(ctx, name, c.AppsV1().Deployments(ns), func(d *appsv1.Deployment) (*appsv1.Deployment, error) {
			u := d.DeepCopy()
			if input.Replicas != nil {
				r := *input.Replicas
				u.Spec.Replicas = &r
			}
			if input.Paused != nil {
				u.Spec.Paused = *input.Paused
			}
			if err := applyQuickContainerUpdates(&u.Spec.Template.Spec, input.Containers); err != nil {
				return nil, err
			}
			return u, nil
		}); err != nil {
			return WorkloadDetail{}, err
		}
	case WorkloadKindStatefulSets:
		if input.Paused != nil {
			return WorkloadDetail{}, ErrSuspendUnsupported
		}
		if _, err := retryUpdate(ctx, name, c.AppsV1().StatefulSets(ns), func(s *appsv1.StatefulSet) (*appsv1.StatefulSet, error) {
			u := s.DeepCopy()
			if input.Replicas != nil {
				r := *input.Replicas
				u.Spec.Replicas = &r
			}
			if err := applyQuickContainerUpdates(&u.Spec.Template.Spec, input.Containers); err != nil {
				return nil, err
			}
			return u, nil
		}); err != nil {
			return WorkloadDetail{}, err
		}
	case WorkloadKindDaemonSets:
		if input.Replicas != nil {
			return WorkloadDetail{}, ErrScaleUnsupported
		}
		if input.Paused != nil {
			return WorkloadDetail{}, ErrSuspendUnsupported
		}
		if _, err := retryUpdate(ctx, name, c.AppsV1().DaemonSets(ns), func(ds *appsv1.DaemonSet) (*appsv1.DaemonSet, error) {
			u := ds.DeepCopy()
			if err := applyQuickContainerUpdates(&u.Spec.Template.Spec, input.Containers); err != nil {
				return nil, err
			}
			return u, nil
		}); err != nil {
			return WorkloadDetail{}, err
		}
	case WorkloadKindCronJobs:
		if input.Replicas != nil {
			return WorkloadDetail{}, ErrScaleUnsupported
		}
		if _, err := retryUpdate(ctx, name, c.BatchV1().CronJobs(ns), func(cj *batchv1.CronJob) (*batchv1.CronJob, error) {
			u := cj.DeepCopy()
			if input.Paused != nil {
				p := *input.Paused
				u.Spec.Suspend = &p
			}
			if err := applyQuickContainerUpdates(&u.Spec.JobTemplate.Spec.Template.Spec, input.Containers); err != nil {
				return nil, err
			}
			return u, nil
		}); err != nil {
			return WorkloadDetail{}, err
		}
	case WorkloadKindJobs:
		if input.Replicas != nil || len(input.Containers) > 0 {
			return WorkloadDetail{}, ErrQuickUpdateUnsupported
		}
		if _, err := retryUpdate(ctx, name, c.BatchV1().Jobs(ns), func(j *batchv1.Job) (*batchv1.Job, error) {
			u := j.DeepCopy()
			if input.Paused != nil {
				p := *input.Paused
				u.Spec.Suspend = &p
			}
			return u, nil
		}); err != nil {
			return WorkloadDetail{}, err
		}
	default:
		return WorkloadDetail{}, fmt.Errorf("%w: %q", ErrInvalidWorkloadKind, kind)
	}
	return GetWorkload(ctx, c, kind, ns, name)
}

func verifyTargetIdentity(objKind, expectedKind, objName, objNS, expectedName, expectedNS string) error {
	if objKind != "" && !strings.EqualFold(objKind, expectedKind) {
		return fmt.Errorf("%w: kind=%q does not match expected %q", ErrInvalidYAMLPayload, objKind, expectedKind)
	}
	if objName != expectedName {
		return fmt.Errorf("%w: metadata.name=%q does not match target %q", ErrInvalidYAMLPayload, objName, expectedName)
	}
	if objNS != "" && objNS != expectedNS {
		return fmt.Errorf("%w: metadata.namespace=%q does not match target %q", ErrInvalidYAMLPayload, objNS, expectedNS)
	}
	return nil
}
func metaTimePtr(t *metav1.Time) *time.Time {
	if t == nil || t.IsZero() {
		return nil
	}
	v := t.Time
	return &v
}
func podControllerSummary(kind WorkloadKind, meta metav1.ObjectMeta, status string, desired, ready, updated, avail int32, tpl corev1.PodTemplateSpec, sel *metav1.LabelSelector, strategy string) WorkloadSummary {
	return WorkloadSummary{Kind: kind, Name: meta.Name, Namespace: meta.Namespace, Status: status, DesiredReplicas: desired, ReadyReplicas: ready, UpdatedReplicas: updated, AvailableReplicas: avail, Images: extractImages(tpl.Spec.Containers), Labels: copyStringMap(meta.Labels), Selector: formatLabelSelector(sel), Strategy: cmp.Or(strategy, "RollingUpdate"), RestartedAt: tpl.Annotations[restartTimestampAnnotation], CreatedAt: meta.CreationTimestamp.Time}
}
func summarizeWorkload(obj any) WorkloadSummary {
	switch o := obj.(type) {
	case *appsv1.Deployment:
		desired, st := derefOr(o.Spec.Replicas, 1), "Updating"
		switch {
		case desired == 0 && o.Status.Replicas == 0:
			st = "Stopped"
		case o.Spec.Paused:
			st = "Paused"
		case o.Status.ObservedGeneration < o.Generation:
		case slices.ContainsFunc(o.Status.Conditions, func(c appsv1.DeploymentCondition) bool {
			return (c.Type == appsv1.DeploymentReplicaFailure && c.Status == corev1.ConditionTrue) || (c.Type == appsv1.DeploymentProgressing && c.Status == corev1.ConditionFalse)
		}):
			st = "Failed"
		case o.Status.UpdatedReplicas == desired && o.Status.ReadyReplicas == desired && o.Status.AvailableReplicas == desired && o.Status.UnavailableReplicas == 0:
			st = "Running"
		}
		s := podControllerSummary(WorkloadKindDeployments, o.ObjectMeta, st, desired, o.Status.ReadyReplicas, o.Status.UpdatedReplicas, o.Status.AvailableReplicas, o.Spec.Template, o.Spec.Selector, string(o.Spec.Strategy.Type))
		s.Paused = o.Spec.Paused
		return s
	case *appsv1.StatefulSet:
		desired := derefOr(o.Spec.Replicas, 1)
		ready := o.Status.ObservedGeneration >= o.Generation && o.Status.Replicas == desired && o.Status.ReadyReplicas == desired &&
			(o.Spec.UpdateStrategy.Type == appsv1.OnDeleteStatefulSetStrategyType || o.Status.UpdatedReplicas == desired || (o.Status.CurrentRevision != "" && o.Status.CurrentRevision == o.Status.UpdateRevision))
		s := podControllerSummary(WorkloadKindStatefulSets, o.ObjectMeta, cond(desired == 0 && o.Status.Replicas == 0, "Stopped", cond(ready, "Running", "Updating")), desired, o.Status.ReadyReplicas, o.Status.UpdatedReplicas, o.Status.AvailableReplicas, o.Spec.Template, o.Spec.Selector, string(o.Spec.UpdateStrategy.Type))
		s.ServiceName = o.Spec.ServiceName
		return s
	case *appsv1.DaemonSet:
		desired, st := o.Status.DesiredNumberScheduled, "Updating"
		if o.Status.ObservedGeneration >= o.Generation {
			st = cond(desired == 0 && o.Status.CurrentNumberScheduled == 0, "Stopped", cond(o.Status.NumberReady == desired && o.Status.NumberUnavailable == 0 && (o.Status.UpdatedNumberScheduled == desired || o.Spec.UpdateStrategy.Type == appsv1.OnDeleteDaemonSetStrategyType), "Running", "Updating"))
		}
		return podControllerSummary(WorkloadKindDaemonSets, o.ObjectMeta, st, desired, o.Status.NumberReady, o.Status.UpdatedNumberScheduled, o.Status.NumberAvailable, o.Spec.Template, o.Spec.Selector, string(o.Spec.UpdateStrategy.Type))
	case *batchv1.Job:
		suspended, st := ptrTrue(o.Spec.Suspend), ""
		for _, c := range o.Status.Conditions {
			if c.Status == corev1.ConditionTrue {
				if c.Type == batchv1.JobComplete {
					st = "Completed"
					break
				}
				if c.Type == batchv1.JobFailed {
					st = "Failed"
					break
				}
				suspended = suspended || c.Type == batchv1.JobSuspended
			}
		}
		st = cmp.Or(st, cond(suspended, "Paused", cond(o.Status.Active > 0, "Running", "Pending")))
		return WorkloadSummary{Kind: WorkloadKindJobs, Name: o.Name, Namespace: o.Namespace, Status: st, DesiredReplicas: derefOr(o.Spec.Completions, 1), ReadyReplicas: o.Status.Succeeded, ActiveJobs: o.Status.Active, Succeeded: o.Status.Succeeded, Failed: o.Status.Failed, Paused: ptrTrue(o.Spec.Suspend), Images: extractImages(o.Spec.Template.Spec.Containers), Labels: copyStringMap(o.Labels), Selector: cmp.Or(formatLabelSelector(o.Spec.Selector), "batch.kubernetes.io/job-name="+o.Name), Strategy: ptrStrOr(o.Spec.CompletionMode, batchv1.NonIndexedCompletion), StartTime: metaTimePtr(o.Status.StartTime), CompletionTime: metaTimePtr(o.Status.CompletionTime), CreatedAt: o.CreationTimestamp.Time}
	case *batchv1.CronJob:
		policy, suspended := cmp.Or(string(o.Spec.ConcurrencyPolicy), string(batchv1.AllowConcurrent)), ptrTrue(o.Spec.Suspend)
		return WorkloadSummary{Kind: WorkloadKindCronJobs, Name: o.Name, Namespace: o.Namespace, Status: cond(suspended, "Paused", "Running"), Images: extractImages(o.Spec.JobTemplate.Spec.Template.Spec.Containers), Labels: copyStringMap(o.Labels), Strategy: policy, Schedule: o.Spec.Schedule, ConcurrencyPolicy: policy, ActiveJobs: int32(len(o.Status.Active)), Paused: suspended, LastScheduleTime: metaTimePtr(o.Status.LastScheduleTime), LastSuccessfulTime: metaTimePtr(o.Status.LastSuccessfulTime), CreatedAt: o.CreationTimestamp.Time}
	}
	return WorkloadSummary{}
}

func buildWorkloadDetail(ctx context.Context, c kubernetes.Interface, ns string, obj any, cleanYAML string) WorkloadDetail {
	spec, conds := workloadDetailParts(obj)
	var anns map[string]string
	if m, ok := obj.(metav1.Object); ok {
		anns = copyStringMap(m.GetAnnotations())
	}
	d := WorkloadDetail{
		WorkloadSummary:    summarizeWorkload(obj),
		Annotations:        anns,
		Containers:         extractWorkloadContainers(spec),
		Conditions:         conds,
		Volumes:            extractPodVolumesFromSpec(spec),
		NodeSelector:       copyStringMap(spec.NodeSelector),
		AffinitySummary:    extractAffinitySummary(spec.Affinity),
		Tolerations:        extractPodTolerations(spec.Tolerations),
		ServiceAccountName: cmp.Or(spec.ServiceAccountName, spec.DeprecatedServiceAccount),
		YAML:               cleanYAML,
	}
	switch o := obj.(type) {
	case *appsv1.Deployment:
		if ru := o.Spec.Strategy.RollingUpdate; ru != nil {
			if ru.MaxSurge != nil {
				d.MaxSurge = ru.MaxSurge.String()
			}
			if ru.MaxUnavailable != nil {
				d.MaxUnavailable = ru.MaxUnavailable.String()
			}
		}
	case *appsv1.StatefulSet:
		d.PodManagementPolicy = string(o.Spec.PodManagementPolicy)
		if ru := o.Spec.UpdateStrategy.RollingUpdate; ru != nil && ru.Partition != nil {
			p := *ru.Partition
			d.Partition = &p
		}
		if len(o.Spec.VolumeClaimTemplates) > 0 {
			var pvcs []corev1.PersistentVolumeClaim
			if c != nil {
				if pvcList, err := c.CoreV1().PersistentVolumeClaims(ns).List(ctx, metav1.ListOptions{}); err == nil && pvcList != nil {
					pvcs = pvcList.Items
				}
			}
			vcts := make([]VolumeClaimTemplateSpec, 0, len(o.Spec.VolumeClaimTemplates))
			for i := range o.Spec.VolumeClaimTemplates {
				t := &o.Spec.VolumeClaimTemplates[i]
				sc := ""
				if t.Spec.StorageClassName != nil {
					sc = *t.Spec.StorageClassName
				}
				prefix := t.Name + "-" + o.Name + "-"
				bound := make([]string, 0)
				for j := range pvcs {
					if strings.HasPrefix(pvcs[j].Name, prefix) {
						bound = append(bound, pvcs[j].Name)
					}
				}
				slices.Sort(bound)
				vcts = append(vcts, VolumeClaimTemplateSpec{
					Name:         t.Name,
					StorageClass: sc,
					AccessModes: mapSlice(t.Spec.AccessModes, func(m *corev1.PersistentVolumeAccessMode) string {
						return cmp.Or(pvcAccessModeShortNames[*m], string(*m))
					}),
					Storage:   quantityString(t.Spec.Resources.Requests, corev1.ResourceStorage),
					BoundPVCs: bound,
				})
			}
			d.VolumeClaimTemplates = vcts
		}
	case *appsv1.DaemonSet:
		d.NumberMisscheduled = o.Status.NumberMisscheduled
		d.NumberUnavailable = o.Status.NumberUnavailable
		if ru := o.Spec.UpdateStrategy.RollingUpdate; ru != nil {
			if ru.MaxSurge != nil {
				d.MaxSurge = ru.MaxSurge.String()
			}
			if ru.MaxUnavailable != nil {
				d.MaxUnavailable = ru.MaxUnavailable.String()
			}
		}
	case *batchv1.Job:
		d.Parallelism = copyInt32Ptr(o.Spec.Parallelism)
		d.BackoffLimit = copyInt32Ptr(o.Spec.BackoffLimit)
		d.ActiveDeadlineSeconds = copyInt64Ptr(o.Spec.ActiveDeadlineSeconds)
		d.TTLSecondsAfterFinished = copyInt32Ptr(o.Spec.TTLSecondsAfterFinished)
		for _, ref := range o.OwnerReferences {
			if ref.Kind == "CronJob" && ref.Name != "" {
				d.OwnerCronJob = ref.Name
				break
			}
		}
	case *batchv1.CronJob:
		if o.Spec.TimeZone != nil {
			d.TimeZone = *o.Spec.TimeZone
		}
		d.SuccessfulJobsHistoryLimit = copyInt32Ptr(o.Spec.SuccessfulJobsHistoryLimit)
		d.FailedJobsHistoryLimit = copyInt32Ptr(o.Spec.FailedJobsHistoryLimit)
		d.NextScheduleTime = nextCronTime(o.Spec.Schedule, d.TimeZone, ptrTrue(o.Spec.Suspend), time.Now())
	}
	return d
}

func copyInt32Ptr(p *int32) *int32 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
func copyInt64Ptr(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
func marshalPodTemplateYAML(tpl corev1.PodTemplateSpec) string {
	raw, err := yaml.Marshal(tpl)
	if err != nil {
		return ""
	}
	return string(raw)
}

func workloadDetailParts(obj any) (corev1.PodSpec, []WorkloadCondition) {
	switch o := obj.(type) {
	case *appsv1.Deployment:
		return o.Spec.Template.Spec, mapSlice(o.Status.Conditions, func(x *appsv1.DeploymentCondition) WorkloadCondition {
			return WorkloadCondition{string(x.Type), string(x.Status), x.Reason, x.Message}
		})
	case *appsv1.StatefulSet:
		return o.Spec.Template.Spec, mapSlice(o.Status.Conditions, func(x *appsv1.StatefulSetCondition) WorkloadCondition {
			return WorkloadCondition{string(x.Type), string(x.Status), x.Reason, x.Message}
		})
	case *appsv1.DaemonSet:
		return o.Spec.Template.Spec, mapSlice(o.Status.Conditions, func(x *appsv1.DaemonSetCondition) WorkloadCondition {
			return WorkloadCondition{string(x.Type), string(x.Status), x.Reason, x.Message}
		})
	case *batchv1.Job:
		return o.Spec.Template.Spec, mapSlice(o.Status.Conditions, func(x *batchv1.JobCondition) WorkloadCondition {
			return WorkloadCondition{string(x.Type), string(x.Status), x.Reason, x.Message}
		})
	case *batchv1.CronJob:
		return o.Spec.JobTemplate.Spec.Template.Spec, []WorkloadCondition{}
	}
	return corev1.PodSpec{}, []WorkloadCondition{}
}
func extractImages(containers []corev1.Container) []string {
	images := make([]string, 0, len(containers))
	for _, c := range containers {
		if c.Image != "" {
			images = append(images, c.Image)
		}
	}
	return images
}
func extractContainerEnv(env []corev1.EnvVar) []ContainerEnvVar {
	if len(env) == 0 {
		return nil
	}
	out := make([]ContainerEnvVar, 0, len(env))
	for _, e := range env {
		item := ContainerEnvVar{Name: e.Name, Value: e.Value}
		if vf := e.ValueFrom; vf != nil {
			switch {
			case vf.ConfigMapKeyRef != nil:
				item.ValueFrom = fmt.Sprintf("configMap:%s/%s", vf.ConfigMapKeyRef.Name, vf.ConfigMapKeyRef.Key)
			case vf.SecretKeyRef != nil:
				item.ValueFrom = fmt.Sprintf("secret:%s/%s", vf.SecretKeyRef.Name, vf.SecretKeyRef.Key)
			case vf.FieldRef != nil:
				item.ValueFrom = fmt.Sprintf("field:%s", vf.FieldRef.FieldPath)
			case vf.ResourceFieldRef != nil:
				item.ValueFrom = fmt.Sprintf("resource:%s", vf.ResourceFieldRef.Resource)
			}
		}
		out = append(out, item)
	}
	return out
}
func extractContainerEnvFrom(envFrom []corev1.EnvFromSource) []ContainerEnvFromSource {
	if len(envFrom) == 0 {
		return nil
	}
	out := make([]ContainerEnvFromSource, 0, len(envFrom))
	for _, ef := range envFrom {
		switch {
		case ef.ConfigMapRef != nil:
			out = append(out, ContainerEnvFromSource{Kind: "ConfigMap", Name: ef.ConfigMapRef.Name, Prefix: ef.Prefix, Optional: ptrTrue(ef.ConfigMapRef.Optional)})
		case ef.SecretRef != nil:
			out = append(out, ContainerEnvFromSource{Kind: "Secret", Name: ef.SecretRef.Name, Prefix: ef.Prefix, Optional: ptrTrue(ef.SecretRef.Optional)})
		}
	}
	return out
}
func extractProbeSpec(p *corev1.Probe) *ContainerProbeSpec {
	if p == nil {
		return nil
	}
	spec := &ContainerProbeSpec{
		InitialDelaySeconds: p.InitialDelaySeconds,
		PeriodSeconds:       p.PeriodSeconds,
		TimeoutSeconds:      p.TimeoutSeconds,
		FailureThreshold:    p.FailureThreshold,
		SuccessThreshold:    p.SuccessThreshold,
	}
	switch {
	case p.HTTPGet != nil:
		spec.Type = "httpGet"
		scheme := cmp.Or(string(p.HTTPGet.Scheme), "HTTP")
		host := p.HTTPGet.Host
		pathStr := cmp.Or(p.HTTPGet.Path, "/")
		spec.Summary = fmt.Sprintf("%s %s:%s%s", scheme, host, p.HTTPGet.Port.String(), pathStr)
	case p.TCPSocket != nil:
		spec.Type = "tcpSocket"
		spec.Summary = fmt.Sprintf("TCP %s:%s", p.TCPSocket.Host, p.TCPSocket.Port.String())
	case p.Exec != nil:
		spec.Type = "exec"
		spec.Summary = "exec: " + strings.Join(p.Exec.Command, " ")
	case p.GRPC != nil:
		spec.Type = "grpc"
		spec.Summary = fmt.Sprintf("gRPC :%d %s", p.GRPC.Port, derefOr(p.GRPC.Service, ""))
	default:
		spec.Type = "unknown"
	}
	spec.Summary = strings.TrimSpace(spec.Summary)
	return spec
}
func extractVolumeMounts(mounts []corev1.VolumeMount) []ContainerVolumeMount {
	if len(mounts) == 0 {
		return nil
	}
	out := make([]ContainerVolumeMount, len(mounts))
	for i, m := range mounts {
		out[i] = ContainerVolumeMount{Name: m.Name, MountPath: m.MountPath, SubPath: m.SubPath, ReadOnly: m.ReadOnly}
	}
	return out
}
func extractSecurityContext(sc *corev1.SecurityContext) *ContainerSecuritySummary {
	if sc == nil {
		return nil
	}
	out := &ContainerSecuritySummary{
		Privileged:               sc.Privileged,
		RunAsUser:                sc.RunAsUser,
		RunAsNonRoot:             sc.RunAsNonRoot,
		ReadOnlyRootFilesystem:   sc.ReadOnlyRootFilesystem,
		AllowPrivilegeEscalation: sc.AllowPrivilegeEscalation,
	}
	if sc.Capabilities != nil {
		for _, capName := range sc.Capabilities.Add {
			out.CapabilitiesAdd = append(out.CapabilitiesAdd, string(capName))
		}
		for _, capName := range sc.Capabilities.Drop {
			out.CapabilitiesDrop = append(out.CapabilitiesDrop, string(capName))
		}
	}
	return out
}
func extractGPULimit(limits corev1.ResourceList) string {
	for _, key := range []corev1.ResourceName{"nvidia.com/gpu", "amd.com/gpu", "intel.com/gpu"} {
		if q, ok := limits[key]; ok {
			return q.String()
		}
	}
	keys := make([]string, 0, len(limits))
	for k := range limits {
		keys = append(keys, string(k))
	}
	slices.Sort(keys)
	for _, k := range keys {
		if strings.HasSuffix(strings.ToLower(k), "/gpu") {
			q := limits[corev1.ResourceName(k)]
			return q.String()
		}
	}
	return ""
}
func extractPodVolumes(volumes []corev1.Volume) []PodVolumeSpec {
	if len(volumes) == 0 {
		return nil
	}
	out := make([]PodVolumeSpec, 0, len(volumes))
	for _, v := range volumes {
		item := PodVolumeSpec{Name: v.Name, Type: "Other"}
		switch {
		case v.ConfigMap != nil:
			item.Type, item.Source = "ConfigMap", v.ConfigMap.Name
		case v.Secret != nil:
			item.Type, item.Source = "Secret", v.Secret.SecretName
		case v.PersistentVolumeClaim != nil:
			item.Type, item.Source, item.ReadOnly = "PVC", v.PersistentVolumeClaim.ClaimName, v.PersistentVolumeClaim.ReadOnly
		case v.EmptyDir != nil:
			item.Type = "EmptyDir"
			var parts []string
			if v.EmptyDir.Medium != "" {
				parts = append(parts, string(v.EmptyDir.Medium))
			}
			if v.EmptyDir.SizeLimit != nil {
				parts = append(parts, v.EmptyDir.SizeLimit.String())
			}
			item.Source = strings.Join(parts, " ")
		case v.HostPath != nil:
			item.Type, item.Source = "HostPath", v.HostPath.Path
		case v.Projected != nil:
			item.Type = "Projected"
			var sources []string
			for _, ps := range v.Projected.Sources {
				switch {
				case ps.ConfigMap != nil:
					sources = append(sources, "configMap:"+ps.ConfigMap.Name)
				case ps.Secret != nil:
					sources = append(sources, "secret:"+ps.Secret.Name)
				case ps.ServiceAccountToken != nil:
					sources = append(sources, "serviceAccountToken")
				case ps.DownwardAPI != nil:
					sources = append(sources, "downwardAPI")
				}
			}
			item.Source = strings.Join(sources, ", ")
		case v.DownwardAPI != nil:
			item.Type = "DownwardAPI"
		case v.CSI != nil:
			item.Type, item.Source, item.ReadOnly = "CSI", v.CSI.Driver, ptrTrue(v.CSI.ReadOnly)
		case v.NFS != nil:
			item.Type, item.Source, item.ReadOnly = "NFS", fmt.Sprintf("%s:%s", v.NFS.Server, v.NFS.Path), v.NFS.ReadOnly
		case v.Ephemeral != nil:
			item.Type = "Ephemeral"
			var parts []string
			if v.Ephemeral.VolumeClaimTemplate != nil {
				pvcSpec := v.Ephemeral.VolumeClaimTemplate.Spec
				if pvcSpec.StorageClassName != nil && *pvcSpec.StorageClassName != "" {
					parts = append(parts, *pvcSpec.StorageClassName)
				}
				if qty := quantityString(pvcSpec.Resources.Requests, corev1.ResourceStorage); qty != "" {
					parts = append(parts, qty)
				}
			}
			item.Source = strings.Join(parts, " · ")
		case v.Image != nil:
			item.Type, item.Source = "Image", v.Image.Reference
		}
		out = append(out, item)
	}
	return out
}

func extractPodVolumesFromSpec(spec corev1.PodSpec) []PodVolumeSpec {
	vols := extractPodVolumes(spec.Volumes)
	if len(vols) == 0 {
		return nil
	}
	mountsByVol := make(map[string][]PodVolumeMountRef)
	collect := func(containerName string, mounts []corev1.VolumeMount) {
		for _, m := range mounts {
			mountsByVol[m.Name] = append(mountsByVol[m.Name], PodVolumeMountRef{
				Container: containerName,
				MountPath: m.MountPath,
				SubPath:   m.SubPath,
				ReadOnly:  m.ReadOnly,
			})
		}
	}
	for _, c := range spec.InitContainers {
		collect(c.Name, c.VolumeMounts)
	}
	for _, c := range spec.Containers {
		collect(c.Name, c.VolumeMounts)
	}
	for _, c := range spec.EphemeralContainers {
		collect(c.Name, c.VolumeMounts)
	}
	for i := range vols {
		if refs := mountsByVol[vols[i].Name]; len(refs) > 0 {
			vols[i].Mounts = refs
		}
	}
	return vols
}
func extractPodTolerations(tols []corev1.Toleration) []PodTolerationSpec {
	if len(tols) == 0 {
		return nil
	}
	out := make([]PodTolerationSpec, len(tols))
	for i, t := range tols {
		out[i] = PodTolerationSpec{
			Key:               t.Key,
			Operator:          string(t.Operator),
			Value:             t.Value,
			Effect:            string(t.Effect),
			TolerationSeconds: copyInt64Ptr(t.TolerationSeconds),
		}
	}
	return out
}
func extractAffinitySummary(aff *corev1.Affinity) []string {
	if aff == nil {
		return nil
	}
	var out []string
	if na := aff.NodeAffinity; na != nil {
		if req := na.RequiredDuringSchedulingIgnoredDuringExecution; req != nil && len(req.NodeSelectorTerms) > 0 {
			out = append(out, fmt.Sprintf("NodeAffinity(required): %d selector term(s)", len(req.NodeSelectorTerms)))
		}
		if len(na.PreferredDuringSchedulingIgnoredDuringExecution) > 0 {
			out = append(out, fmt.Sprintf("NodeAffinity(preferred): %d term(s)", len(na.PreferredDuringSchedulingIgnoredDuringExecution)))
		}
	}
	if pa := aff.PodAffinity; pa != nil {
		if len(pa.RequiredDuringSchedulingIgnoredDuringExecution) > 0 {
			out = append(out, fmt.Sprintf("PodAffinity(required): topology=%s", pa.RequiredDuringSchedulingIgnoredDuringExecution[0].TopologyKey))
		}
		if len(pa.PreferredDuringSchedulingIgnoredDuringExecution) > 0 {
			out = append(out, fmt.Sprintf("PodAffinity(preferred): %d term(s)", len(pa.PreferredDuringSchedulingIgnoredDuringExecution)))
		}
	}
	if paa := aff.PodAntiAffinity; paa != nil {
		if len(paa.RequiredDuringSchedulingIgnoredDuringExecution) > 0 {
			out = append(out, fmt.Sprintf("PodAntiAffinity(required): topology=%s", paa.RequiredDuringSchedulingIgnoredDuringExecution[0].TopologyKey))
		}
		if len(paa.PreferredDuringSchedulingIgnoredDuringExecution) > 0 {
			out = append(out, fmt.Sprintf("PodAntiAffinity(preferred): %d term(s)", len(paa.PreferredDuringSchedulingIgnoredDuringExecution)))
		}
	}
	return out
}
func extractWorkloadContainers(podSpec corev1.PodSpec) []WorkloadContainerSpec {
	specs := make([]WorkloadContainerSpec, 0, len(podSpec.InitContainers)+len(podSpec.Containers))
	for i, list := range [][]corev1.Container{podSpec.InitContainers, podSpec.Containers} {
		isInit := i == 0
		for _, c := range list {
			ports := mapSlice(c.Ports, func(p *corev1.ContainerPort) string {
				proto := cmp.Or(string(p.Protocol), "TCP")
				return cond(p.Name != "", fmt.Sprintf("%s:%d/%s", p.Name, p.ContainerPort, proto), fmt.Sprintf("%d/%s", p.ContainerPort, proto))
			})
			isSidecar := isInit && c.RestartPolicy != nil && *c.RestartPolicy == corev1.ContainerRestartPolicyAlways
			specs = append(specs, WorkloadContainerSpec{
				Name:                    c.Name,
				Image:                   c.Image,
				ImagePullPolicy:         string(c.ImagePullPolicy),
				Ports:                   ports,
				Init:                    isInit,
				Sidecar:                 isSidecar,
				Command:                 slices.Clone(c.Command),
				Args:                    slices.Clone(c.Args),
				Env:                     extractContainerEnv(c.Env),
				EnvFrom:                 extractContainerEnvFrom(c.EnvFrom),
				LivenessProbe:           extractProbeSpec(c.LivenessProbe),
				ReadinessProbe:          extractProbeSpec(c.ReadinessProbe),
				StartupProbe:            extractProbeSpec(c.StartupProbe),
				VolumeMounts:            extractVolumeMounts(c.VolumeMounts),
				SecurityContext:         extractSecurityContext(c.SecurityContext),
				CPURequest:              quantityString(c.Resources.Requests, corev1.ResourceCPU),
				CPULimit:                quantityString(c.Resources.Limits, corev1.ResourceCPU),
				MemoryRequest:           quantityString(c.Resources.Requests, corev1.ResourceMemory),
				MemoryLimit:             quantityString(c.Resources.Limits, corev1.ResourceMemory),
				EphemeralStorageRequest: quantityString(c.Resources.Requests, corev1.ResourceEphemeralStorage),
				EphemeralStorageLimit:   quantityString(c.Resources.Limits, corev1.ResourceEphemeralStorage),
				GPULimit:                extractGPULimit(c.Resources.Limits),
				ExtendedRequests:        extractExtendedResources(c.Resources.Requests),
				ExtendedLimits:          extractExtendedResources(c.Resources.Limits),
			})
		}
	}
	return specs
}

// ---- Stdlib 5-field + macro CronJob schedule parser ----

type cronSchedule struct {
	minutes    [60]bool
	hours      [24]bool
	dom        [32]bool
	months     [13]bool
	dow        [7]bool
	domAny     bool
	dowAny     bool
	inlineTZ   string
}

var (
	cronMonthNames = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}
	cronDowNames   = map[string]int{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}
	cronMacros     = map[string]string{
		"@yearly":   "0 0 1 1 *",
		"@annually": "0 0 1 1 *",
		"@monthly":  "0 0 1 * *",
		"@weekly":   "0 0 * * 0",
		"@daily":    "0 0 * * *",
		"@midnight": "0 0 * * *",
		"@hourly":   "0 * * * *",
	}
)

func parseCronInt(token string, minVal, maxVal int, names map[string]int, wrapSeven bool) (int, bool) {
	t := strings.ToLower(strings.TrimSpace(token))
	if names != nil {
		if v, ok := names[t]; ok {
			return v, true
		}
	}
	v, err := strconv.Atoi(t)
	if err != nil {
		return 0, false
	}
	if wrapSeven && v == 7 {
		v = 0
	}
	if v < minVal || v > maxVal {
		return 0, false
	}
	return v, true
}

func parseCronField(expr string, minVal, maxVal int, names map[string]int, wrapSeven bool) (bits []bool, isWildcard bool, ok bool) {
	bits = make([]bool, maxVal+1)
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil, false, false
	}
	if expr == "*" {
		for i := minVal; i <= maxVal; i++ {
			bits[i] = true
		}
		return bits, true, true
	}
	for _, part := range strings.Split(expr, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, false, false
		}
		rangeStr, stepStr, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			s, err := strconv.Atoi(strings.TrimSpace(stepStr))
			if err != nil || s <= 0 {
				return nil, false, false
			}
			step = s
		}
		rangeStr = strings.TrimSpace(rangeStr)
		var start, end int
		if rangeStr == "*" {
			start, end = minVal, maxVal
		} else if loStr, hiStr, hasRange := strings.Cut(rangeStr, "-"); hasRange {
			lo, ok1 := parseCronInt(loStr, minVal, maxVal, names, false)
			hi, ok2 := parseCronInt(hiStr, minVal, maxVal, names, false)
			if wrapSeven {
				// Allow 0-7 or 5-7 ranges
				if !ok1 {
					lo, ok1 = parseCronInt(loStr, minVal, 7, names, false)
				}
				if !ok2 {
					hi, ok2 = parseCronInt(hiStr, minVal, 7, names, false)
				}
			}
			if !ok1 || !ok2 || lo > hi {
				return nil, false, false
			}
			start, end = lo, hi
		} else {
			v, ok1 := parseCronInt(rangeStr, minVal, maxVal, names, wrapSeven)
			if !ok1 {
				return nil, false, false
			}
			start = v
			end = cond(hasStep, maxVal, v)
		}
		for v := start; v <= end; v += step {
			idx := v
			if wrapSeven && idx == 7 {
				idx = 0
			}
			if idx >= minVal && idx <= maxVal {
				bits[idx] = true
			}
		}
	}
	return bits, false, true
}

func parseCronSchedule(raw string) (cronSchedule, bool) {
	var sched cronSchedule
	s := strings.TrimSpace(raw)
	for strings.HasPrefix(s, "TZ=") || strings.HasPrefix(s, "CRON_TZ=") {
		head, rest, found := strings.Cut(s, " ")
		if !found {
			return sched, false
		}
		if _, val, ok := strings.Cut(head, "="); ok {
			sched.inlineTZ = strings.TrimSpace(val)
		}
		s = strings.TrimSpace(rest)
	}
	if expanded, ok := cronMacros[strings.ToLower(s)]; ok {
		s = expanded
	}
	fields := strings.Fields(s)
	if len(fields) != 5 {
		return sched, false
	}
	mins, _, ok0 := parseCronField(fields[0], 0, 59, nil, false)
	hrs, _, ok1 := parseCronField(fields[1], 0, 23, nil, false)
	doms, domAny, ok2 := parseCronField(fields[2], 1, 31, nil, false)
	mos, _, ok3 := parseCronField(fields[3], 1, 12, cronMonthNames, false)
	dows, dowAny, ok4 := parseCronField(fields[4], 0, 6, cronDowNames, true)
	if !ok0 || !ok1 || !ok2 || !ok3 || !ok4 {
		return sched, false
	}
	copy(sched.minutes[:], mins)
	copy(sched.hours[:], hrs)
	copy(sched.dom[:], doms)
	copy(sched.months[:], mos)
	copy(sched.dow[:], dows)
	sched.domAny = domAny
	sched.dowAny = dowAny
	return sched, true
}

func (s *cronSchedule) matchesDay(day, weekday int) bool {
	if s.domAny && s.dowAny {
		return true
	}
	if s.domAny {
		return s.dow[weekday]
	}
	if s.dowAny {
		return s.dom[day]
	}
	return s.dom[day] || s.dow[weekday]
}

func nextCronTime(schedule, tz string, suspended bool, from time.Time) *time.Time {
	if suspended {
		return nil
	}
	sched, ok := parseCronSchedule(schedule)
	if !ok {
		return nil
	}
	loc := time.UTC
	effectiveTZ := cmp.Or(strings.TrimSpace(tz), sched.inlineTZ)
	if effectiveTZ != "" {
		loaded, err := time.LoadLocation(effectiveTZ)
		if err != nil {
			return nil
		}
		loc = loaded
	}
	t := from.In(loc).Truncate(time.Minute).Add(time.Minute)
	limit := t.Add(5 * 366 * 24 * time.Hour)
	for t.Before(limit) {
		if !sched.months[int(t.Month())] {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc)
			continue
		}
		if !sched.matchesDay(t.Day(), int(t.Weekday())) {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
			continue
		}
		if !sched.hours[t.Hour()] {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, loc)
			continue
		}
		if !sched.minutes[t.Minute()] {
			t = t.Add(time.Minute)
			continue
		}
		res := t.UTC()
		return &res
	}
	return nil
}

func quantityString(list corev1.ResourceList, key corev1.ResourceName) string {
	if q, ok := list[key]; ok {
		return q.String()
	}
	return ""
}
func formatLabelSelector(sel *metav1.LabelSelector) string {
	if sel != nil {
		if parsed, err := metav1.LabelSelectorAsSelector(sel); err == nil && !parsed.Empty() && parsed != labels.Nothing() {
			return parsed.String()
		}
	}
	return ""
}
func copyStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
