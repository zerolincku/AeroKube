package kubeclient

import (
	"sync"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// ClientBuilder 根据直连配置构建 Kubernetes 客户端，便于在单元测试中注入 Fake Client。
type ClientBuilder func(rawKubeconfig []byte, proxyURL string, insecureSkipTLSVerify bool, timeout time.Duration) (kubernetes.Interface, string, error)

// DefaultClientBuilder 使用标准 client-go 构建真实 Kubernetes 客户端。
func DefaultClientBuilder(rawKubeconfig []byte, proxyURL string, insecureSkipTLSVerify bool, timeout time.Duration) (kubernetes.Interface, string, error) {
	restCfg, serverURL, err := ParseAndValidateKubeconfig(rawKubeconfig, proxyURL, insecureSkipTLSVerify, timeout)
	if err != nil {
		return nil, "", err
	}
	clientset, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		return nil, "", err
	}
	return clientset, serverURL, nil
}

type cachedEntry struct {
	version               int64
	proxyURL              string
	insecureSkipTLSVerify bool
	apiServerURL          string
	client                kubernetes.Interface
}

// Manager 维护按 (clusterID, version) 缓存的多集群客户端连接池。
type Manager struct {
	mu      sync.RWMutex
	timeout time.Duration
	builder ClientBuilder
	entries map[string]cachedEntry
}

// NewManager 创建多集群连接池管理器。
func NewManager(timeout time.Duration, builder ClientBuilder) *Manager {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if builder == nil {
		builder = DefaultClientBuilder
	}
	return &Manager{
		timeout: timeout,
		builder: builder,
		entries: make(map[string]cachedEntry),
	}
}

// BuildTransient 不经过缓存直接构建临时客户端（用于导入前连通性预检）。
func (m *Manager) BuildTransient(rawKubeconfig []byte, proxyURL string, insecureSkipTLSVerify bool) (kubernetes.Interface, string, error) {
	return m.builder(rawKubeconfig, proxyURL, insecureSkipTLSVerify, m.timeout)
}

// GetClient 获取或重建指定集群的 Kubernetes 客户端。当集群 version 或连接参数变化时自动淘汰旧实例。
func (m *Manager) GetClient(clusterID string, version int64, rawKubeconfig []byte, proxyURL string, insecureSkipTLSVerify bool) (kubernetes.Interface, string, error) {
	m.mu.RLock()
	entry, ok := m.entries[clusterID]
	m.mu.RUnlock()
	if ok &&
		entry.version == version &&
		entry.proxyURL == proxyURL &&
		entry.insecureSkipTLSVerify == insecureSkipTLSVerify &&
		entry.client != nil {
		return entry.client, entry.apiServerURL, nil
	}

	client, serverURL, err := m.builder(rawKubeconfig, proxyURL, insecureSkipTLSVerify, m.timeout)
	if err != nil {
		return nil, "", err
	}

	m.mu.Lock()
	m.entries[clusterID] = cachedEntry{
		version:               version,
		proxyURL:              proxyURL,
		insecureSkipTLSVerify: insecureSkipTLSVerify,
		apiServerURL:          serverURL,
		client:                client,
	}
	m.mu.Unlock()
	return client, serverURL, nil
}

// Invalidate 主动清理指定集群的客户端缓存。
func (m *Manager) Invalidate(clusterID string) {
	m.mu.Lock()
	delete(m.entries, clusterID)
	m.mu.Unlock()
}

var _ *rest.Config
