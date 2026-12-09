package sshclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

const maxTextFileBytes = 1 << 20 // 1 MiB

// FileContent 描述远程宿主机小文本文件读取或写入结果。
type FileContent struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Size    int64  `json:"size"`
}

// Mkdir 在目标节点通过 SSH 创建目录（拒绝符号链接）。
func Mkdir(ctx context.Context, cfg Config, dirPath string) (string, error) {
	if strings.TrimSpace(dirPath) == "" {
		return "", errors.New("目录路径不能为空")
	}
	cleaned, err := validateRemotePath(dirPath)
	if err != nil {
		return "", err
	}
	if cleaned == "/" {
		return "/", nil
	}
	qParent, qTarget := ShellQuote(path.Dir(cleaned)), ShellQuote(cleaned)
	script := fmt.Sprintf("test ! -L %s && test ! -L %s && mkdir -p -- %s", qParent, qTarget, qTarget)
	if err := runRemoteSh(ctx, cfg, script, "创建目录", cleaned, func(*ssh.Session) {}); err != nil {
		return "", err
	}
	return cleaned, nil
}

// DeleteFile 删除目标节点上的指定文件或目录（禁止删除根目录）。
func DeleteFile(ctx context.Context, cfg Config, targetPath string) error {
	if strings.TrimSpace(targetPath) == "" {
		return errors.New("目标路径不能为空")
	}
	cleaned, err := validateRemotePath(targetPath)
	if err != nil {
		return err
	}
	if cleaned == "/" {
		return errors.New("禁止删除根目录")
	}
	q := ShellQuote(cleaned)
	script := fmt.Sprintf("(test -e %s || test -L %s) && rm -rf -- %s", q, q, q)
	return runRemoteSh(ctx, cfg, script, "删除路径", cleaned, func(*ssh.Session) {})
}

// RenameFile 重命名或移动目标节点上的文件或目录。
func RenameFile(ctx context.Context, cfg Config, oldPath, newPath string) (string, error) {
	if strings.TrimSpace(oldPath) == "" || strings.TrimSpace(newPath) == "" {
		return "", errors.New("源路径与目标路径不能为空")
	}
	cleanedOld, err := validateRemotePath(oldPath)
	if err != nil {
		return "", err
	}
	cleanedNew, err := validateRemotePath(newPath)
	if err != nil {
		return "", err
	}
	if cleanedOld == "/" || cleanedNew == "/" {
		return "", errors.New("禁止对根目录执行重命名或移动")
	}
	qOld, qNew := ShellQuote(cleanedOld), ShellQuote(cleanedNew)
	qOldParent, qNewParent := ShellQuote(path.Dir(cleanedOld)), ShellQuote(path.Dir(cleanedNew))
	script := fmt.Sprintf("test ! -L %s && test ! -L %s && mv -f -- %s %s", qOldParent, qNewParent, qOld, qNew)
	if err := runRemoteSh(ctx, cfg, script, "重命名路径", cleanedOld, func(*ssh.Session) {}); err != nil {
		return "", err
	}
	return cleanedNew, nil
}

// ReadFile 读取目标节点小文本文件内容（上限 1 MiB，拒绝符号链接与二进制文件）。
func ReadFile(ctx context.Context, cfg Config, filePath string) (FileContent, error) {
	if strings.TrimSpace(filePath) == "" {
		return FileContent{}, errors.New("文件路径不能为空")
	}
	cleaned, err := validateRemotePath(filePath)
	if err != nil {
		return FileContent{}, err
	}
	if cleaned == "/" {
		return FileContent{}, errors.New("无法读取根目录内容")
	}
	q := ShellQuote(cleaned)
	stdout := &limitedBuffer{limit: maxTextFileBytes + 1}
	script := fmt.Sprintf("test ! -L %s && test -f %s && cat -- %s", q, q, q)
	if err := runRemoteSh(ctx, cfg, script, "读取文件", cleaned, func(s *ssh.Session) { s.Stdout = stdout }); err != nil {
		return FileContent{}, err
	}
	return decodeTextFileContent(cleaned, stdout.Bytes(), stdout.Truncated())
}

func decodeTextFileContent(cleaned string, raw []byte, truncated bool) (FileContent, error) {
	if truncated || int64(len(raw)) > maxTextFileBytes {
		return FileContent{}, fmt.Errorf("文件 %s 超过 %d MiB 在线编辑上限，请使用下载功能", cleaned, maxTextFileBytes>>20)
	}
	if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return FileContent{}, fmt.Errorf("文件 %s 为二进制内容，不支持在线文本查看与编辑", cleaned)
	}
	return FileContent{Path: cleaned, Content: string(raw), Size: int64(len(raw))}, nil
}

// WriteFile 原子写入目标节点上的小文本文件（上限 1 MiB，拒绝符号链接）。
func WriteFile(ctx context.Context, cfg Config, filePath, content string) (FileContent, error) {
	if strings.TrimSpace(filePath) == "" {
		return FileContent{}, errors.New("文件路径不能为空")
	}
	if int64(len(content)) > maxTextFileBytes {
		return FileContent{}, fmt.Errorf("内容大小超过 %d MiB 在线编辑上限", maxTextFileBytes>>20)
	}
	cleaned, err := validateRemotePath(filePath)
	if err != nil {
		return FileContent{}, err
	}
	if cleaned == "/" {
		return FileContent{}, errors.New("无法写入根目录")
	}
	dir, base := path.Dir(cleaned), path.Base(cleaned)
	tmpPath := path.Join(dir, fmt.Sprintf(".aero-edit-%s-%d.tmp", base, time.Now().UnixNano()))
	qDir, qDest, qTmp := ShellQuote(dir), ShellQuote(cleaned), ShellQuote(tmpPath)
	script := fmt.Sprintf("test ! -L %s && mkdir -p -- %s && test ! -L %s && (cat > %s && mv -f -- %s %s) || { rm -f -- %s; exit 1; }", qDir, qDir, qDest, qTmp, qTmp, qDest, qTmp)
	if err := runRemoteSh(ctx, cfg, script, "写入文件", cleaned, func(s *ssh.Session) { s.Stdin = strings.NewReader(content) }); err != nil {
		return FileContent{}, err
	}
	return FileContent{Path: cleaned, Content: content, Size: int64(len(content))}, nil
}

// ArchiveDir 将目标节点指定目录打包为 tar.gz 并流式写入 writer。
func ArchiveDir(ctx context.Context, cfg Config, dirPath string, writer io.Writer) (string, error) {
	if strings.TrimSpace(dirPath) == "" {
		return "", errors.New("目录路径不能为空")
	}
	cleaned, err := validateRemotePath(dirPath)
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
		qTarget, qParent, qBase := ShellQuote(cleaned), ShellQuote(parent), ShellQuote(base)
		script = fmt.Sprintf("test ! -L %s && test -d %s && tar -czf - -C %s -- %s", qTarget, qTarget, qParent, qBase)
	}
	if err := withSession(ctx, cfg, func(_ *ssh.Client, s *ssh.Session) error {
		stderr := &limitedBuffer{limit: maxStderrBytes}
		pr, pw := io.Pipe()
		s.Stdout, s.Stderr = pw, stderr
		var limitExceeded atomic.Bool
		copyDone := make(chan error, 1)
		go func() {
			_, copyErr := io.Copy(writer, io.LimitReader(pr, maxDownloadBytes))
			if copyErr == nil {
				var extra [1]byte
				if n, _ := pr.Read(extra[:]); n > 0 {
					limitExceeded.Store(true)
					copyErr = fmt.Errorf("归档大小超过 %d MiB 上限", maxDownloadBytes>>20)
				}
			}
			_ = pr.CloseWithError(copyErr)
			copyDone <- copyErr
		}()
		runErr := runSessionWithContext(ctx, s, wrapShCommand(script))
		_ = pw.Close()
		copyErr := <-copyDone
		if limitExceeded.Load() || (runErr == nil && copyErr != nil) {
			return fmt.Errorf("打包目录 %s 失败: %w", cleaned, copyErr)
		}
		if runErr != nil {
			return sshFileErr("打包目录", cleaned, stderr, "（请确认路径为目录且系统包含 tar）", runErr)
		}
		return nil
	}); err != nil {
		return "", err
	}
	return archiveName, nil
}
