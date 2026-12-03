// Package kubeclient 封装多集群 Kubernetes 客户端池、安全凭证解析与原生资源操作。
package kubeclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

var (
	// ErrInvalidKubeconfig 表示 KubeConfig 格式不合法或缺少必要上下文。
	ErrInvalidKubeconfig = errors.New("invalid kubeconfig")
	// ErrUnsafeKubeconfig 表示 KubeConfig 包含本地文件路径引用、外部命令插件或不安全目标地址等禁止配置。
	ErrUnsafeKubeconfig = errors.New("unsafe kubeconfig: local file paths, exec plugins, and auth providers are forbidden")

	blockedDialPrefixes = []netip.Prefix{
		netip.MustParsePrefix("169.254.0.0/16"),     // IPv4 link-local & AWS/GCP/Azure IMDS
		netip.MustParsePrefix("fe80::/10"),          // IPv6 link-local
		netip.MustParsePrefix("100.100.100.200/32"), // Alibaba Cloud metadata
		netip.MustParsePrefix("fd00:ec2::254/128"),  // AWS IMDSv2 IPv6
	}
)

// ParseAndValidateKubeconfig 安全解析并校验直连模式的 KubeConfig 内容。
// 严格拒绝任何本地文件引用（CA/Cert/Key/TokenFile）与外部命令执行插件（exec/auth-provider）。
// 当 insecureSkipTLSVerify 为 true 时，自动清理内联 CAData 并跳过服务端证书校验（适用于自签名证书或 VIP 转发场景）。
func ParseAndValidateKubeconfig(raw []byte, proxyURL string, insecureSkipTLSVerify bool, timeout time.Duration) (*rest.Config, string, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, "", fmt.Errorf("%w: kubeconfig content is empty", ErrInvalidKubeconfig)
	}

	apiCfg, err := clientcmd.Load(raw)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrInvalidKubeconfig, err)
	}
	if err := validateSafeRawConfig(apiCfg); err != nil {
		return nil, "", err
	}

	clientCfg := clientcmd.NewDefaultClientConfig(*apiCfg, &clientcmd.ConfigOverrides{})
	restCfg, err := clientCfg.ClientConfig()
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrInvalidKubeconfig, err)
	}

	if insecureSkipTLSVerify {
		restCfg.Insecure = true
		restCfg.CAData = nil
		restCfg.CAFile = ""
	} else {
		restCfg.Insecure = false
	}

	serverURL, err := normalizeServerURL(restCfg.Host)
	if err != nil {
		return nil, "", err
	}
	restCfg.Host = serverURL

	if trimmedProxy := strings.TrimSpace(proxyURL); trimmedProxy != "" {
		parsedProxy, err := validateProxyURL(trimmedProxy, ErrInvalidKubeconfig)
		if err != nil {
			return nil, "", err
		}
		restCfg.Proxy = http.ProxyURL(parsedProxy)
	}

	// 拨号阶段 SSRF 防护：拦截云元数据与链路本地地址，同时保留 127.0.0.1 与私网集群地址。
	restCfg.Dial = newSafeDialContext()

	// timeout == 0 表示显式禁用整请求超时（用于 Informer Watch / Pod Logs Stream / Exec 长连接）；
	// 仅在 timeout < 0 时回落默认 10 秒短请求超时。
	if timeout < 0 {
		timeout = 10 * time.Second
	}
	restCfg.Timeout = timeout
	restCfg.QPS = 50
	restCfg.Burst = 100

	return restCfg, serverURL, nil
}

func validateSafeRawConfig(cfg *clientcmdapi.Config) error {
	if cfg == nil || len(cfg.Clusters) == 0 {
		return fmt.Errorf("%w: no clusters defined", ErrInvalidKubeconfig)
	}

	ctxName := strings.TrimSpace(cfg.CurrentContext)
	if ctxName == "" && len(cfg.Contexts) == 1 {
		for k := range cfg.Contexts {
			ctxName = k
		}
	}
	if ctxName == "" {
		return fmt.Errorf("%w: current-context is empty", ErrInvalidKubeconfig)
	}
	cfg.CurrentContext = ctxName

	activeCtx, ok := cfg.Contexts[ctxName]
	if !ok || activeCtx == nil {
		return fmt.Errorf("%w: current-context %q not found", ErrInvalidKubeconfig, ctxName)
	}

	for name, cluster := range cfg.Clusters {
		if cluster == nil {
			continue
		}
		if strings.TrimSpace(cluster.CertificateAuthority) != "" {
			return fmt.Errorf("%w: cluster %q uses local certificate-authority file path", ErrUnsafeKubeconfig, name)
		}
		if strings.TrimSpace(cluster.ProxyURL) != "" {
			if _, err := validateProxyURL(cluster.ProxyURL, ErrUnsafeKubeconfig); err != nil {
				return fmt.Errorf("%w: cluster %q contains invalid proxy-url", ErrUnsafeKubeconfig, name)
			}
		}
	}

	for name, auth := range cfg.AuthInfos {
		if auth == nil {
			continue
		}
		if auth.Exec != nil {
			return fmt.Errorf("%w: user %q uses exec plugin", ErrUnsafeKubeconfig, name)
		}
		if auth.AuthProvider != nil {
			return fmt.Errorf("%w: user %q uses auth-provider plugin", ErrUnsafeKubeconfig, name)
		}
		if strings.TrimSpace(auth.ClientCertificate) != "" ||
			strings.TrimSpace(auth.ClientKey) != "" ||
			strings.TrimSpace(auth.TokenFile) != "" {
			return fmt.Errorf("%w: user %q references local credential file path", ErrUnsafeKubeconfig, name)
		}
	}

	targetCluster := cfg.Clusters[activeCtx.Cluster]
	if targetCluster == nil || strings.TrimSpace(targetCluster.Server) == "" {
		return fmt.Errorf("%w: active context references empty cluster server", ErrInvalidKubeconfig)
	}
	return nil
}

func normalizeServerURL(rawHost string) (string, error) {
	trimmed := strings.TrimSpace(rawHost)
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("%w: invalid cluster server URL %q", ErrInvalidKubeconfig, rawHost)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "https" && scheme != "http" {
		return "", fmt.Errorf("%w: unsupported server URL scheme %q", ErrInvalidKubeconfig, parsed.Scheme)
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

func validateProxyURL(raw string, sentinel error) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("%w: invalid proxy_url", sentinel)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		return parsed, nil
	default:
		return nil, fmt.Errorf("%w: unsupported proxy scheme %q", sentinel, parsed.Scheme)
	}
}

func newSafeDialContext() func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return fmt.Errorf("%w: invalid dial address %q: %w", ErrUnsafeKubeconfig, address, err)
			}
			if isBlockedDialIP(ap.Addr()) {
				return fmt.Errorf("%w: dial target %s is blocked", ErrUnsafeKubeconfig, ap.Addr().String())
			}
			return nil
		},
	}
	return dialer.DialContext
}

func isBlockedDialIP(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	unmapped := addr.Unmap()
	for _, prefix := range blockedDialPrefixes {
		if prefix.Contains(unmapped) {
			return true
		}
	}
	return false
}
