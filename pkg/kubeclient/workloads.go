package kubeclient

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/yaml"
)

// WorkloadKind 表示受支持的 Kubernetes 控制器类型（统一复数路由标识）。
type WorkloadKind string

// 受支持的工作负载类型常量定义。
const (
	// WorkloadKindDeployments 表示 Deployment 工作负载类型。
	WorkloadKindDeployments  WorkloadKind = "deployments"
	WorkloadKindStatefulSets WorkloadKind = "statefulsets"
	WorkloadKindDaemonSets   WorkloadKind = "daemonsets"
	WorkloadKindJobs         WorkloadKind = "jobs"
	WorkloadKindCronJobs     WorkloadKind = "cronjobs"
)

const restartTimestampAnnotation = "kubectl.kubernetes.io/restartedAt"

// AllNamespaces 表示跨全部命名空间查询的保留哨兵标识（非法 DNS-1123 名称，不会与真实命名空间冲突）。
const AllNamespaces = "_all"

func resolveListNamespace(namespace string) (string, error) {
	ns := strings.TrimSpace(namespace)
	if ns == AllNamespaces {
		return metav1.NamespaceAll, nil
	}
	if err := ValidateNamespaceName(ns); err != nil {
		return "", err
	}
	return ns, nil
}

var (
	// ErrInvalidWorkloadKind 表示不受支持的工作负载类型。
	ErrInvalidWorkloadKind = errors.New("unsupported workload kind; expected deployments, statefulsets, daemonsets, jobs, or cronjobs")
	// ErrScaleUnsupported 表示当前工作负载类型不支持手动调整副本数。
	ErrScaleUnsupported = errors.New("only deployments and statefulsets support manual scaling")
	// ErrInvalidReplicas 表示副本数超出合法范围（0..1000）。
	ErrInvalidReplicas = errors.New("replicas must be between 0 and 1000")
	// ErrRestartPausedDeployment 表示处于暂停状态的 Deployment 不允许直接滚动重启。
	ErrRestartPausedDeployment = errors.New("deployment is paused; resume it before restarting")
	// ErrRestartUnsupported 表示 Job / CronJob 不支持滚动重启。
	ErrRestartUnsupported = errors.New("rollout restart is only supported for deployments, statefulsets, and daemonsets")
	// ErrTriggerUnsupported 表示仅 CronJob 支持手动立即触发。
	ErrTriggerUnsupported = errors.New("manual trigger is only supported for cronjobs")
	// ErrSuspendUnsupported 表示当前工作负载类型不支持暂停/恢复调度。
	ErrSuspendUnsupported = errors.New("suspend toggle is only supported for cronjobs, jobs, and deployments")
)

// NormalizeWorkloadKind 将单复数或大小写混用的工作负载类型规范为标准类型。
func NormalizeWorkloadKind(raw string) (WorkloadKind, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "deployment", "deployments":
		return WorkloadKindDeployments, nil
	case "statefulset", "statefulsets":
		return WorkloadKindStatefulSets, nil
	case "daemonset", "daemonsets":
		return WorkloadKindDaemonSets, nil
	case "job", "jobs":
		return WorkloadKindJobs, nil
	case "cronjob", "cronjobs":
		return WorkloadKindCronJobs, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidWorkloadKind, raw)
	}
}

// WorkloadContainerSpec 描述工作负载模板中容器的核心配置摘要。
type WorkloadContainerSpec struct {
	Name          string   `json:"name"`
	Image         string   `json:"image"`
	Ports         []string `json:"ports"`
	Init          bool     `json:"init,omitempty"`
	CPURequest    string   `json:"cpu_request,omitempty"`
	CPULimit      string   `json:"cpu_limit,omitempty"`
	MemoryRequest string   `json:"memory_request,omitempty"`
	MemoryLimit   string   `json:"memory_limit,omitempty"`
}

// WorkloadCondition 描述控制器最新的状态条件。
type WorkloadCondition struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// WorkloadSummary 表示工作负载列表页使用的统一摘要结构。
type WorkloadSummary struct {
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
type WorkloadDetail struct {
	WorkloadSummary
	Annotations map[string]string       `json:"annotations"`
	Containers  []WorkloadContainerSpec `json:"containers"`
	Conditions  []WorkloadCondition     `json:"conditions"`
	YAML        string                  `json:"yaml"`
}

// ListWorkloads 查询命名空间（或全部命名空间 _all）下指定类型的工作负载列表。
func ListWorkloads(ctx context.Context, client kubernetes.Interface, kind WorkloadKind, namespace string) ([]WorkloadSummary, error) {
	targetNS, err := resolveListNamespace(namespace)
	if err != nil {
		return nil, err
	}
	var items []WorkloadSummary

	switch kind {
	case WorkloadKindDeployments:
		list, err := client.AppsV1().Deployments(targetNS).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		items = make([]WorkloadSummary, 0, len(list.Items))
		for i := range list.Items {
			items = append(items, deploymentSummary(&list.Items[i]))
		}
	case WorkloadKindStatefulSets:
		list, err := client.AppsV1().StatefulSets(targetNS).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		items = make([]WorkloadSummary, 0, len(list.Items))
		for i := range list.Items {
			items = append(items, statefulSetSummary(&list.Items[i]))
		}
	case WorkloadKindDaemonSets:
		list, err := client.AppsV1().DaemonSets(targetNS).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		items = make([]WorkloadSummary, 0, len(list.Items))
		for i := range list.Items {
			items = append(items, daemonSetSummary(&list.Items[i]))
		}
	case WorkloadKindJobs:
		list, err := client.BatchV1().Jobs(targetNS).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		items = make([]WorkloadSummary, 0, len(list.Items))
		for i := range list.Items {
			items = append(items, jobSummary(&list.Items[i]))
		}
	case WorkloadKindCronJobs:
		list, err := client.BatchV1().CronJobs(targetNS).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		items = make([]WorkloadSummary, 0, len(list.Items))
		for i := range list.Items {
			items = append(items, cronJobSummary(&list.Items[i]))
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

// GetWorkload 获取单个工作负载的详细信息与 YAML。
func GetWorkload(ctx context.Context, client kubernetes.Interface, kind WorkloadKind, namespace, name string) (WorkloadDetail, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return WorkloadDetail{}, err
	}
	name = strings.TrimSpace(name)

	switch kind {
	case WorkloadKindDeployments:
		obj, err := client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return WorkloadDetail{}, err
		}
		yamlStr, err := marshalAppsYAML(obj.DeepCopy(), "Deployment")
		if err != nil {
			return WorkloadDetail{}, err
		}
		conds := make([]WorkloadCondition, 0, len(obj.Status.Conditions))
		for _, c := range obj.Status.Conditions {
			conds = append(conds, WorkloadCondition{Type: string(c.Type), Status: string(c.Status), Reason: c.Reason, Message: c.Message})
		}
		return WorkloadDetail{
			WorkloadSummary: deploymentSummary(obj),
			Annotations:     copyStringMap(obj.Annotations),
			Containers:      extractWorkloadContainers(obj.Spec.Template.Spec),
			Conditions:      conds,
			YAML:            yamlStr,
		}, nil
	case WorkloadKindStatefulSets:
		obj, err := client.AppsV1().StatefulSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return WorkloadDetail{}, err
		}
		yamlStr, err := marshalAppsYAML(obj.DeepCopy(), "StatefulSet")
		if err != nil {
			return WorkloadDetail{}, err
		}
		conds := make([]WorkloadCondition, 0, len(obj.Status.Conditions))
		for _, c := range obj.Status.Conditions {
			conds = append(conds, WorkloadCondition{Type: string(c.Type), Status: string(c.Status), Reason: c.Reason, Message: c.Message})
		}
		return WorkloadDetail{
			WorkloadSummary: statefulSetSummary(obj),
			Annotations:     copyStringMap(obj.Annotations),
			Containers:      extractWorkloadContainers(obj.Spec.Template.Spec),
			Conditions:      conds,
			YAML:            yamlStr,
		}, nil
	case WorkloadKindDaemonSets:
		obj, err := client.AppsV1().DaemonSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return WorkloadDetail{}, err
		}
		yamlStr, err := marshalAppsYAML(obj.DeepCopy(), "DaemonSet")
		if err != nil {
			return WorkloadDetail{}, err
		}
		conds := make([]WorkloadCondition, 0, len(obj.Status.Conditions))
		for _, c := range obj.Status.Conditions {
			conds = append(conds, WorkloadCondition{Type: string(c.Type), Status: string(c.Status), Reason: c.Reason, Message: c.Message})
		}
		return WorkloadDetail{
			WorkloadSummary: daemonSetSummary(obj),
			Annotations:     copyStringMap(obj.Annotations),
			Containers:      extractWorkloadContainers(obj.Spec.Template.Spec),
			Conditions:      conds,
			YAML:            yamlStr,
		}, nil
	case WorkloadKindJobs:
		obj, err := client.BatchV1().Jobs(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return WorkloadDetail{}, err
		}
		yamlStr, err := marshalAppsYAML(obj.DeepCopy(), "Job")
		if err != nil {
			return WorkloadDetail{}, err
		}
		conds := make([]WorkloadCondition, 0, len(obj.Status.Conditions))
		for _, c := range obj.Status.Conditions {
			conds = append(conds, WorkloadCondition{Type: string(c.Type), Status: string(c.Status), Reason: c.Reason, Message: c.Message})
		}
		return WorkloadDetail{
			WorkloadSummary: jobSummary(obj),
			Annotations:     copyStringMap(obj.Annotations),
			Containers:      extractWorkloadContainers(obj.Spec.Template.Spec),
			Conditions:      conds,
			YAML:            yamlStr,
		}, nil
	case WorkloadKindCronJobs:
		obj, err := client.BatchV1().CronJobs(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return WorkloadDetail{}, err
		}
		yamlStr, err := marshalAppsYAML(obj.DeepCopy(), "CronJob")
		if err != nil {
			return WorkloadDetail{}, err
		}
		return WorkloadDetail{
			WorkloadSummary: cronJobSummary(obj),
			Annotations:     copyStringMap(obj.Annotations),
			Containers:      extractWorkloadContainers(obj.Spec.JobTemplate.Spec.Template.Spec),
			Conditions:      []WorkloadCondition{},
			YAML:            yamlStr,
		}, nil
	default:
		return WorkloadDetail{}, fmt.Errorf("%w: %q", ErrInvalidWorkloadKind, kind)
	}
}

// ScaleWorkload 通过 scale 子资源调整 Deployment 或 StatefulSet 的目标副本数。
func ScaleWorkload(ctx context.Context, client kubernetes.Interface, kind WorkloadKind, namespace, name string, replicas int32) (WorkloadSummary, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return WorkloadSummary{}, err
	}
	if replicas < 0 || replicas > 1000 {
		return WorkloadSummary{}, ErrInvalidReplicas
	}
	name = strings.TrimSpace(name)

	switch kind {
	case WorkloadKindDeployments:
		if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
			scale, err := client.AppsV1().Deployments(namespace).GetScale(ctx, name, metav1.GetOptions{})
			if err != nil {
				return err
			}
			scale.Spec.Replicas = replicas
			_, err = client.AppsV1().Deployments(namespace).UpdateScale(ctx, name, scale, metav1.UpdateOptions{})
			return err
		}); err != nil {
			return WorkloadSummary{}, err
		}
		updated, err := client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return WorkloadSummary{}, err
		}
		return deploymentSummary(updated), nil
	case WorkloadKindStatefulSets:
		if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
			scale, err := client.AppsV1().StatefulSets(namespace).GetScale(ctx, name, metav1.GetOptions{})
			if err != nil {
				return err
			}
			scale.Spec.Replicas = replicas
			_, err = client.AppsV1().StatefulSets(namespace).UpdateScale(ctx, name, scale, metav1.UpdateOptions{})
			return err
		}); err != nil {
			return WorkloadSummary{}, err
		}
		updated, err := client.AppsV1().StatefulSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return WorkloadSummary{}, err
		}
		return statefulSetSummary(updated), nil
	case WorkloadKindDaemonSets, WorkloadKindJobs, WorkloadKindCronJobs:
		return WorkloadSummary{}, ErrScaleUnsupported
	default:
		return WorkloadSummary{}, fmt.Errorf("%w: %q", ErrInvalidWorkloadKind, kind)
	}
}

// RestartWorkload 对齐 kubectl rollout restart 语义，更新 Pod 模板注解触发滚动重建。
func RestartWorkload(ctx context.Context, client kubernetes.Interface, kind WorkloadKind, namespace, name string) (WorkloadSummary, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return WorkloadSummary{}, err
	}
	name = strings.TrimSpace(name)
	payload, err := json.Marshal(map[string]any{
		"spec": map[string]any{
			"template": map[string]any{
				"metadata": map[string]any{
					"annotations": map[string]string{
						restartTimestampAnnotation: time.Now().UTC().Format(time.RFC3339),
					},
				},
			},
		},
	})
	if err != nil {
		return WorkloadSummary{}, err
	}

	switch kind {
	case WorkloadKindDeployments:
		existing, err := client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return WorkloadSummary{}, err
		}
		if existing.Spec.Paused {
			return WorkloadSummary{}, ErrRestartPausedDeployment
		}
		updated, err := client.AppsV1().Deployments(namespace).Patch(ctx, name, types.StrategicMergePatchType, payload, metav1.PatchOptions{})
		if err != nil {
			return WorkloadSummary{}, err
		}
		return deploymentSummary(updated), nil
	case WorkloadKindStatefulSets:
		updated, err := client.AppsV1().StatefulSets(namespace).Patch(ctx, name, types.StrategicMergePatchType, payload, metav1.PatchOptions{})
		if err != nil {
			return WorkloadSummary{}, err
		}
		return statefulSetSummary(updated), nil
	case WorkloadKindDaemonSets:
		updated, err := client.AppsV1().DaemonSets(namespace).Patch(ctx, name, types.StrategicMergePatchType, payload, metav1.PatchOptions{})
		if err != nil {
			return WorkloadSummary{}, err
		}
		return daemonSetSummary(updated), nil
	case WorkloadKindJobs, WorkloadKindCronJobs:
		return WorkloadSummary{}, ErrRestartUnsupported
	default:
		return WorkloadSummary{}, fmt.Errorf("%w: %q", ErrInvalidWorkloadKind, kind)
	}
}

// TriggerCronJob 对齐 kubectl create job --from=cronjob/<name> 与 KubeSphere「立即执行」语义，基于 CronJob 模板立即创建一次性 Job。
func TriggerCronJob(ctx context.Context, client kubernetes.Interface, namespace, name string) (WorkloadSummary, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return WorkloadSummary{}, err
	}
	name = strings.TrimSpace(name)
	cj, err := client.BatchV1().CronJobs(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return WorkloadSummary{}, err
	}

	const (
		manualSuffix          = "-manual-"
		k8sGeneratedSuffixLen = 5
	)
	baseMax := 63 - len(manualSuffix) - k8sGeneratedSuffixLen
	base := name
	if len(base) > baseMax {
		base = strings.TrimRight(base[:baseMax], "-")
	}
	generateName := base + manualSuffix

	anns := copyStringMap(cj.Spec.JobTemplate.Annotations)
	anns["cronjob.kubernetes.io/instantiate"] = "manual"

	blockOwnerDeletion := true
	controller := true
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: generateName,
			Namespace:    namespace,
			Labels:       copyStringMap(cj.Spec.JobTemplate.Labels),
			Annotations:  anns,
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion:         "batch/v1",
					Kind:               "CronJob",
					Name:               cj.Name,
					UID:                cj.UID,
					Controller:         &controller,
					BlockOwnerDeletion: &blockOwnerDeletion,
				},
			},
		},
		Spec: *cj.Spec.JobTemplate.Spec.DeepCopy(),
	}
	created, err := client.BatchV1().Jobs(namespace).Create(ctx, job, metav1.CreateOptions{})
	if err != nil {
		return WorkloadSummary{}, err
	}
	return jobSummary(created), nil
}

// SetWorkloadSuspended 暂停或恢复 CronJob / Job / Deployment 的调度或推进状态。
func SetWorkloadSuspended(ctx context.Context, client kubernetes.Interface, kind WorkloadKind, namespace, name string, suspended bool) (WorkloadSummary, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return WorkloadSummary{}, err
	}
	name = strings.TrimSpace(name)

	switch kind {
	case WorkloadKindCronJobs:
		payload, err := json.Marshal(map[string]any{
			"spec": map[string]any{"suspend": suspended},
		})
		if err != nil {
			return WorkloadSummary{}, err
		}
		updated, err := client.BatchV1().CronJobs(namespace).Patch(ctx, name, types.StrategicMergePatchType, payload, metav1.PatchOptions{})
		if err != nil {
			return WorkloadSummary{}, err
		}
		return cronJobSummary(updated), nil
	case WorkloadKindJobs:
		payload, err := json.Marshal(map[string]any{
			"spec": map[string]any{"suspend": suspended},
		})
		if err != nil {
			return WorkloadSummary{}, err
		}
		updated, err := client.BatchV1().Jobs(namespace).Patch(ctx, name, types.StrategicMergePatchType, payload, metav1.PatchOptions{})
		if err != nil {
			return WorkloadSummary{}, err
		}
		return jobSummary(updated), nil
	case WorkloadKindDeployments:
		payload, err := json.Marshal(map[string]any{
			"spec": map[string]any{"paused": suspended},
		})
		if err != nil {
			return WorkloadSummary{}, err
		}
		updated, err := client.AppsV1().Deployments(namespace).Patch(ctx, name, types.StrategicMergePatchType, payload, metav1.PatchOptions{})
		if err != nil {
			return WorkloadSummary{}, err
		}
		return deploymentSummary(updated), nil
	case WorkloadKindStatefulSets, WorkloadKindDaemonSets:
		return WorkloadSummary{}, ErrSuspendUnsupported
	default:
		return WorkloadSummary{}, fmt.Errorf("%w: %q", ErrInvalidWorkloadKind, kind)
	}
}

func deploymentSummary(d *appsv1.Deployment) WorkloadSummary {
	desired := int32(1)
	if d.Spec.Replicas != nil {
		desired = *d.Spec.Replicas
	}
	strategy := string(d.Spec.Strategy.Type)
	if strategy == "" {
		strategy = "RollingUpdate"
	}
	return WorkloadSummary{
		Kind:              WorkloadKindDeployments,
		Name:              d.Name,
		Namespace:         d.Namespace,
		Status:            computeDeploymentStatus(d, desired),
		DesiredReplicas:   desired,
		ReadyReplicas:     d.Status.ReadyReplicas,
		UpdatedReplicas:   d.Status.UpdatedReplicas,
		AvailableReplicas: d.Status.AvailableReplicas,
		Images:            extractImages(d.Spec.Template.Spec.Containers),
		Labels:            copyStringMap(d.Labels),
		Selector:          formatLabelSelector(d.Spec.Selector),
		Strategy:          strategy,
		Paused:            d.Spec.Paused,
		RestartedAt:       d.Spec.Template.Annotations[restartTimestampAnnotation],
		CreatedAt:         d.CreationTimestamp.Time,
	}
}

func statefulSetSummary(s *appsv1.StatefulSet) WorkloadSummary {
	desired := int32(1)
	if s.Spec.Replicas != nil {
		desired = *s.Spec.Replicas
	}
	strategy := string(s.Spec.UpdateStrategy.Type)
	if strategy == "" {
		strategy = "RollingUpdate"
	}
	return WorkloadSummary{
		Kind:              WorkloadKindStatefulSets,
		Name:              s.Name,
		Namespace:         s.Namespace,
		Status:            computeStatefulSetStatus(s, desired),
		DesiredReplicas:   desired,
		ReadyReplicas:     s.Status.ReadyReplicas,
		UpdatedReplicas:   s.Status.UpdatedReplicas,
		AvailableReplicas: s.Status.AvailableReplicas,
		Images:            extractImages(s.Spec.Template.Spec.Containers),
		Labels:            copyStringMap(s.Labels),
		Selector:          formatLabelSelector(s.Spec.Selector),
		Strategy:          strategy,
		ServiceName:       s.Spec.ServiceName,
		RestartedAt:       s.Spec.Template.Annotations[restartTimestampAnnotation],
		CreatedAt:         s.CreationTimestamp.Time,
	}
}

func daemonSetSummary(ds *appsv1.DaemonSet) WorkloadSummary {
	strategy := string(ds.Spec.UpdateStrategy.Type)
	if strategy == "" {
		strategy = "RollingUpdate"
	}
	return WorkloadSummary{
		Kind:              WorkloadKindDaemonSets,
		Name:              ds.Name,
		Namespace:         ds.Namespace,
		Status:            computeDaemonSetStatus(ds),
		DesiredReplicas:   ds.Status.DesiredNumberScheduled,
		ReadyReplicas:     ds.Status.NumberReady,
		UpdatedReplicas:   ds.Status.UpdatedNumberScheduled,
		AvailableReplicas: ds.Status.NumberAvailable,
		Images:            extractImages(ds.Spec.Template.Spec.Containers),
		Labels:            copyStringMap(ds.Labels),
		Selector:          formatLabelSelector(ds.Spec.Selector),
		Strategy:          strategy,
		RestartedAt:       ds.Spec.Template.Annotations[restartTimestampAnnotation],
		CreatedAt:         ds.CreationTimestamp.Time,
	}
}

func jobSummary(j *batchv1.Job) WorkloadSummary {
	desired := int32(1)
	if j.Spec.Completions != nil {
		desired = *j.Spec.Completions
	}
	selector := formatLabelSelector(j.Spec.Selector)
	if selector == "" {
		selector = "batch.kubernetes.io/job-name=" + j.Name
	}
	strategy := "NonIndexed"
	if j.Spec.CompletionMode != nil && *j.Spec.CompletionMode != "" {
		strategy = string(*j.Spec.CompletionMode)
	}
	var startTime, completionTime *time.Time
	if j.Status.StartTime != nil {
		t := j.Status.StartTime.Time
		startTime = &t
	}
	if j.Status.CompletionTime != nil {
		t := j.Status.CompletionTime.Time
		completionTime = &t
	}
	suspended := j.Spec.Suspend != nil && *j.Spec.Suspend
	return WorkloadSummary{
		Kind:            WorkloadKindJobs,
		Name:            j.Name,
		Namespace:       j.Namespace,
		Status:          computeJobStatus(j),
		DesiredReplicas: desired,
		ReadyReplicas:   j.Status.Succeeded,
		ActiveJobs:      j.Status.Active,
		Succeeded:       j.Status.Succeeded,
		Failed:          j.Status.Failed,
		Paused:          suspended,
		Images:          extractImages(j.Spec.Template.Spec.Containers),
		Labels:          copyStringMap(j.Labels),
		Selector:        selector,
		Strategy:        strategy,
		StartTime:       startTime,
		CompletionTime:  completionTime,
		CreatedAt:       j.CreationTimestamp.Time,
	}
}

func cronJobSummary(cj *batchv1.CronJob) WorkloadSummary {
	policy := string(cj.Spec.ConcurrencyPolicy)
	if policy == "" {
		policy = string(batchv1.AllowConcurrent)
	}
	var lastSchedule, lastSuccess *time.Time
	if cj.Status.LastScheduleTime != nil {
		t := cj.Status.LastScheduleTime.Time
		lastSchedule = &t
	}
	if cj.Status.LastSuccessfulTime != nil {
		t := cj.Status.LastSuccessfulTime.Time
		lastSuccess = &t
	}
	suspended := cj.Spec.Suspend != nil && *cj.Spec.Suspend
	return WorkloadSummary{
		Kind:               WorkloadKindCronJobs,
		Name:               cj.Name,
		Namespace:          cj.Namespace,
		Status:             computeCronJobStatus(cj),
		Images:             extractImages(cj.Spec.JobTemplate.Spec.Template.Spec.Containers),
		Labels:             copyStringMap(cj.Labels),
		Strategy:           policy,
		Schedule:           cj.Spec.Schedule,
		ConcurrencyPolicy:  policy,
		ActiveJobs:         int32(len(cj.Status.Active)),
		Paused:             suspended,
		LastScheduleTime:   lastSchedule,
		LastSuccessfulTime: lastSuccess,
		CreatedAt:          cj.CreationTimestamp.Time,
	}
}

func computeJobStatus(j *batchv1.Job) string {
	for _, cond := range j.Status.Conditions {
		if cond.Type == batchv1.JobComplete && cond.Status == corev1.ConditionTrue {
			return "Completed"
		}
		if cond.Type == batchv1.JobFailed && cond.Status == corev1.ConditionTrue {
			return "Failed"
		}
	}
	if j.Spec.Suspend != nil && *j.Spec.Suspend {
		return "Paused"
	}
	for _, cond := range j.Status.Conditions {
		if cond.Type == batchv1.JobSuspended && cond.Status == corev1.ConditionTrue {
			return "Paused"
		}
	}
	if j.Status.Active > 0 {
		return "Running"
	}
	return "Pending"
}

func computeCronJobStatus(cj *batchv1.CronJob) string {
	if cj.Spec.Suspend != nil && *cj.Spec.Suspend {
		return "Paused"
	}
	return "Running"
}

func computeDeploymentStatus(d *appsv1.Deployment, desired int32) string {
	if desired == 0 && d.Status.Replicas == 0 {
		return "Stopped"
	}
	if d.Spec.Paused {
		return "Paused"
	}
	if d.Status.ObservedGeneration >= d.Generation {
		for _, cond := range d.Status.Conditions {
			if cond.Type == appsv1.DeploymentReplicaFailure && cond.Status == corev1.ConditionTrue {
				return "Failed"
			}
			if cond.Type == appsv1.DeploymentProgressing && cond.Status == corev1.ConditionFalse {
				return "Failed"
			}
		}
		if d.Status.UpdatedReplicas == desired &&
			d.Status.ReadyReplicas == desired &&
			d.Status.AvailableReplicas == desired &&
			d.Status.UnavailableReplicas == 0 {
			return "Running"
		}
	}
	return "Updating"
}

func computeStatefulSetStatus(s *appsv1.StatefulSet, desired int32) string {
	if desired == 0 && s.Status.Replicas == 0 {
		return "Stopped"
	}
	if s.Status.ObservedGeneration >= s.Generation &&
		s.Status.Replicas == desired &&
		s.Status.ReadyReplicas == desired {
		if s.Spec.UpdateStrategy.Type == appsv1.OnDeleteStatefulSetStrategyType ||
			s.Status.UpdatedReplicas == desired ||
			(s.Status.CurrentRevision != "" && s.Status.CurrentRevision == s.Status.UpdateRevision) {
			return "Running"
		}
	}
	return "Updating"
}

func computeDaemonSetStatus(ds *appsv1.DaemonSet) string {
	if ds.Status.ObservedGeneration < ds.Generation {
		return "Updating"
	}
	desired := ds.Status.DesiredNumberScheduled
	if desired == 0 && ds.Status.CurrentNumberScheduled == 0 {
		return "Stopped"
	}
	if ds.Status.NumberReady == desired &&
		ds.Status.NumberUnavailable == 0 &&
		(ds.Status.UpdatedNumberScheduled == desired || ds.Spec.UpdateStrategy.Type == appsv1.OnDeleteDaemonSetStrategyType) {
		return "Running"
	}
	return "Updating"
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

func extractWorkloadContainers(podSpec corev1.PodSpec) []WorkloadContainerSpec {
	specs := make([]WorkloadContainerSpec, 0, len(podSpec.InitContainers)+len(podSpec.Containers))
	specs = append(specs, extractContainerSpecs(podSpec.InitContainers, true)...)
	specs = append(specs, extractContainerSpecs(podSpec.Containers, false)...)
	return specs
}

func extractContainerSpecs(containers []corev1.Container, isInit bool) []WorkloadContainerSpec {
	specs := make([]WorkloadContainerSpec, 0, len(containers))
	for _, c := range containers {
		ports := make([]string, 0, len(c.Ports))
		for _, p := range c.Ports {
			proto := string(p.Protocol)
			if proto == "" {
				proto = "TCP"
			}
			if p.Name != "" {
				ports = append(ports, fmt.Sprintf("%s:%d/%s", p.Name, p.ContainerPort, proto))
			} else {
				ports = append(ports, fmt.Sprintf("%d/%s", p.ContainerPort, proto))
			}
		}
		specs = append(specs, WorkloadContainerSpec{
			Name:          c.Name,
			Image:         c.Image,
			Ports:         ports,
			Init:          isInit,
			CPURequest:    quantityString(c.Resources.Requests, corev1.ResourceCPU),
			CPULimit:      quantityString(c.Resources.Limits, corev1.ResourceCPU),
			MemoryRequest: quantityString(c.Resources.Requests, corev1.ResourceMemory),
			MemoryLimit:   quantityString(c.Resources.Limits, corev1.ResourceMemory),
		})
	}
	return specs
}

func quantityString(list corev1.ResourceList, key corev1.ResourceName) string {
	if q, ok := list[key]; ok {
		return q.String()
	}
	return ""
}

func formatLabelSelector(sel *metav1.LabelSelector) string {
	if sel == nil {
		return ""
	}
	parsed, err := metav1.LabelSelectorAsSelector(sel)
	if err != nil || parsed.Empty() {
		return ""
	}
	if parsed == labels.Nothing() {
		return ""
	}
	return parsed.String()
}

func copyStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func marshalAppsYAML(obj interface {
	SetManagedFields([]metav1.ManagedFieldsEntry)
}, kind string) (string, error) {
	obj.SetManagedFields(nil)
	switch typed := obj.(type) {
	case *appsv1.Deployment:
		typed.TypeMeta = metav1.TypeMeta{APIVersion: "apps/v1", Kind: kind}
	case *appsv1.StatefulSet:
		typed.TypeMeta = metav1.TypeMeta{APIVersion: "apps/v1", Kind: kind}
	case *appsv1.DaemonSet:
		typed.TypeMeta = metav1.TypeMeta{APIVersion: "apps/v1", Kind: kind}
	case *batchv1.Job:
		typed.TypeMeta = metav1.TypeMeta{APIVersion: "batch/v1", Kind: kind}
	case *batchv1.CronJob:
		typed.TypeMeta = metav1.TypeMeta{APIVersion: "batch/v1", Kind: kind}
	}
	raw, err := yaml.Marshal(obj)
	if err != nil {
		return "", fmt.Errorf("marshal %s yaml: %w", kind, err)
	}
	return string(raw), nil
}
