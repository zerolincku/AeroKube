package kubeclient

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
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

	// drainPDBRetryInterval / drainPollInterval 作为包内可调变量便于单元测试加速。
	drainPDBRetryInterval = 5 * time.Second
	drainPollInterval     = 500 * time.Millisecond
)

const maxConcurrentEvictions = 8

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

// DrainNode 先将节点设为不可调度（Cordon），再重列 Pod 完成安全预检（预检不通过时自动回滚 Uncordon），
// 随后通过 Kubernetes Eviction API 并发安全驱逐可迁移 Pod（遇 PDB 429 持续重试直至超时），
// 最后轮询等待所有被驱逐与终止中的 Pod 彻底消失后返回。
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

	// 1. 先检查节点原调度状态并立即执行 Cordon，消除「列 Pod -> Cordon」窗口期内新 Pod 调度上来的竞态
	nodeObj, err := client.CoreV1().Nodes().Get(drainCtx, nodeName, metav1.GetOptions{})
	if err != nil {
		return DrainNodeResult{}, err
	}
	wasUnschedulable := nodeObj.Spec.Unschedulable
	if !wasUnschedulable {
		if _, err := SetNodeUnschedulable(drainCtx, client, nodeName, true); err != nil {
			return DrainNodeResult{}, err
		}
	}
	rollbackCordon := func() {
		if !wasUnschedulable {
			rbCtx, rbCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer rbCancel()
			_, _ = SetNodeUnschedulable(rbCtx, client, nodeName, false)
		}
	}

	// 2. Cordon 生效后再拉取节点上全部 Pod 并完成安全预检（若被预检策略拦截且原本可调度，则回滚 Uncordon）
	podList, err := client.CoreV1().Pods(metav1.NamespaceAll).List(drainCtx, metav1.ListOptions{
		FieldSelector: "spec.nodeName=" + nodeName,
	})
	if err != nil {
		rollbackCordon()
		return DrainNodeResult{}, err
	}

	var (
		toEvict            []corev1.Pod
		alreadyTerminating []corev1.Pod
		skipped            = make([]string, 0)
		daemonSetBlock     []string
		unmanagedBlock     []string
		emptyDirBlock      []string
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
		// 已处于 Terminating 状态的 Pod 不重复发起 Evict，直接纳入后续终止等待集合
		if pod.DeletionTimestamp != nil {
			alreadyTerminating = append(alreadyTerminating, pod)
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
		rollbackCordon()
		return DrainNodeResult{Node: nodeName, Cordoned: wasUnschedulable},
			fmt.Errorf("%w: DaemonSet-managed pods found (%s); enable ignore_daemonsets to skip them", ErrDrainBlocked, strings.Join(daemonSetBlock, ", "))
	}
	if len(unmanagedBlock) > 0 {
		rollbackCordon()
		return DrainNodeResult{Node: nodeName, Cordoned: wasUnschedulable},
			fmt.Errorf("%w: standalone pods without controller found (%s); enable force to evict", ErrDrainBlocked, strings.Join(unmanagedBlock, ", "))
	}
	if len(emptyDirBlock) > 0 {
		rollbackCordon()
		return DrainNodeResult{Node: nodeName, Cordoned: wasUnschedulable},
			fmt.Errorf("%w: pods using emptyDir local storage found (%s); enable delete_emptydir_data to proceed", ErrDrainBlocked, strings.Join(emptyDirBlock, ", "))
	}

	var delOpts *metav1.DeleteOptions
	if opts.GracePeriodSeconds != nil && *opts.GracePeriodSeconds >= 0 {
		gp := *opts.GracePeriodSeconds
		delOpts = &metav1.DeleteOptions{GracePeriodSeconds: &gp}
	}

	// 3. 并发执行 Eviction（受限并发池），遇到 PDB 429 持续退避重试直至 drainCtx 超时
	var (
		mu       sync.Mutex
		evicted  = make([]string, 0, len(toEvict)+len(alreadyTerminating))
		failed   = make([]DrainPodFailure, 0)
		waitPods = append(make([]corev1.Pod, 0, len(toEvict)+len(alreadyTerminating)), alreadyTerminating...)
		sem      = make(chan struct{}, maxConcurrentEvictions)
		wg       sync.WaitGroup
	)

	for _, pod := range toEvict {
		wg.Add(1)
		go func(p corev1.Pod) {
			defer wg.Done()

			ref := p.Namespace + "/" + p.Name
			eviction := &policyv1.Eviction{
				ObjectMeta: metav1.ObjectMeta{
					Name:      p.Name,
					Namespace: p.Namespace,
				},
				DeleteOptions: delOpts,
			}

			var evictErr error
			for {
				select {
				case sem <- struct{}{}:
				case <-drainCtx.Done():
					if evictErr == nil {
						evictErr = drainCtx.Err()
					}
					goto doneEvict
				}

				evictErr = client.PolicyV1().Evictions(p.Namespace).Evict(drainCtx, eviction)
				<-sem

				if evictErr == nil || apierrors.IsNotFound(evictErr) || !apierrors.IsTooManyRequests(evictErr) {
					break
				}
				// PDB 429 受阻时已释放并发信号量，等待后重试直至成功或 drainCtx 到期
				timer := time.NewTimer(drainPDBRetryInterval)
				select {
				case <-drainCtx.Done():
					timer.Stop()
					goto doneEvict
				case <-timer.C:
				}
			}

		doneEvict:
			mu.Lock()
			defer mu.Unlock()
			if apierrors.IsNotFound(evictErr) {
				evicted = append(evicted, ref)
				return
			}
			if evictErr == nil {
				waitPods = append(waitPods, p)
				return
			}
			reason := evictErr.Error()
			if errors.Is(evictErr, context.DeadlineExceeded) || errors.Is(evictErr, context.Canceled) {
				reason = "drain timeout exceeded"
			} else if apierrors.IsTooManyRequests(evictErr) {
				reason = "blocked by PodDisruptionBudget (PDB): " + reason
			}
			failed = append(failed, DrainPodFailure{
				Namespace: p.Namespace,
				Name:      p.Name,
				Reason:    reason,
			})
		}(pod)
	}
	wg.Wait()

	// 4. 轮询等待所有已接受驱逐（以及原本正在 Terminating）的 Pod 彻底终止消失（404 或 UID 变更）
	if len(waitPods) > 0 {
		pending := make(map[string]corev1.Pod, len(waitPods))
		for _, p := range waitPods {
			pending[p.Namespace+"/"+p.Name] = p
		}

		checkPending := func() {
			curList, listErr := client.CoreV1().Pods(metav1.NamespaceAll).List(drainCtx, metav1.ListOptions{
				FieldSelector: "spec.nodeName=" + nodeName,
			})
			if listErr != nil {
				return
			}
			livePods := make(map[string]*corev1.Pod, len(curList.Items))
			for i := range curList.Items {
				cur := &curList.Items[i]
				// fake clientset 在测试中可能不处理 FieldSelector，这里做一次二次校验确保准确性
				if cur.Spec.NodeName != nodeName {
					continue
				}
				livePods[cur.Namespace+"/"+cur.Name] = cur
			}
			for ref, p := range pending {
				cur, exists := livePods[ref]
				if !exists {
					evicted = append(evicted, ref)
					delete(pending, ref)
					continue
				}
				if (p.UID != "" && cur.UID != p.UID) ||
					cur.Status.Phase == corev1.PodSucceeded ||
					cur.Status.Phase == corev1.PodFailed {
					evicted = append(evicted, ref)
					delete(pending, ref)
				}
			}
		}

		checkPending()
		if len(pending) > 0 {
			ticker := time.NewTicker(drainPollInterval)
			defer ticker.Stop()
		waitLoop:
			for len(pending) > 0 {
				select {
				case <-drainCtx.Done():
					break waitLoop
				case <-ticker.C:
					checkPending()
				}
			}
		}

		for _, p := range pending {
			failed = append(failed, DrainPodFailure{
				Namespace: p.Namespace,
				Name:      p.Name,
				Reason:    "timed out waiting for pod to terminate after eviction",
			})
		}
	}

	slices.Sort(evicted)
	slices.Sort(skipped)
	slices.SortFunc(failed, func(a, b DrainPodFailure) int {
		if a.Namespace != b.Namespace {
			return strings.Compare(a.Namespace, b.Namespace)
		}
		return strings.Compare(a.Name, b.Name)
	})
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
		seenIdx := make(map[string]int, len(*taints))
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
			// 保护 Kubernetes 控制器管理的系统污点，禁止用户覆盖或伪造 node.kubernetes.io/ 污点
			if strings.HasPrefix(key, "node.kubernetes.io/") {
				continue
			}
			dedupKey := key + "|" + string(eff)
			taintObj := corev1.Taint{
				Key:    key,
				Value:  val,
				Effect: eff,
			}
			if idx, exists := seenIdx[dedupKey]; exists {
				k8sTaints[idx] = taintObj
				continue
			}
			seenIdx[dedupKey] = len(k8sTaints)
			k8sTaints = append(k8sTaints, taintObj)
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
			// 忽略用户提交的受保护系统标签，防止覆盖或伪造节点拓扑/角色标签
			for k, v := range *labelsMap {
				k = strings.TrimSpace(k)
				if k == "" || isProtectedNodeLabel(k) {
					continue
				}
				clean[k] = strings.TrimSpace(v)
			}
			// 保留节点原有的 Kubernetes 系统与拓扑标签
			for k, v := range node.Labels {
				if isProtectedNodeLabel(k) {
					clean[k] = v
				}
			}
			updated.Labels = clean
		}
		if taints != nil {
			// 保留节点原有受保护系统污点（node.kubernetes.io/），并追加去重后的用户污点
			mergedTaints := make([]corev1.Taint, 0, len(k8sTaints)+len(node.Spec.Taints))
			mergedTaints = append(mergedTaints, k8sTaints...)
			seenSystem := make(map[string]struct{})
			for _, existing := range node.Spec.Taints {
				if strings.HasPrefix(existing.Key, "node.kubernetes.io/") {
					dedupKey := existing.Key + "|" + string(existing.Effect)
					if _, exists := seenSystem[dedupKey]; !exists {
						seenSystem[dedupKey] = struct{}{}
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
