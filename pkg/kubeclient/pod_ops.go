package kubeclient

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/httpstream"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/yaml"
)

const (
	maxWorkloadLogPods         = 20
	maxWorkloadLogConcurrency  = 5
	maxPortForwardHTTPBodySize = 1 << 20
	maxRemoteTextFileBytes     = 1 << 20
)

type (
	// EphemeralContainerParams 定义注入 Pod 临时调试容器的参数。
	EphemeralContainerParams struct {
		Name            string
		Image           string
		TargetContainer string
		Command         []string
		Args            []string
		ImagePullPolicy string
		Stdin           bool
		TTY             bool
	}
	// PortForwardHTTPParams 定义通过 Pod Port-Forward SPDY 隧道发起一次性 HTTP 探测的参数。
	PortForwardHTTPParams struct {
		Port    int
		Method  string
		Path    string
		Headers map[string]string
		Body    string
	}
	// PortForwardHTTPResult 描述 Pod Port-Forward HTTP 探测响应结果。
	PortForwardHTTPResult struct {
		StatusCode int                 `json:"status_code"`
		Headers    map[string][]string `json:"headers"`
		Body       string              `json:"body"`
		Truncated  bool                `json:"truncated,omitempty"`
		LatencyMs  int64               `json:"latency_ms"`
	}
	// WorkloadLogItem 描述多 Pod 聚合日志中的单个容器日志片段。
	WorkloadLogItem struct {
		PodName   string `json:"pod_name"`
		Container string `json:"container"`
		Content   string `json:"content"`
		Truncated bool   `json:"truncated,omitempty"`
		Error     string `json:"error,omitempty"`
	}
	// WorkloadLogsResult 汇总工作负载级多 Pod 聚合日志结果。
	WorkloadLogsResult struct {
		Kind      WorkloadKind      `json:"kind"`
		Name      string            `json:"name"`
		Namespace string            `json:"namespace"`
		TailLines int64             `json:"tail_lines"`
		TotalPods int               `json:"total_pods"`
		Truncated bool              `json:"truncated"`
		Content   string            `json:"content"`
		Items     []WorkloadLogItem `json:"items"`
	}
	// PodFileContent 描述 Pod 容器内文本文件读取或写入结果。
	PodFileContent struct {
		Path    string `json:"path"`
		Content string `json:"content"`
		Size    int64  `json:"size"`
	}
)

// ApplyPodYAML 严格解析并更新 Pod YAML，支持 Dry-Run 预检。
func ApplyPodYAML(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, dryRun bool) (PodDetail, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return PodDetail{}, err
	}
	trimmed, name := strings.TrimSpace(rawYAML), strings.TrimSpace(name)
	if trimmed == "" || name == "" {
		return PodDetail{}, ErrInvalidYAMLPayload
	}
	var pod corev1.Pod
	if err := yaml.UnmarshalStrict([]byte(trimmed), &pod); err != nil {
		return PodDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
	}
	if err := verifyTargetIdentity(pod.GroupVersionKind().Kind, "Pod", pod.Name, pod.Namespace, name, ns); err != nil {
		return PodDetail{}, err
	}
	pod.Namespace = ns
	pod.ManagedFields = nil
	if pod.ResourceVersion == "" {
		cur, err := c.CoreV1().Pods(ns).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return PodDetail{}, err
		}
		if cur != nil {
			pod.ResourceVersion = cur.ResourceVersion
		}
	}
	opts := metav1.UpdateOptions{}
	if dryRun {
		opts.DryRun = []string{metav1.DryRunAll}
	}
	u, err := c.CoreV1().Pods(ns).Update(ctx, &pod, opts)
	if err != nil {
		return PodDetail{}, err
	}
	if !dryRun {
		return GetPod(ctx, c, ns, name)
	}
	cleanYAML, yErr := marshalCleanYAML(u, "v1", "Pod")
	if yErr != nil {
		cleanYAML = trimmed
	}
	return buildPodDetail(u, cleanYAML), nil
}

// EvictPod 使用 Kubernetes policy/v1 Eviction API 安全驱逐 Pod（遵循 PDB）。
func EvictPod(ctx context.Context, c kubernetes.Interface, ns, podName string) error {
	if err := ValidateNamespaceName(ns); err != nil {
		return err
	}
	podName = strings.TrimSpace(podName)
	if podName == "" {
		return errors.New("pod name is required")
	}
	return c.PolicyV1().Evictions(ns).Evict(ctx, &policyv1.Eviction{
		ObjectMeta: metav1.ObjectMeta{Name: podName, Namespace: ns},
	})
}

// ForceDeletePod 以 GracePeriodSeconds=0 强制立即删除 Pod。
func ForceDeletePod(ctx context.Context, c kubernetes.Interface, ns, podName string) error {
	if err := ValidateNamespaceName(ns); err != nil {
		return err
	}
	podName = strings.TrimSpace(podName)
	if podName == "" {
		return errors.New("pod name is required")
	}
	gp := int64(0)
	policy := metav1.DeletePropagationBackground
	return c.CoreV1().Pods(ns).Delete(ctx, podName, metav1.DeleteOptions{
		GracePeriodSeconds: &gp,
		PropagationPolicy:  &policy,
	})
}

// CreatePodEphemeralContainer 通过 ephemeralcontainers 子资源向运行中 Pod 注入临时调试容器。
func CreatePodEphemeralContainer(ctx context.Context, c kubernetes.Interface, ns, podName string, params EphemeralContainerParams) (PodDetail, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return PodDetail{}, err
	}
	podName = strings.TrimSpace(podName)
	image := strings.TrimSpace(params.Image)
	if podName == "" || image == "" {
		return PodDetail{}, errors.New("pod name and container image are required")
	}
	ecName := strings.TrimSpace(params.Name)
	if ecName == "" {
		ecName = fmt.Sprintf("debug-%d", time.Now().UTC().Unix()%1000000)
	}
	var pullPolicy corev1.PullPolicy
	if pol := strings.TrimSpace(params.ImagePullPolicy); pol != "" {
		switch corev1.PullPolicy(pol) {
		case corev1.PullAlways, corev1.PullIfNotPresent, corev1.PullNever:
			pullPolicy = corev1.PullPolicy(pol)
		default:
			return PodDetail{}, fmt.Errorf("%w: unsupported imagePullPolicy %q", ErrInvalidYAMLPayload, pol)
		}
	}
	if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		pod, err := c.CoreV1().Pods(ns).Get(ctx, podName, metav1.GetOptions{})
		if err != nil {
			return err
		}
		updated := pod.DeepCopy()
		updated.Spec.EphemeralContainers = append(updated.Spec.EphemeralContainers, corev1.EphemeralContainer{
			EphemeralContainerCommon: corev1.EphemeralContainerCommon{
				Name:            ecName,
				Image:           image,
				Command:         slices.Clone(params.Command),
				Args:            slices.Clone(params.Args),
				ImagePullPolicy: pullPolicy,
				Stdin:           params.Stdin,
				TTY:             params.TTY,
			},
			TargetContainerName: strings.TrimSpace(params.TargetContainer),
		})
		_, err = c.CoreV1().Pods(ns).UpdateEphemeralContainers(ctx, pod.Name, updated, metav1.UpdateOptions{})
		return err
	}); err != nil {
		return PodDetail{}, err
	}
	return GetPod(ctx, c, ns, podName)
}

type portForwardDialerFunc func(ctx context.Context) (httpstream.Connection, error)

func buildPodPortForwardDialer(restCfg *rest.Config, c kubernetes.Interface, ns, podName string) portForwardDialerFunc {
	return func(ctx context.Context) (httpstream.Connection, error) {
		if restCfg == nil || c == nil {
			return nil, errors.New("kubernetes client is nil")
		}
		targetURL := c.CoreV1().RESTClient().Post().Resource("pods").Namespace(ns).Name(podName).SubResource("portforward").URL()
		transport, upgrader, err := spdy.RoundTripperFor(restCfg)
		if err != nil {
			return nil, err
		}
		spdyDialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, http.MethodPost, targetURL)
		dialer := spdyDialer
		if wsDialer, wsErr := portforward.NewSPDYOverWebsocketDialer(targetURL, restCfg); wsErr == nil {
			dialer = portforward.NewFallbackDialer(wsDialer, spdyDialer, httpstream.IsUpgradeFailure)
		}
		conn, _, err := dialer.Dial(portforward.PortForwardProtocolV1Name)
		if err != nil {
			return nil, err
		}
		return conn, nil
	}
}

func openPodPortForwardStreams(ctx context.Context, dial portForwardDialerFunc, targetPort int) (httpstream.Connection, httpstream.Stream, httpstream.Stream, error) {
	if targetPort < 1 || targetPort > 65535 {
		return nil, nil, nil, errors.New("port must be between 1 and 65535")
	}
	conn, err := dial(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	reqID := strconv.FormatInt(time.Now().UnixNano(), 10)
	errHeaders := http.Header{}
	errHeaders.Set(corev1.StreamType, corev1.StreamTypeError)
	errHeaders.Set(corev1.PortHeader, strconv.Itoa(targetPort))
	errHeaders.Set(corev1.PortForwardRequestIDHeader, reqID)
	errStream, err := conn.CreateStream(errHeaders)
	if err != nil {
		_ = conn.Close()
		return nil, nil, nil, fmt.Errorf("create portforward error stream: %w", err)
	}
	_ = errStream.Close()

	dataHeaders := http.Header{}
	dataHeaders.Set(corev1.StreamType, corev1.StreamTypeData)
	dataHeaders.Set(corev1.PortHeader, strconv.Itoa(targetPort))
	dataHeaders.Set(corev1.PortForwardRequestIDHeader, reqID)
	dataStream, err := conn.CreateStream(dataHeaders)
	if err != nil {
		_ = conn.Close()
		return nil, nil, nil, fmt.Errorf("create portforward data stream: %w", err)
	}
	return conn, errStream, dataStream, nil
}

// PortForwardPod 建立到目标 Pod 指定端口的 SPDY Port-Forward 双向隧道，并与 rw 桥接通信。
func PortForwardPod(ctx context.Context, restCfg *rest.Config, c kubernetes.Interface, ns, podName string, targetPort int, rw io.ReadWriteCloser) error {
	if err := ValidateNamespaceName(ns); err != nil {
		return err
	}
	podName = strings.TrimSpace(podName)
	if podName == "" {
		return errors.New("pod name is required")
	}
	return portForwardWithDialer(ctx, buildPodPortForwardDialer(restCfg, c, ns, podName), targetPort, rw)
}

type closeWriter interface {
	CloseWrite() error
}

func isExpectedStreamCloseErr(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, net.ErrClosed)
}

func portForwardWithDialer(ctx context.Context, dial portForwardDialerFunc, targetPort int, rw io.ReadWriteCloser) error {
	if rw == nil {
		return errors.New("tunnel stream is nil")
	}
	conn, errStream, dataStream, err := openPodPortForwardStreams(ctx, dial, targetPort)
	if err != nil {
		return err
	}
	defer func() {
		_ = dataStream.Close()
		_ = conn.Close()
	}()
	defer context.AfterFunc(ctx, func() {
		_ = dataStream.Close()
		_ = conn.Close()
		_ = rw.Close()
	})()

	errMsgCh := make(chan string, 1)
	go func() {
		raw, _ := io.ReadAll(io.LimitReader(errStream, 4096))
		errMsgCh <- strings.TrimSpace(string(raw))
	}()

	type copyOutcome struct {
		fromPod bool
		err     error
	}
	doneCh := make(chan copyOutcome, 2)
	go func() {
		_, copyErr := io.Copy(dataStream, rw)
		if copyErr == nil {
			if cw, ok := dataStream.(closeWriter); ok {
				_ = cw.CloseWrite()
			}
		}
		doneCh <- copyOutcome{fromPod: false, err: copyErr}
	}()
	go func() {
		_, copyErr := io.Copy(rw, dataStream)
		if copyErr == nil {
			if cw, ok := rw.(closeWriter); ok {
				_ = cw.CloseWrite()
			}
		}
		doneCh <- copyOutcome{fromPod: true, err: copyErr}
	}()

	first := <-doneCh
	var forcedTeardown bool
	if first.fromPod || first.err != nil {
		forcedTeardown = true
		_ = dataStream.Close()
		_ = rw.Close()
	}
	second := <-doneCh

	var remoteErr string
	select {
	case remoteErr = <-errMsgCh:
	case <-time.After(150 * time.Millisecond):
	}
	if remoteErr != "" {
		return errors.New(remoteErr)
	}
	if ctx.Err() != nil {
		return nil
	}
	err1, err2 := first.err, second.err
	if forcedTeardown && isExpectedStreamCloseErr(err2) && first.err == nil {
		err2 = nil
	}
	return cmp.Or(err1, err2)
}

type streamNetConn struct {
	io.ReadWriteCloser
}

func (s streamNetConn) LocalAddr() net.Addr                { return dummyAddr("portforward-local") }
func (s streamNetConn) RemoteAddr() net.Addr               { return dummyAddr("portforward-pod") }
func (s streamNetConn) SetDeadline(time.Time) error      { return nil }
func (s streamNetConn) SetReadDeadline(time.Time) error  { return nil }
func (s streamNetConn) SetWriteDeadline(time.Time) error { return nil }

type dummyAddr string

func (a dummyAddr) Network() string { return "tcp" }
func (a dummyAddr) String() string  { return string(a) }

// ProbePodPortForwardHTTP 通过临时 Port-Forward SPDY 流向 Pod 端口发送一次 HTTP 请求并返回响应。
func ProbePodPortForwardHTTP(ctx context.Context, restCfg *rest.Config, c kubernetes.Interface, ns, podName string, params PortForwardHTTPParams) (PortForwardHTTPResult, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return PortForwardHTTPResult{}, err
	}
	podName = strings.TrimSpace(podName)
	if podName == "" {
		return PortForwardHTTPResult{}, errors.New("pod name is required")
	}
	return probePodPortForwardHTTPWithDialer(ctx, buildPodPortForwardDialer(restCfg, c, ns, podName), params)
}

func probePodPortForwardHTTPWithDialer(ctx context.Context, dial portForwardDialerFunc, params PortForwardHTTPParams) (PortForwardHTTPResult, error) {
	method := strings.ToUpper(cmp.Or(strings.TrimSpace(params.Method), http.MethodGet))
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
	default:
		return PortForwardHTTPResult{}, fmt.Errorf("unsupported HTTP method %q", method)
	}
	reqPath := cmp.Or(strings.TrimSpace(params.Path), "/")
	if !strings.HasPrefix(reqPath, "/") {
		reqPath = "/" + reqPath
	}

	started := time.Now()
	conn, errStream, dataStream, err := openPodPortForwardStreams(ctx, dial, params.Port)
	if err != nil {
		return PortForwardHTTPResult{}, err
	}
	defer func() {
		_ = dataStream.Close()
		_ = conn.Close()
	}()

	errMsgCh := make(chan string, 1)
	go func() {
		raw, _ := io.ReadAll(io.LimitReader(errStream, 4096))
		errMsgCh <- strings.TrimSpace(string(raw))
	}()

	var used sync.Mutex
	dialed := false
	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
			used.Lock()
			defer used.Unlock()
			if dialed {
				return nil, errors.New("portforward HTTP probe does not follow multi-connection redirects")
			}
			dialed = true
			return streamNetConn{dataStream}, nil
		},
	}
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	var bodyReader io.Reader
	if params.Body != "" {
		bodyReader = strings.NewReader(params.Body)
	}
	target := fmt.Sprintf("http://127.0.0.1:%d%s", params.Port, reqPath)
	req, err := http.NewRequestWithContext(ctx, method, target, bodyReader)
	if err != nil {
		return PortForwardHTTPResult{}, err
	}
	for k, v := range params.Headers {
		if tk := strings.TrimSpace(k); tk != "" {
			if strings.EqualFold(tk, "Host") {
				req.Host = v
			} else {
				req.Header.Set(tk, v)
			}
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		select {
		case remoteErr := <-errMsgCh:
			if remoteErr != "" {
				return PortForwardHTTPResult{}, errors.New(remoteErr)
			}
		default:
		}
		return PortForwardHTTPResult{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	rawBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxPortForwardHTTPBodySize+1))
	if readErr != nil {
		return PortForwardHTTPResult{}, readErr
	}
	truncated := len(rawBody) > maxPortForwardHTTPBodySize
	if truncated {
		rawBody = rawBody[:maxPortForwardHTTPBodySize]
	}
	hdrs := make(map[string][]string, len(resp.Header))
	for k, vals := range resp.Header {
		hdrs[k] = slices.Clone(vals)
	}
	return PortForwardHTTPResult{
		StatusCode: resp.StatusCode,
		Headers:    hdrs,
		Body:       string(rawBody),
		Truncated:  truncated,
		LatencyMs:  max(time.Since(started).Milliseconds(), 1),
	}, nil
}

// DownloadPodLogs 流式下载 Pod 容器全量日志（不设 1MB 截断上限）。
func DownloadPodLogs(ctx context.Context, c kubernetes.Interface, ns, podName, container string, previous, timestamps bool, sinceSeconds *int64, writer io.Writer) (string, string, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return "", "", err
	}
	podName = strings.TrimSpace(podName)
	if podName == "" {
		return "", "", errors.New("pod name is required")
	}
	resolved, err := resolvePodContainer(ctx, c, ns, podName, container)
	if err != nil {
		return "", "", err
	}
	opts := &corev1.PodLogOptions{
		Container:  resolved,
		Timestamps: timestamps,
		Previous:   previous,
	}
	if sinceSeconds != nil && *sinceSeconds > 0 {
		v := *sinceSeconds
		opts.SinceSeconds = &v
	}
	stream, err := c.CoreV1().Pods(ns).GetLogs(podName, opts).Stream(ctx)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = stream.Close() }()
	if _, err := io.Copy(writer, stream); err != nil {
		return "", "", err
	}
	return podName, resolved, nil
}

// GetWorkloadLogs 聚合工作负载关联多个 Pod（及多容器）的日志，按 `[pod/container] ` 前缀汇总输出。
func GetWorkloadLogs(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name string, params PodLogsParams) (WorkloadLogsResult, error) {
	pods, err := ListWorkloadPods(ctx, c, kind, ns, name)
	if err != nil {
		return WorkloadLogsResult{}, err
	}
	tailLines := cmp.Or(min(max(params.TailLines, 0), 2000), int64(100))
	truncated := len(pods) > maxWorkloadLogPods
	totalPods := len(pods)
	if truncated {
		pods = pods[:maxWorkloadLogPods]
	}

	type logTarget struct {
		podName   string
		container string
	}
	requestedContainer := strings.TrimSpace(params.Container)
	var targets []logTarget
	for _, p := range pods {
		switch requestedContainer {
		case "", "__all__":
			added := false
			for _, cs := range p.Containers {
				if cs.Init && requestedContainer == "" {
					continue
				}
				if cs.Init && cs.State == "Terminated" && cs.ExitCode != nil && *cs.ExitCode == 0 {
					continue
				}
				targets = append(targets, logTarget{p.Name, cs.Name})
				added = true
				if requestedContainer == "" {
					break
				}
			}
			if !added && len(p.Containers) > 0 {
				targets = append(targets, logTarget{p.Name, p.Containers[0].Name})
			}
		default:
			if slices.ContainsFunc(p.Containers, func(cs PodContainerStatus) bool { return cs.Name == requestedContainer }) {
				targets = append(targets, logTarget{p.Name, requestedContainer})
			}
		}
	}

	items := make([]WorkloadLogItem, len(targets))
	sem := make(chan struct{}, maxWorkloadLogConcurrency)
	var wg sync.WaitGroup
	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, t logTarget) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				items[idx] = WorkloadLogItem{PodName: t.podName, Container: t.container, Error: ctx.Err().Error()}
				return
			}
			res, logErr := GetPodLogs(ctx, c, ns, t.podName, PodLogsParams{
				Container:    t.container,
				TailLines:    tailLines,
				Timestamps:   params.Timestamps,
				Previous:     params.Previous,
				SinceSeconds: params.SinceSeconds,
			})
			if logErr != nil {
				items[idx] = WorkloadLogItem{PodName: t.podName, Container: t.container, Error: logErr.Error()}
				return
			}
			items[idx] = WorkloadLogItem{
				PodName:   t.podName,
				Container: res.Container,
				Content:   res.Content,
				Truncated: res.Truncated,
			}
		}(i, tgt)
	}
	wg.Wait()

	var combined strings.Builder
	for _, it := range items {
		if it.Truncated {
			truncated = true
		}
		if it.Content == "" {
			continue
		}
		prefix := fmt.Sprintf("[%s/%s] ", it.PodName, it.Container)
		for _, line := range strings.Split(strings.TrimSuffix(it.Content, "\n"), "\n") {
			combined.WriteString(prefix)
			combined.WriteString(line)
			combined.WriteByte('\n')
		}
	}

	return WorkloadLogsResult{
		Kind:      kind,
		Name:      strings.TrimSpace(name),
		Namespace: ns,
		TailLines: tailLines,
		TotalPods: totalPods,
		Truncated: truncated,
		Content:   combined.String(),
		Items:     items,
	}, nil
}

// ---- Pod Container Extended File Operations ----

// MkdirPodFile 在指定 Pod 容器内创建目录（拒绝符号链接）。
func MkdirPodFile(ctx context.Context, restCfg *rest.Config, c kubernetes.Interface, ns, podName, container, dirPath string) (string, error) {
	if strings.TrimSpace(dirPath) == "" {
		return "", errors.New("目录路径不能为空")
	}
	ns, cleaned, err := cleanPodNSAndPath(ns, dirPath)
	if err != nil {
		return "", err
	}
	if cleaned == "/" {
		return "/", nil
	}
	parent, qParent, qTarget := path.Dir(cleaned), shellQuote(path.Dir(cleaned)), shellQuote(cleaned)
	_ = parent
	script := fmt.Sprintf("test ! -L %s && test ! -L %s && mkdir -p -- %s", qParent, qTarget, qTarget)
	if stderr, err := runPodShell(ctx, restCfg, c, ns, podName, container, script, nil, io.Discard); err != nil {
		return "", formatPodFileErr("创建容器目录 "+cleaned+" 失败", "", stderr, err)
	}
	return cleaned, nil
}

// DeletePodFile 删除指定 Pod 容器内的文件或目录（禁止删除根目录）。
func DeletePodFile(ctx context.Context, restCfg *rest.Config, c kubernetes.Interface, ns, podName, container, targetPath string) error {
	if strings.TrimSpace(targetPath) == "" {
		return errors.New("目标路径不能为空")
	}
	ns, cleaned, err := cleanPodNSAndPath(ns, targetPath)
	if err != nil {
		return err
	}
	if cleaned == "/" {
		return errors.New("禁止删除根目录")
	}
	q := shellQuote(cleaned)
	script := fmt.Sprintf("(test -e %s || test -L %s) && rm -rf -- %s", q, q, q)
	if stderr, err := runPodShell(ctx, restCfg, c, ns, podName, container, script, nil, io.Discard); err != nil {
		return formatPodFileErr("删除容器路径 "+cleaned+" 失败", "", stderr, err)
	}
	return nil
}

// RenamePodFile 重命名或移动 Pod 容器内的文件/目录。
func RenamePodFile(ctx context.Context, restCfg *rest.Config, c kubernetes.Interface, ns, podName, container, oldPath, newPath string) (string, error) {
	if strings.TrimSpace(oldPath) == "" || strings.TrimSpace(newPath) == "" {
		return "", errors.New("源路径与目标路径不能为空")
	}
	ns, cleanedOld, err := cleanPodNSAndPath(ns, oldPath)
	if err != nil {
		return "", err
	}
	_, cleanedNew, err := cleanPodNSAndPath(ns, newPath)
	if err != nil {
		return "", err
	}
	if cleanedOld == "/" || cleanedNew == "/" {
		return "", errors.New("禁止对根目录执行重命名或移动")
	}
	qOld, qNew := shellQuote(cleanedOld), shellQuote(cleanedNew)
	qOldParent, qNewParent := shellQuote(path.Dir(cleanedOld)), shellQuote(path.Dir(cleanedNew))
	script := fmt.Sprintf("test ! -L %s && test ! -L %s && mv -f -- %s %s", qOldParent, qNewParent, qOld, qNew)
	if stderr, err := runPodShell(ctx, restCfg, c, ns, podName, container, script, nil, io.Discard); err != nil {
		return "", formatPodFileErr("重命名容器路径 "+cleanedOld+" 失败", "", stderr, err)
	}
	return cleanedNew, nil
}

// ReadPodFile 读取 Pod 容器内小文本文件内容（上限 1 MiB，拒绝符号链接与二进制文件）。
func ReadPodFile(ctx context.Context, restCfg *rest.Config, c kubernetes.Interface, ns, podName, container, filePath string) (PodFileContent, error) {
	if strings.TrimSpace(filePath) == "" {
		return PodFileContent{}, errors.New("文件路径不能为空")
	}
	ns, cleaned, err := cleanPodNSAndPath(ns, filePath)
	if err != nil {
		return PodFileContent{}, err
	}
	if cleaned == "/" {
		return PodFileContent{}, errors.New("无法读取根目录内容")
	}
	q := shellQuote(cleaned)
	stdout := &limitedBuffer{limit: maxRemoteTextFileBytes + 1}
	stderr, execErr := runPodShell(ctx, restCfg, c, ns, podName, container, fmt.Sprintf("test ! -L %s && test -f %s && cat -- %s", q, q, q), nil, stdout)
	if execErr != nil {
		return PodFileContent{}, formatPodFileErr("读取容器文件 "+cleaned+" 失败", "（请确认路径为可读普通文件且非符号链接）", stderr, execErr)
	}
	raw := stdout.Bytes()
	if stdout.Truncated() || int64(len(raw)) > maxRemoteTextFileBytes {
		return PodFileContent{}, fmt.Errorf("文件 %s 超过 %d MiB 在线编辑上限，请使用下载功能", cleaned, maxRemoteTextFileBytes>>20)
	}
	if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return PodFileContent{}, fmt.Errorf("文件 %s 为二进制内容，不支持在线文本查看与编辑", cleaned)
	}
	return PodFileContent{Path: cleaned, Content: string(raw), Size: int64(len(raw))}, nil
}

// WritePodFile 原子写入 Pod 容器内文本文件（上限 1 MiB，拒绝符号链接）。
func WritePodFile(ctx context.Context, restCfg *rest.Config, c kubernetes.Interface, ns, podName, container, filePath, content string) (PodFileContent, error) {
	if strings.TrimSpace(filePath) == "" {
		return PodFileContent{}, errors.New("文件路径不能为空")
	}
	if int64(len(content)) > maxRemoteTextFileBytes {
		return PodFileContent{}, fmt.Errorf("内容大小超过 %d MiB 在线编辑上限", maxRemoteTextFileBytes>>20)
	}
	ns, cleaned, err := cleanPodNSAndPath(ns, filePath)
	if err != nil {
		return PodFileContent{}, err
	}
	if cleaned == "/" {
		return PodFileContent{}, errors.New("无法写入根目录")
	}
	dir := path.Dir(cleaned)
	base := path.Base(cleaned)
	tmpPath := path.Join(dir, fmt.Sprintf(".aero-edit-%s-%d.tmp", base, time.Now().UnixNano()))
	qDir, qDest, qTmp := shellQuote(dir), shellQuote(cleaned), shellQuote(tmpPath)
	script := fmt.Sprintf("test ! -L %s && mkdir -p -- %s && test ! -L %s && (cat > %s && mv -f -- %s %s) || { rm -f -- %s; exit 1; }", qDir, qDir, qDest, qTmp, qTmp, qDest, qTmp)
	if stderr, err := runPodShell(ctx, restCfg, c, ns, podName, container, script, strings.NewReader(content), io.Discard); err != nil {
		return PodFileContent{}, formatPodFileErr("保存容器文件 "+cleaned+" 失败", "", stderr, err)
	}
	return PodFileContent{Path: cleaned, Content: content, Size: int64(len(content))}, nil
}

// ArchivePodDir 将 Pod 容器内指定目录打包为 tar.gz 并流式写入 writer。
func ArchivePodDir(ctx context.Context, restCfg *rest.Config, c kubernetes.Interface, ns, podName, container, dirPath string, writer io.Writer) (string, error) {
	if strings.TrimSpace(dirPath) == "" {
		return "", errors.New("目录路径不能为空")
	}
	ns, cleaned, err := cleanPodNSAndPath(ns, dirPath)
	if err != nil {
		return "", err
	}
	var script, archiveName string
	if cleaned == "/" {
		archiveName = "root.tar.gz"
		script = "tar -czf - -C / ."
	} else {
		parent, base := path.Dir(cleaned), path.Base(cleaned)
		archiveName = base + ".tar.gz"
		qTarget, qParent, qBase := shellQuote(cleaned), shellQuote(parent), shellQuote(base)
		script = fmt.Sprintf("test ! -L %s && test -d %s && tar -czf - -C %s -- %s", qTarget, qTarget, qParent, qBase)
	}
	pr, pw := io.Pipe()
	copyDone := make(chan error, 1)
	var limitExceeded atomic.Bool
	go func() {
		_, copyErr := io.Copy(writer, io.LimitReader(pr, maxPodDownloadBytes))
		if copyErr == nil {
			var extra [1]byte
			if n, _ := pr.Read(extra[:]); n > 0 {
				limitExceeded.Store(true)
				copyErr = fmt.Errorf("归档大小超过 %d MiB 上限", maxPodDownloadBytes>>20)
			}
		}
		_ = pr.CloseWithError(copyErr)
		copyDone <- copyErr
	}()
	stderr, execErr := runPodShell(ctx, restCfg, c, ns, podName, container, script, nil, pw)
	_ = pw.Close()
	copyErr := <-copyDone
	if limitExceeded.Load() || (execErr == nil && copyErr != nil) {
		return "", fmt.Errorf("打包容器目录 %s 失败: %w", cleaned, copyErr)
	}
	if execErr != nil {
		return "", formatPodFileErr("打包容器目录 "+cleaned+" 失败", "（请确认路径为目录且容器包含 tar）", stderr, execErr)
	}
	return archiveName, nil
}
