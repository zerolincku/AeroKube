package kubeclient

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/yaml"
)

const (
	deploymentRevisionAnnotation = "deployment.kubernetes.io/revision"
	changeCauseAnnotation        = "kubernetes.io/change-cause"
)

var (
	// ErrRevisionNotFound 表示未找到可供回滚的 ReplicaSet 历史版本。
	ErrRevisionNotFound = errors.New("target deployment revision not found")
	// ErrRollbackSameRevision 表示目标回滚版本已是当前生效版本。
	ErrRollbackSameRevision = errors.New("target revision is already the current active revision")
	// ErrInvalidYAMLPayload 表示提交的 YAML 格式非法或与目标资源名称/命名空间不匹配。
	ErrInvalidYAMLPayload = errors.New("invalid YAML payload or resource identity mismatch")
)

// DeploymentRevision 描述 Deployment 关联的历史 ReplicaSet 版本摘要。
type DeploymentRevision struct {
	Revision    int64     `json:"revision"`
	ReplicaSet  string    `json:"replica_set"`
	Images      []string  `json:"images"`
	Replicas    int32     `json:"replicas"`
	Ready       int32     `json:"ready"`
	Current     bool      `json:"current"`
	ChangeCause string    `json:"change_cause,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// DeletePod 删除指定命名空间下的 Pod（常用于重建异常 Pod）。
func DeletePod(ctx context.Context, client kubernetes.Interface, namespace, podName string) error {
	if err := ValidateNamespaceName(namespace); err != nil {
		return err
	}
	podName = strings.TrimSpace(podName)
	return client.CoreV1().Pods(namespace).Delete(ctx, podName, metav1.DeleteOptions{})
}

// ListDeploymentRevisions 按 K8s/KubeSphere 控制器所有权语义列出 Deployment 的 ReplicaSet 历史版本。
func ListDeploymentRevisions(ctx context.Context, client kubernetes.Interface, namespace, deploymentName string) ([]DeploymentRevision, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return nil, err
	}
	deploymentName = strings.TrimSpace(deploymentName)
	deploy, err := client.AppsV1().Deployments(namespace).Get(ctx, deploymentName, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}

	sel := metav1.FormatLabelSelector(deploy.Spec.Selector)
	if sel == "<none>" || sel == "<error>" {
		sel = ""
	}
	rsList, err := client.AppsV1().ReplicaSets(namespace).List(ctx, metav1.ListOptions{LabelSelector: sel})
	if err != nil {
		return nil, err
	}

	curRev, _ := strconv.ParseInt(deploy.Annotations[deploymentRevisionAnnotation], 10, 64)
	revisions := make([]DeploymentRevision, 0, len(rsList.Items))
	for i := range rsList.Items {
		rs := &rsList.Items[i]
		if !metav1.IsControlledBy(rs, deploy) {
			continue
		}
		rev, err := strconv.ParseInt(rs.Annotations[deploymentRevisionAnnotation], 10, 64)
		if err != nil || rev <= 0 {
			continue
		}
		revisions = append(revisions, DeploymentRevision{
			Revision:    rev,
			ReplicaSet:  rs.Name,
			Images:      extractImages(rs.Spec.Template.Spec.Containers),
			Replicas:    rs.Status.Replicas,
			Ready:       rs.Status.ReadyReplicas,
			Current:     curRev > 0 && rev == curRev,
			ChangeCause: rs.Annotations[changeCauseAnnotation],
			CreatedAt:   rs.CreationTimestamp.Time,
		})
	}
	slices.SortFunc(revisions, func(a, b DeploymentRevision) int {
		return cmp.Compare(b.Revision, a.Revision)
	})
	return revisions, nil
}

// RollbackDeployment 对齐 kubectl rollout undo 与 KubeSphere 一键回滚语义：
// 使用 RetryOnConflict 防止控制器并发更新导致 409 冲突；拒绝回滚到当前生效版本；
// 恢复目标历史 ReplicaSet 的 PodTemplate（剥离 pod-template-hash），当 revision <= 0 时默认回滚到上一版本。
func RollbackDeployment(ctx context.Context, client kubernetes.Interface, namespace, deploymentName string, targetRevision int64) (WorkloadSummary, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return WorkloadSummary{}, err
	}
	deploymentName = strings.TrimSpace(deploymentName)

	var saved *appsv1.Deployment
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		deploy, err := client.AppsV1().Deployments(namespace).Get(ctx, deploymentName, metav1.GetOptions{})
		if err != nil {
			return err
		}
		if deploy.Spec.Paused {
			return ErrRestartPausedDeployment
		}

		sel := metav1.FormatLabelSelector(deploy.Spec.Selector)
		if sel == "<none>" || sel == "<error>" {
			sel = ""
		}
		rsList, err := client.AppsV1().ReplicaSets(namespace).List(ctx, metav1.ListOptions{LabelSelector: sel})
		if err != nil {
			return err
		}

		curRev, _ := strconv.ParseInt(deploy.Annotations[deploymentRevisionAnnotation], 10, 64)
		if targetRevision > 0 && curRev > 0 && targetRevision == curRev {
			return ErrRollbackSameRevision
		}

		type rsCandidate struct {
			rs  *appsv1.ReplicaSet
			rev int64
		}
		var (
			chosenRS   *appsv1.ReplicaSet
			chosenRev  int64
			candidates []rsCandidate
		)
		for i := range rsList.Items {
			rs := &rsList.Items[i]
			if !metav1.IsControlledBy(rs, deploy) {
				continue
			}
			rev, parseErr := strconv.ParseInt(rs.Annotations[deploymentRevisionAnnotation], 10, 64)
			if parseErr != nil || rev <= 0 {
				continue
			}
			if targetRevision > 0 {
				if rev == targetRevision {
					chosenRS = rs
					chosenRev = rev
					break
				}
			} else if curRev > 0 {
				if rev < curRev && rev > chosenRev {
					chosenRS = rs
					chosenRev = rev
				}
			} else {
				candidates = append(candidates, rsCandidate{rs: rs, rev: rev})
			}
		}
		if chosenRS == nil && targetRevision <= 0 && curRev == 0 && len(candidates) >= 2 {
			slices.SortFunc(candidates, func(a, b rsCandidate) int {
				return cmp.Compare(b.rev, a.rev)
			})
			chosenRS = candidates[1].rs
			chosenRev = candidates[1].rev
		}
		if chosenRS == nil {
			return ErrRevisionNotFound
		}

		updated := deploy.DeepCopy()
		tpl := chosenRS.Spec.Template.DeepCopy()
		delete(tpl.Labels, appsv1.DefaultDeploymentUniqueLabelKey)
		updated.Spec.Template = *tpl
		if updated.Annotations == nil {
			updated.Annotations = make(map[string]string)
		}
		if cause := strings.TrimSpace(chosenRS.Annotations[changeCauseAnnotation]); cause != "" {
			updated.Annotations[changeCauseAnnotation] = fmt.Sprintf("rollback to revision %d (%s)", chosenRev, cause)
		} else {
			updated.Annotations[changeCauseAnnotation] = fmt.Sprintf("rollback to revision %d", chosenRev)
		}

		res, err := client.AppsV1().Deployments(namespace).Update(ctx, updated, metav1.UpdateOptions{})
		if err != nil {
			return err
		}
		saved = res
		return nil
	})
	if err != nil {
		return WorkloadSummary{}, err
	}
	return deploymentSummary(saved), nil
}

// ApplyWorkloadYAML 严格解析并更新指定工作负载的 YAML：
// 1. 使用 yaml.UnmarshalStrict 拦截拼写错误与未知字段，避免静默丢弃；
// 2. 强校验 Kind、metadata.name 与 metadata.namespace 一致性，防止跨资源/跨类型误覆盖；
// 3. 保留前端提交的 resourceVersion 以支持乐观锁并发冲突检测。
func ApplyWorkloadYAML(ctx context.Context, client kubernetes.Interface, kind WorkloadKind, namespace, name, rawYAML string) (WorkloadDetail, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return WorkloadDetail{}, err
	}
	name = strings.TrimSpace(name)
	rawYAML = strings.TrimSpace(rawYAML)
	if rawYAML == "" {
		return WorkloadDetail{}, ErrInvalidYAMLPayload
	}

	switch kind {
	case WorkloadKindDeployments:
		var obj appsv1.Deployment
		if err := yaml.UnmarshalStrict([]byte(rawYAML), &obj); err != nil {
			return WorkloadDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
		}
		if err := verifyTargetIdentity(obj.Kind, "Deployment", obj.Name, obj.Namespace, name, namespace); err != nil {
			return WorkloadDetail{}, err
		}
		obj.Namespace = namespace
		obj.ManagedFields = nil
		if obj.ResourceVersion == "" {
			cur, err := client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				return WorkloadDetail{}, err
			}
			obj.ResourceVersion = cur.ResourceVersion
		}
		if _, err := client.AppsV1().Deployments(namespace).Update(ctx, &obj, metav1.UpdateOptions{}); err != nil {
			return WorkloadDetail{}, err
		}
		return GetWorkload(ctx, client, kind, namespace, name)
	case WorkloadKindStatefulSets:
		var obj appsv1.StatefulSet
		if err := yaml.UnmarshalStrict([]byte(rawYAML), &obj); err != nil {
			return WorkloadDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
		}
		if err := verifyTargetIdentity(obj.Kind, "StatefulSet", obj.Name, obj.Namespace, name, namespace); err != nil {
			return WorkloadDetail{}, err
		}
		obj.Namespace = namespace
		obj.ManagedFields = nil
		if obj.ResourceVersion == "" {
			cur, err := client.AppsV1().StatefulSets(namespace).Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				return WorkloadDetail{}, err
			}
			obj.ResourceVersion = cur.ResourceVersion
		}
		if _, err := client.AppsV1().StatefulSets(namespace).Update(ctx, &obj, metav1.UpdateOptions{}); err != nil {
			return WorkloadDetail{}, err
		}
		return GetWorkload(ctx, client, kind, namespace, name)
	case WorkloadKindDaemonSets:
		var obj appsv1.DaemonSet
		if err := yaml.UnmarshalStrict([]byte(rawYAML), &obj); err != nil {
			return WorkloadDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
		}
		if err := verifyTargetIdentity(obj.Kind, "DaemonSet", obj.Name, obj.Namespace, name, namespace); err != nil {
			return WorkloadDetail{}, err
		}
		obj.Namespace = namespace
		obj.ManagedFields = nil
		if obj.ResourceVersion == "" {
			cur, err := client.AppsV1().DaemonSets(namespace).Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				return WorkloadDetail{}, err
			}
			obj.ResourceVersion = cur.ResourceVersion
		}
		if _, err := client.AppsV1().DaemonSets(namespace).Update(ctx, &obj, metav1.UpdateOptions{}); err != nil {
			return WorkloadDetail{}, err
		}
		return GetWorkload(ctx, client, kind, namespace, name)
	case WorkloadKindCronJobs:
		var obj batchv1.CronJob
		if err := yaml.UnmarshalStrict([]byte(rawYAML), &obj); err != nil {
			return WorkloadDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
		}
		if err := verifyTargetIdentity(obj.Kind, "CronJob", obj.Name, obj.Namespace, name, namespace); err != nil {
			return WorkloadDetail{}, err
		}
		obj.Namespace = namespace
		obj.ManagedFields = nil
		if obj.ResourceVersion == "" {
			cur, err := client.BatchV1().CronJobs(namespace).Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				return WorkloadDetail{}, err
			}
			obj.ResourceVersion = cur.ResourceVersion
		}
		if _, err := client.BatchV1().CronJobs(namespace).Update(ctx, &obj, metav1.UpdateOptions{}); err != nil {
			return WorkloadDetail{}, err
		}
		return GetWorkload(ctx, client, kind, namespace, name)
	case WorkloadKindJobs:
		var obj batchv1.Job
		if err := yaml.UnmarshalStrict([]byte(rawYAML), &obj); err != nil {
			return WorkloadDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
		}
		if err := verifyTargetIdentity(obj.Kind, "Job", obj.Name, obj.Namespace, name, namespace); err != nil {
			return WorkloadDetail{}, err
		}
		obj.Namespace = namespace
		obj.ManagedFields = nil
		if obj.ResourceVersion == "" {
			cur, err := client.BatchV1().Jobs(namespace).Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				return WorkloadDetail{}, err
			}
			obj.ResourceVersion = cur.ResourceVersion
		}
		if _, err := client.BatchV1().Jobs(namespace).Update(ctx, &obj, metav1.UpdateOptions{}); err != nil {
			return WorkloadDetail{}, err
		}
		return GetWorkload(ctx, client, kind, namespace, name)
	default:
		return WorkloadDetail{}, fmt.Errorf("%w: %q", ErrInvalidWorkloadKind, kind)
	}
}

func verifyTargetIdentity(objKind, expectedKind, objName, objNamespace, expectedName, expectedNamespace string) error {
	if objKind != "" && !strings.EqualFold(objKind, expectedKind) {
		return fmt.Errorf("%w: kind=%q does not match expected %q", ErrInvalidYAMLPayload, objKind, expectedKind)
	}
	if objName != expectedName {
		return fmt.Errorf("%w: metadata.name=%q does not match target %q", ErrInvalidYAMLPayload, objName, expectedName)
	}
	if objNamespace != "" && objNamespace != expectedNamespace {
		return fmt.Errorf("%w: metadata.namespace=%q does not match target %q", ErrInvalidYAMLPayload, objNamespace, expectedNamespace)
	}
	return nil
}
