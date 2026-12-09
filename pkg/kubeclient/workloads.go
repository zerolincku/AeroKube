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
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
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
	// WorkloadContainerSpec 描述工作负载模板中容器的核心配置摘要。
	WorkloadContainerSpec struct {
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
		Annotations map[string]string       `json:"annotations"`
		Containers  []WorkloadContainerSpec `json:"containers"`
		Conditions  []WorkloadCondition     `json:"conditions"`
		YAML        string                  `json:"yaml"`
	}
	// DeploymentRevision 描述 Deployment 关联的历史 ReplicaSet 版本摘要。
	DeploymentRevision struct {
		Revision    int64     `json:"revision"`
		ReplicaSet  string    `json:"replica_set"`
		Images      []string  `json:"images"`
		Replicas    int32     `json:"replicas"`
		Ready       int32     `json:"ready"`
		Current     bool      `json:"current"`
		ChangeCause string    `json:"change_cause,omitempty"`
		CreatedAt   time.Time `json:"created_at"`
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
		list  func(context.Context, kubernetes.Interface, string) ([]WorkloadSummary, error)
		listC func(context.Context, *ClusterCache, string) ([]WorkloadSummary, error)
		get   func(context.Context, kubernetes.Interface, string, string) (WorkloadDetail, error)
		patch func(context.Context, kubernetes.Interface, string, string, []byte) (WorkloadSummary, error)
		apply func(context.Context, kubernetes.Interface, string, string, string, func() (WorkloadDetail, error)) (WorkloadDetail, error)
		del   func(kubernetes.Interface, string) k8sDeleter
	}
	deploymentRSRevision struct {
		rs  *appsv1.ReplicaSet
		rev int64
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
				spec, conds := workloadDetailParts(o)
				return WorkloadDetail{summarizeWorkload(o), copyStringMap(o.GetAnnotations()), extractWorkloadContainers(spec), conds, y}, nil
			})
		},
		patch: func(ctx context.Context, c kubernetes.Interface, ns, name string, payload []byte) (WorkloadSummary, error) {
			u, err := clientOf(c, ns).Patch(ctx, name, types.StrategicMergePatchType, payload, metav1.PatchOptions{})
			return mapErr(u, err, sumT)
		},
		apply: func(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, fetch func() (WorkloadDetail, error)) (WorkloadDetail, error) {
			return applyTypedYAML[T, PT](ctx, ns, name, rawYAML, kind, true, clientOf(c, ns), nil, nil, fetch)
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
				return DeploymentRevision{e.rev, e.rs.Name, extractImages(e.rs.Spec.Template.Spec.Containers), e.rs.Status.Replicas, e.rs.Status.ReadyReplicas, curRev > 0 && e.rev == curRev, e.rs.Annotations[changeCauseAnnotation], e.rs.CreationTimestamp.Time}
			})
		})
	})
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

// ApplyWorkloadYAML 严格解析并更新指定工作负载的 YAML。
func ApplyWorkloadYAML(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name, rawYAML string) (WorkloadDetail, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return WorkloadDetail{}, err
	}
	if strings.TrimSpace(rawYAML) == "" {
		return WorkloadDetail{}, ErrInvalidYAMLPayload
	}
	ops, err := getWorkloadOps(kind)
	return flatMapErr(ops, err, func(o workloadOps) (WorkloadDetail, error) {
		return o.apply(ctx, c, ns, name, rawYAML, func() (WorkloadDetail, error) { return GetWorkload(ctx, c, kind, ns, name) })
	})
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
	if t == nil {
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
func extractWorkloadContainers(podSpec corev1.PodSpec) []WorkloadContainerSpec {
	specs := make([]WorkloadContainerSpec, 0, len(podSpec.InitContainers)+len(podSpec.Containers))
	for i, list := range [][]corev1.Container{podSpec.InitContainers, podSpec.Containers} {
		for _, c := range list {
			ports := mapSlice(c.Ports, func(p *corev1.ContainerPort) string {
				proto := cmp.Or(string(p.Protocol), "TCP")
				return cond(p.Name != "", fmt.Sprintf("%s:%d/%s", p.Name, p.ContainerPort, proto), fmt.Sprintf("%d/%s", p.ContainerPort, proto))
			})
			specs = append(specs, WorkloadContainerSpec{c.Name, c.Image, ports, i == 0, quantityString(c.Resources.Requests, corev1.ResourceCPU), quantityString(c.Resources.Limits, corev1.ResourceCPU), quantityString(c.Resources.Requests, corev1.ResourceMemory), quantityString(c.Resources.Limits, corev1.ResourceMemory)})
		}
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
