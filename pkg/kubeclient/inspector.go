package kubeclient

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
)

// ClusterSnapshot 表示目标 Kubernetes 集群的健康状态与资源容量水位快照。
type ClusterSnapshot struct {
	APIServerURL           string
	ClusterUID             string
	KubernetesVersion      string
	Status                 string
	StatusMessage          string
	NodeCount              int32
	NodeReadyCount         int32
	NamespaceCount         int32
	PodCount               int32
	CPUCapacityMilli       int64
	CPUAllocatableMilli    int64
	CPURequestedMilli      int64
	MemoryCapacityBytes    int64
	MemoryAllocatableBytes int64
	MemoryRequestedBytes   int64
	APILatencyMs           int32
}

// NodeTaint 描述节点上的污点配置。
type NodeTaint struct {
	Key    string `json:"key"`
	Value  string `json:"value,omitempty"`
	Effect string `json:"effect"`
}

// NodeSummary 表示集群节点的运行概览信息。
type NodeSummary struct {
	Name                   string            `json:"name"`
	Roles                  []string          `json:"roles"`
	Status                 string            `json:"status"`
	Unschedulable          bool              `json:"unschedulable"`
	Taints                 []NodeTaint       `json:"taints"`
	InternalIP             string            `json:"internal_ip"`
	KubeletVersion         string            `json:"kubelet_version"`
	ContainerRuntime       string            `json:"container_runtime"`
	OSImage                string            `json:"os_image"`
	KernelVersion          string            `json:"kernel_version"`
	Architecture           string            `json:"architecture"`
	PodCount               int32             `json:"pod_count"`
	PodCapacity            int64             `json:"pod_capacity"`
	CPUCapacityMilli       int64             `json:"cpu_capacity_milli"`
	CPUAllocatableMilli    int64             `json:"cpu_allocatable_milli"`
	CPURequestedMilli      int64             `json:"cpu_requested_milli"`
	MemoryCapacityBytes    int64             `json:"memory_capacity_bytes"`
	MemoryAllocatableBytes int64             `json:"memory_allocatable_bytes"`
	MemoryRequestedBytes   int64             `json:"memory_requested_bytes"`
	Labels                 map[string]string `json:"labels"`
	CreatedAt              time.Time         `json:"created_at"`
}

// InspectCluster 探测集群版本、UID、节点健康度与 Pod 资源分配水位。
func InspectCluster(ctx context.Context, client kubernetes.Interface, apiServerURL string) (ClusterSnapshot, error) {
	start := time.Now()
	verInfo, err := client.Discovery().ServerVersion()
	latencyMs := int32(max(time.Since(start).Milliseconds(), 1))
	if err != nil {
		return ClusterSnapshot{
			APIServerURL:  apiServerURL,
			Status:        "unreachable",
			StatusMessage: err.Error(),
			APILatencyMs:  latencyMs,
		}, err
	}

	var (
		clusterUID string
		nodes      *corev1.NodeList
		nodesErr   error
		namespaces *corev1.NamespaceList
		nsListErr  error
		pods       *corev1.PodList
		podsErr    error
	)

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		nodes, nodesErr = client.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	}()
	go func() {
		defer wg.Done()
		namespaces, nsListErr = client.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	}()
	go func() {
		defer wg.Done()
		pods, podsErr = client.CoreV1().Pods("").List(ctx, metav1.ListOptions{
			FieldSelector: "status.phase!=Succeeded,status.phase!=Failed",
		})
	}()
	wg.Wait()

	if namespaces != nil {
		for i := range namespaces.Items {
			if namespaces.Items[i].Name == "kube-system" {
				clusterUID = string(namespaces.Items[i].UID)
				break
			}
		}
	}

	for _, step := range []struct {
		label string
		err   error
	}{
		{label: "list nodes", err: nodesErr},
		{label: "list namespaces", err: nsListErr},
		{label: "list pods", err: podsErr},
	} {
		if step.err != nil {
			return ClusterSnapshot{
				APIServerURL:      apiServerURL,
				ClusterUID:        clusterUID,
				KubernetesVersion: verInfo.GitVersion,
				Status:            "unreachable",
				StatusMessage:     describeInspectFailure(step.label, step.err),
				APILatencyMs:      latencyMs,
			}, step.err
		}
	}

	var (
		readyNodes   int32
		cpuCap       int64
		cpuAlloc     int64
		memCap       int64
		memAlloc     int64
		cpuRequested int64
		memRequested int64
		activePods   int32
	)

	for i := range nodes.Items {
		node := &nodes.Items[i]
		if isNodeReady(node) {
			readyNodes++
		}
		cpuCap += node.Status.Capacity.Cpu().MilliValue()
		cpuAlloc += node.Status.Allocatable.Cpu().MilliValue()
		memCap += node.Status.Capacity.Memory().Value()
		memAlloc += node.Status.Allocatable.Memory().Value()
	}

	for i := range pods.Items {
		pod := &pods.Items[i]
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		activePods++
		pCPU, pMem := podResourceRequests(pod)
		cpuRequested += pCPU
		memRequested += pMem
	}

	totalNodes := int32(len(nodes.Items))
	status := "ready"
	statusMsg := ""
	if totalNodes == 0 {
		status = "degraded"
		statusMsg = "集群当前没有已注册节点"
	} else if readyNodes < totalNodes {
		status = "degraded"
		statusMsg = fmt.Sprintf("%d/%d 节点未就绪", totalNodes-readyNodes, totalNodes)
	}

	return ClusterSnapshot{
		APIServerURL:           apiServerURL,
		ClusterUID:             clusterUID,
		KubernetesVersion:      verInfo.GitVersion,
		Status:                 status,
		StatusMessage:          statusMsg,
		NodeCount:              totalNodes,
		NodeReadyCount:         readyNodes,
		NamespaceCount:         int32(len(namespaces.Items)),
		PodCount:               activePods,
		CPUCapacityMilli:       cpuCap,
		CPUAllocatableMilli:    cpuAlloc,
		CPURequestedMilli:      cpuRequested,
		MemoryCapacityBytes:    memCap,
		MemoryAllocatableBytes: memAlloc,
		MemoryRequestedBytes:   memRequested,
		APILatencyMs:           latencyMs,
	}, nil
}

// ListNodes 实时查询集群节点列表并聚合每个节点上的活跃 Pod 资源请求量。
func ListNodes(ctx context.Context, client kubernetes.Interface) ([]NodeSummary, error) {
	var (
		nodeList *corev1.NodeList
		podList  *corev1.PodList
		nodeErr  error
		podErr   error
	)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		nodeList, nodeErr = client.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	}()
	go func() {
		defer wg.Done()
		podList, podErr = client.CoreV1().Pods("").List(ctx, metav1.ListOptions{
			FieldSelector: "status.phase!=Succeeded,status.phase!=Failed",
		})
	}()
	wg.Wait()
	if nodeErr != nil {
		return nil, nodeErr
	}
	if podErr != nil {
		return nil, podErr
	}

	type nodeUsage struct {
		pods int32
		cpu  int64
		mem  int64
	}
	usageByNode := make(map[string]nodeUsage, len(nodeList.Items))
	for i := range podList.Items {
		pod := &podList.Items[i]
		if pod.Spec.NodeName == "" || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		u := usageByNode[pod.Spec.NodeName]
		pCPU, pMem := podResourceRequests(pod)
		u.pods++
		u.cpu += pCPU
		u.mem += pMem
		usageByNode[pod.Spec.NodeName] = u
	}

	result := make([]NodeSummary, 0, len(nodeList.Items))
	for i := range nodeList.Items {
		node := &nodeList.Items[i]
		u := usageByNode[node.Name]
		status := "NotReady"
		if isNodeReady(node) {
			status = "Ready"
		}
		labelsCopy := make(map[string]string, len(node.Labels))
		for k, v := range node.Labels {
			labelsCopy[k] = v
		}
		result = append(result, NodeSummary{
			Name:                   node.Name,
			Roles:                  extractNodeRoles(node.Labels),
			Status:                 status,
			Unschedulable:          node.Spec.Unschedulable,
			Taints:                 extractNodeTaints(node.Spec.Taints),
			InternalIP:             extractNodeInternalIP(node.Status.Addresses),
			KubeletVersion:         node.Status.NodeInfo.KubeletVersion,
			ContainerRuntime:       node.Status.NodeInfo.ContainerRuntimeVersion,
			OSImage:                node.Status.NodeInfo.OSImage,
			KernelVersion:          node.Status.NodeInfo.KernelVersion,
			Architecture:           node.Status.NodeInfo.Architecture,
			PodCount:               u.pods,
			PodCapacity:            node.Status.Allocatable.Pods().Value(),
			CPUCapacityMilli:       node.Status.Capacity.Cpu().MilliValue(),
			CPUAllocatableMilli:    node.Status.Allocatable.Cpu().MilliValue(),
			CPURequestedMilli:      u.cpu,
			MemoryCapacityBytes:    node.Status.Capacity.Memory().Value(),
			MemoryAllocatableBytes: node.Status.Allocatable.Memory().Value(),
			MemoryRequestedBytes:   u.mem,
			Labels:                 labelsCopy,
			CreatedAt:              node.CreationTimestamp.Time,
		})
	}

	slices.SortFunc(result, func(a, b NodeSummary) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return result, nil
}

// SetNodeUnschedulable 对齐 kubectl cordon / uncordon 语义，切换节点的 spec.unschedulable 调度状态。
func SetNodeUnschedulable(ctx context.Context, client kubernetes.Interface, nodeName string, unschedulable bool) (NodeSummary, error) {
	nodeName = strings.TrimSpace(nodeName)
	payload, err := json.Marshal(map[string]any{
		"spec": map[string]any{"unschedulable": unschedulable},
	})
	if err != nil {
		return NodeSummary{}, err
	}
	updated, err := client.CoreV1().Nodes().Patch(ctx, nodeName, types.StrategicMergePatchType, payload, metav1.PatchOptions{})
	if err != nil {
		return NodeSummary{}, err
	}
	summaries := buildNodeSummaries([]*corev1.Node{updated}, nil)
	return summaries[0], nil
}

func extractNodeTaints(taints []corev1.Taint) []NodeTaint {
	if len(taints) == 0 {
		return []NodeTaint{}
	}
	out := make([]NodeTaint, 0, len(taints))
	for _, t := range taints {
		out = append(out, NodeTaint{
			Key:    t.Key,
			Value:  t.Value,
			Effect: string(t.Effect),
		})
	}
	return out
}

func isNodeReady(node *corev1.Node) bool {
	if node == nil {
		return false
	}
	for _, cond := range node.Status.Conditions {
		if cond.Type == corev1.NodeReady {
			return cond.Status == corev1.ConditionTrue
		}
	}
	return false
}

func extractNodeRoles(labels map[string]string) []string {
	const prefix = "node-role.kubernetes.io/"
	var roles []string
	for k, v := range labels {
		if after, ok := strings.CutPrefix(k, prefix); ok && after != "" {
			roles = append(roles, after)
		} else if k == "kubernetes.io/role" && v != "" {
			roles = append(roles, v)
		}
	}
	if len(roles) == 0 {
		return []string{"worker"}
	}
	slices.Sort(roles)
	return slices.Compact(roles)
}

func extractNodeInternalIP(addrs []corev1.NodeAddress) string {
	for _, addr := range addrs {
		if addr.Type == corev1.NodeInternalIP && addr.Address != "" {
			return addr.Address
		}
	}
	for _, addr := range addrs {
		if addr.Address != "" {
			return addr.Address
		}
	}
	return ""
}

func describeInspectFailure(action string, err error) string {
	if apierrors.IsUnauthorized(err) {
		return fmt.Sprintf("KubeConfig 凭据认证失败（%s）: %v", action, err)
	}
	if apierrors.IsForbidden(err) {
		return fmt.Sprintf("KubeConfig 缺少集群级只读权限（%s）: %v", action, err)
	}
	return fmt.Sprintf("%s failed: %v", action, err)
}

// podResourceRequests 按照 Kubernetes 调度器语义（含 Native Sidecar InitContainers 与 Pod Overhead）计算单个活跃 Pod 的有效请求量。
func podResourceRequests(pod *corev1.Pod) (cpuMilli int64, memBytes int64) {
	var regularCPU, regularMem int64
	for i := range pod.Spec.Containers {
		req := pod.Spec.Containers[i].Resources.Requests
		regularCPU += req.Cpu().MilliValue()
		regularMem += req.Memory().Value()
	}

	var sidecarCPU, sidecarMem int64
	var maxInitCPU, maxInitMem int64
	for i := range pod.Spec.InitContainers {
		c := &pod.Spec.InitContainers[i]
		req := c.Resources.Requests
		cCPU := req.Cpu().MilliValue()
		cMem := req.Memory().Value()
		if c.RestartPolicy != nil && *c.RestartPolicy == corev1.ContainerRestartPolicyAlways {
			sidecarCPU += cCPU
			sidecarMem += cMem
			continue
		}
		if seqCPU := sidecarCPU + cCPU; seqCPU > maxInitCPU {
			maxInitCPU = seqCPU
		}
		if seqMem := sidecarMem + cMem; seqMem > maxInitMem {
			maxInitMem = seqMem
		}
	}

	cpuMilli = max(regularCPU+sidecarCPU, maxInitCPU)
	memBytes = max(regularMem+sidecarMem, maxInitMem)
	if len(pod.Spec.Overhead) > 0 {
		cpuMilli += pod.Spec.Overhead.Cpu().MilliValue()
		memBytes += pod.Spec.Overhead.Memory().Value()
	}
	return cpuMilli, memBytes
}
