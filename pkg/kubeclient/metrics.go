package kubeclient

import (
	"context"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

var (
	nodeMetricsGVR = schema.GroupVersionResource{
		Group:    "metrics.k8s.io",
		Version:  "v1beta1",
		Resource: "nodes",
	}
	podMetricsGVR = schema.GroupVersionResource{
		Group:    "metrics.k8s.io",
		Version:  "v1beta1",
		Resource: "pods",
	}
)

// NodeUsageMetric 表示单个节点的实时 CPU 与内存用量（来自 metrics.k8s.io/v1beta1）。
type NodeUsageMetric struct {
	Name        string    `json:"name"`
	CPUMilli    int64     `json:"cpu_milli"`
	MemoryBytes int64     `json:"memory_bytes"`
	Timestamp   time.Time `json:"timestamp"`
	Window      string    `json:"window,omitempty"`
}

// NodeMetricsSnapshot 汇总集群节点实时指标，集群未安装 Metrics Server 时 Available=false 优雅降级。
type NodeMetricsSnapshot struct {
	Available bool                       `json:"available"`
	Items     map[string]NodeUsageMetric `json:"items"`
}

// ContainerUsageMetric 表示单个容器的实时 CPU 与内存用量。
type ContainerUsageMetric struct {
	Name        string `json:"name"`
	CPUMilli    int64  `json:"cpu_milli"`
	MemoryBytes int64  `json:"memory_bytes"`
}

// PodUsageMetric 表示单个 Pod 的实时 CPU 与内存聚合用量及各容器明细。
type PodUsageMetric struct {
	Name        string                 `json:"name"`
	Namespace   string                 `json:"namespace"`
	CPUMilli    int64                  `json:"cpu_milli"`
	MemoryBytes int64                  `json:"memory_bytes"`
	Containers  []ContainerUsageMetric `json:"containers"`
	Timestamp   time.Time              `json:"timestamp"`
}

// PodMetricsSnapshot 汇总命名空间（或全集群）Pod 实时指标，Key 为 "namespace/name"。
type PodMetricsSnapshot struct {
	Available bool                      `json:"available"`
	Items     map[string]PodUsageMetric `json:"items"`
}

// GetNodeMetrics 通过 metrics.k8s.io/v1beta1 读取全部节点的实时 CPU / 内存用量。
// 若目标集群未部署或不可访问 Metrics Server，返回 Available=false 且不返回错误以便前端优雅降级。
func GetNodeMetrics(ctx context.Context, dynClient dynamic.Interface) (NodeMetricsSnapshot, error) {
	list, err := dynClient.Resource(nodeMetricsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		if isMetricsUnavailable(err) {
			return NodeMetricsSnapshot{Available: false, Items: map[string]NodeUsageMetric{}}, nil
		}
		return NodeMetricsSnapshot{Available: false, Items: map[string]NodeUsageMetric{}}, err
	}

	items := make(map[string]NodeUsageMetric, len(list.Items))
	for i := range list.Items {
		m := parseNodeMetric(&list.Items[i])
		if m.Name != "" {
			items[m.Name] = m
		}
	}
	return NodeMetricsSnapshot{
		Available: true,
		Items:     items,
	}, nil
}

// GetPodMetrics 通过 metrics.k8s.io/v1beta1 读取指定命名空间（或 _all）下全部 Pod 的实时 CPU / 内存用量。
func GetPodMetrics(ctx context.Context, dynClient dynamic.Interface, namespace string) (PodMetricsSnapshot, error) {
	ns := strings.TrimSpace(namespace)
	var ri dynamic.ResourceInterface
	if ns == "" || ns == AllNamespaces {
		ri = dynClient.Resource(podMetricsGVR).Namespace(metav1.NamespaceAll)
	} else {
		if err := ValidateNamespaceName(ns); err != nil {
			return PodMetricsSnapshot{Available: false, Items: map[string]PodUsageMetric{}}, err
		}
		ri = dynClient.Resource(podMetricsGVR).Namespace(ns)
	}

	list, err := ri.List(ctx, metav1.ListOptions{})
	if err != nil {
		if isMetricsUnavailable(err) {
			return PodMetricsSnapshot{Available: false, Items: map[string]PodUsageMetric{}}, nil
		}
		return PodMetricsSnapshot{Available: false, Items: map[string]PodUsageMetric{}}, err
	}

	items := make(map[string]PodUsageMetric, len(list.Items))
	for i := range list.Items {
		m := parsePodMetric(&list.Items[i])
		if m.Name != "" {
			key := m.Namespace + "/" + m.Name
			items[key] = m
		}
	}
	return PodMetricsSnapshot{
		Available: true,
		Items:     items,
	}, nil
}

func isMetricsUnavailable(err error) bool {
	return apierrors.IsNotFound(err) ||
		apierrors.IsServiceUnavailable(err) ||
		apierrors.IsForbidden(err) ||
		apierrors.IsMethodNotSupported(err)
}

func parseNodeMetric(obj *unstructured.Unstructured) NodeUsageMetric {
	cpuStr, _, _ := unstructured.NestedString(obj.Object, "usage", "cpu")
	memStr, _, _ := unstructured.NestedString(obj.Object, "usage", "memory")
	tsStr, _, _ := unstructured.NestedString(obj.Object, "timestamp")
	winStr, _, _ := unstructured.NestedString(obj.Object, "window")

	var ts time.Time
	if tsStr != "" {
		ts, _ = time.Parse(time.RFC3339, tsStr)
	}

	return NodeUsageMetric{
		Name:        obj.GetName(),
		CPUMilli:    parseCPUMilli(cpuStr),
		MemoryBytes: parseMemoryBytes(memStr),
		Timestamp:   ts,
		Window:      winStr,
	}
}

func parsePodMetric(obj *unstructured.Unstructured) PodUsageMetric {
	tsStr, _, _ := unstructured.NestedString(obj.Object, "timestamp")
	var ts time.Time
	if tsStr != "" {
		ts, _ = time.Parse(time.RFC3339, tsStr)
	}

	rawContainers, _, _ := unstructured.NestedSlice(obj.Object, "containers")
	containers := make([]ContainerUsageMetric, 0, len(rawContainers))
	var totalCPU int64
	var totalMem int64
	for _, entry := range rawContainers {
		cm, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		cName, _ := cm["name"].(string)
		usage, _ := cm["usage"].(map[string]any)
		cpuStr, _ := usage["cpu"].(string)
		memStr, _ := usage["memory"].(string)
		cCPU := parseCPUMilli(cpuStr)
		cMem := parseMemoryBytes(memStr)
		totalCPU += cCPU
		totalMem += cMem
		containers = append(containers, ContainerUsageMetric{
			Name:        cName,
			CPUMilli:    cCPU,
			MemoryBytes: cMem,
		})
	}

	return PodUsageMetric{
		Name:        obj.GetName(),
		Namespace:   obj.GetNamespace(),
		CPUMilli:    totalCPU,
		MemoryBytes: totalMem,
		Containers:  containers,
		Timestamp:   ts,
	}
}

func parseCPUMilli(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	q, err := resource.ParseQuantity(raw)
	if err != nil {
		return 0
	}
	return q.MilliValue()
}

func parseMemoryBytes(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	q, err := resource.ParseQuantity(raw)
	if err != nil {
		return 0
	}
	return q.Value()
}
