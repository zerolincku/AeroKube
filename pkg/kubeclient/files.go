package kubeclient

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
)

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

func cleanPosixPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	cleaned := path.Clean(p)
	if cleaned == "." || cleaned == "" {
		return "/"
	}
	return cleaned
}

func validatePosixFileName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "", errors.New("文件名不合法")
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return "", errors.New("文件名不能包含路径分隔符")
	}
	return name, nil
}

func parsePodLSOutput(dirPath, raw string) []PodFileEntry {
	dirPath = cleanPosixPath(dirPath)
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

// execPodNonTTY 通过 SPDY pods/exec 在非 TTY 二进制安全模式下执行命令。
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
	resolvedContainer, err := resolvePodContainer(ctx, client, strings.TrimSpace(namespace), strings.TrimSpace(podName), container)
	if err != nil {
		return err
	}

	req := client.CoreV1().RESTClient().Post().
		Resource("pods").
		Name(strings.TrimSpace(podName)).
		Namespace(strings.TrimSpace(namespace)).
		SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: resolvedContainer,
			Command:   command,
			Stdin:     stdin != nil,
			Stdout:    stdout != nil,
			Stderr:    stderr != nil,
			TTY:       false,
		}, scheme.ParameterCodec)

	executor, err := remotecommand.NewSPDYExecutor(restCfg, http.MethodPost, req.URL())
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
	cleaned := cleanPosixPath(dirPath)
	quoted := shellQuote(cleaned)
	var stdout, stderr bytes.Buffer
	err := execPodNonTTY(
		ctx,
		restCfg,
		client,
		namespace,
		podName,
		container,
		[]string{"/bin/sh", "-c", fmt.Sprintf("ls -la --time-style=long-iso %s 2>/dev/null || ls -la %s", quoted, quoted)},
		nil,
		&stdout,
		&stderr,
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

// UploadPodFile 通过非 TTY Exec Stdin 将文件流式写入 Pod 容器指定目录。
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
	cleanedDir := cleanPosixPath(destDir)
	safeName, err := validatePosixFileName(fileName)
	if err != nil {
		return "", err
	}
	destPath := path.Join(cleanedDir, safeName)

	var stderr bytes.Buffer
	err = execPodNonTTY(
		ctx,
		restCfg,
		client,
		namespace,
		podName,
		container,
		[]string{"/bin/sh", "-c", fmt.Sprintf("mkdir -p %s && cat > %s", shellQuote(cleanedDir), shellQuote(destPath))},
		reader,
		io.Discard,
		&stderr,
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

// DownloadPodFile 通过非 TTY Exec Stdout 流式下载 Pod 容器内的普通文件。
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
	cleaned := cleanPosixPath(filePath)
	if cleaned == "/" {
		return errors.New("无法下载根目录")
	}
	quoted := shellQuote(cleaned)
	var stderr bytes.Buffer
	err := execPodNonTTY(
		ctx,
		restCfg,
		client,
		namespace,
		podName,
		container,
		[]string{"/bin/sh", "-c", fmt.Sprintf("test -f %s && cat %s", quoted, quoted)},
		nil,
		writer,
		&stderr,
	)
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("下载容器文件 %s 失败: %s", cleaned, msg)
		}
		return fmt.Errorf("下载容器文件 %s 失败（请确认路径为可读普通文件）: %w", cleaned, err)
	}
	return nil
}

// ExecPodCommand 在指定 Pod 容器中非交互执行 Shell 命令，返回标准输出与标准错误（单路最多保留 64KB）。
func ExecPodCommand(
	ctx context.Context,
	restCfg *rest.Config,
	client kubernetes.Interface,
	namespace, podName, container, command string,
) (string, string, string, bool, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return "", "", "", false, errors.New("执行的命令不能为空")
	}
	resolvedContainer, err := resolvePodContainer(ctx, client, namespace, podName, container)
	if err != nil {
		return "", "", "", false, err
	}
	var stdout, stderr bytes.Buffer
	execErr := execPodNonTTY(ctx, restCfg, client, namespace, podName, resolvedContainer, []string{"/bin/sh", "-c", command}, nil, &stdout, &stderr)
	const maxOut = 64 << 10
	outStr := stdout.String()
	errStr := stderr.String()
	truncated := false
	if len(outStr) > maxOut {
		outStr = outStr[:maxOut]
		truncated = true
	}
	if len(errStr) > maxOut {
		errStr = errStr[:maxOut]
		truncated = true
	}
	return resolvedContainer, outStr, errStr, truncated, execErr
}
