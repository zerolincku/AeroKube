package kubeclient

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
)

var (
	// ErrDrainBlocked 表示节点上存在不满足驱逐安全条件的 Pod（如未忽略 DaemonSet、存在 emptyDir 或无控制器托管 Pod）。
	ErrDrainBlocked = errors.New("node drain blocked by pod safety policy")
	// ErrInvalidNodeTaint 表示节点污点配置不合法。
	ErrInvalidNodeTaint = errors.New("invalid node taint")
)

// DrainNodeOptions 定义节点安全驱逐选项（对齐 kubectl drain / KubeSphere 排空语义）。
type DrainNodeOptions struct {
	IgnoreDaemonSets   bool
	DeleteEmptyDirData bool
	Force              bool
	GracePeriodSeconds *int64
	TimeoutSeconds     int
}

// DrainPodFailure 记录单 Pod 驱逐失败原因（例如受 PDB 保护返回 429）。
type DrainPodFailure struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Reason    string `json:"reason"`
}

// DrainNodeResult 汇总节点排空结果。
type DrainNodeResult struct {
	Node        string            `json:"node"`
	Cordoned    bool              `json:"cordoned"`
	EvictedPods []string          `json:"evicted_pods"`
	SkippedPods []string          `json:"skipped_pods"`
	FailedPods  []DrainPodFailure `json:"failed_pods"`
}

// DrainNode 先将节点设为不可调度（Cordon），再通过 Kubernetes Eviction API 逐一安全驱逐可迁移 Pod（尊重 PDB）。
func DrainNode(ctx context.Context, client kubernetes.Interface, nodeName string, opts DrainNodeOptions) (DrainNodeResult, error) {
	nodeName = strings.TrimSpace(nodeName)
	if nodeName == "" {
		return DrainNodeResult{}, errors.New("node name is required")
	}

	timeout := time.Duration(opts.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	} else if timeout > 300*time.Second {
		timeout = 300 * time.Second
	}
	drainCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// 1. 先拉取调度在该节点上的全部 Pod 并完成安全预检（预检拦截时不应误封锁生产节点）
	podList, err := client.CoreV1().Pods(metav1.NamespaceAll).List(drainCtx, metav1.ListOptions{
		FieldSelector: "spec.nodeName=" + nodeName,
	})
	if err != nil {
		return DrainNodeResult{}, err
	}

	var (
		toEvict        []corev1.Pod
		skipped        = make([]string, 0)
		daemonSetBlock []string
		unmanagedBlock []string
		emptyDirBlock  []string
	)

	for _, pod := range podList.Items {
		// fake clientset 在测试中可能不处理 FieldSelector，这里做一次二次校验确保准确性
		if pod.Spec.NodeName != nodeName {
			continue
		}
		ref := pod.Namespace + "/" + pod.Name
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			skipped = append(skipped, ref+" (terminated)")
			continue
		}
		if pod.Annotations[corev1.MirrorPodAnnotationKey] != "" {
			skipped = append(skipped, ref+" (mirror)")
			continue
		}

		owner := metav1.GetControllerOf(&pod)
		if owner != nil && owner.Kind == "DaemonSet" {
			if opts.IgnoreDaemonSets {
				skipped = append(skipped, ref+" (DaemonSet)")
				continue
			}
			daemonSetBlock = append(daemonSetBlock, ref)
			continue
		}
		if owner == nil && !opts.Force {
			unmanagedBlock = append(unmanagedBlock, ref)
			continue
		}
		if hasEmptyDirVolume(&pod) && !opts.DeleteEmptyDirData {
			emptyDirBlock = append(emptyDirBlock, ref)
			continue
		}
		toEvict = append(toEvict, pod)
	}

	if len(daemonSetBlock) > 0 {
		return DrainNodeResult{Node: nodeName, Cordoned: false},
			fmt.Errorf("%w: DaemonSet-managed pods found (%s); enable ignore_daemonsets to skip them", ErrDrainBlocked, strings.Join(daemonSetBlock, ", "))
	}
	if len(unmanagedBlock) > 0 {
		return DrainNodeResult{Node: nodeName, Cordoned: false},
			fmt.Errorf("%w: standalone pods without controller found (%s); enable force to evict", ErrDrainBlocked, strings.Join(unmanagedBlock, ", "))
	}
	if len(emptyDirBlock) > 0 {
		return DrainNodeResult{Node: nodeName, Cordoned: false},
			fmt.Errorf("%w: pods using emptyDir local storage found (%s); enable delete_emptydir_data to proceed", ErrDrainBlocked, strings.Join(emptyDirBlock, ", "))
	}

	// 2. 预检通过后执行 Cordon，防止驱逐过程中继续调度新 Pod
	if _, err := SetNodeUnschedulable(drainCtx, client, nodeName, true); err != nil {
		return DrainNodeResult{}, err
	}

	evicted := make([]string, 0, len(toEvict))
	failed := make([]DrainPodFailure, 0)

	var delOpts *metav1.DeleteOptions
	if opts.GracePeriodSeconds != nil && *opts.GracePeriodSeconds >= 0 {
		gp := *opts.GracePeriodSeconds
		delOpts = &metav1.DeleteOptions{GracePeriodSeconds: &gp}
	}

	for _, pod := range toEvict {
		ref := pod.Namespace + "/" + pod.Name
		if drainCtx.Err() != nil {
			failed = append(failed, DrainPodFailure{
				Namespace: pod.Namespace,
				Name:      pod.Name,
				Reason:    "drain timeout exceeded",
			})
			continue
		}
		eviction := &policyv1.Eviction{
			ObjectMeta: metav1.ObjectMeta{
				Name:      pod.Name,
				Namespace: pod.Namespace,
			},
			DeleteOptions: delOpts,
		}
		var evictErr error
		for attempt := 0; attempt < 4; attempt++ {
			evictErr = client.PolicyV1().Evictions(pod.Namespace).Evict(drainCtx, eviction)
			if evictErr == nil || apierrors.IsNotFound(evictErr) || !apierrors.IsTooManyRequests(evictErr) {
				break
			}
			// PDB 429 临时受阻时按退避重试（对齐 kubectl drain 行为）
			backoff := time.Duration(attempt+1) * time.Second
			timer := time.NewTimer(backoff)
			select {
			case <-drainCtx.Done():
				timer.Stop()
				evictErr = drainCtx.Err()
			case <-timer.C:
			}
			if drainCtx.Err() != nil {
				break
			}
		}
		if evictErr == nil || apierrors.IsNotFound(evictErr) {
			evicted = append(evicted, ref)
			continue
		}
		reason := evictErr.Error()
		if apierrors.IsTooManyRequests(evictErr) {
			reason = "blocked by PodDisruptionBudget (PDB): " + reason
		}
		failed = append(failed, DrainPodFailure{
			Namespace: pod.Namespace,
			Name:      pod.Name,
			Reason:    reason,
		})
	}

	slices.Sort(evicted)
	slices.Sort(skipped)
	return DrainNodeResult{
		Node:        nodeName,
		Cordoned:    true,
		EvictedPods: evicted,
		SkippedPods: skipped,
		FailedPods:  failed,
	}, nil
}

func hasEmptyDirVolume(pod *corev1.Pod) bool {
	for _, v := range pod.Spec.Volumes {
		if v.EmptyDir != nil {
			return true
		}
	}
	return false
}

func isProtectedNodeLabel(key string) bool {
	return strings.HasPrefix(key, "kubernetes.io/") ||
		strings.HasPrefix(key, "beta.kubernetes.io/") ||
		strings.HasPrefix(key, "topology.kubernetes.io/") ||
		strings.HasPrefix(key, "node-role.kubernetes.io/") ||
		strings.HasPrefix(key, "node.kubernetes.io/")
}

// UpdateNodeMetadata 更新节点的 Labels 与 Taints（使用 RetryOnConflict 避免与 kubelet 心跳冲突）。
func UpdateNodeMetadata(ctx context.Context, client kubernetes.Interface, nodeName string, labelsMap *map[string]string, taints *[]NodeTaint) (NodeSummary, error) {
	nodeName = strings.TrimSpace(nodeName)
	if nodeName == "" {
		return NodeSummary{}, errors.New("node name is required")
	}

	var k8sTaints []corev1.Taint
	if taints != nil {
		k8sTaints = make([]corev1.Taint, 0, len(*taints))
		for _, t := range *taints {
			key := strings.TrimSpace(t.Key)
			val := strings.TrimSpace(t.Value)
			eff := corev1.TaintEffect(strings.TrimSpace(t.Effect))
			if key == "" {
				return NodeSummary{}, fmt.Errorf("%w: taint key cannot be empty", ErrInvalidNodeTaint)
			}
			switch eff {
			case corev1.TaintEffectNoSchedule, corev1.TaintEffectPreferNoSchedule, corev1.TaintEffectNoExecute:
			default:
				return NodeSummary{}, fmt.Errorf("%w: unsupported taint effect %q", ErrInvalidNodeTaint, t.Effect)
			}
			k8sTaints = append(k8sTaints, corev1.Taint{
				Key:    key,
				Value:  val,
				Effect: eff,
			})
		}
	}

	var saved *corev1.Node
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		node, err := client.CoreV1().Nodes().Get(ctx, nodeName, metav1.GetOptions{})
		if err != nil {
			return err
		}
		updated := node.DeepCopy()
		if labelsMap != nil {
			clean := make(map[string]string, len(*labelsMap)+len(node.Labels))
			// 保护 Kubernetes 系统与拓扑标签，防止前端仅提交自定义标签时误清空节点调度元信息
			for k, v := range node.Labels {
				if isProtectedNodeLabel(k) {
					clean[k] = v
				}
			}
			for k, v := range *labelsMap {
				k = strings.TrimSpace(k)
				if k == "" {
					continue
				}
				clean[k] = strings.TrimSpace(v)
			}
			updated.Labels = clean
		}
		if taints != nil {
			// 保护 Kubernetes 控制器管理的系统污点（如 node.kubernetes.io/unschedulable / not-ready）
			mergedTaints := make([]corev1.Taint, 0, len(k8sTaints)+len(node.Spec.Taints))
			submittedKeys := make(map[string]struct{}, len(k8sTaints))
			for _, t := range k8sTaints {
				submittedKeys[t.Key+"|"+string(t.Effect)] = struct{}{}
				mergedTaints = append(mergedTaints, t)
			}
			for _, existing := range node.Spec.Taints {
				if strings.HasPrefix(existing.Key, "node.kubernetes.io/") {
					if _, exists := submittedKeys[existing.Key+"|"+string(existing.Effect)]; !exists {
						mergedTaints = append(mergedTaints, existing)
					}
				}
			}
			updated.Spec.Taints = mergedTaints
		}
		res, err := client.CoreV1().Nodes().Update(ctx, updated, metav1.UpdateOptions{})
		if err != nil {
			return err
		}
		saved = res
		return nil
	})
	if err != nil {
		return NodeSummary{}, err
	}
	summaries := buildNodeSummaries([]*corev1.Node{saved}, nil)
	return summaries[0], nil
}
