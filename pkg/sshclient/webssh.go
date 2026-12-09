// Package sshclient 提供安全加固的节点 SSH 终端、命令执行与远程文件操作客户端。
package sshclient

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	maxCommandOutputBytes = 64 << 10
	maxListOutputBytes    = 4 << 20
	maxStderrBytes        = 16 << 10
	maxDownloadBytes      = 100 << 20
)

var (
	blockedMetadataIPs        = []net.IP{net.ParseIP("fd00:ec2::254"), net.ParseIP("100.100.100.200")}
	sshKeepaliveInterval      = 30 * time.Second
	sessionCancelGraceTimeout = 2 * time.Second
)

// CommandResult 表示在宿主机上非交互执行单条 Shell 命令的结果。
type CommandResult struct {
	ExitCode       int
	Stdout, Stderr string
	Truncated      bool
}

// TerminalSize 描述 SSH 伪终端窗口尺寸。
type TerminalSize struct{ Cols, Rows uint16 }

// FileEntry 描述远程宿主机目录中的单个文件或目录条目。
type FileEntry struct {
	Name, Path, Mode string
	Size             int64
	ModTime          string
	IsDir, IsSymlink bool
}

// Config 定义直连宿主机 SSH 会话参数。
type Config struct {
	Host                                                                   string
	Port                                                                   int
	Username, Password, PrivateKey, Passphrase, ExpectedHostKeyFingerprint string
	OnHostKey                                                              func(fingerprint string)
	OnConnected                                                            func()
	Cols, Rows                                                             uint16
	Timeout                                                                time.Duration
}

type limitedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.limit > 0 {
		if remain := l.limit - l.buf.Len(); len(p) > remain {
			if remain > 0 {
				_, _ = l.buf.Write(p[:remain])
			}
			l.truncated = true
			return len(p), nil
		}
	}
	return l.buf.Write(p)
}
func (l *limitedBuffer) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.buf.String() }
func (l *limitedBuffer) Bytes() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	return bytes.Clone(l.buf.Bytes())
}
func (l *limitedBuffer) Truncated() bool { l.mu.Lock(); defer l.mu.Unlock(); return l.truncated }
func posOr[T cmp.Ordered](v, def T) T {
	var zero T
	if v > zero {
		return v
	}
	return def
}

// BuildHostKeyCallback 构造支持 TOFU（Trust On First Use）的 SSH 主机密钥校验回调。
func BuildHostKeyCallback(expectedFingerprint string, onHostKey func(fingerprint string)) ssh.HostKeyCallback {
	expected := strings.TrimSpace(expectedFingerprint)
	return func(hostname string, _ net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		if expected != "" && fp != expected {
			return fmt.Errorf("SSH 主机 %s 公钥指纹校验失败（期望 %s，实际 %s）；若节点已重装请清除已保存 SSH 配置后重试", hostname, expected, fp)
		}
		if onHostKey != nil {
			onHostKey(fp)
		}
		return nil
	}
}

func validateResolvedIP(ip net.IP, label string) error {
	if ip == nil {
		return fmt.Errorf("无效的 SSH 目标 IP %q", label)
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() ||
		slices.ContainsFunc(blockedMetadataIPs, func(b net.IP) bool { return b != nil && ip.Equal(b) }) {
		return fmt.Errorf("出于安全策略禁止 SSH 连接保留/回环/元数据网段地址 %q", label)
	}
	return nil
}

// ValidateHost 校验 SSH 目标主机地址，阻止回环、云元数据服务与非法地址，降低 SSRF 风险。
func ValidateHost(host string) error {
	host = strings.TrimSpace(host)
	lo := strings.ToLower(host)
	switch {
	case host == "":
		return errors.New("SSH 目标主机地址不能为空")
	case strings.ContainsAny(host, " \t\r\n/@\\"):
		return errors.New("SSH 目标主机地址格式非法")
	case lo == "localhost" || strings.HasSuffix(lo, ".localhost") || lo == "metadata" || lo == "metadata.google.internal":
		return fmt.Errorf("出于安全策略禁止 SSH 连接目标地址 %q", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		return validateResolvedIP(ip, host)
	}
	return nil
}

// Validate 校验 SSH 连接参数完整性。
func (c Config) Validate() error {
	if err := ValidateHost(c.Host); err != nil {
		return err
	}
	switch {
	case c.Port <= 0 || c.Port > 65535:
		return errors.New("SSH 端口必须在 1-65535 之间")
	case strings.TrimSpace(c.Username) == "":
		return errors.New("SSH 用户名不能为空")
	case c.Password == "" && strings.TrimSpace(c.PrivateKey) == "":
		return errors.New("请提供 SSH 密码或私钥凭证")
	}
	return nil
}

// BuildAuthMethods 按凭证类型构造 SSH 认证方式列表。
func BuildAuthMethods(password, privateKey, passphrase string) ([]ssh.AuthMethod, error) {
	methods := make([]ssh.AuthMethod, 0, 2)
	if key := strings.TrimSpace(privateKey); key != "" {
		signer, err := ssh.ParsePrivateKey([]byte(key))
		if passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(key), []byte(passphrase))
		}
		if err != nil {
			return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if password != "" {
		methods = append(methods, ssh.Password(password), ssh.KeyboardInteractive(func(_, _ string, qs []string, _ []bool) ([]string, error) {
			return slices.Repeat([]string{password}, len(qs)), nil
		}))
	}
	if len(methods) == 0 {
		return nil, errors.New("未提供有效的 SSH 认证方式")
	}
	return methods, nil
}

func dialClient(ctx context.Context, cfg Config) (*ssh.Client, error) {
	cfg.Port = cmp.Or(cfg.Port, 22)
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	authMethods, err := BuildAuthMethods(cfg.Password, cfg.PrivateKey, cfg.Passphrase)
	if err != nil {
		return nil, err
	}
	timeout := posOr(cfg.Timeout, 12*time.Second)
	sshCfg := &ssh.ClientConfig{User: strings.TrimSpace(cfg.Username), Auth: authMethods, Timeout: timeout, HostKeyCallback: BuildHostKeyCallback(cfg.ExpectedHostKeyFingerprint, cfg.OnHostKey)}
	addr := net.JoinHostPort(strings.TrimSpace(cfg.Host), strconv.Itoa(cfg.Port))
	dialer := &net.Dialer{Timeout: timeout, Control: func(_, resolvedAddr string, _ syscall.RawConn) error {
		hostPart, _, splitErr := net.SplitHostPort(resolvedAddr)
		if splitErr != nil {
			return fmt.Errorf("解析 SSH 连接地址失败: %w", splitErr)
		}
		return validateResolvedIP(net.ParseIP(hostPart), hostPart)
	}}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("连接节点 %s 失败: %w", addr, err)
	}
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = rawConn.SetDeadline(deadline)
	stopCancel := context.AfterFunc(ctx, func() { _ = rawConn.Close() })
	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, sshCfg)
	stopCancel()
	if err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("SSH 认证握手失败: %w", cmp.Or(ctx.Err(), err))
	}
	if ctx.Err() != nil {
		_ = c.Close()
		return nil, fmt.Errorf("SSH 认证握手失败: %w", ctx.Err())
	}
	_ = rawConn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

func withSession(ctx context.Context, cfg Config, fn func(*ssh.Client, *ssh.Session) error) error {
	client, err := dialClient(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	if cfg.OnConnected != nil {
		cfg.OnConnected()
	}
	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	defer func() { _ = session.Close() }()
	return fn(client, session)
}

// ExecCommand 通过已校验的 SSH 配置在目标节点宿主机执行非交互式 Shell 命令。
func ExecCommand(ctx context.Context, cfg Config, command string) (CommandResult, error) {
	if command = strings.TrimSpace(command); command == "" {
		return CommandResult{}, errors.New("执行的命令不能为空")
	}
	var res CommandResult
	err := withSession(ctx, cfg, func(_ *ssh.Client, s *ssh.Session) error {
		stdout, stderr := &limitedBuffer{limit: maxCommandOutputBytes}, &limitedBuffer{limit: maxCommandOutputBytes}
		s.Stdout, s.Stderr = stdout, stderr
		runErr := runSessionWithContext(ctx, s, command)
		res = CommandResult{Stdout: stdout.String(), Stderr: stderr.String(), Truncated: stdout.Truncated() || stderr.Truncated()}
		var exitErr *ssh.ExitError
		if errors.As(runErr, &exitErr) {
			res.ExitCode = exitErr.ExitStatus()
			return nil
		}
		return runErr
	})
	return res, err
}

// StartShell 建立 SSH 连接并打开交互式 xterm-256color PTY 会话，直到会话结束或上下文取消。
func StartShell(ctx context.Context, cfg Config, stdin io.Reader, stdout, stderr io.Writer, resizeCh <-chan TerminalSize) error {
	return withSession(ctx, cfg, func(client *ssh.Client, session *ssh.Session) error {
		if err := session.RequestPty("xterm-256color", posOr(int(cfg.Rows), 32), posOr(int(cfg.Cols), 120), ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 14400, ssh.TTY_OP_OSPEED: 14400}); err != nil {
			return fmt.Errorf("申请 PTY 失败: %w", err)
		}
		session.Stdin, session.Stdout, session.Stderr = stdin, stdout, stderr
		if err := session.Shell(); err != nil {
			return fmt.Errorf("启动远程 Shell 失败: %w", err)
		}
		sCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(ctx, func() { _ = session.Close(); _ = client.Close() })()
		go func() {
			t := time.NewTicker(sshKeepaliveInterval)
			defer t.Stop()
			keepaliveCh := t.C
			for {
				select {
				case <-sCtx.Done():
					return
				case <-keepaliveCh:
					if _, _, err := client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
						t.Stop()
						keepaliveCh = nil
					}
				case sz, ok := <-resizeCh:
					if !ok {
						resizeCh = nil
					} else if sz.Cols > 0 && sz.Rows > 0 {
						_ = session.WindowChange(int(sz.Rows), int(sz.Cols))
					}
				}
			}
		}()
		if err := session.Wait(); err != nil && ctx.Err() == nil {
			return err
		}
		return nil
	})
}

// ShellQuote 使用 POSIX 单引号转义参数，防止命令注入。
func ShellQuote(s string) string         { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
func wrapShCommand(script string) string { return "/bin/sh -c " + ShellQuote(script) }

// CleanRemotePath 规范化远程 POSIX 绝对路径；若包含空字节或换行符则返回空字符串。
func CleanRemotePath(p string) string {
	if strings.ContainsAny(p, "\x00\r\n") {
		return ""
	}
	return path.Clean("/" + strings.TrimSpace(p))
}
func validateRemotePath(p string) (string, error) {
	if cleaned := CleanRemotePath(p); cleaned != "" {
		return cleaned, nil
	}
	return "", errors.New("远程路径不能包含空字节或换行符")
}

// ValidateFileName 校验上传文件名，禁止路径分隔符与目录穿越。
func ValidateFileName(name string) (string, error) {
	switch {
	case strings.ContainsAny(name, "\x00\r\n"):
		return "", errors.New("文件名不能包含非法控制字符")
	case strings.ContainsAny(name, `/\`):
		return "", errors.New("文件名不能包含路径分隔符")
	}
	if name = strings.TrimSpace(name); name == "" || name == "." || name == ".." {
		return "", errors.New("文件名不合法")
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
		fields := strings.Fields(line)
		if line == "" || strings.HasPrefix(line, "total ") || len(fields) < 8 || len(fields[0]) < 2 || strings.IndexByte("-dlbcps", fields[0][0]) < 0 {
			continue
		}
		mode := fields[0]
		size, _ := strconv.ParseInt(fields[4], 10, 64)
		var modTime, name string
		if len(fields[5]) == 10 && fields[5][4] == '-' && fields[5][7] == '-' {
			modTime, name = fields[5]+" "+fields[6], extractLSName(line, fields, 7)
		} else if len(fields) >= 9 {
			modTime, name = fields[5]+" "+fields[6]+" "+fields[7], extractLSName(line, fields, 8)
		} else {
			continue
		}
		if mode[0] == 'l' {
			name, _, _ = strings.Cut(name, " -> ")
		}
		if name = strings.TrimSpace(name); name == "" || name == "." || name == ".." {
			continue
		}
		entries = append(entries, FileEntry{Name: name, Path: path.Join(dirPath, name), Mode: mode, Size: size, ModTime: modTime, IsDir: mode[0] == 'd', IsSymlink: mode[0] == 'l'})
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

func extractLSName(line string, fields []string, nameFieldIdx int) string {
	pos := 0
	for i := range nameFieldIdx {
		idx := strings.Index(line[pos:], fields[i])
		if idx < 0 {
			return strings.Join(fields[nameFieldIdx:], " ")
		}
		pos += idx + len(fields[i])
	}
	return strings.TrimLeft(line[pos:], " \t")
}

func sshFileErr(action, target string, stderr *limitedBuffer, suffix string, err error) error {
	if msg := strings.TrimSpace(stderr.String()); msg != "" {
		return fmt.Errorf("%s %s 失败: %s", action, target, msg)
	}
	return fmt.Errorf("%s %s 失败%s: %w", action, target, suffix, err)
}

func runRemoteSh(ctx context.Context, cfg Config, script, action, target string, setup func(*ssh.Session)) error {
	return withSession(ctx, cfg, func(_ *ssh.Client, s *ssh.Session) error {
		stderr := &limitedBuffer{limit: maxStderrBytes}
		s.Stderr = stderr
		setup(s)
		if err := runSessionWithContext(ctx, s, wrapShCommand(script)); err != nil {
			return sshFileErr(action, target, stderr, "", err)
		}
		return nil
	})
}

// ListFiles 通过 SSH 列出目标节点指定目录的文件列表。
func ListFiles(ctx context.Context, cfg Config, dirPath string) (string, []FileEntry, error) {
	cleaned, err := validateRemotePath(dirPath)
	if err != nil {
		return "", nil, err
	}
	stdout, q := &limitedBuffer{limit: maxListOutputBytes}, ShellQuote(cleaned)
	script := fmt.Sprintf("LC_ALL=C ls -la --time-style=long-iso -- %s 2>/dev/null || LC_ALL=C ls -la -- %s", q, q)
	if err := runRemoteSh(ctx, cfg, script, "读取目录", cleaned, func(s *ssh.Session) { s.Stdout = stdout }); err != nil {
		return "", nil, err
	}
	return cleaned, ParseLSOutput(cleaned, stdout.String()), nil
}

// UploadFile 通过 SSH 标准输入流将文件原子写入节点目标目录（拒绝符号链接）。
func UploadFile(ctx context.Context, cfg Config, destDir, fileName string, reader io.Reader) (string, error) {
	cleanedDir, err := validateRemotePath(destDir)
	if err != nil {
		return "", err
	}
	safeName, err := ValidateFileName(fileName)
	if err != nil {
		return "", err
	}
	destPath := path.Join(cleanedDir, safeName)
	tmpPath := path.Join(cleanedDir, fmt.Sprintf(".aero-upload-%s-%d.tmp", safeName, time.Now().UnixNano()))
	qDir, qDest, qTmp := ShellQuote(cleanedDir), ShellQuote(destPath), ShellQuote(tmpPath)
	script := fmt.Sprintf("test ! -L %s && mkdir -p -- %s && test ! -L %s && (cat > %s && mv -f -- %s %s) || { rm -f -- %s; exit 1; }", qDir, qDir, qDest, qTmp, qTmp, qDest, qTmp)
	if err := runRemoteSh(ctx, cfg, script, "上传文件到", destPath, func(s *ssh.Session) { s.Stdin = reader }); err != nil {
		return "", err
	}
	return destPath, nil
}

// DownloadFile 通过 SSH 流式读取节点上的指定普通文件并写入 writer（拒绝符号链接，单次上限 100 MiB）。
func DownloadFile(ctx context.Context, cfg Config, filePath string, writer io.Writer) error {
	if strings.TrimSpace(filePath) == "" {
		return errors.New("文件路径不能为空")
	}
	cleaned, err := validateRemotePath(filePath)
	if err != nil {
		return err
	}
	if cleaned == "/" {
		return errors.New("无法下载根目录")
	}
	return withSession(ctx, cfg, func(_ *ssh.Client, s *ssh.Session) error {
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
					copyErr = fmt.Errorf("文件大小超过 %d MiB 上限", maxDownloadBytes>>20)
				}
			}
			_ = pr.CloseWithError(copyErr)
			copyDone <- copyErr
		}()
		q := ShellQuote(cleaned)
		runErr := runSessionWithContext(ctx, s, wrapShCommand(fmt.Sprintf("test ! -L %s && test -f %s && cat -- %s", q, q, q)))
		_ = pw.Close()
		copyErr := <-copyDone
		if limitExceeded.Load() || (runErr == nil && copyErr != nil) {
			return fmt.Errorf("下载文件 %s 失败: %w", cleaned, copyErr)
		}
		if runErr != nil {
			return sshFileErr("下载文件", cleaned, stderr, "（请确认路径为可读普通文件且非符号链接）", runErr)
		}
		return nil
	})
}

func runSessionWithContext(ctx context.Context, session interface {
	Start(string) error
	Wait() error
	Close() error
	Signal(ssh.Signal) error
}, cmd string) error {
	if err := session.Start(cmd); err != nil {
		return err
	}
	var waitErr error
	done := make(chan struct{})
	go func() { waitErr = session.Wait(); close(done) }()
	select {
	case <-ctx.Done():
		_ = session.Signal(ssh.SIGTERM)
		_ = session.Close()
		t := time.NewTimer(sessionCancelGraceTimeout)
		defer t.Stop()
		select {
		case <-done:
		case <-t.C:
		}
		return ctx.Err()
	case <-done:
		return waitErr
	}
}
