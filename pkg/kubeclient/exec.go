package kubeclient

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
)

// TerminalSize 描述 Web Terminal 窗口尺寸。
type TerminalSize struct {
	Cols uint16
	Rows uint16
}

// ChannelSizeQueue 将外部窗口大小通道适配为 remotecommand.TerminalSizeQueue。
type ChannelSizeQueue struct {
	ch <-chan TerminalSize
}

// Next 返回下一次终端窗口大小变化；通道关闭时返回 nil。
func (q *ChannelSizeQueue) Next() *remotecommand.TerminalSize {
	if q == nil || q.ch == nil {
		return nil
	}
	sz, ok := <-q.ch
	if !ok {
		return nil
	}
	return &remotecommand.TerminalSize{
		Width:  sz.Cols,
		Height: sz.Rows,
	}
}

// ExecPod 通过 Kubernetes pods/exec SPDY 协议在指定 Pod 容器内打开交互式终端。
func ExecPod(
	ctx context.Context,
	restCfg *rest.Config,
	client kubernetes.Interface,
	namespace string,
	podName string,
	container string,
	command []string,
	stdin io.Reader,
	stdout io.Writer,
	stderr io.Writer,
	resizeCh <-chan TerminalSize,
) error {
	if restCfg == nil || client == nil {
		return errors.New("kubernetes client is nil")
	}
	namespace = strings.TrimSpace(namespace)
	podName = strings.TrimSpace(podName)
	container = strings.TrimSpace(container)
	if container == "" {
		if pod, err := client.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{}); err == nil && len(pod.Spec.Containers) > 0 {
			container = pod.Spec.Containers[0].Name
		}
	}
	if len(command) == 0 {
		command = []string{"/bin/sh", "-c", "command -v bash >/dev/null 2>&1 && exec bash || exec sh"}
	}

	req := client.CoreV1().RESTClient().Post().
		Resource("pods").
		Name(podName).
		Namespace(namespace).
		SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: container,
			Command:   command,
			Stdin:     stdin != nil,
			Stdout:    stdout != nil,
			Stderr:    stderr != nil,
			TTY:       true,
		}, scheme.ParameterCodec)

	executor, err := remotecommand.NewSPDYExecutor(restCfg, http.MethodPost, req.URL())
	if err != nil {
		return err
	}

	var queue remotecommand.TerminalSizeQueue
	if resizeCh != nil {
		queue = &ChannelSizeQueue{ch: resizeCh}
	}

	return executor.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdin:             stdin,
		Stdout:            stdout,
		Stderr:            stderr,
		Tty:               true,
		TerminalSizeQueue: queue,
	})
}
