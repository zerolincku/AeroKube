package kubeclient

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
)

const (
	maxPodExecOutputBytes = 64 << 10  // 64 KiB
	maxPodListOutputBytes = 4 << 20   // 4 MiB
	maxPodStderrBytes     = 16 << 10  // 16 KiB
	maxPodDownloadBytes   = 100 << 20 // 100 MiB
)

type limitedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.limit <= 0 {
		return l.buf.Write(p)
	}
	remain := l.limit - l.buf.Len()
	if remain <= 0 {
		l.truncated = true
		return len(p), nil
	}
	if len(p) > remain {
		_, _ = l.buf.Write(p[:remain])
		l.truncated = true
		return len(p), nil
	}
	return l.buf.Write(p)
}

func (l *limitedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func (l *limitedBuffer) Bytes() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.buf.Bytes()
	out := make([]byte, len(b))
	copy(out, b)
	return out
}

func (l *limitedBuffer) Truncated() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.truncated
}

// PodFileEntry 描述容器目录中的单个文件或目录条目。
type PodFileEntry struct {
	Name      string
	Path      string
	Mode      string
	Size      int64
	ModTime   string
	IsDir     bool
	IsSymlink bool
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func cleanPosixPath(p string) (string, error) {
	if strings.ContainsAny(p, "\x00\r\n") {
		return "", errors.New("容器路径不能包含空字节或换行符")
	}
	p = strings.TrimSpace(p)
	if p == "" {
		return "/", nil
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	cleaned := path.Clean(p)
	if cleaned == "." || cleaned == "" {
		return "/", nil
	}
	return cleaned, nil
}

func validatePosixFileName(name string) (string, error) {
	if strings.ContainsAny(name, "\x00\r\n") {
		return "", errors.New("文件名不能包含非法控制字符")
	}
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "", errors.New("文件名不合法")
	}
	if strings.ContainsAny(name, "/\\") {
		return "", errors.New("文件名不能包含路径分隔符")
	}
	return name, nil
}

func parsePodLSOutput(dirPath, raw string) []PodFileEntry {
	cleanedDir, err := cleanPosixPath(dirPath)
	if err != nil {
		cleanedDir = "/"
	}
	dirPath = cleanedDir
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	entries := make([]PodFileEntry, 0, len(lines))

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "total ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue
		}
		mode := fields[0]
		if len(mode) < 2 {
			continue
		}
		switch mode[0] {
		case '-', 'd', 'l', 'b', 'c', 'p', 's':
		default:
			continue
		}
		size, _ := strconv.ParseInt(fields[4], 10, 64)

		var modTime, nameRaw string
		if len(fields) >= 8 && len(fields[5]) == 10 && fields[5][4] == '-' && fields[5][7] == '-' {
			modTime = fields[5] + " " + fields[6]
			nameRaw = extractPosixLSName(line, fields, 7)
		} else if len(fields) >= 9 {
			modTime = fields[5] + " " + fields[6] + " " + fields[7]
			nameRaw = extractPosixLSName(line, fields, 8)
		} else {
			continue
		}

		isSymlink := mode[0] == 'l'
		name := nameRaw
		if isSymlink {
			if idx := strings.Index(name, " -> "); idx >= 0 {
				name = name[:idx]
			}
		}
		name = strings.TrimSpace(name)
		if name == "" || name == "." || name == ".." {
			continue
		}
		entries = append(entries, PodFileEntry{
			Name:      name,
			Path:      path.Join(dirPath, name),
			Mode:      mode,
			Size:      size,
			ModTime:   modTime,
			IsDir:     mode[0] == 'd',
			IsSymlink: isSymlink,
		})
	}

	slices.SortFunc(entries, func(a, b PodFileEntry) int {
		if a.IsDir != b.IsDir {
			if a.IsDir {
				return -1
			}
			return 1
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return entries
}

func extractPosixLSName(line string, fields []string, nameFieldIdx int) string {
	pos := 0
	for i := 0; i < nameFieldIdx; i++ {
		idx := strings.Index(line[pos:], fields[i])
		if idx < 0 {
			return strings.Join(fields[nameFieldIdx:], " ")
		}
		pos += idx + len(fields[i])
	}
	return strings.TrimLeft(line[pos:], " \t")
}

func resolvePodContainer(ctx context.Context, client kubernetes.Interface, namespace, podName, container string) (string, error) {
	container = strings.TrimSpace(container)
	if container != "" {
		return container, nil
	}
	pod, err := client.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
	if err != nil {
		return "", err
	}
	if len(pod.Spec.Containers) == 0 {
		return "", errors.New("目标 Pod 无可用容器")
	}
	return pod.Spec.Containers[0].Name, nil
}

// execPodNonTTY 通过 WebSocket/SPDY pods/exec 在非 TTY 二进制安全模式下执行命令。
func execPodNonTTY(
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
	resolvedContainer, err := resolvePodContainer(ctx, client, namespace, podName, container)
	if err != nil {
		return err
	}

	req := client.CoreV1().RESTClient().Post().
		Resource("pods").
		Name(podName).
		Namespace(namespace).
		SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: resolvedContainer,
			Command:   command,
			Stdin:     stdin != nil,
			Stdout:    stdout != nil,
			Stderr:    stderr != nil,
			TTY:       false,
		}, scheme.ParameterCodec)

	executor, err := newPodExecExecutor(restCfg, req.URL())
	if err != nil {
		return err
	}
	return executor.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdin:  stdin,
		Stdout: stdout,
		Stderr: stderr,
		Tty:    false,
	})
}

// ListPodFiles 列出指定 Pod 容器内的目录文件列表。
func ListPodFiles(
	ctx context.Context,
	restCfg *rest.Config,
	client kubernetes.Interface,
	namespace string,
	podName string,
	container string,
	dirPath string,
) (string, []PodFileEntry, error) {
	namespace = strings.TrimSpace(namespace)
	if err := ValidateNamespaceName(namespace); err != nil {
		return "", nil, err
	}
	cleaned, err := cleanPosixPath(dirPath)
	if err != nil {
		return "", nil, err
	}
	quoted := shellQuote(cleaned)
	stdout := &limitedBuffer{limit: maxPodListOutputBytes}
	stderr := &limitedBuffer{limit: maxPodStderrBytes}
	err = execPodNonTTY(
		ctx,
		restCfg,
		client,
		namespace,
		podName,
		container,
		[]string{"/bin/sh", "-c", fmt.Sprintf("LC_ALL=C ls -la --time-style=long-iso -- %s 2>/dev/null || LC_ALL=C ls -la -- %s", quoted, quoted)},
		nil,
		stdout,
		stderr,
	)
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return "", nil, fmt.Errorf("读取容器目录 %s 失败: %s", cleaned, msg)
		}
		return "", nil, fmt.Errorf("读取容器目录 %s 失败（请确认容器包含 /bin/sh 与 ls）: %w", cleaned, err)
	}
	return cleaned, parsePodLSOutput(cleaned, stdout.String()), nil
}

// UploadPodFile 通过非 TTY Exec Stdin 将文件原子写入 Pod 容器指定目录（拒绝符号链接）。
func UploadPodFile(
	ctx context.Context,
	restCfg *rest.Config,
	client kubernetes.Interface,
	namespace string,
	podName string,
	container string,
	destDir string,
	fileName string,
	reader io.Reader,
) (string, error) {
	namespace = strings.TrimSpace(namespace)
	if err := ValidateNamespaceName(namespace); err != nil {
		return "", err
	}
	cleanedDir, err := cleanPosixPath(destDir)
	if err != nil {
		return "", err
	}
	safeName, err := validatePosixFileName(fileName)
	if err != nil {
		return "", err
	}
	destPath := path.Join(cleanedDir, safeName)
	tmpPath := path.Join(cleanedDir, fmt.Sprintf(".aero-upload-%s-%d.tmp", safeName, time.Now().UnixNano()))

	quotedDir := shellQuote(cleanedDir)
	quotedDest := shellQuote(destPath)
	quotedTmp := shellQuote(tmpPath)
	script := fmt.Sprintf(
		"test ! -L %s && mkdir -p -- %s && test ! -L %s && (cat > %s && mv -f -- %s %s) || { rm -f -- %s; exit 1; }",
		quotedDir, quotedDir, quotedDest, quotedTmp, quotedTmp, quotedDest, quotedTmp,
	)

	stderr := &limitedBuffer{limit: maxPodStderrBytes}
	err = execPodNonTTY(
		ctx,
		restCfg,
		client,
		namespace,
		podName,
		container,
		[]string{"/bin/sh", "-c", script},
		reader,
		io.Discard,
		stderr,
	)
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return "", fmt.Errorf("上传文件到容器 %s 失败: %s", destPath, msg)
		}
		return "", fmt.Errorf("上传文件到容器 %s 失败: %w", destPath, err)
	}
	return destPath, nil
}

// DownloadPodFile 通过非 TTY Exec Stdout 流式下载 Pod 容器内的普通文件（拒绝符号链接，单次上限 100 MiB）。
func DownloadPodFile(
	ctx context.Context,
	restCfg *rest.Config,
	client kubernetes.Interface,
	namespace string,
	podName string,
	container string,
	filePath string,
	writer io.Writer,
) error {
	namespace = strings.TrimSpace(namespace)
	if err := ValidateNamespaceName(namespace); err != nil {
		return err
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
	quoted := shellQuote(cleaned)
	stderr := &limitedBuffer{limit: maxPodStderrBytes}

	pr, pw := io.Pipe()
	var limitExceeded atomic.Bool
	copyDone := make(chan error, 1)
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

	execErr := execPodNonTTY(
		ctx,
		restCfg,
		client,
		namespace,
		podName,
		container,
		[]string{"/bin/sh", "-c", fmt.Sprintf("test ! -L %s && test -f %s && cat -- %s", quoted, quoted, quoted)},
		nil,
		pw,
		stderr,
	)
	_ = pw.Close()
	copyErr := <-copyDone

	if limitExceeded.Load() {
		return fmt.Errorf("下载容器文件 %s 失败: %w", cleaned, copyErr)
	}
	if execErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("下载容器文件 %s 失败: %s", cleaned, msg)
		}
		return fmt.Errorf("下载容器文件 %s 失败（请确认路径为可读普通文件且非符号链接）: %w", cleaned, execErr)
	}
	if copyErr != nil {
		return fmt.Errorf("下载容器文件 %s 失败: %w", cleaned, copyErr)
	}
	return nil
}

// ExecPodCommand 在指定 Pod 容器中非交互执行 Shell 命令，返回标准输出（上限 64 KiB）与标准错误（上限 16 KiB）。
func ExecPodCommand(
	ctx context.Context,
	restCfg *rest.Config,
	client kubernetes.Interface,
	namespace, podName, container, command string,
) (string, string, string, bool, error) {
	namespace = strings.TrimSpace(namespace)
	if err := ValidateNamespaceName(namespace); err != nil {
		return "", "", "", false, err
	}
	command = strings.TrimSpace(command)
	if command == "" {
		return "", "", "", false, errors.New("执行的命令不能为空")
	}
	resolvedContainer, err := resolvePodContainer(ctx, client, namespace, strings.TrimSpace(podName), container)
	if err != nil {
		return "", "", "", false, err
	}
	stdout := &limitedBuffer{limit: maxPodExecOutputBytes}
	stderr := &limitedBuffer{limit: maxPodStderrBytes}
	execErr := execPodNonTTY(ctx, restCfg, client, namespace, podName, resolvedContainer, []string{"/bin/sh", "-c", command}, nil, stdout, stderr)
	return resolvedContainer, stdout.String(), stderr.String(), stdout.Truncated() || stderr.Truncated(), execErr
}
