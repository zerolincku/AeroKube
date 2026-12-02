package sshclient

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
)

// FileEntry 描述远程宿主机目录中的单个文件或目录条目。
type FileEntry struct {
	Name      string
	Path      string
	Mode      string
	Size      int64
	ModTime   string
	IsDir     bool
	IsSymlink bool
}

// ShellQuote 使用 POSIX 单引号转义参数，防止命令注入。
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// CleanRemotePath 规范化远程 POSIX 绝对路径。
func CleanRemotePath(p string) string {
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

// ValidateFileName 校验上传文件名，禁止路径分隔符与目录穿越。
func ValidateFileName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "", errors.New("文件名不合法")
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return "", errors.New("文件名不能包含路径分隔符")
	}
	return name, nil
}

// ParseLSOutput 解析标准 ls -la（兼容 GNU --time-style=long-iso 与 BusyBox/BSD）输出。
func ParseLSOutput(dirPath, raw string) []FileEntry {
	dirPath = CleanRemotePath(dirPath)
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	entries := make([]FileEntry, 0, len(lines))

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
		// 仅解析标准权限前缀（d/- /l/b/c/p/s）
		switch mode[0] {
		case '-', 'd', 'l', 'b', 'c', 'p', 's':
		default:
			continue
		}

		size, _ := strconv.ParseInt(fields[4], 10, 64)

		// GNU long-iso: perms links owner group size YYYY-MM-DD HH:MM name... (8+ fields)
		// BusyBox/BSD:  perms links owner group size Mon DD HH:MM/YYYY name... (9+ fields)
		var modTime, nameRaw string
		if len(fields) >= 8 && len(fields[5]) == 10 && fields[5][4] == '-' && fields[5][7] == '-' {
			modTime = fields[5] + " " + fields[6]
			nameRaw = extractLSName(line, fields, 7)
		} else if len(fields) >= 9 {
			modTime = fields[5] + " " + fields[6] + " " + fields[7]
			nameRaw = extractLSName(line, fields, 8)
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

		entries = append(entries, FileEntry{
			Name:      name,
			Path:      path.Join(dirPath, name),
			Mode:      mode,
			Size:      size,
			ModTime:   modTime,
			IsDir:     mode[0] == 'd',
			IsSymlink: isSymlink,
		})
	}

	slices.SortFunc(entries, func(a, b FileEntry) int {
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

// extractLSName 从原始 ls 行中精确切出第 nameFieldIdx 个字段之后的完整文件名（保留空格）。
func extractLSName(line string, fields []string, nameFieldIdx int) string {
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

// ListFiles 通过 SSH 列出目标节点指定目录的文件列表。
func ListFiles(ctx context.Context, cfg Config, dirPath string) (string, []FileEntry, error) {
	cleaned := CleanRemotePath(dirPath)
	client, err := dialClient(ctx, cfg)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = client.Close() }()

	session, err := client.NewSession()
	if err != nil {
		return "", nil, fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	defer func() { _ = session.Close() }()

	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr

	quoted := ShellQuote(cleaned)
	cmd := fmt.Sprintf("ls -la --time-style=long-iso %s 2>/dev/null || ls -la %s", quoted, quoted)
	if err := runSessionWithContext(ctx, session, cmd); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return "", nil, fmt.Errorf("读取目录 %s 失败: %s", cleaned, msg)
		}
		return "", nil, fmt.Errorf("读取目录 %s 失败: %w", cleaned, err)
	}

	return cleaned, ParseLSOutput(cleaned, stdout.String()), nil
}

// UploadFile 通过 SSH 标准输入流将文件写入节点目标目录。
func UploadFile(ctx context.Context, cfg Config, destDir, fileName string, reader io.Reader) (string, error) {
	cleanedDir := CleanRemotePath(destDir)
	safeName, err := ValidateFileName(fileName)
	if err != nil {
		return "", err
	}
	destPath := path.Join(cleanedDir, safeName)

	client, err := dialClient(ctx, cfg)
	if err != nil {
		return "", err
	}
	defer func() { _ = client.Close() }()

	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	defer func() { _ = session.Close() }()

	var stderr bytes.Buffer
	session.Stdin = reader
	session.Stderr = &stderr

	cmd := fmt.Sprintf("mkdir -p %s && cat > %s", ShellQuote(cleanedDir), ShellQuote(destPath))
	if err := runSessionWithContext(ctx, session, cmd); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return "", fmt.Errorf("上传文件到 %s 失败: %s", destPath, msg)
		}
		return "", fmt.Errorf("上传文件到 %s 失败: %w", destPath, err)
	}
	return destPath, nil
}

// DownloadFile 通过 SSH 流式读取节点上的指定文件并写入 writer。
func DownloadFile(ctx context.Context, cfg Config, filePath string, writer io.Writer) error {
	cleaned := CleanRemotePath(filePath)
	if cleaned == "/" {
		return errors.New("无法下载根目录")
	}

	client, err := dialClient(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()

	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	defer func() { _ = session.Close() }()

	var stderr bytes.Buffer
	session.Stdout = writer
	session.Stderr = &stderr

	quoted := ShellQuote(cleaned)
	cmd := fmt.Sprintf("test -f %s && cat %s", quoted, quoted)
	if err := runSessionWithContext(ctx, session, cmd); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("下载文件 %s 失败: %s", cleaned, msg)
		}
		return fmt.Errorf("下载文件 %s 失败（请确认路径为可读普通文件）: %w", cleaned, err)
	}
	return nil
}

func runSessionWithContext(ctx context.Context, session interface {
	Start(string) error
	Wait() error
	Close() error
}, cmd string) error {
	if err := session.Start(cmd); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		done <- session.Wait()
	}()
	select {
	case <-ctx.Done():
		_ = session.Close()
		return ctx.Err()
	case err := <-done:
		return err
	}
}
