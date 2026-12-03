package sshclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
)

// TerminalSize 描述 SSH 伪终端窗口尺寸。
type TerminalSize struct {
	Cols uint16
	Rows uint16
}

// Config 定义直连宿主机 SSH 会话参数。
type Config struct {
	Host                       string
	Port                       int
	Username                   string
	Password                   string
	PrivateKey                 string
	Passphrase                 string
	ExpectedHostKeyFingerprint string
	OnHostKey                  func(fingerprint string)
	OnConnected                func()
	Cols                       uint16
	Rows                       uint16
	Timeout                    time.Duration
}

// BuildHostKeyCallback 构造支持 TOFU（Trust On First Use）的 SSH 主机密钥校验回调。
// 当 expectedFingerprint 非空时严格比对 SHA256 指纹，防止中间人攻击；
// 首次连接（expectedFingerprint 为空）接受并通过 onHostKey 回调上报指纹供持久化。
func BuildHostKeyCallback(expectedFingerprint string, onHostKey func(fingerprint string)) ssh.HostKeyCallback {
	expected := strings.TrimSpace(expectedFingerprint)
	return func(hostname string, _ net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		if expected != "" && fp != expected {
			return fmt.Errorf(
				"SSH 主机 %s 公钥指纹校验失败（期望 %s，实际 %s）；若节点已重装请清除已保存 SSH 配置后重试",
				hostname, expected, fp,
			)
		}
		if onHostKey != nil {
			onHostKey(fp)
		}
		return nil
	}
}

var (
	blockedMetadataIPs = []net.IP{
		net.ParseIP("fd00:ec2::254"),
		net.ParseIP("100.100.100.200"),
	}
	sshKeepaliveInterval = 30 * time.Second
)

// validateResolvedIP 校验最终连接 IP，阻止回环、云元数据(169.254.0.0/16、fd00:ec2::254、100.100.100.200)及组播等危险网段，防止 DNS Rebinding SSRF。
func validateResolvedIP(ip net.IP, label string) error {
	if ip == nil {
		return fmt.Errorf("无效的 SSH 目标 IP %q", label)
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return fmt.Errorf("出于安全策略禁止 SSH 连接保留/回环/元数据网段地址 %q", label)
	}
	for _, blocked := range blockedMetadataIPs {
		if blocked != nil && ip.Equal(blocked) {
			return fmt.Errorf("出于安全策略禁止 SSH 连接保留/回环/元数据网段地址 %q", label)
		}
	}
	return nil
}

// ValidateHost 校验 SSH 目标主机地址，阻止回环、云元数据服务与非法地址，降低 SSRF 风险。
func ValidateHost(host string) error {
	host = strings.TrimSpace(host)
	if host == "" {
		return errors.New("SSH 目标主机地址不能为空")
	}
	if strings.ContainsAny(host, " \t\r\n/@\\") {
		return errors.New("SSH 目标主机地址格式非法")
	}
	lower := strings.ToLower(host)
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") ||
		lower == "metadata" || lower == "metadata.google.internal" {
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
	if c.Port <= 0 || c.Port > 65535 {
		return errors.New("SSH 端口必须在 1-65535 之间")
	}
	if strings.TrimSpace(c.Username) == "" {
		return errors.New("SSH 用户名不能为空")
	}
	if c.Password == "" && strings.TrimSpace(c.PrivateKey) == "" {
		return errors.New("请提供 SSH 密码或私钥凭证")
	}
	return nil
}

// BuildAuthMethods 按凭证类型构造 SSH 认证方式列表。
func BuildAuthMethods(password, privateKey, passphrase string) ([]ssh.AuthMethod, error) {
	methods := make([]ssh.AuthMethod, 0, 2)
	if key := strings.TrimSpace(privateKey); key != "" {
		var (
			signer ssh.Signer
			err    error
		)
		if passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(key), []byte(passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(key))
		}
		if err != nil {
			return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if password != "" {
		methods = append(methods,
			ssh.Password(password),
			ssh.KeyboardInteractive(func(_ string, _ string, questions []string, _ []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range questions {
					answers[i] = password
				}
				return answers, nil
			}),
		)
	}
	if len(methods) == 0 {
		return nil, errors.New("未提供有效的 SSH 认证方式")
	}
	return methods, nil
}

// dialClient 校验连接参数并通过 DNS-Rebinding 安全 Dialer 建立 SSH 客户端连接。
func dialClient(ctx context.Context, cfg Config) (*ssh.Client, error) {
	if cfg.Port == 0 {
		cfg.Port = 22
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	authMethods, err := BuildAuthMethods(cfg.Password, cfg.PrivateKey, cfg.Passphrase)
	if err != nil {
		return nil, err
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 12 * time.Second
	}

	sshCfg := &ssh.ClientConfig{
		User:            strings.TrimSpace(cfg.Username),
		Auth:            authMethods,
		HostKeyCallback: BuildHostKeyCallback(cfg.ExpectedHostKeyFingerprint, cfg.OnHostKey),
		Timeout:         timeout,
	}

	addr := net.JoinHostPort(strings.TrimSpace(cfg.Host), strconv.Itoa(cfg.Port))
	dialer := &net.Dialer{
		Timeout: timeout,
		Control: func(_ string, resolvedAddr string, _ syscall.RawConn) error {
			hostPart, _, splitErr := net.SplitHostPort(resolvedAddr)
			if splitErr != nil {
				return fmt.Errorf("解析 SSH 连接地址失败: %w", splitErr)
			}
			return validateResolvedIP(net.ParseIP(hostPart), hostPart)
		},
	}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("连接节点 %s 失败: %w", addr, err)
	}

	deadline := time.Now().Add(timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	_ = rawConn.SetDeadline(deadline)

	handshakeDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = rawConn.Close()
		case <-handshakeDone:
		}
	}()

	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, sshCfg)
	close(handshakeDone)
	if err != nil {
		_ = rawConn.Close()
		if ctx.Err() != nil {
			return nil, fmt.Errorf("SSH 认证握手失败: %w", ctx.Err())
		}
		return nil, fmt.Errorf("SSH 认证握手失败: %w", err)
	}
	if ctx.Err() != nil {
		_ = c.Close()
		return nil, fmt.Errorf("SSH 认证握手失败: %w", ctx.Err())
	}
	_ = rawConn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

// StartShell 建立 SSH 连接并打开交互式 xterm-256color PTY 会话，直到会话结束或上下文取消。
func StartShell(
	ctx context.Context,
	cfg Config,
	stdin io.Reader,
	stdout io.Writer,
	stderr io.Writer,
	resizeCh <-chan TerminalSize,
) error {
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

	cols := int(cfg.Cols)
	rows := int(cfg.Rows)
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 32
	}

	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := session.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		return fmt.Errorf("申请 PTY 失败: %w", err)
	}

	session.Stdin = stdin
	session.Stdout = stdout
	session.Stderr = stderr

	if err := session.Shell(); err != nil {
		return fmt.Errorf("启动远程 Shell 失败: %w", err)
	}

	done := make(chan struct{})
	defer close(done)

	// 监听上下文取消，主动关闭底层连接中断阻塞读取
	go func() {
		select {
		case <-ctx.Done():
			_ = session.Close()
			_ = client.Close()
		case <-done:
		}
	}()

	// 定期发送 SSH keepalive，防止长时间空闲被中间网络设备断开
	go func() {
		ticker := time.NewTicker(sshKeepaliveInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, _, err := client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
					return
				}
			}
		}
	}()

	// 监听终端窗口尺寸变化
	if resizeCh != nil {
		go func() {
			for {
				select {
				case <-done:
					return
				case <-ctx.Done():
					return
				case sz, ok := <-resizeCh:
					if !ok {
						return
					}
					if sz.Cols > 0 && sz.Rows > 0 {
						_ = session.WindowChange(int(sz.Rows), int(sz.Cols))
					}
				}
			}
		}()
	}

	if err := session.Wait(); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}
