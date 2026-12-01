// Package kubeclient 封装多集群 Kubernetes 客户端池、安全凭证解析与原生资源操作。
package kubeclient

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

var (
	// ErrInvalidKubeconfig 表示 KubeConfig 格式不合法或缺少必要上下文。
	ErrInvalidKubeconfig = errors.New("invalid kubeconfig")
	// ErrUnsafeKubeconfig 表示 KubeConfig 包含本地文件路径引用或外部命令插件等不安全字段。
	ErrUnsafeKubeconfig = errors.New("unsafe kubeconfig: local file paths, exec plugins, and auth providers are forbidden")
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
		return nil, "", fmt.Errorf("%w: %v", ErrInvalidKubeconfig, err)
	}
	if err := validateSafeRawConfig(apiCfg); err != nil {
		return nil, "", err
	}

	clientCfg := clientcmd.NewDefaultClientConfig(*apiCfg, &clientcmd.ConfigOverrides{})
	restCfg, err := clientCfg.ClientConfig()
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrInvalidKubeconfig, err)
	}

	if insecureSkipTLSVerify {
		restCfg.TLSClientConfig.Insecure = true
		restCfg.TLSClientConfig.CAData = nil
		restCfg.TLSClientConfig.CAFile = ""
	}

	serverURL, err := normalizeServerURL(restCfg.Host)
	if err != nil {
		return nil, "", err
	}
	restCfg.Host = serverURL

	if trimmedProxy := strings.TrimSpace(proxyURL); trimmedProxy != "" {
		parsedProxy, err := url.Parse(trimmedProxy)
		if err != nil || parsedProxy.Scheme == "" || parsedProxy.Host == "" {
			return nil, "", fmt.Errorf("%w: invalid proxy_url", ErrInvalidKubeconfig)
		}
		switch strings.ToLower(parsedProxy.Scheme) {
		case "http", "https", "socks5":
		default:
			return nil, "", fmt.Errorf("%w: unsupported proxy scheme %q", ErrInvalidKubeconfig, parsedProxy.Scheme)
		}
		restCfg.Proxy = http.ProxyURL(parsedProxy)
	}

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
			if u, err := url.Parse(cluster.ProxyURL); err != nil || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5") {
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
