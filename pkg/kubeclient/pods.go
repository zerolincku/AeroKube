package kubeclient

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/streaming/pkg/httpstream"
)

const (
	maxPodLogBytes        int64 = 1 << 20
	maxPodExecOutputBytes       = 64 << 10
	maxPodListOutputBytes       = 4 << 20
	maxPodStderrBytes           = 16 << 10
	maxPodDownloadBytes         = 100 << 20
)

type (
	// ContainerTerminationInfo 描述容器最近一次终止原因与退出码。
	ContainerTerminationInfo struct {
		Reason     string     `json:"reason,omitempty"`
		Message    string     `json:"message,omitempty"`
		ExitCode   int32      `json:"exit_code"`
		Signal     int32      `json:"signal,omitempty"`
		StartedAt  *time.Time `json:"started_at,omitempty"`
		FinishedAt *time.Time `json:"finished_at,omitempty"`
	}
	// PodContainerStatus 描述单个容器的就绪状态、重启次数及当前原因。
	PodContainerStatus struct {
		Name                 string                    `json:"name"`
		Image                string                    `json:"image"`
		Ready                bool                      `json:"ready"`
		RestartCount         int32                     `json:"restart_count"`
		State                string                    `json:"state"`
		Reason               string                    `json:"reason,omitempty"`
		Message              string                    `json:"message,omitempty"`
		Init                 bool                      `json:"init,omitempty"`
		Ephemeral            bool                      `json:"ephemeral,omitempty"`
		ExitCode             *int32                    `json:"exit_code,omitempty"`
		StartedAt            *time.Time                `json:"started_at,omitempty"`
		ContainerID          string                    `json:"container_id,omitempty"`
		LastTerminationState *ContainerTerminationInfo `json:"last_termination_state,omitempty"`
		CPURequestMilli         int64                     `json:"cpu_request_milli,omitempty"`
		CPULimitMilli           int64                     `json:"cpu_limit_milli,omitempty"`
		MemoryRequestBytes      int64                     `json:"memory_request_bytes,omitempty"`
		MemoryLimitBytes        int64                     `json:"memory_limit_bytes,omitempty"`
		EphemeralStorageRequest string                    `json:"ephemeral_storage_request,omitempty"`
		EphemeralStorageLimit   string                    `json:"ephemeral_storage_limit,omitempty"`
		ExtendedRequests        map[string]string         `json:"extended_requests,omitempty"`
		ExtendedLimits          map[string]string         `json:"extended_limits,omitempty"`
	}
	// PodNetworkInterface 描述 Multus / CNI 附加网络接口状态。
	PodNetworkInterface struct {
		Name      string   `json:"name"`
		Interface string   `json:"interface,omitempty"`
		IPs       []string `json:"ips,omitempty"`
		MAC       string   `json:"mac,omitempty"`
		Default   bool     `json:"default,omitempty"`
		PCIAddr   string   `json:"pci_address,omitempty"`
	}
	// PodNetworkInfo 描述 Pod 级网络配置、带宽限速与多网卡信息。
	PodNetworkInfo struct {
		HostNetwork       bool                  `json:"host_network,omitempty"`
		DNSPolicy         string                `json:"dns_policy,omitempty"`
		IngressBandwidth  string                `json:"ingress_bandwidth,omitempty"`
		EgressBandwidth   string                `json:"egress_bandwidth,omitempty"`
		RequestedNetworks []string              `json:"requested_networks,omitempty"`
		Interfaces        []PodNetworkInterface `json:"interfaces,omitempty"`
	}
	// PodSummary 表示 Pod 列表项。
	PodSummary struct {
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
		ExtendedRequests   map[string]string    `json:"extended_requests,omitempty"`
		ExtendedLimits     map[string]string    `json:"extended_limits,omitempty"`
		Containers         []PodContainerStatus `json:"containers"`
		Labels             map[string]string    `json:"labels"`
		CreatedAt          time.Time            `json:"created_at"`
	}
	// PodDetail 表示单个 Pod 的完整排障信息与干净 YAML。
	PodDetail struct {
		PodSummary
		Annotations         map[string]string    `json:"annotations"`
		Conditions          []WorkloadCondition  `json:"conditions"`
		Reason              string               `json:"reason,omitempty"`
		Message             string               `json:"message,omitempty"`
		PodIPs              []string             `json:"pod_ips,omitempty"`
		HostIPs             []string             `json:"host_ips,omitempty"`
		NetworkInfo         *PodNetworkInfo      `json:"network_info,omitempty"`
		StartTime           *time.Time           `json:"start_time,omitempty"`
		DeletionTimestamp   *time.Time           `json:"deletion_timestamp,omitempty"`
		Finalizers          []string             `json:"finalizers,omitempty"`
		ServiceAccountName  string               `json:"service_account_name,omitempty"`
		NodeSelector        map[string]string    `json:"node_selector,omitempty"`
		Tolerations         []PodTolerationSpec  `json:"tolerations,omitempty"`
		Volumes             []PodVolumeSpec      `json:"volumes,omitempty"`
		EphemeralContainers []PodContainerStatus `json:"ephemeral_containers,omitempty"`
		YAML                string               `json:"yaml"`
	}
	// PodLogsParams 控制容器日志拉取参数。
	PodLogsParams struct {
		Container            string
		TailLines            int64
		Timestamps, Previous bool
		SinceSeconds         *int64
	}
	// PodLogsResult 表示拉取到的容器日志内容与截断提示。
	PodLogsResult struct {
		PodName   string `json:"pod_name"`
		Namespace string `json:"namespace"`
		Container string `json:"container"`
		TailLines int64  `json:"tail_lines"`
		Truncated bool   `json:"truncated"`
		Content   string `json:"content"`
	}
	// K8sEventItem 表示 Kubernetes Event 诊断记录。
	K8sEventItem struct {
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
	// TerminalSize 描述 Web Terminal 窗口尺寸。
	TerminalSize struct{ Cols, Rows uint16 }
	// ChannelSizeQueue 将外部窗口大小通道适配为 remotecommand.TerminalSizeQueue。
	ChannelSizeQueue struct {
		ch  <-chan TerminalSize
		ctx context.Context
	}
	// PodFileEntry 描述容器目录中的单个文件或目录条目。
	PodFileEntry struct {
		Name, Path, Mode string
		Size             int64
		ModTime          string
		IsDir, IsSymlink bool
	}
	limitedBuffer struct {
		mu        sync.Mutex
		buf       bytes.Buffer
		limit     int
		truncated bool
	}
)

func (s PodSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}

// NewChannelSizeQueue 构造支持上下文取消的终端窗口大小队列。
func NewChannelSizeQueue(ctx context.Context, ch <-chan TerminalSize) *ChannelSizeQueue {
	return &ChannelSizeQueue{ch: ch, ctx: ctx}
}

// Next 返回下一次终端窗口大小变化；通道关闭或上下文取消时返回 nil。
func (q *ChannelSizeQueue) Next() *remotecommand.TerminalSize {
	if q == nil || q.ch == nil {
		return nil
	}
	var done <-chan struct{}
	if q.ctx != nil {
		done = q.ctx.Done()
	}
	select {
	case <-done:
		return nil
	case sz, ok := <-q.ch:
		return cond(ok, &remotecommand.TerminalSize{Width: sz.Cols, Height: sz.Rows}, nil)
	}
}

// ListPods 查询命名空间（或 _all）下符合可选 labelSelector 的 Pod 列表。
func ListPods(ctx context.Context, c kubernetes.Interface, ns, labelSelector string) ([]PodSummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{LabelSelector: strings.TrimSpace(labelSelector)}, c.CoreV1().Pods, func(l *corev1.PodList) []corev1.Pod { return l.Items }, toPodSummary, sortCreatedNSName[PodSummary])
}

// GetPod 获取单个 Pod 详情、容器运行状态、调度条件与干净 YAML。
func GetPod(ctx context.Context, c kubernetes.Interface, ns, name string) (PodDetail, error) {
	return getTypedDetail[corev1.Pod](ctx, ns, name, "v1", "Pod", true, false, c.CoreV1().Pods(ns), func(pod *corev1.Pod, y string) (PodDetail, error) {
		return buildPodDetail(pod, y), nil
	})
}

func buildPodDetail(pod *corev1.Pod, y string) PodDetail {
	podIPs := make([]string, 0, len(pod.Status.PodIPs))
	for _, p := range pod.Status.PodIPs {
		if p.IP != "" {
			podIPs = append(podIPs, p.IP)
		}
	}
	if len(podIPs) == 0 && pod.Status.PodIP != "" {
		podIPs = append(podIPs, pod.Status.PodIP)
	}
	hostIPs := make([]string, 0, len(pod.Status.HostIPs))
	for _, h := range pod.Status.HostIPs {
		if h.IP != "" {
			hostIPs = append(hostIPs, h.IP)
		}
	}
	if len(hostIPs) == 0 && pod.Status.HostIP != "" {
		hostIPs = append(hostIPs, pod.Status.HostIP)
	}
	ephemStatuses := make(map[string]corev1.ContainerStatus, len(pod.Status.EphemeralContainerStatuses))
	for i := range pod.Status.EphemeralContainerStatuses {
		ephemStatuses[pod.Status.EphemeralContainerStatuses[i].Name] = pod.Status.EphemeralContainerStatuses[i]
	}
	var ephemContainers []PodContainerStatus
	for i := range pod.Spec.EphemeralContainers {
		ec := &pod.Spec.EphemeralContainers[i]
		item := PodContainerStatus{
			Name:      ec.Name,
			Image:     ec.Image,
			Ephemeral: true,
			State:     "Waiting",
		}
		if st, ok := ephemStatuses[ec.Name]; ok {
			populateContainerStatusFields(&item, st)
		}
		ephemContainers = append(ephemContainers, item)
	}
	return PodDetail{
		PodSummary:  toPodSummary(pod),
		Annotations: copyStringMap(pod.Annotations),
		Conditions: mapSlice(pod.Status.Conditions, func(x *corev1.PodCondition) WorkloadCondition {
			return WorkloadCondition{string(x.Type), string(x.Status), x.Reason, x.Message}
		}),
		Reason:              pod.Status.Reason,
		Message:             pod.Status.Message,
		PodIPs:              podIPs,
		HostIPs:             hostIPs,
		NetworkInfo:         extractPodNetworkInfo(pod),
		StartTime:           metaTimePtr(pod.Status.StartTime),
		DeletionTimestamp:   metaTimePtr(pod.DeletionTimestamp),
		Finalizers:          slices.Clone(pod.Finalizers),
		ServiceAccountName:  cmp.Or(pod.Spec.ServiceAccountName, pod.Spec.DeprecatedServiceAccount),
		NodeSelector:        copyStringMap(pod.Spec.NodeSelector),
		Tolerations:         extractPodTolerations(pod.Spec.Tolerations),
		Volumes:             extractPodVolumesFromSpec(pod.Spec),
		EphemeralContainers: ephemContainers,
		YAML:                y,
	}
}
func openPodLogStream(ctx context.Context, c kubernetes.Interface, ns, podName string, params PodLogsParams, follow bool, limitBytes int64) (string, string, int64, io.ReadCloser, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return "", "", 0, nil, err
	}
	podName, container := strings.TrimSpace(podName), strings.TrimSpace(params.Container)
	if container == "" {
		pod, err := c.CoreV1().Pods(ns).Get(ctx, podName, metav1.GetOptions{})
		if err != nil {
			return "", "", 0, nil, err
		}
		if all := slices.Concat(pod.Spec.Containers, pod.Spec.InitContainers); len(all) > 0 {
			container = all[0].Name
		}
	}
	tailLines := cmp.Or(min(max(params.TailLines, 0), 2000), int64(200))
	opts := &corev1.PodLogOptions{Container: container, TailLines: &tailLines, Timestamps: params.Timestamps, Previous: params.Previous, Follow: follow, LimitBytes: cond(limitBytes > 0, &limitBytes, nil)}
	if params.SinceSeconds != nil && *params.SinceSeconds > 0 {
		v := *params.SinceSeconds
		opts.SinceSeconds = &v
	}
	stream, err := c.CoreV1().Pods(ns).GetLogs(podName, opts).Stream(ctx)
	return podName, container, tailLines, stream, err
}

// GetPodLogs 拉取指定 Pod 与容器的标准输出日志（支持 container="__all__" 多容器聚合）。
func GetPodLogs(ctx context.Context, c kubernetes.Interface, ns, podName string, params PodLogsParams) (PodLogsResult, error) {
	if strings.TrimSpace(params.Container) == "__all__" {
		return getAllPodContainersLogs(ctx, c, ns, podName, params)
	}
	podName, container, tailLines, stream, err := openPodLogStream(ctx, c, ns, podName, params, false, maxPodLogBytes+1)
	if err != nil {
		return PodLogsResult{}, err
	}
	defer func() { _ = stream.Close() }()
	raw, err := io.ReadAll(io.LimitReader(stream, maxPodLogBytes+1))
	return mapErr(raw, err, func(b []byte) PodLogsResult {
		return PodLogsResult{podName, ns, container, tailLines, int64(len(b)) > maxPodLogBytes, string(b[:min(int64(len(b)), maxPodLogBytes)])}
	})
}

func getAllPodContainersLogs(ctx context.Context, c kubernetes.Interface, ns, podName string, params PodLogsParams) (PodLogsResult, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return PodLogsResult{}, err
	}
	podName = strings.TrimSpace(podName)
	if podName == "" {
		return PodLogsResult{}, errors.New("pod name is required")
	}
	pod, err := c.CoreV1().Pods(ns).Get(ctx, podName, metav1.GetOptions{})
	if err != nil {
		return PodLogsResult{}, err
	}
	specs := pod.Spec.Containers
	if len(specs) == 0 {
		specs = pod.Spec.InitContainers
	}
	tailLines := cmp.Or(min(max(params.TailLines, 0), 2000), int64(200))
	if len(specs) == 0 {
		return PodLogsResult{PodName: podName, Namespace: ns, Container: "__all__", TailLines: tailLines}, nil
	}

	var combined bytes.Buffer
	var truncated bool
	var firstErr error
	succeeded := 0
	for _, sp := range specs {
		cParams := params
		cParams.Container = sp.Name
		_, _, _, stream, sErr := openPodLogStream(ctx, c, ns, podName, cParams, false, maxPodLogBytes+1)
		if sErr != nil {
			if firstErr == nil {
				firstErr = sErr
			}
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(stream, maxPodLogBytes+1))
		_ = stream.Close()
		if readErr != nil {
			if firstErr == nil {
				firstErr = readErr
			}
			continue
		}
		succeeded++
		if int64(len(raw)) > maxPodLogBytes {
			truncated = true
			raw = raw[:maxPodLogBytes]
		}
		text := string(raw)
		if text == "" {
			continue
		}
		prefix := "[" + sp.Name + "] "
		for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
			if int64(combined.Len()+len(prefix)+len(line)+1) > maxPodLogBytes {
				truncated = true
				break
			}
			combined.WriteString(prefix)
			combined.WriteString(line)
			combined.WriteByte('\n')
		}
	}
	if succeeded == 0 && firstErr != nil {
		return PodLogsResult{}, firstErr
	}
	return PodLogsResult{
		PodName:   podName,
		Namespace: ns,
		Container: "__all__",
		TailLines: tailLines,
		Truncated: truncated,
		Content:   combined.String(),
	}, nil
}

// StreamPodLogs 通过 PodLogs(Follow: true) 持续流式推送日志行。
func StreamPodLogs(ctx context.Context, c kubernetes.Interface, ns, podName string, params PodLogsParams, onLine func(line string) error) error {
	_, _, _, stream, err := openPodLogStream(ctx, c, ns, podName, params, !params.Previous, 0)
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	defer context.AfterFunc(ctx, func() { _ = stream.Close() })()
	const maxLineBytes, maxBufCap = 256 * 1024, 64 * 1024
	reader, lineBuf, truncated := bufio.NewReaderSize(stream, 32*1024), []byte(nil), false
	for {
		chunk, readErr := reader.ReadSlice('\n')
		if len(chunk) > 0 {
			if remain := maxLineBytes - len(lineBuf); len(chunk) > remain {
				lineBuf, truncated = append(lineBuf, chunk[:max(remain, 0)]...), true
			} else {
				lineBuf = append(lineBuf, chunk...)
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
			lineBuf, truncated = cond(cap(lineBuf) > maxBufCap, []byte(nil), lineBuf[:0]), false
		}
		if readErr != nil {
			return cond(errors.Is(readErr, io.EOF) || ctx.Err() != nil, nil, readErr)
		}
	}
}

// ListEvents 查询命名空间（或 _all）内的 Kubernetes Events。
func ListEvents(ctx context.Context, c kubernetes.Interface, ns, involvedKind, involvedName string) ([]K8sEventItem, error) {
	selectors := fields.Set{}
	if k := strings.TrimSpace(involvedKind); k != "" {
		selectors["involvedObject.kind"] = k
	}
	if n := strings.TrimSpace(involvedName); n != "" {
		selectors["involvedObject.name"] = n
	}
	return listNSClient(ctx, ns, metav1.ListOptions{FieldSelector: selectors.AsSelector().String()}, c.CoreV1().Events,
		func(l *corev1.EventList) []corev1.Event { return l.Items },
		func(ev *corev1.Event) K8sEventItem {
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
			return K8sEventItem{ev.Name, ev.Namespace, ev.Type, ev.Reason, ev.Message, max(count, 1), src, ev.InvolvedObject.Kind, ev.InvolvedObject.Name, firstSeen, firstNonZeroTime(ev.LastTimestamp.Time, seriesLastObserved, ev.EventTime.Time, firstSeen)}
		},
		func(items []K8sEventItem) {
			sortByCreatedNSName(items, func(e K8sEventItem) (time.Time, string, string) { return e.LastSeen, e.Namespace, e.Name })
		})
}
func firstNonZeroTime(ts ...time.Time) time.Time {
	for _, t := range ts {
		if !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}
func populateContainerStatusFields(item *PodContainerStatus, st corev1.ContainerStatus) {
	item.Ready, item.RestartCount, item.ContainerID = st.Ready, st.RestartCount, st.ContainerID
	switch {
	case st.State.Running != nil:
		item.State = "Running"
		item.StartedAt = metaTimePtr(&st.State.Running.StartedAt)
	case st.State.Waiting != nil:
		item.State, item.Reason, item.Message = "Waiting", st.State.Waiting.Reason, st.State.Waiting.Message
	case st.State.Terminated != nil:
		item.State, item.Reason, item.Message = "Terminated", st.State.Terminated.Reason, st.State.Terminated.Message
		ec := st.State.Terminated.ExitCode
		item.ExitCode = &ec
		item.StartedAt = metaTimePtr(&st.State.Terminated.StartedAt)
	}
	if last := st.LastTerminationState.Terminated; last != nil {
		item.LastTerminationState = &ContainerTerminationInfo{
			Reason:     last.Reason,
			Message:    last.Message,
			ExitCode:   last.ExitCode,
			Signal:     last.Signal,
			StartedAt:  metaTimePtr(&last.StartedAt),
			FinishedAt: metaTimePtr(&last.FinishedAt),
		}
	}
}

func toPodSummary(pod *corev1.Pod) PodSummary {
	containers := make([]PodContainerStatus, 0, len(pod.Spec.InitContainers)+len(pod.Spec.Containers))
	var restarts int32
	var readyCount int
	var totalCPUReq, totalCPULim, totalMemReq, totalMemLim int64
	for _, g := range []struct {
		specs  []corev1.Container
		list   []corev1.ContainerStatus
		isInit bool
	}{{pod.Spec.InitContainers, pod.Status.InitContainerStatuses, true}, {pod.Spec.Containers, pod.Status.ContainerStatuses, false}} {
		statuses := make(map[string]corev1.ContainerStatus, len(g.list))
		for i := range g.list {
			statuses[g.list[i].Name] = g.list[i]
		}
		for _, c := range g.specs {
			item := PodContainerStatus{Name: c.Name, Image: c.Image, Init: g.isInit, State: "Waiting"}
			if st, ok := statuses[c.Name]; ok {
				populateContainerStatusFields(&item, st)
			}
			item.CPURequestMilli, item.CPULimitMilli = qtyLookup(c.Resources.Requests, true, corev1.ResourceCPU), qtyLookup(c.Resources.Limits, true, corev1.ResourceCPU)
			item.MemoryRequestBytes, item.MemoryLimitBytes = qtyLookup(c.Resources.Requests, false, corev1.ResourceMemory), qtyLookup(c.Resources.Limits, false, corev1.ResourceMemory)
			item.EphemeralStorageRequest = quantityString(c.Resources.Requests, corev1.ResourceEphemeralStorage)
			item.EphemeralStorageLimit = quantityString(c.Resources.Limits, corev1.ResourceEphemeralStorage)
			item.ExtendedRequests = extractExtendedResources(c.Resources.Requests)
			item.ExtendedLimits = extractExtendedResources(c.Resources.Limits)
			if !g.isInit {
				totalCPUReq, totalCPULim, totalMemReq, totalMemLim = totalCPUReq+item.CPURequestMilli, totalCPULim+item.CPULimitMilli, totalMemReq+item.MemoryRequestBytes, totalMemLim+item.MemoryLimitBytes
				readyCount += cond(item.Ready, 1, 0)
			}
			restarts, containers = restarts+item.RestartCount, append(containers, item)
		}
	}
	var ownerKind, ownerName string
	for _, ref := range pod.OwnerReferences {
		if ownerName == "" || ptrTrue(ref.Controller) {
			ownerKind, ownerName = ref.Kind, ref.Name
			if ptrTrue(ref.Controller) {
				break
			}
		}
	}
	extReq := quantitiesToStringMap(podExtendedRequests(pod))
	extLim := quantitiesToStringMap(podExtendedLimits(pod))
	return PodSummary{
		Name: pod.Name, Namespace: pod.Namespace, Status: computePodDisplayStatus(pod), Phase: string(pod.Status.Phase),
		ReadyContainers: readyCount, TotalContainers: len(pod.Spec.Containers), Restarts: restarts,
		PodIP: pod.Status.PodIP, HostIP: pod.Status.HostIP, NodeName: pod.Spec.NodeName, QoSClass: string(pod.Status.QOSClass),
		OwnerKind: ownerKind, OwnerName: ownerName,
		CPURequestMilli: totalCPUReq, CPULimitMilli: totalCPULim, MemoryRequestBytes: totalMemReq, MemoryLimitBytes: totalMemLim,
		ExtendedRequests: extReq, ExtendedLimits: extLim,
		Containers: containers, Labels: copyStringMap(pod.Labels), CreatedAt: pod.CreationTimestamp.Time,
	}
}

func podExtendedLimits(pod *corev1.Pod) map[string]resource.Quantity {
	if pod == nil {
		return nil
	}
	reg, side, maxInit := make(map[string]resource.Quantity), make(map[string]resource.Quantity), make(map[string]resource.Quantity)
	addList := func(dst map[string]resource.Quantity, list corev1.ResourceList) {
		for k, q := range list {
			if isStandardNodeResource(k) || q.Sign() <= 0 {
				continue
			}
			cur := dst[string(k)]
			cur.Add(q)
			dst[string(k)] = cur
		}
	}
	for i := range pod.Spec.Containers {
		addList(reg, pod.Spec.Containers[i].Resources.Limits)
	}
	for i := range pod.Spec.InitContainers {
		c := &pod.Spec.InitContainers[i]
		if c.RestartPolicy != nil && *c.RestartPolicy == corev1.ContainerRestartPolicyAlways {
			addList(side, c.Resources.Limits)
		} else {
			for k, q := range c.Resources.Limits {
				if isStandardNodeResource(k) || q.Sign() <= 0 {
					continue
				}
				cand := side[string(k)]
				cand.Add(q)
				if cur, ok := maxInit[string(k)]; !ok || cand.Cmp(cur) > 0 {
					maxInit[string(k)] = cand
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

func extractPodNetworkInfo(pod *corev1.Pod) *PodNetworkInfo {
	if pod == nil {
		return nil
	}
	info := &PodNetworkInfo{
		HostNetwork: pod.Spec.HostNetwork,
		DNSPolicy:   string(pod.Spec.DNSPolicy),
	}
	if pod.Annotations != nil {
		info.IngressBandwidth = strings.TrimSpace(pod.Annotations["kubernetes.io/ingress-bandwidth"])
		info.EgressBandwidth = strings.TrimSpace(pod.Annotations["kubernetes.io/egress-bandwidth"])
		if rawNets := strings.TrimSpace(pod.Annotations["k8s.v1.cni.cncf.io/networks"]); rawNets != "" {
			if strings.HasPrefix(rawNets, "[") {
				var parsed []struct {
					Name      string `json:"name"`
					Namespace string `json:"namespace"`
					Interface string `json:"interface"`
				}
				if err := json.Unmarshal([]byte(rawNets), &parsed); err == nil {
					for _, n := range parsed {
						label := strings.TrimSpace(n.Name)
						if label == "" {
							continue
						}
						if n.Namespace != "" {
							label = n.Namespace + "/" + label
						}
						if n.Interface != "" {
							label += "@" + n.Interface
						}
						info.RequestedNetworks = append(info.RequestedNetworks, label)
					}
				}
			}
			if len(info.RequestedNetworks) == 0 {
				for _, part := range strings.Split(rawNets, ",") {
					if p := strings.TrimSpace(part); p != "" {
						info.RequestedNetworks = append(info.RequestedNetworks, p)
					}
				}
			}
		}
		if rawStatus := strings.TrimSpace(pod.Annotations["k8s.v1.cni.cncf.io/network-status"]); rawStatus != "" {
			var parsed []struct {
				Name       string   `json:"name"`
				Interface  string   `json:"interface"`
				IPs        []string `json:"ips"`
				MAC        string   `json:"mac"`
				Default    bool     `json:"default"`
				DeviceInfo *struct {
					PCI *struct {
						PCIAddress string `json:"pci-address"`
					} `json:"pci"`
				} `json:"device-info"`
			}
			if err := json.Unmarshal([]byte(rawStatus), &parsed); err == nil {
				for _, iface := range parsed {
					item := PodNetworkInterface{
						Name:      iface.Name,
						Interface: iface.Interface,
						IPs:       iface.IPs,
						MAC:       iface.MAC,
						Default:   iface.Default,
					}
					if iface.DeviceInfo != nil && iface.DeviceInfo.PCI != nil {
						item.PCIAddr = iface.DeviceInfo.PCI.PCIAddress
					}
					info.Interfaces = append(info.Interfaces, item)
				}
			}
		}
	}
	if !info.HostNetwork && info.IngressBandwidth == "" && info.EgressBandwidth == "" && len(info.RequestedNetworks) == 0 && len(info.Interfaces) == 0 {
		return nil
	}
	return info
}
func computePodDisplayStatus(pod *corev1.Pod) string {
	if pod.DeletionTimestamp != nil {
		return "Terminating"
	}
	reason, sidecarInit := cmp.Or(pod.Status.Reason, string(pod.Status.Phase)), make(map[string]bool, len(pod.Spec.InitContainers))
	for i := range pod.Spec.InitContainers {
		if c := &pod.Spec.InitContainers[i]; c.RestartPolicy != nil && *c.RestartPolicy == corev1.ContainerRestartPolicyAlways {
			sidecarInit[c.Name] = true
		}
	}
	for i, st := range pod.Status.InitContainerStatuses {
		switch {
		case st.State.Terminated != nil && st.State.Terminated.ExitCode == 0:
		case sidecarInit[st.Name] && st.State.Running != nil && ptrTrue(st.Started):
		case st.State.Terminated != nil:
			return cond(st.State.Terminated.Reason != "", "Init:"+st.State.Terminated.Reason, fmt.Sprintf("Init:ExitCode:%d", st.State.Terminated.ExitCode))
		case st.State.Waiting != nil && st.State.Waiting.Reason != "" && st.State.Waiting.Reason != "PodInitializing":
			return "Init:" + st.State.Waiting.Reason
		default:
			return fmt.Sprintf("Init:%d/%d", i, len(pod.Spec.InitContainers))
		}
	}
	hasRunning, hasUnreadyRunning := false, false
	for i := len(pod.Status.ContainerStatuses) - 1; i >= 0; i-- {
		cs := pod.Status.ContainerStatuses[i]
		switch {
		case cs.State.Waiting != nil && cs.State.Waiting.Reason != "":
			reason = cs.State.Waiting.Reason
		case cs.State.Terminated != nil && cs.State.Terminated.Reason != "":
			reason = cs.State.Terminated.Reason
		case cs.State.Terminated != nil && cs.State.Terminated.ExitCode != 0:
			reason = fmt.Sprintf("ExitCode:%d", cs.State.Terminated.ExitCode)
		case cs.State.Running != nil:
			if cs.Ready {
				hasRunning = true
			} else {
				hasUnreadyRunning = true
			}
		}
	}
	if reason == "Completed" && (hasRunning || hasUnreadyRunning) {
		return cond(slices.ContainsFunc(pod.Status.Conditions, func(c corev1.PodCondition) bool { return c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue }), "Running", "NotReady")
	}
	if reason == "Running" && (hasUnreadyRunning || slices.ContainsFunc(pod.Status.Conditions, func(c corev1.PodCondition) bool { return c.Type == corev1.PodReady && c.Status == corev1.ConditionFalse })) {
		return "NotReady"
	}
	return cmp.Or(reason, "Unknown")
}
func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.limit <= 0 {
		return l.buf.Write(p)
	}
	if remain := l.limit - l.buf.Len(); len(p) > remain {
		if remain > 0 {
			_, _ = l.buf.Write(p[:remain])
		}
		l.truncated = true
		return len(p), nil
	}
	return l.buf.Write(p)
}
func (l *limitedBuffer) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.buf.String() }
func (l *limitedBuffer) Bytes() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]byte(nil), l.buf.Bytes()...)
}
func (l *limitedBuffer) Truncated() bool { l.mu.Lock(); defer l.mu.Unlock(); return l.truncated }
func runPodExec(ctx context.Context, restCfg *rest.Config, c kubernetes.Interface, ns, podName, container string, command []string, stdin io.Reader, stdout, stderr io.Writer, tty bool, resizeCh <-chan TerminalSize) error {
	if restCfg == nil || c == nil {
		return errors.New("kubernetes client is nil")
	}
	if ns = strings.TrimSpace(ns); ValidateNamespaceName(ns) != nil {
		return ErrInvalidNamespaceName
	}
	if podName = strings.TrimSpace(podName); podName == "" {
		return errors.New("pod name is required")
	}
	resolved, err := resolvePodContainer(ctx, c, ns, podName, container)
	if err != nil {
		return err
	}
	if tty {
		stderr = nil
	}
	targetURL := c.CoreV1().RESTClient().Post().Resource("pods").Name(podName).Namespace(ns).SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{Container: resolved, Command: command, Stdin: stdin != nil, Stdout: stdout != nil, Stderr: stderr != nil, TTY: tty}, scheme.ParameterCodec).URL()
	executor, err := remotecommand.NewSPDYExecutor(restCfg, http.MethodPost, targetURL)
	if err != nil {
		return err
	}
	if wsExec, wsErr := remotecommand.NewWebSocketExecutor(restCfg, http.MethodGet, targetURL.String()); wsErr == nil {
		if fb, fbErr := remotecommand.NewFallbackExecutor(wsExec, executor, httpstream.IsUpgradeFailure); fbErr == nil {
			executor = fb
		}
	}
	var queue remotecommand.TerminalSizeQueue
	if tty && resizeCh != nil {
		queue = NewChannelSizeQueue(ctx, resizeCh)
	}
	return executor.StreamWithContext(ctx, remotecommand.StreamOptions{Stdin: stdin, Stdout: stdout, Stderr: stderr, Tty: tty, TerminalSizeQueue: queue})
}

// ExecPod 通过 Kubernetes pods/exec 在指定 Pod 容器内打开交互式终端。
func ExecPod(ctx context.Context, restCfg *rest.Config, c kubernetes.Interface, ns, podName, container string, command []string, stdin io.Reader, stdout, _ io.Writer, resizeCh <-chan TerminalSize) error {
	if len(command) == 0 {
		command = []string{"/bin/sh", "-c", "command -v bash >/dev/null 2>&1 && exec bash || exec sh"}
	}
	return runPodExec(ctx, restCfg, c, ns, podName, container, command, stdin, stdout, nil, true, resizeCh)
}
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
func cleanPosixPath(p string) (string, error) {
	if strings.ContainsAny(p, "\x00\r\n") {
		return "", errors.New("容器路径不能包含空字节或换行符")
	}
	if p = strings.TrimSpace(p); p == "" {
		return "/", nil
	}
	cleaned := path.Clean(cond(strings.HasPrefix(p, "/"), p, "/"+p))
	return cond(cleaned != "." && cleaned != "", cleaned, "/"), nil
}
func cleanPodNSAndPath(ns, p string) (string, string, error) {
	if ns = strings.TrimSpace(ns); ValidateNamespaceName(ns) != nil {
		return "", "", ErrInvalidNamespaceName
	}
	cleaned, err := cleanPosixPath(p)
	return ns, cleaned, err
}
func extractPosixLSName(line string, fields []string, idx int) string {
	pos := 0
	for i := 0; i < idx; i++ {
		j := strings.Index(line[pos:], fields[i])
		if j < 0 {
			return strings.Join(fields[idx:], " ")
		}
		pos += j + len(fields[i])
	}
	return strings.TrimLeft(line[pos:], " \t")
}
func resolvePodContainer(ctx context.Context, c kubernetes.Interface, ns, podName, container string) (string, error) {
	if container = strings.TrimSpace(container); container != "" {
		return container, nil
	}
	pod, err := c.CoreV1().Pods(ns).Get(ctx, podName, metav1.GetOptions{})
	return flatMapErr(pod, err, func(p *corev1.Pod) (string, error) {
		if len(p.Spec.Containers) == 0 {
			return "", errors.New("目标 Pod 无可用容器")
		}
		return p.Spec.Containers[0].Name, nil
	})
}
func formatPodFileErr(prefix, fallbackHint string, stderr *limitedBuffer, err error) error {
	if msg := strings.TrimSpace(stderr.String()); msg != "" {
		return fmt.Errorf("%s: %s", prefix, msg)
	}
	return fmt.Errorf("%s%s: %w", prefix, fallbackHint, err)
}
func runPodShell(ctx context.Context, restCfg *rest.Config, c kubernetes.Interface, ns, pod, container, script string, stdin io.Reader, stdout io.Writer) (*limitedBuffer, error) {
	stderr := &limitedBuffer{limit: maxPodStderrBytes}
	return stderr, runPodExec(ctx, restCfg, c, ns, pod, container, []string{"/bin/sh", "-c", script}, stdin, stdout, stderr, false, nil)
}

// ListPodFiles 列出指定 Pod 容器内的目录文件列表。
func ListPodFiles(ctx context.Context, restCfg *rest.Config, c kubernetes.Interface, ns, podName, container, dirPath string) (string, []PodFileEntry, error) {
	ns, cleaned, err := cleanPodNSAndPath(ns, dirPath)
	if err != nil {
		return "", nil, err
	}
	q, stdout := shellQuote(cleaned), &limitedBuffer{limit: maxPodListOutputBytes}
	if stderr, err := runPodShell(ctx, restCfg, c, ns, podName, container, fmt.Sprintf("LC_ALL=C ls -la --time-style=long-iso -- %s 2>/dev/null || LC_ALL=C ls -la -- %s", q, q), nil, stdout); err != nil {
		return "", nil, formatPodFileErr("读取容器目录 "+cleaned+" 失败", "（请确认容器包含 /bin/sh 与 ls）", stderr, err)
	}
	lines := strings.Split(strings.ReplaceAll(stdout.String(), "\r\n", "\n"), "\n")
	entries := make([]PodFileEntry, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		f := strings.Fields(line)
		if line == "" || strings.HasPrefix(line, "total ") || len(f) < 8 || len(f[0]) < 2 || !strings.ContainsRune("-dlbcps", rune(f[0][0])) {
			continue
		}
		mode, size := f[0], int64(0)
		size, _ = strconv.ParseInt(f[4], 10, 64)
		var modTime, name string
		if len(f[5]) == 10 && f[5][4] == '-' && f[5][7] == '-' {
			modTime, name = f[5]+" "+f[6], extractPosixLSName(line, f, 7)
		} else if len(f) >= 9 {
			modTime, name = f[5]+" "+f[6]+" "+f[7], extractPosixLSName(line, f, 8)
		} else {
			continue
		}
		if mode[0] == 'l' {
			name, _, _ = strings.Cut(name, " -> ")
		}
		if name = strings.TrimSpace(name); name != "" && name != "." && name != ".." {
			entries = append(entries, PodFileEntry{name, path.Join(cleaned, name), mode, size, modTime, mode[0] == 'd', mode[0] == 'l'})
		}
	}
	slices.SortFunc(entries, func(a, b PodFileEntry) int {
		return cmp.Or(boolFirstCmp(a.IsDir, b.IsDir, true), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return cleaned, entries, nil
}

// UploadPodFile 通过非 TTY Exec Stdin 将文件原子写入 Pod 容器指定目录。
func UploadPodFile(ctx context.Context, restCfg *rest.Config, c kubernetes.Interface, ns, podName, container, destDir, fileName string, reader io.Reader) (string, error) {
	ns, cleanedDir, err := cleanPodNSAndPath(ns, destDir)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(fileName, "\x00\r\n") {
		return "", errors.New("文件名不能包含非法控制字符")
	}
	if fileName = strings.TrimSpace(fileName); fileName == "" || fileName == "." || fileName == ".." {
		return "", errors.New("文件名不合法")
	}
	if strings.ContainsAny(fileName, "/\\") {
		return "", errors.New("文件名不能包含路径分隔符")
	}
	destPath, tmpPath := path.Join(cleanedDir, fileName), path.Join(cleanedDir, fmt.Sprintf(".aero-upload-%s-%d.tmp", fileName, time.Now().UnixNano()))
	qDir, qDest, qTmp := shellQuote(cleanedDir), shellQuote(destPath), shellQuote(tmpPath)
	script := fmt.Sprintf("test ! -L %s && mkdir -p -- %s && test ! -L %s && (cat > %s && mv -f -- %s %s) || { rm -f -- %s; exit 1; }", qDir, qDir, qDest, qTmp, qTmp, qDest, qTmp)
	if stderr, err := runPodShell(ctx, restCfg, c, ns, podName, container, script, reader, io.Discard); err != nil {
		return "", formatPodFileErr("上传文件到容器 "+destPath+" 失败", "", stderr, err)
	}
	return destPath, nil
}

// DownloadPodFile 通过非 TTY Exec Stdout 流式下载 Pod 容器内的普通文件。
func DownloadPodFile(ctx context.Context, restCfg *rest.Config, c kubernetes.Interface, ns, podName, container, filePath string, writer io.Writer) error {
	if ns = strings.TrimSpace(ns); ValidateNamespaceName(ns) != nil {
		return ErrInvalidNamespaceName
	}
	if strings.TrimSpace(filePath) == "" {
		return errors.New("文件路径不能为空")
	}
	cleaned, err := cleanPosixPath(filePath)
	if err != nil {
		return err
	}
	if cleaned == "/" {
		return errors.New("无法下载根目录")
	}
	q, copyDone := shellQuote(cleaned), make(chan error, 1)
	pr, pw := io.Pipe()
	var limitExceeded atomic.Bool
	go func() {
		_, copyErr := io.Copy(writer, io.LimitReader(pr, maxPodDownloadBytes))
		if copyErr == nil {
			var extra [1]byte
			if n, _ := pr.Read(extra[:]); n > 0 {
				limitExceeded.Store(true)
				copyErr = fmt.Errorf("文件大小超过 %d MiB 上限", maxPodDownloadBytes>>20)
			}
		}
		_ = pr.CloseWithError(copyErr)
		copyDone <- copyErr
	}()
	stderr, execErr := runPodShell(ctx, restCfg, c, ns, podName, container, fmt.Sprintf("test ! -L %s && test -f %s && cat -- %s", q, q, q), nil, pw)
	_ = pw.Close()
	copyErr := <-copyDone
	if limitExceeded.Load() || (execErr == nil && copyErr != nil) {
		return fmt.Errorf("下载容器文件 %s 失败: %w", cleaned, copyErr)
	}
	if execErr != nil {
		return formatPodFileErr("下载容器文件 "+cleaned+" 失败", "（请确认路径为可读普通文件且非符号链接）", stderr, execErr)
	}
	return nil
}

// ExecPodCommand 在指定 Pod 容器中非交互执行 Shell 命令。
func ExecPodCommand(ctx context.Context, restCfg *rest.Config, c kubernetes.Interface, ns, podName, container, command string) (string, string, string, bool, error) {
	if ns = strings.TrimSpace(ns); ValidateNamespaceName(ns) != nil {
		return "", "", "", false, ErrInvalidNamespaceName
	}
	if command = strings.TrimSpace(command); command == "" {
		return "", "", "", false, errors.New("执行的命令不能为空")
	}
	resolved, err := resolvePodContainer(ctx, c, ns, strings.TrimSpace(podName), container)
	if err != nil {
		return "", "", "", false, err
	}
	stdout := &limitedBuffer{limit: maxPodExecOutputBytes}
	stderr, execErr := runPodShell(ctx, restCfg, c, ns, podName, resolved, command, nil, stdout)
	return resolved, stdout.String(), stderr.String(), stdout.Truncated() || stderr.Truncated(), execErr
}
