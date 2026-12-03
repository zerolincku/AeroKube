package kubeclient

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/yaml"
)

const maxPodLogBytes int64 = 1 << 20 // 1 MiB 日志单次读取上限，避免大日志导致内存飙升

// PodContainerStatus 描述单个容器的就绪状态、重启次数及当前原因。
type PodContainerStatus struct {
	Name               string `json:"name"`
	Image              string `json:"image"`
	Ready              bool   `json:"ready"`
	RestartCount       int32  `json:"restart_count"`
	State              string `json:"state"`
	Reason             string `json:"reason,omitempty"`
	Message            string `json:"message,omitempty"`
	Init               bool   `json:"init,omitempty"`
	CPURequestMilli    int64  `json:"cpu_request_milli,omitempty"`
	CPULimitMilli      int64  `json:"cpu_limit_milli,omitempty"`
	MemoryRequestBytes int64  `json:"memory_request_bytes,omitempty"`
	MemoryLimitBytes   int64  `json:"memory_limit_bytes,omitempty"`
}

// PodSummary 表示 Pod 列表项，突出就绪比、重启次数、Pod IP 与调度节点。
type PodSummary struct {
	Name               string               `json:"name"`
	Namespace          string               `json:"namespace"`
	Status             string               `json:"status"`
	Phase              string               `json:"phase"`
	ReadyContainers    int                  `json:"ready_containers"`
	TotalContainers    int                  `json:"total_containers"`
	Restarts           int32                `json:"restarts"`
	PodIP              string               `json:"pod_ip"`
	HostIP             string               `json:"host_ip"`
	NodeName           string               `json:"node_name"`
	QoSClass           string               `json:"qos_class"`
	OwnerKind          string               `json:"owner_kind,omitempty"`
	OwnerName          string               `json:"owner_name,omitempty"`
	CPURequestMilli    int64                `json:"cpu_request_milli"`
	CPULimitMilli      int64                `json:"cpu_limit_milli"`
	MemoryRequestBytes int64                `json:"memory_request_bytes"`
	MemoryLimitBytes   int64                `json:"memory_limit_bytes"`
	Containers         []PodContainerStatus `json:"containers"`
	Labels             map[string]string    `json:"labels"`
	CreatedAt          time.Time            `json:"created_at"`
}

// PodDetail 表示单个 Pod 的完整排障信息与干净 YAML。
type PodDetail struct {
	PodSummary
	Annotations map[string]string   `json:"annotations"`
	Conditions  []WorkloadCondition `json:"conditions"`
	Reason      string              `json:"reason,omitempty"`
	Message     string              `json:"message,omitempty"`
	YAML        string              `json:"yaml"`
}

// PodLogsParams 控制容器日志拉取参数。
type PodLogsParams struct {
	Container    string
	TailLines    int64
	Timestamps   bool
	Previous     bool
	SinceSeconds *int64
}

// PodLogsResult 表示拉取到的容器日志内容与截断提示。
type PodLogsResult struct {
	PodName   string `json:"pod_name"`
	Namespace string `json:"namespace"`
	Container string `json:"container"`
	TailLines int64  `json:"tail_lines"`
	Truncated bool   `json:"truncated"`
	Content   string `json:"content"`
}

// K8sEventItem 表示 Kubernetes Event 诊断记录。
type K8sEventItem struct {
	Name         string    `json:"name"`
	Namespace    string    `json:"namespace"`
	Type         string    `json:"type"`
	Reason       string    `json:"reason"`
	Message      string    `json:"message"`
	Count        int32     `json:"count"`
	Source       string    `json:"source"`
	InvolvedKind string    `json:"involved_kind"`
	InvolvedName string    `json:"involved_name"`
	FirstSeen    time.Time `json:"first_seen"`
	LastSeen     time.Time `json:"last_seen"`
}

// ListPods 查询命名空间（或全部命名空间 _all）下符合可选 labelSelector 的 Pod 列表。
func ListPods(ctx context.Context, client kubernetes.Interface, namespace, labelSelector string) ([]PodSummary, error) {
	targetNS, err := resolveListNamespace(namespace)
	if err != nil {
		return nil, err
	}
	opts := metav1.ListOptions{
		LabelSelector: strings.TrimSpace(labelSelector),
	}
	list, err := client.CoreV1().Pods(targetNS).List(ctx, opts)
	if err != nil {
		return nil, err
	}

	items := make([]PodSummary, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, toPodSummary(&list.Items[i]))
	}
	slices.SortFunc(items, func(a, b PodSummary) int {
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

// GetPod 获取单个 Pod 详情、容器运行状态、调度条件与干净 YAML。
func GetPod(ctx context.Context, client kubernetes.Interface, namespace, name string) (PodDetail, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return PodDetail{}, err
	}
	pod, err := client.CoreV1().Pods(namespace).Get(ctx, strings.TrimSpace(name), metav1.GetOptions{})
	if err != nil {
		return PodDetail{}, err
	}
	conds := make([]WorkloadCondition, 0, len(pod.Status.Conditions))
	for _, c := range pod.Status.Conditions {
		conds = append(conds, WorkloadCondition{
			Type:    string(c.Type),
			Status:  string(c.Status),
			Reason:  c.Reason,
			Message: c.Message,
		})
	}

	clean := pod.DeepCopy()
	clean.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"}
	clean.ManagedFields = nil
	rawYAML, err := yaml.Marshal(clean)
	if err != nil {
		return PodDetail{}, fmt.Errorf("marshal pod yaml: %w", err)
	}

	return PodDetail{
		PodSummary:  toPodSummary(pod),
		Annotations: copyStringMap(pod.Annotations),
		Conditions:  conds,
		Reason:      pod.Status.Reason,
		Message:     pod.Status.Message,
		YAML:        string(rawYAML),
	}, nil
}

// GetPodLogs 拉取指定 Pod 与容器的标准输出日志，多容器 Pod 未显式指定容器时默认选择首个业务容器。
func GetPodLogs(ctx context.Context, client kubernetes.Interface, namespace, podName string, params PodLogsParams) (PodLogsResult, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return PodLogsResult{}, err
	}
	podName = strings.TrimSpace(podName)
	containerName := strings.TrimSpace(params.Container)

	if containerName == "" {
		pod, err := client.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
		if err != nil {
			return PodLogsResult{}, err
		}
		if len(pod.Spec.Containers) > 0 {
			containerName = pod.Spec.Containers[0].Name
		} else if len(pod.Spec.InitContainers) > 0 {
			containerName = pod.Spec.InitContainers[0].Name
		}
	}

	tailLines := params.TailLines
	if tailLines <= 0 {
		tailLines = 200
	} else if tailLines > 2000 {
		tailLines = 2000
	}

	var sinceSeconds *int64
	if params.SinceSeconds != nil && *params.SinceSeconds > 0 {
		v := *params.SinceSeconds
		sinceSeconds = &v
	}
	limitBytes := maxPodLogBytes + 1
	opts := &corev1.PodLogOptions{
		Container:    containerName,
		TailLines:    &tailLines,
		Timestamps:   params.Timestamps,
		Previous:     params.Previous,
		SinceSeconds: sinceSeconds,
		LimitBytes:   &limitBytes,
	}

	stream, err := client.CoreV1().Pods(namespace).GetLogs(podName, opts).Stream(ctx)
	if err != nil {
		return PodLogsResult{}, err
	}
	defer func() { _ = stream.Close() }()

	raw, err := io.ReadAll(io.LimitReader(stream, maxPodLogBytes+1))
	if err != nil {
		return PodLogsResult{}, err
	}
	truncated := int64(len(raw)) > maxPodLogBytes
	if truncated {
		raw = raw[:maxPodLogBytes]
	}

	return PodLogsResult{
		PodName:   podName,
		Namespace: namespace,
		Container: containerName,
		TailLines: tailLines,
		Truncated: truncated,
		Content:   string(raw),
	}, nil
}

// StreamPodLogs 通过 Kubernetes PodLogs(Follow: true) 持续流式推送日志行，直到 ctx 取消或容器流结束。
func StreamPodLogs(
	ctx context.Context,
	client kubernetes.Interface,
	namespace string,
	podName string,
	params PodLogsParams,
	onLine func(line string) error,
) error {
	if err := ValidateNamespaceName(namespace); err != nil {
		return err
	}
	podName = strings.TrimSpace(podName)
	containerName := strings.TrimSpace(params.Container)

	if containerName == "" {
		pod, err := client.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
		if err != nil {
			return err
		}
		if len(pod.Spec.Containers) > 0 {
			containerName = pod.Spec.Containers[0].Name
		} else if len(pod.Spec.InitContainers) > 0 {
			containerName = pod.Spec.InitContainers[0].Name
		}
	}

	tailLines := params.TailLines
	if tailLines <= 0 {
		tailLines = 200
	} else if tailLines > 2000 {
		tailLines = 2000
	}

	var sinceSeconds *int64
	if params.SinceSeconds != nil && *params.SinceSeconds > 0 {
		v := *params.SinceSeconds
		sinceSeconds = &v
	}

	opts := &corev1.PodLogOptions{
		Container:    containerName,
		TailLines:    &tailLines,
		Timestamps:   params.Timestamps,
		Previous:     params.Previous,
		SinceSeconds: sinceSeconds,
		Follow:       !params.Previous,
	}

	stream, err := client.CoreV1().Pods(namespace).GetLogs(podName, opts).Stream(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = stream.Close()
		case <-done:
		}
	}()

	const maxStreamLineBytes = 256 * 1024
	const maxRetainedLineBufCap = 64 * 1024
	reader := bufio.NewReaderSize(stream, 32*1024)
	var lineBuf []byte
	var truncated bool
	for {
		chunk, readErr := reader.ReadSlice('\n')
		if len(chunk) > 0 {
			if len(lineBuf) < maxStreamLineBytes {
				remain := maxStreamLineBytes - len(lineBuf)
				if len(chunk) > remain {
					lineBuf = append(lineBuf, chunk[:remain]...)
					truncated = true
				} else {
					lineBuf = append(lineBuf, chunk...)
				}
			} else {
				truncated = true
			}
		}
		if errors.Is(readErr, bufio.ErrBufferFull) {
			continue
		}
		if len(lineBuf) > 0 {
			if truncated {
				lineBuf = append(lineBuf, "... [truncated]\n"...)
			}
			if err := onLine(string(lineBuf)); err != nil {
				return err
			}
			if cap(lineBuf) > maxRetainedLineBufCap {
				lineBuf = nil
			} else {
				lineBuf = lineBuf[:0]
			}
			truncated = false
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) || ctx.Err() != nil {
				return nil
			}
			return readErr
		}
	}
}

// ListEvents 查询命名空间（或全部命名空间 _all）内的 Kubernetes Events。
func ListEvents(ctx context.Context, client kubernetes.Interface, namespace, involvedKind, involvedName string) ([]K8sEventItem, error) {
	targetNS, err := resolveListNamespace(namespace)
	if err != nil {
		return nil, err
	}
	selectors := fields.Set{}
	if k := strings.TrimSpace(involvedKind); k != "" {
		selectors["involvedObject.kind"] = k
	}
	if n := strings.TrimSpace(involvedName); n != "" {
		selectors["involvedObject.name"] = n
	}

	list, err := client.CoreV1().Events(targetNS).List(ctx, metav1.ListOptions{
		FieldSelector: selectors.AsSelector().String(),
	})
	if err != nil {
		return nil, err
	}

	items := make([]K8sEventItem, 0, len(list.Items))
	for i := range list.Items {
		ev := &list.Items[i]
		firstSeen := ev.FirstTimestamp.Time
		if firstSeen.IsZero() {
			firstSeen = ev.EventTime.Time
		}
		if firstSeen.IsZero() {
			firstSeen = ev.CreationTimestamp.Time
		}
		lastSeen := ev.LastTimestamp.Time
		if lastSeen.IsZero() {
			lastSeen = ev.EventTime.Time
		}
		if lastSeen.IsZero() {
			lastSeen = firstSeen
		}
		count := ev.Count
		if count <= 0 && ev.Series != nil {
			count = ev.Series.Count
		}
		if count <= 0 {
			count = 1
		}
		source := ev.Source.Component
		if source != "" && ev.Source.Host != "" {
			source = fmt.Sprintf("%s (%s)", source, ev.Source.Host)
		} else if source == "" {
			source = ev.ReportingController
		}
		items = append(items, K8sEventItem{
			Name:         ev.Name,
			Namespace:    ev.Namespace,
			Type:         ev.Type,
			Reason:       ev.Reason,
			Message:      ev.Message,
			Count:        count,
			Source:       source,
			InvolvedKind: ev.InvolvedObject.Kind,
			InvolvedName: ev.InvolvedObject.Name,
			FirstSeen:    firstSeen,
			LastSeen:     lastSeen,
		})
	}

	slices.SortFunc(items, func(a, b K8sEventItem) int {
		if c := b.LastSeen.Compare(a.LastSeen); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Namespace, b.Namespace); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return items, nil
}

func toPodSummary(pod *corev1.Pod) PodSummary {
	containers := make([]PodContainerStatus, 0, len(pod.Spec.InitContainers)+len(pod.Spec.Containers))
	initStatuses := indexContainerStatuses(pod.Status.InitContainerStatuses)
	appStatuses := indexContainerStatuses(pod.Status.ContainerStatuses)

	var restarts int32
	for _, c := range pod.Spec.InitContainers {
		st, ok := initStatuses[c.Name]
		item := buildContainerStatus(c.Name, c.Image, true, st, ok)
		restarts += item.RestartCount
		containers = append(containers, item)
	}

	readyCount := 0
	var (
		totalCPUReq int64
		totalCPULim int64
		totalMemReq int64
		totalMemLim int64
	)
	for _, c := range pod.Spec.Containers {
		st, ok := appStatuses[c.Name]
		item := buildContainerStatus(c.Name, c.Image, false, st, ok)
		if q, ok := c.Resources.Requests[corev1.ResourceCPU]; ok {
			item.CPURequestMilli = q.MilliValue()
			totalCPUReq += item.CPURequestMilli
		}
		if q, ok := c.Resources.Limits[corev1.ResourceCPU]; ok {
			item.CPULimitMilli = q.MilliValue()
			totalCPULim += item.CPULimitMilli
		}
		if q, ok := c.Resources.Requests[corev1.ResourceMemory]; ok {
			item.MemoryRequestBytes = q.Value()
			totalMemReq += item.MemoryRequestBytes
		}
		if q, ok := c.Resources.Limits[corev1.ResourceMemory]; ok {
			item.MemoryLimitBytes = q.Value()
			totalMemLim += item.MemoryLimitBytes
		}
		if item.Ready {
			readyCount++
		}
		restarts += item.RestartCount
		containers = append(containers, item)
	}

	var ownerKind, ownerName string
	for _, ref := range pod.OwnerReferences {
		if ref.Controller != nil && *ref.Controller {
			ownerKind = ref.Kind
			ownerName = ref.Name
			break
		}
		if ownerName == "" {
			ownerKind = ref.Kind
			ownerName = ref.Name
		}
	}

	return PodSummary{
		Name:               pod.Name,
		Namespace:          pod.Namespace,
		Status:             computePodDisplayStatus(pod),
		Phase:              string(pod.Status.Phase),
		ReadyContainers:    readyCount,
		TotalContainers:    len(pod.Spec.Containers),
		Restarts:           restarts,
		PodIP:              pod.Status.PodIP,
		HostIP:             pod.Status.HostIP,
		NodeName:           pod.Spec.NodeName,
		QoSClass:           string(pod.Status.QOSClass),
		OwnerKind:          ownerKind,
		OwnerName:          ownerName,
		CPURequestMilli:    totalCPUReq,
		CPULimitMilli:      totalCPULim,
		MemoryRequestBytes: totalMemReq,
		MemoryLimitBytes:   totalMemLim,
		Containers:         containers,
		Labels:             copyStringMap(pod.Labels),
		CreatedAt:          pod.CreationTimestamp.Time,
	}
}

func indexContainerStatuses(list []corev1.ContainerStatus) map[string]corev1.ContainerStatus {
	out := make(map[string]corev1.ContainerStatus, len(list))
	for i := range list {
		out[list[i].Name] = list[i]
	}
	return out
}

func buildContainerStatus(name, image string, isInit bool, st corev1.ContainerStatus, ok bool) PodContainerStatus {
	item := PodContainerStatus{
		Name:  name,
		Image: image,
		Init:  isInit,
		State: "Waiting",
	}
	if !ok {
		return item
	}
	item.Ready = st.Ready
	item.RestartCount = st.RestartCount
	switch {
	case st.State.Running != nil:
		item.State = "Running"
	case st.State.Waiting != nil:
		item.State = "Waiting"
		item.Reason = st.State.Waiting.Reason
		item.Message = st.State.Waiting.Message
	case st.State.Terminated != nil:
		item.State = "Terminated"
		item.Reason = st.State.Terminated.Reason
		item.Message = st.State.Terminated.Message
	}
	return item
}

// computePodDisplayStatus 对齐 kubectl / KubeSphere 对 Pod 实际展示状态的推导规则。
func computePodDisplayStatus(pod *corev1.Pod) string {
	if pod.DeletionTimestamp != nil {
		return "Terminating"
	}
	reason := string(pod.Status.Phase)
	if pod.Status.Reason != "" {
		reason = pod.Status.Reason
	}

	sidecarInitContainers := make(map[string]bool, len(pod.Spec.InitContainers))
	for i := range pod.Spec.InitContainers {
		c := &pod.Spec.InitContainers[i]
		if c.RestartPolicy != nil && *c.RestartPolicy == corev1.ContainerRestartPolicyAlways {
			sidecarInitContainers[c.Name] = true
		}
	}

	for i, initSt := range pod.Status.InitContainerStatuses {
		switch {
		case initSt.State.Terminated != nil && initSt.State.Terminated.ExitCode == 0:
			continue
		case sidecarInitContainers[initSt.Name] && initSt.State.Running != nil && initSt.Started != nil && *initSt.Started:
			// Native Sidecar initContainer 启动就绪后常驻运行，不再阻碍 Pod 进入业务容器阶段
			continue
		case initSt.State.Terminated != nil:
			if initSt.State.Terminated.Reason != "" {
				return "Init:" + initSt.State.Terminated.Reason
			}
			return fmt.Sprintf("Init:ExitCode:%d", initSt.State.Terminated.ExitCode)
		case initSt.State.Waiting != nil && initSt.State.Waiting.Reason != "" && initSt.State.Waiting.Reason != "PodInitializing":
			return "Init:" + initSt.State.Waiting.Reason
		default:
			return fmt.Sprintf("Init:%d/%d", i, len(pod.Spec.InitContainers))
		}
	}

	hasRunning := false
	for i := len(pod.Status.ContainerStatuses) - 1; i >= 0; i-- {
		cs := pod.Status.ContainerStatuses[i]
		if cs.State.Waiting != nil && cs.State.Waiting.Reason != "" {
			reason = cs.State.Waiting.Reason
		} else if cs.State.Terminated != nil && cs.State.Terminated.Reason != "" {
			reason = cs.State.Terminated.Reason
		} else if cs.State.Terminated != nil && cs.State.Terminated.ExitCode != 0 {
			reason = fmt.Sprintf("ExitCode:%d", cs.State.Terminated.ExitCode)
		} else if cs.Ready && cs.State.Running != nil {
			hasRunning = true
		}
	}

	if reason == "Completed" && hasRunning {
		if hasPodReadyCondition(pod.Status.Conditions) {
			return "Running"
		}
		return "NotReady"
	}
	if reason == "" {
		return "Unknown"
	}
	return reason
}

func hasPodReadyCondition(conditions []corev1.PodCondition) bool {
	for _, c := range conditions {
		if c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue {
			return true
		}
	}
	return false
}
