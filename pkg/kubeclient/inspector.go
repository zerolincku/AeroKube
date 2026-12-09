package kubeclient

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

const (
	activePodsFieldSelector = "status.phase!=Succeeded,status.phase!=Failed"
	maxConcurrentEvictions  = 8
)

// 节点驱逐与污点操作哨兵错误及内部常量配置。
var (
	ErrDrainBlocked                 = errors.New("node drain blocked by pod safety policy")
	ErrInvalidNodeTaint             = errors.New("invalid node taint")
	drainPDBRetryInterval           = 5 * time.Second
	drainPollInterval               = 500 * time.Millisecond
	protectedNodeLabelPrefixes      = []string{"kubernetes.io/", "beta.kubernetes.io/", "topology.kubernetes.io/", "node-role.kubernetes.io/", "node.kubernetes.io/"}
	protectedNodeAnnotationPrefixes = []string{"kubeadm.alpha.kubernetes.io/", "node.alpha.kubernetes.io/", "volumes.kubernetes.io/", "csi.volume.kubernetes.io/", "kubernetes.io/"}
	nodeMetricsGVR                  = schema.GroupVersionResource{Group: "metrics.k8s.io", Version: "v1beta1", Resource: "nodes"}
	podMetricsGVR                   = schema.GroupVersionResource{Group: "metrics.k8s.io", Version: "v1beta1", Resource: "pods"}
)

type (
	// ClusterSnapshot 表示目标 Kubernetes 集群的健康状态与资源容量水位快照。
	ClusterSnapshot struct {
		APIServerURL, ClusterUID, KubernetesVersion, Status, StatusMessage string
		NodeCount, NodeReadyCount, NamespaceCount, PodCount                int32
		CPUCapacityMilli, CPUAllocatableMilli, CPURequestedMilli           int64
		MemoryCapacityBytes, MemoryAllocatableBytes, MemoryRequestedBytes  int64
		APILatencyMs                                                       int32
	}
	// NodeTaint 描述节点上的污点配置。
	NodeTaint struct {
		Key    string `json:"key"`
		Value  string `json:"value,omitempty"`
		Effect string `json:"effect"`
	}
	// NodeAttachedVolume 描述节点已挂接的存储卷条目（Node.status.volumesAttached）。
	NodeAttachedVolume struct {
		Name       string `json:"name"`
		DevicePath string `json:"device_path"`
	}
	// NodeSummary 表示集群节点的运行概览信息。
	NodeSummary struct {
		Name                   string               `json:"name"`
		Roles                  []string             `json:"roles"`
		Status                 string               `json:"status"`
		Unschedulable          bool                 `json:"unschedulable"`
		MemoryPressure         bool                 `json:"memory_pressure"`
		DiskPressure           bool                 `json:"disk_pressure"`
		PIDPressure            bool                 `json:"pid_pressure"`
		NetworkUnavailable     bool                 `json:"network_unavailable"`
		Taints                 []NodeTaint          `json:"taints"`
		InternalIP             string               `json:"internal_ip"`
		KubeletVersion         string               `json:"kubelet_version"`
		KubeProxyVersion       string               `json:"kube_proxy_version"`
		ContainerRuntime       string               `json:"container_runtime"`
		OSImage                string               `json:"os_image"`
		OperatingSystem        string               `json:"operating_system"`
		KernelVersion          string               `json:"kernel_version"`
		Architecture           string               `json:"architecture"`
		PodCount               int32                `json:"pod_count"`
		PodCapacity            int64                `json:"pod_capacity"`
		CPUCapacityMilli       int64                `json:"cpu_capacity_milli"`
		CPUAllocatableMilli    int64                `json:"cpu_allocatable_milli"`
		CPURequestedMilli      int64                `json:"cpu_requested_milli"`
		CPULimitMilli          int64                `json:"cpu_limit_milli"`
		MemoryCapacityBytes    int64                `json:"memory_capacity_bytes"`
		MemoryAllocatableBytes int64                `json:"memory_allocatable_bytes"`
		MemoryRequestedBytes   int64                `json:"memory_requested_bytes"`
		MemoryLimitBytes       int64                `json:"memory_limit_bytes"`
		ExtendedCapacity       map[string]string    `json:"extended_capacity,omitempty"`
		ExtendedAllocatable    map[string]string    `json:"extended_allocatable,omitempty"`
		ExtendedRequested      map[string]string    `json:"extended_requested,omitempty"`
		VolumesAttached        []NodeAttachedVolume `json:"volumes_attached,omitempty"`
		VolumesInUse           []string             `json:"volumes_in_use,omitempty"`
		Labels                 map[string]string    `json:"labels"`
		Annotations            map[string]string    `json:"annotations,omitempty"`
		CreatedAt              time.Time            `json:"created_at"`
	}
	// NodeAddress 描述节点网络地址条目（InternalIP / ExternalIP / Hostname 等）。
	NodeAddress struct {
		Type    string `json:"type"`
		Address string `json:"address"`
	}
	// NodeCondition 描述节点运行健康与资源压力状态条件。
	NodeCondition struct {
		Type               string    `json:"type"`
		Status             string    `json:"status"`
		Reason             string    `json:"reason,omitempty"`
		Message            string    `json:"message,omitempty"`
		LastHeartbeatTime  time.Time `json:"last_heartbeat_time,omitempty"`
		LastTransitionTime time.Time `json:"last_transition_time,omitempty"`
	}
	// NodeImage 描述 kubelet 通过 Node.status.images 上报的节点本地缓存镜像。
	NodeImage struct {
		Names     []string `json:"names"`
		SizeBytes int64    `json:"size_bytes"`
	}
	// NodeDetail 表示单个集群节点的完整详情、状态条件、网络存储信息、kubelet 上报镜像与干净 YAML。
	NodeDetail struct {
		NodeSummary
		ExternalIP                    string          `json:"external_ip,omitempty"`
		Hostname                      string          `json:"hostname,omitempty"`
		Addresses                     []NodeAddress   `json:"addresses"`
		PodCIDR                       string          `json:"pod_cidr,omitempty"`
		PodCIDRs                      []string        `json:"pod_cidrs"`
		ProviderID                    string          `json:"provider_id,omitempty"`
		MachineID                     string          `json:"machine_id,omitempty"`
		SystemUUID                    string          `json:"system_uuid,omitempty"`
		BootID                        string          `json:"boot_id,omitempty"`
		EphemeralStorageCapacityBytes int64           `json:"ephemeral_storage_capacity_bytes"`
		EphemeralStorageAllocBytes    int64           `json:"ephemeral_storage_allocatable_bytes"`
		Conditions                    []NodeCondition `json:"conditions"`
		Images                        []NodeImage     `json:"images"`
		YAML                          string          `json:"yaml"`
	}
	// DrainNodeOptions 定义节点安全驱逐选项。
	DrainNodeOptions struct {
		IgnoreDaemonSets, DeleteEmptyDirData, Force bool
		GracePeriodSeconds                          *int64
		TimeoutSeconds                              int
	}
	// DrainPodFailure 记录单 Pod 驱逐失败原因。
	DrainPodFailure struct {
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
		Reason    string `json:"reason"`
	}
	// DrainNodeResult 汇总节点排空结果。
	DrainNodeResult struct {
		Node        string            `json:"node"`
		Cordoned    bool              `json:"cordoned"`
		EvictedPods []string          `json:"evicted_pods"`
		SkippedPods []string          `json:"skipped_pods"`
		FailedPods  []DrainPodFailure `json:"failed_pods"`
	}
	// NodeUsageMetric 表示单个节点的实时 CPU 与内存用量。
	NodeUsageMetric struct {
		Name        string    `json:"name"`
		CPUMilli    int64     `json:"cpu_milli"`
		MemoryBytes int64     `json:"memory_bytes"`
		Timestamp   time.Time `json:"timestamp"`
		Window      string    `json:"window,omitempty"`
	}
	// NodeMetricsSnapshot 汇总集群节点实时指标。
	NodeMetricsSnapshot struct {
		Available bool                       `json:"available"`
		Items     map[string]NodeUsageMetric `json:"items"`
	}
	// ContainerUsageMetric 表示单个容器的实时 CPU 与内存用量。
	ContainerUsageMetric struct {
		Name        string `json:"name"`
		CPUMilli    int64  `json:"cpu_milli"`
		MemoryBytes int64  `json:"memory_bytes"`
	}
	// PodUsageMetric 表示单个 Pod 的实时 CPU 与内存聚合用量及各容器明细。
	PodUsageMetric struct {
		Name        string                 `json:"name"`
		Namespace   string                 `json:"namespace"`
		CPUMilli    int64                  `json:"cpu_milli"`
		MemoryBytes int64                  `json:"memory_bytes"`
		Containers  []ContainerUsageMetric `json:"containers"`
		Timestamp   time.Time              `json:"timestamp"`
	}
	// PodMetricsSnapshot 汇总命名空间（或全集群）Pod 实时指标。
	PodMetricsSnapshot struct {
		Available bool                      `json:"available"`
		Items     map[string]PodUsageMetric `json:"items"`
	}
)

// InspectCluster 探测集群版本、UID、节点健康度与 Pod 资源分配水位。
func InspectCluster(ctx context.Context, c kubernetes.Interface, apiServerURL string) (ClusterSnapshot, error) {
	start := time.Now()
	verInfo, err := c.Discovery().ServerVersion()
	latencyMs := int32(max(time.Since(start).Milliseconds(), 1))
	if err != nil {
		return ClusterSnapshot{APIServerURL: apiServerURL, Status: "unreachable", StatusMessage: err.Error(), APILatencyMs: latencyMs}, err
	}
	var nodes *corev1.NodeList
	var namespaces *corev1.NamespaceList
	var pods *corev1.PodList
	var nErr, nsErr, pErr error
	runParallel(
		func() { nodes, nErr = c.CoreV1().Nodes().List(ctx, metav1.ListOptions{}) },
		func() { namespaces, nsErr = c.CoreV1().Namespaces().List(ctx, metav1.ListOptions{}) },
		func() {
			pods, pErr = c.CoreV1().Pods("").List(ctx, metav1.ListOptions{FieldSelector: activePodsFieldSelector})
		},
	)
	var clusterUID string
	if namespaces != nil {
		if i := slices.IndexFunc(namespaces.Items, func(n corev1.Namespace) bool { return n.Name == "kube-system" }); i >= 0 {
			clusterUID = string(namespaces.Items[i].UID)
		}
	}
	for _, s := range []struct {
		label string
		err   error
	}{{"list nodes", nErr}, {"list namespaces", nsErr}, {"list pods", pErr}} {
		if s.err != nil {
			msg := cond(apierrors.IsUnauthorized(s.err), fmt.Sprintf("KubeConfig 凭据认证失败（%s）: %v", s.label, s.err), cond(apierrors.IsForbidden(s.err), fmt.Sprintf("KubeConfig 缺少集群级只读权限（%s）: %v", s.label, s.err), fmt.Sprintf("%s failed: %v", s.label, s.err)))
			return ClusterSnapshot{APIServerURL: apiServerURL, ClusterUID: clusterUID, KubernetesVersion: verInfo.GitVersion, Status: "unreachable", StatusMessage: msg, APILatencyMs: latencyMs}, s.err
		}
	}
	snap := ClusterSnapshot{APIServerURL: apiServerURL, ClusterUID: clusterUID, KubernetesVersion: verInfo.GitVersion, NodeCount: int32(len(nodes.Items)), NamespaceCount: int32(len(namespaces.Items)), APILatencyMs: latencyMs, Status: "ready"}
	for i := range nodes.Items {
		n := &nodes.Items[i]
		snap.NodeReadyCount += cond(isNodeReady(n), int32(1), 0)
		snap.CPUCapacityMilli, snap.CPUAllocatableMilli = snap.CPUCapacityMilli+n.Status.Capacity.Cpu().MilliValue(), snap.CPUAllocatableMilli+n.Status.Allocatable.Cpu().MilliValue()
		snap.MemoryCapacityBytes, snap.MemoryAllocatableBytes = snap.MemoryCapacityBytes+n.Status.Capacity.Memory().Value(), snap.MemoryAllocatableBytes+n.Status.Allocatable.Memory().Value()
	}
	for i := range pods.Items {
		if p := &pods.Items[i]; !isPodTerminated(p) {
			cpu, mem := podResourceRequests(p)
			snap.PodCount, snap.CPURequestedMilli, snap.MemoryRequestedBytes = snap.PodCount+1, snap.CPURequestedMilli+cpu, snap.MemoryRequestedBytes+mem
		}
	}
	if snap.NodeCount == 0 || snap.NodeReadyCount < snap.NodeCount {
		snap.Status, snap.StatusMessage = "degraded", cond(snap.NodeCount == 0, "集群当前没有已注册节点", fmt.Sprintf("%d/%d 节点未就绪", snap.NodeCount-snap.NodeReadyCount, snap.NodeCount))
	}
	return snap, nil
}

// ListNodes 实时查询集群节点列表并聚合每个节点上的活跃 Pod 资源请求量。
func ListNodes(ctx context.Context, c kubernetes.Interface) ([]NodeSummary, error) {
	var nl *corev1.NodeList
	var pl *corev1.PodList
	var nErr, pErr error
	runParallel(
		func() { nl, nErr = c.CoreV1().Nodes().List(ctx, metav1.ListOptions{}) },
		func() {
			pl, pErr = c.CoreV1().Pods("").List(ctx, metav1.ListOptions{FieldSelector: activePodsFieldSelector})
		},
	)
	return mapErr(struct{}{}, cmp.Or(nErr, pErr), func(struct{}) []NodeSummary {
		return buildNodeSummaries(slicePointers(nl.Items), slicePointers(pl.Items))
	})
}
func buildNodeSummaries(nodes []*corev1.Node, pods []*corev1.Pod) []NodeSummary {
	type nodeUsage struct {
		pods           int32
		cpu, mem       int64
		cpuLim, memLim int64
		extReq         map[string]resource.Quantity
	}
	usageByNode := make(map[string]*nodeUsage, len(nodes))
	for _, pod := range pods {
		if pod.Spec.NodeName != "" && !isPodTerminated(pod) {
			u := usageByNode[pod.Spec.NodeName]
			if u == nil {
				u = &nodeUsage{}
				usageByNode[pod.Spec.NodeName] = u
			}
			cpu, mem := podResourceRequests(pod)
			cpuLim, memLim := podResourceLimits(pod)
			u.pods++
			u.cpu += cpu
			u.mem += mem
			u.cpuLim += cpuLim
			u.memLim += memLim
			for k, q := range podExtendedRequests(pod) {
				if u.extReq == nil {
					u.extReq = make(map[string]resource.Quantity)
				}
				cur := u.extReq[k]
				cur.Add(q)
				u.extReq[k] = cur
			}
		}
	}
	result := mapPtrSlice(nodes, func(node *corev1.Node) NodeSummary {
		u := usageByNode[node.Name]
		if u == nil {
			u = &nodeUsage{}
		}
		ni := node.Status.NodeInfo
		var roles []string
		for k, v := range node.Labels {
			if after, ok := strings.CutPrefix(k, "node-role.kubernetes.io/"); ok && after != "" {
				roles = append(roles, after)
			} else if k == "kubernetes.io/role" && v != "" {
				roles = append(roles, v)
			}
		}
		if len(roles) == 0 {
			roles = []string{"worker"}
		} else {
			slices.Sort(roles)
			roles = slices.Compact(roles)
		}
		var ip, fallbackIP string
		for _, a := range node.Status.Addresses {
			if a.Type == corev1.NodeInternalIP && a.Address != "" {
				ip = a.Address
				break
			}
			fallbackIP = cmp.Or(fallbackIP, a.Address)
		}
		var extReq map[string]string
		if len(u.extReq) > 0 {
			extReq = make(map[string]string, len(u.extReq))
			for k, q := range u.extReq {
				if q.Sign() > 0 {
					extReq[k] = q.String()
				}
			}
		}
		var attached []NodeAttachedVolume
		if len(node.Status.VolumesAttached) > 0 {
			attached = make([]NodeAttachedVolume, 0, len(node.Status.VolumesAttached))
			for _, v := range node.Status.VolumesAttached {
				attached = append(attached, NodeAttachedVolume{Name: string(v.Name), DevicePath: v.DevicePath})
			}
		}
		var inUse []string
		if len(node.Status.VolumesInUse) > 0 {
			inUse = make([]string, 0, len(node.Status.VolumesInUse))
			for _, v := range node.Status.VolumesInUse {
				inUse = append(inUse, string(v))
			}
		}
		return NodeSummary{
			Name:               node.Name,
			Roles:              roles,
			Status:             cond(isNodeReady(node), "Ready", "NotReady"),
			Unschedulable:      node.Spec.Unschedulable,
			MemoryPressure:     isNodeConditionTrue(node, corev1.NodeMemoryPressure),
			DiskPressure:       isNodeConditionTrue(node, corev1.NodeDiskPressure),
			PIDPressure:        isNodeConditionTrue(node, corev1.NodePIDPressure),
			NetworkUnavailable: isNodeConditionTrue(node, corev1.NodeNetworkUnavailable),
			Taints: mapSlice(node.Spec.Taints, func(t *corev1.Taint) NodeTaint {
				return NodeTaint{Key: t.Key, Value: t.Value, Effect: string(t.Effect)}
			}),
			InternalIP:             cmp.Or(ip, fallbackIP),
			KubeletVersion:         ni.KubeletVersion,
			KubeProxyVersion:       ni.KubeProxyVersion, //nolint:staticcheck // SA1019: still reported by kubelet on K8s < 1.33 clusters
			ContainerRuntime:       ni.ContainerRuntimeVersion,
			OSImage:                ni.OSImage,
			OperatingSystem:        ni.OperatingSystem,
			KernelVersion:          ni.KernelVersion,
			Architecture:           ni.Architecture,
			PodCount:               u.pods,
			PodCapacity:            node.Status.Allocatable.Pods().Value(),
			CPUCapacityMilli:       node.Status.Capacity.Cpu().MilliValue(),
			CPUAllocatableMilli:    node.Status.Allocatable.Cpu().MilliValue(),
			CPURequestedMilli:      u.cpu,
			CPULimitMilli:          u.cpuLim,
			MemoryCapacityBytes:    node.Status.Capacity.Memory().Value(),
			MemoryAllocatableBytes: node.Status.Allocatable.Memory().Value(),
			MemoryRequestedBytes:   u.mem,
			MemoryLimitBytes:       u.memLim,
			ExtendedCapacity:       extractExtendedResources(node.Status.Capacity),
			ExtendedAllocatable:    extractExtendedResources(node.Status.Allocatable),
			ExtendedRequested:      extReq,
			VolumesAttached:        attached,
			VolumesInUse:           inUse,
			Labels:                 copyStringMap(node.Labels),
			Annotations:            copyStringMap(node.Annotations),
			CreatedAt:              node.CreationTimestamp.Time,
		}
	})
	slices.SortFunc(result, func(a, b NodeSummary) int { return cmp.Compare(a.Name, b.Name) })
	return result
}

// GetNode 查询单个集群节点的完整详情、活跃 Pod 资源汇总、状态条件与干净 YAML。
func GetNode(ctx context.Context, c kubernetes.Interface, nodeName string) (NodeDetail, error) {
	if nodeName = strings.TrimSpace(nodeName); nodeName == "" {
		return NodeDetail{}, errors.New("node name is required")
	}
	var node *corev1.Node
	var pods []corev1.Pod
	var nErr, pErr error
	runParallel(
		func() { node, nErr = c.CoreV1().Nodes().Get(ctx, nodeName, metav1.GetOptions{}) },
		func() { pods, pErr = listPodsOnNode(ctx, c, nodeName) },
	)
	if err := cmp.Or(nErr, pErr); err != nil {
		return NodeDetail{}, err
	}
	rawYAML, err := marshalCleanYAML(node, "v1", "Node")
	if err != nil {
		return NodeDetail{}, err
	}
	podPtrs := slicePointers(pods)
	summary := buildNodeSummaries([]*corev1.Node{node}, podPtrs)[0]
	addresses := make([]NodeAddress, 0, len(node.Status.Addresses))
	var externalIP, hostname string
	for _, a := range node.Status.Addresses {
		addresses = append(addresses, NodeAddress{Type: string(a.Type), Address: a.Address})
		switch a.Type {
		case corev1.NodeExternalIP:
			externalIP = cmp.Or(externalIP, a.Address)
		case corev1.NodeHostName:
			hostname = cmp.Or(hostname, a.Address)
		}
	}
	podCIDRs := slices.Clone(node.Spec.PodCIDRs)
	if len(podCIDRs) == 0 && node.Spec.PodCIDR != "" {
		podCIDRs = []string{node.Spec.PodCIDR}
	} else if podCIDRs == nil {
		podCIDRs = []string{}
	}
	conditions := mapSlice(node.Status.Conditions, func(condItem *corev1.NodeCondition) NodeCondition {
		return NodeCondition{
			Type:               string(condItem.Type),
			Status:             string(condItem.Status),
			Reason:             condItem.Reason,
			Message:            condItem.Message,
			LastHeartbeatTime:  condItem.LastHeartbeatTime.Time,
			LastTransitionTime: condItem.LastTransitionTime.Time,
		}
	})
	images := make([]NodeImage, 0, len(node.Status.Images))
	for i := range node.Status.Images {
		raw := node.Status.Images[i]
		names := make([]string, 0, len(raw.Names))
		var digests []string
		for _, n := range raw.Names {
			n = strings.TrimSpace(n)
			if n == "" {
				continue
			}
			if strings.Contains(n, "@sha256:") {
				digests = append(digests, n)
			} else {
				names = append(names, n)
			}
		}
		names = append(names, digests...)
		if len(names) == 0 {
			continue
		}
		images = append(images, NodeImage{Names: names, SizeBytes: raw.SizeBytes})
	}
	slices.SortFunc(images, func(a, b NodeImage) int {
		return cmp.Or(cmp.Compare(b.SizeBytes, a.SizeBytes), cmp.Compare(a.Names[0], b.Names[0]))
	})
	ni := node.Status.NodeInfo
	return NodeDetail{
		NodeSummary:                   summary,
		ExternalIP:                    externalIP,
		Hostname:                      hostname,
		Addresses:                     addresses,
		PodCIDR:                       node.Spec.PodCIDR,
		PodCIDRs:                      podCIDRs,
		ProviderID:                    node.Spec.ProviderID,
		MachineID:                     ni.MachineID,
		SystemUUID:                    ni.SystemUUID,
		BootID:                        ni.BootID,
		EphemeralStorageCapacityBytes: node.Status.Capacity.StorageEphemeral().Value(),
		EphemeralStorageAllocBytes:    node.Status.Allocatable.StorageEphemeral().Value(),
		Conditions:                    conditions,
		Images:                        images,
		YAML:                          rawYAML,
	}, nil
}

// SetNodeUnschedulable 切换节点的 spec.unschedulable 调度状态。
func SetNodeUnschedulable(ctx context.Context, c kubernetes.Interface, nodeName string, unschedulable bool) (NodeSummary, error) {
	payload, err := json.Marshal(map[string]any{"spec": map[string]any{"unschedulable": unschedulable}})
	return flatMapErr(payload, err, func(p []byte) (NodeSummary, error) {
		u, err := c.CoreV1().Nodes().Patch(ctx, strings.TrimSpace(nodeName), types.StrategicMergePatchType, p, metav1.PatchOptions{})
		return mapErr(u, err, func(n *corev1.Node) NodeSummary { return buildNodeSummaries([]*corev1.Node{n}, nil)[0] })
	})
}
func isNodeReady(node *corev1.Node) bool {
	return isNodeConditionTrue(node, corev1.NodeReady)
}
func isNodeConditionTrue(node *corev1.Node, condType corev1.NodeConditionType) bool {
	return node != nil && slices.ContainsFunc(node.Status.Conditions, func(c corev1.NodeCondition) bool {
		return c.Type == condType && c.Status == corev1.ConditionTrue
	})
}
func isStandardNodeResource(name corev1.ResourceName) bool {
	switch name {
	case corev1.ResourceCPU, corev1.ResourceMemory, corev1.ResourcePods, corev1.ResourceEphemeralStorage:
		return true
	default:
		return false
	}
}
func extractExtendedResources(list corev1.ResourceList) map[string]string {
	var out map[string]string
	for k, q := range list {
		if isStandardNodeResource(k) || q.Sign() <= 0 {
			continue
		}
		if out == nil {
			out = make(map[string]string)
		}
		out[string(k)] = q.String()
	}
	return out
}
func containerExtendedRequests(res corev1.ResourceRequirements) map[string]resource.Quantity {
	var out map[string]resource.Quantity
	for k, q := range res.Requests {
		if !isStandardNodeResource(k) && q.Sign() > 0 {
			if out == nil {
				out = make(map[string]resource.Quantity)
			}
			out[string(k)] = q.DeepCopy()
		}
	}
	for k, q := range res.Limits {
		if !isStandardNodeResource(k) && q.Sign() > 0 {
			if out == nil {
				out = make(map[string]resource.Quantity)
			}
			if _, exists := out[string(k)]; !exists {
				out[string(k)] = q.DeepCopy()
			}
		}
	}
	return out
}
func podExtendedRequests(pod *corev1.Pod) map[string]resource.Quantity {
	if pod == nil {
		return nil
	}
	reg, side, maxInit := make(map[string]resource.Quantity), make(map[string]resource.Quantity), make(map[string]resource.Quantity)
	addAll := func(dst map[string]resource.Quantity, src map[string]resource.Quantity) {
		for k, q := range src {
			cur := dst[k]
			cur.Add(q)
			dst[k] = cur
		}
	}
	for i := range pod.Spec.Containers {
		addAll(reg, containerExtendedRequests(pod.Spec.Containers[i].Resources))
	}
	for i := range pod.Spec.InitContainers {
		c := &pod.Spec.InitContainers[i]
		ext := containerExtendedRequests(c.Resources)
		if c.RestartPolicy != nil && *c.RestartPolicy == corev1.ContainerRestartPolicyAlways {
			addAll(side, ext)
		} else {
			for k, q := range ext {
				cand := side[k]
				cand.Add(q)
				if cur, ok := maxInit[k]; !ok || cand.Cmp(cur) > 0 {
					maxInit[k] = cand
				}
			}
		}
	}
	out := make(map[string]resource.Quantity)
	for k, q := range reg {
		out[k] = q
	}
	for k, q := range side {
		cur := out[k]
		cur.Add(q)
		out[k] = cur
	}
	for k, q := range maxInit {
		if cur, ok := out[k]; !ok || q.Cmp(cur) > 0 {
			out[k] = q
		}
	}
	return out
}
func podResourceRequests(pod *corev1.Pod) (cpuMilli, memBytes int64) {
	return podResourceTotals(pod, func(r corev1.ResourceRequirements) corev1.ResourceList { return r.Requests }, true)
}
func podResourceLimits(pod *corev1.Pod) (cpuMilli, memBytes int64) {
	return podResourceTotals(pod, func(r corev1.ResourceRequirements) corev1.ResourceList { return r.Limits }, false)
}
func podResourceTotals(pod *corev1.Pod, pick func(corev1.ResourceRequirements) corev1.ResourceList, includeOverhead bool) (cpuMilli, memBytes int64) {
	var regCPU, regMem, sideCPU, sideMem, maxInitCPU, maxInitMem int64
	for i := range pod.Spec.Containers {
		res := pick(pod.Spec.Containers[i].Resources)
		regCPU, regMem = regCPU+res.Cpu().MilliValue(), regMem+res.Memory().Value()
	}
	for i := range pod.Spec.InitContainers {
		c := &pod.Spec.InitContainers[i]
		res := pick(c.Resources)
		cCPU, cMem := res.Cpu().MilliValue(), res.Memory().Value()
		if c.RestartPolicy != nil && *c.RestartPolicy == corev1.ContainerRestartPolicyAlways {
			sideCPU, sideMem = sideCPU+cCPU, sideMem+cMem
		} else {
			maxInitCPU, maxInitMem = max(maxInitCPU, sideCPU+cCPU), max(maxInitMem, sideMem+cMem)
		}
	}
	cpuMilli, memBytes = max(regCPU+sideCPU, maxInitCPU), max(regMem+sideMem, maxInitMem)
	if includeOverhead && len(pod.Spec.Overhead) > 0 {
		cpuMilli, memBytes = cpuMilli+pod.Spec.Overhead.Cpu().MilliValue(), memBytes+pod.Spec.Overhead.Memory().Value()
	}
	return cpuMilli, memBytes
}
func listPodsOnNode(ctx context.Context, c kubernetes.Interface, nodeName string) ([]corev1.Pod, error) {
	list, err := c.CoreV1().Pods(metav1.NamespaceAll).List(ctx, metav1.ListOptions{FieldSelector: "spec.nodeName=" + nodeName})
	return mapErr(list, err, func(l *corev1.PodList) []corev1.Pod {
		return slices.DeleteFunc(slices.Clone(l.Items), func(p corev1.Pod) bool { return p.Spec.NodeName != nodeName })
	})
}

// DrainNode 执行节点安全排空（Cordon、预检、并发 Eviction API 驱逐并等待终止）。
func DrainNode(ctx context.Context, c kubernetes.Interface, nodeName string, opts DrainNodeOptions) (DrainNodeResult, error) {
	if nodeName = strings.TrimSpace(nodeName); nodeName == "" {
		return DrainNodeResult{}, errors.New("node name is required")
	}
	drainCtx, cancel := context.WithTimeout(ctx, cmp.Or(min(max(time.Duration(opts.TimeoutSeconds)*time.Second, 0), 300*time.Second), 60*time.Second))
	defer cancel()
	nodeObj, err := c.CoreV1().Nodes().Get(drainCtx, nodeName, metav1.GetOptions{})
	if err != nil {
		return DrainNodeResult{}, err
	}
	wasUnsched, needRollback := nodeObj.Spec.Unschedulable, false
	if !wasUnsched {
		if _, err := SetNodeUnschedulable(drainCtx, c, nodeName, true); err != nil {
			return DrainNodeResult{}, err
		}
		needRollback = true
	}
	defer func() {
		if needRollback {
			rbCtx, rbCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer rbCancel()
			_, _ = SetNodeUnschedulable(rbCtx, c, nodeName, false)
		}
	}()
	pods, err := listPodsOnNode(drainCtx, c, nodeName)
	if err != nil {
		return DrainNodeResult{}, err
	}
	var toEvict, waitPods []corev1.Pod
	var dsBlk, unmBlk, edBlk []string
	skipped := make([]string, 0)
	for _, pod := range pods {
		ref, owner := pod.Namespace+"/"+pod.Name, metav1.GetControllerOf(&pod)
		switch {
		case isPodTerminated(&pod):
			skipped = append(skipped, ref+" (terminated)")
		case pod.Annotations[corev1.MirrorPodAnnotationKey] != "":
			skipped = append(skipped, ref+" (mirror)")
		case pod.DeletionTimestamp != nil:
			waitPods = append(waitPods, pod)
		case owner != nil && owner.Kind == "DaemonSet" && opts.IgnoreDaemonSets:
			skipped = append(skipped, ref+" (DaemonSet)")
		case owner != nil && owner.Kind == "DaemonSet":
			dsBlk = append(dsBlk, ref)
		case owner == nil && !opts.Force:
			unmBlk = append(unmBlk, ref)
		case slices.ContainsFunc(pod.Spec.Volumes, func(v corev1.Volume) bool { return v.EmptyDir != nil }) && !opts.DeleteEmptyDirData:
			edBlk = append(edBlk, ref)
		default:
			toEvict = append(toEvict, pod)
		}
	}
	for _, b := range []struct {
		pods []string
		msg  string
	}{
		{dsBlk, "DaemonSet-managed pods found (%s); enable ignore_daemonsets to skip them"},
		{unmBlk, "standalone pods without controller found (%s); enable force to evict"},
		{edBlk, "pods using emptyDir local storage found (%s); enable delete_emptydir_data to proceed"},
	} {
		if len(b.pods) > 0 {
			return DrainNodeResult{Node: nodeName, Cordoned: wasUnsched}, fmt.Errorf("%w: "+b.msg, ErrDrainBlocked, strings.Join(b.pods, ", "))
		}
	}
	needRollback = false
	var delOpts *metav1.DeleteOptions
	if opts.GracePeriodSeconds != nil && *opts.GracePeriodSeconds >= 0 {
		gp := *opts.GracePeriodSeconds
		delOpts = &metav1.DeleteOptions{GracePeriodSeconds: &gp}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	evicted, failed, sem := make([]string, 0, len(toEvict)+len(waitPods)), make([]DrainPodFailure, 0), make(chan struct{}, maxConcurrentEvictions)
	for _, pod := range toEvict {
		wg.Add(1)
		go func(p corev1.Pod) {
			defer wg.Done()
			evErr := evictPodWithRetry(drainCtx, c, sem, p, delOpts)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case apierrors.IsNotFound(evErr):
				evicted = append(evicted, p.Namespace+"/"+p.Name)
			case evErr == nil:
				waitPods = append(waitPods, p)
			default:
				reason := cond(errors.Is(evErr, context.DeadlineExceeded) || errors.Is(evErr, context.Canceled), "drain timeout exceeded", cond(apierrors.IsTooManyRequests(evErr), "blocked by PodDisruptionBudget (PDB): "+evErr.Error(), evErr.Error()))
				failed = append(failed, DrainPodFailure{p.Namespace, p.Name, reason})
			}
		}(pod)
	}
	wg.Wait()
	if len(waitPods) > 0 {
		pending := make(map[string]corev1.Pod, len(waitPods))
		for _, p := range waitPods {
			pending[p.Namespace+"/"+p.Name] = p
		}
		check := func() {
			if livePods, err := listPodsOnNode(drainCtx, c, nodeName); err == nil {
				live := make(map[string]*corev1.Pod, len(livePods))
				for i := range livePods {
					live[livePods[i].Namespace+"/"+livePods[i].Name] = &livePods[i]
				}
				for ref, p := range pending {
					if cur := live[ref]; cur == nil || (p.UID != "" && cur.UID != p.UID) || isPodTerminated(cur) {
						evicted = append(evicted, ref)
						delete(pending, ref)
					}
				}
			}
		}
		check()
		if len(pending) > 0 {
			ticker := time.NewTicker(drainPollInterval)
			defer ticker.Stop()
		poll:
			for len(pending) > 0 {
				select {
				case <-drainCtx.Done():
					break poll
				case <-ticker.C:
					check()
				}
			}
		}
		for _, p := range pending {
			failed = append(failed, DrainPodFailure{p.Namespace, p.Name, "timed out waiting for pod to terminate after eviction"})
		}
	}
	slices.Sort(evicted)
	slices.Sort(skipped)
	slices.SortFunc(failed, func(a, b DrainPodFailure) int {
		return cmp.Or(strings.Compare(a.Namespace, b.Namespace), strings.Compare(a.Name, b.Name))
	})
	return DrainNodeResult{nodeName, true, evicted, skipped, failed}, nil
}
func evictPodWithRetry(ctx context.Context, c kubernetes.Interface, sem chan struct{}, p corev1.Pod, delOpts *metav1.DeleteOptions) error {
	ev, err := &policyv1.Eviction{ObjectMeta: metav1.ObjectMeta{Name: p.Name, Namespace: p.Namespace}, DeleteOptions: delOpts}, error(nil)
	for {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return cmp.Or(err, ctx.Err())
		}
		err = c.PolicyV1().Evictions(p.Namespace).Evict(ctx, ev)
		<-sem
		if err == nil || apierrors.IsNotFound(err) || !apierrors.IsTooManyRequests(err) {
			return err
		}
		timer := time.NewTimer(drainPDBRetryInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return err
		case <-timer.C:
		}
	}
}
func isProtectedNodeLabel(key string) bool {
	return slices.ContainsFunc(protectedNodeLabelPrefixes, func(p string) bool { return strings.HasPrefix(key, p) })
}
func isProtectedNodeAnnotation(key string) bool {
	return slices.ContainsFunc(protectedNodeAnnotationPrefixes, func(p string) bool { return strings.HasPrefix(key, p) })
}

// UpdateNodeMetadata 更新节点的 Labels 与 Taints（使用 RetryOnConflict）。
func UpdateNodeMetadata(ctx context.Context, c kubernetes.Interface, nodeName string, labelsMap *map[string]string, taints *[]NodeTaint) (NodeSummary, error) {
	return UpdateNodeMetadataWithAnnotations(ctx, c, nodeName, labelsMap, nil, taints)
}

// UpdateNodeMetadataWithAnnotations 安全更新节点的 Labels、Annotations 与 Taints（自动保留系统前缀的 Labels/Annotations/Taints）。
func UpdateNodeMetadataWithAnnotations(ctx context.Context, c kubernetes.Interface, nodeName string, labelsMap, annotationsMap *map[string]string, taints *[]NodeTaint) (NodeSummary, error) {
	if nodeName = strings.TrimSpace(nodeName); nodeName == "" {
		return NodeSummary{}, errors.New("node name is required")
	}
	var k8sTaints []corev1.Taint
	if taints != nil {
		k8sTaints = make([]corev1.Taint, 0, len(*taints))
		seenIdx := make(map[string]int, len(*taints))
		for _, t := range *taints {
			key, val, eff := strings.TrimSpace(t.Key), strings.TrimSpace(t.Value), corev1.TaintEffect(strings.TrimSpace(t.Effect))
			if key == "" {
				return NodeSummary{}, fmt.Errorf("%w: taint key cannot be empty", ErrInvalidNodeTaint)
			}
			if eff != corev1.TaintEffectNoSchedule && eff != corev1.TaintEffectPreferNoSchedule && eff != corev1.TaintEffectNoExecute {
				return NodeSummary{}, fmt.Errorf("%w: unsupported taint effect %q", ErrInvalidNodeTaint, t.Effect)
			}
			if !strings.HasPrefix(key, "node.kubernetes.io/") {
				dk, obj := key+"|"+string(eff), corev1.Taint{Key: key, Value: val, Effect: eff}
				if idx, ok := seenIdx[dk]; ok {
					k8sTaints[idx] = obj
				} else {
					seenIdx[dk], k8sTaints = len(k8sTaints), append(k8sTaints, obj)
				}
			}
		}
	}
	saved, err := retryUpdate(ctx, nodeName, c.CoreV1().Nodes(), func(node *corev1.Node) (*corev1.Node, error) {
		updated := node.DeepCopy()
		if labelsMap != nil {
			clean := make(map[string]string, len(*labelsMap)+len(node.Labels))
			for k, v := range *labelsMap {
				if tk := strings.TrimSpace(k); tk != "" && !isProtectedNodeLabel(tk) {
					clean[tk] = strings.TrimSpace(v)
				}
			}
			for k, v := range node.Labels {
				if isProtectedNodeLabel(k) {
					clean[k] = v
				}
			}
			updated.Labels = clean
		}
		if annotationsMap != nil {
			clean := make(map[string]string, len(*annotationsMap)+len(node.Annotations))
			for k, v := range *annotationsMap {
				if tk := strings.TrimSpace(k); tk != "" && !isProtectedNodeAnnotation(tk) {
					clean[tk] = strings.TrimSpace(v)
				}
			}
			for k, v := range node.Annotations {
				if isProtectedNodeAnnotation(k) {
					clean[k] = v
				}
			}
			updated.Annotations = clean
		}
		if taints != nil {
			merged, seen := append(make([]corev1.Taint, 0, len(k8sTaints)+len(node.Spec.Taints)), k8sTaints...), make(map[string]bool)
			for _, ex := range node.Spec.Taints {
				if dk := ex.Key + "|" + string(ex.Effect); strings.HasPrefix(ex.Key, "node.kubernetes.io/") && !seen[dk] {
					seen[dk], merged = true, append(merged, ex)
				}
			}
			updated.Spec.Taints = merged
		}
		return updated, nil
	})
	return mapErr(saved, err, func(n *corev1.Node) NodeSummary { return buildNodeSummaries([]*corev1.Node{n}, nil)[0] })
}
func listMetricsMap[T any](ctx context.Context, ri dynamic.ResourceInterface, parse func(*unstructured.Unstructured) (string, T)) (bool, map[string]T, error) {
	list, err := ri.List(ctx, metav1.ListOptions{})
	if err != nil {
		return false, map[string]T{}, cond(apierrors.IsNotFound(err) || apierrors.IsServiceUnavailable(err) || apierrors.IsForbidden(err) || apierrors.IsMethodNotSupported(err), nil, err)
	}
	items := make(map[string]T, len(list.Items))
	for i := range list.Items {
		if k, v := parse(&list.Items[i]); k != "" {
			items[k] = v
		}
	}
	return true, items, nil
}
func parseMetricQty(raw string, milli bool) int64 {
	if q, err := resource.ParseQuantity(strings.TrimSpace(raw)); err == nil {
		return cond(milli, q.MilliValue(), q.Value())
	}
	return 0
}

// GetNodeMetrics 通过 metrics.k8s.io/v1beta1 读取全部节点的实时 CPU / 内存用量。
func GetNodeMetrics(ctx context.Context, dyn dynamic.Interface) (NodeMetricsSnapshot, error) {
	avail, items, err := listMetricsMap(ctx, dyn.Resource(nodeMetricsGVR), func(o *unstructured.Unstructured) (string, NodeUsageMetric) {
		ts, _ := time.Parse(time.RFC3339, uStr(o.Object, "timestamp"))
		m := NodeUsageMetric{o.GetName(), parseMetricQty(uStr(o.Object, "usage", "cpu"), true), parseMetricQty(uStr(o.Object, "usage", "memory"), false), ts, uStr(o.Object, "window")}
		return m.Name, m
	})
	return NodeMetricsSnapshot{avail, items}, err
}

// GetPodMetrics 通过 metrics.k8s.io/v1beta1 读取指定命名空间（或 _all）下全部 Pod 的实时 CPU / 内存用量。
func GetPodMetrics(ctx context.Context, dyn dynamic.Interface, namespace string) (PodMetricsSnapshot, error) {
	targetNS := metav1.NamespaceAll
	if ns := strings.TrimSpace(namespace); ns != "" && ns != AllNamespaces {
		if err := ValidateNamespaceName(ns); err != nil {
			return PodMetricsSnapshot{false, map[string]PodUsageMetric{}}, err
		}
		targetNS = ns
	}
	avail, items, err := listMetricsMap(ctx, dyn.Resource(podMetricsGVR).Namespace(targetNS), func(o *unstructured.Unstructured) (string, PodUsageMetric) {
		rawContainers := uMaps(o.Object, "containers")
		containers, totalCPU, totalMem := make([]ContainerUsageMetric, 0, len(rawContainers)), int64(0), int64(0)
		for _, cm := range rawContainers {
			cCPU, cMem := parseMetricQty(uStr(cm, "usage", "cpu"), true), parseMetricQty(uStr(cm, "usage", "memory"), false)
			totalCPU, totalMem, containers = totalCPU+cCPU, totalMem+cMem, append(containers, ContainerUsageMetric{uStr(cm, "name"), cCPU, cMem})
		}
		ts, _ := time.Parse(time.RFC3339, uStr(o.Object, "timestamp"))
		m := PodUsageMetric{o.GetName(), o.GetNamespace(), totalCPU, totalMem, containers, ts}
		return cond(m.Name == "", "", m.Namespace+"/"+m.Name), m
	})
	return PodMetricsSnapshot{avail, items}, err
}
