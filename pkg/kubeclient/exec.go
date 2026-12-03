package kubeclient

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/streaming/pkg/httpstream"
)

// TerminalSize 描述 Web Terminal 窗口尺寸。
type TerminalSize struct {
	Cols uint16
	Rows uint16
}

// ChannelSizeQueue 将外部窗口大小通道适配为 remotecommand.TerminalSizeQueue。
type ChannelSizeQueue struct {
	ch  <-chan TerminalSize
	ctx context.Context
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
	if q.ctx != nil {
		select {
		case <-q.ctx.Done():
			return nil
		case sz, ok := <-q.ch:
			if !ok {
				return nil
			}
			return &remotecommand.TerminalSize{
				Width:  sz.Cols,
				Height: sz.Rows,
			}
		}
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

func newPodExecExecutor(restCfg *rest.Config, targetURL *url.URL) (remotecommand.Executor, error) {
	spdyExec, err := remotecommand.NewSPDYExecutor(restCfg, http.MethodPost, targetURL)
	if err != nil {
		return nil, err
	}
	wsExec, err := remotecommand.NewWebSocketExecutor(restCfg, http.MethodGet, targetURL.String())
	if err != nil {
		return spdyExec, nil
	}
	return remotecommand.NewFallbackExecutor(wsExec, spdyExec, httpstream.IsUpgradeFailure)
}

// ExecPod 通过 Kubernetes pods/exec（优先 WebSocket，自动降级 SPDY）在指定 Pod 容器内打开交互式终端。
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
	_ io.Writer,
	resizeCh <-chan TerminalSize,
) error {
	if restCfg == nil || client == nil {
		return errors.New("kubernetes client is nil")
	}
	namespace = strings.TrimSpace(namespace)
	if err := ValidateNamespaceName(namespace); err != nil {
		return err
	}
	podName = strings.TrimSpace(podName)
	if podName == "" {
		return errors.New("pod name is required")
	}
	container = strings.TrimSpace(container)
	if container == "" {
		pod, err := client.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
		if err != nil {
			return err
		}
		if len(pod.Spec.Containers) == 0 {
			return errors.New("目标 Pod 无可用容器")
		}
		container = pod.Spec.Containers[0].Name
	}
	if len(command) == 0 {
		command = []string{"/bin/sh", "-c", "command -v bash >/dev/null 2>&1 && exec bash || exec sh"}
	}

	const tty = true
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
			Stderr:    false,
			TTY:       tty,
		}, scheme.ParameterCodec)

	executor, err := newPodExecExecutor(restCfg, req.URL())
	if err != nil {
		return err
	}

	var queue remotecommand.TerminalSizeQueue
	if resizeCh != nil {
		queue = NewChannelSizeQueue(ctx, resizeCh)
	}

	return executor.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdin:             stdin,
		Stdout:            stdout,
		Stderr:            nil,
		Tty:               tty,
		TerminalSizeQueue: queue,
	})
}
