// Package kubeclient 封装多集群 Kubernetes 客户端池、安全凭证解析与原生资源操作。
package kubeclient

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	defaultIdleClusterTTL    = 30 * time.Minute
	defaultMaxClusters       = 50
	maxReaperInterval        = 5 * time.Minute
	discoveryCacheTTL        = 5 * time.Minute
	discoveryRefreshCooldown = 15 * time.Second
)

// 连接池、KubeConfig 安全校验哨兵错误及内部配置。
var (
	ErrManagerClosed        = errors.New("cluster manager is closed")
	ErrInvalidKubeconfig    = errors.New("invalid kubeconfig")
	ErrUnsafeKubeconfig     = errors.New("unsafe kubeconfig: local file paths, exec plugins, and auth providers are forbidden")
	blockedDialPrefixes     = []netip.Prefix{netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("fe80::/10"), netip.MustParsePrefix("100.100.100.200/32"), netip.MustParsePrefix("fd00:ec2::254/128")}
	readOnlyApplyMetaFields = []string{"managedFields", "resourceVersion", "uid", "creationTimestamp", "generation", "selfLink"}
)

type (
	// ClientBuilder 根据直连配置构建 Kubernetes 客户端，便于在单元测试中注入 Fake Client。
	ClientBuilder func(rawKubeconfig []byte, proxyURL string, insecureSkipTLSVerify bool, timeout time.Duration) (kubernetes.Interface, string, error)
	// ManagerOptions 配置多集群连接池与 Informer 缓存的生命周期参数。
	ManagerOptions struct {
		IdleTTL             time.Duration
		MaxClusters         int
		SyncTimeout, Resync time.Duration
	}
	// ClusterHandle 封装单集群的 Clientset 与按需懒加载的 ClusterCache。
	ClusterHandle struct {
		clusterID, proxyURL, apiServerURL string
		version                           int64
		insecureSkipTLSVerify             bool
		restCfg, watchRestCfg             *rest.Config
		client, watchClient               kubernetes.Interface
		cache                             *ClusterCache
		applyCache                        discoveryApplyCache
		lastAccessUnixNano                atomic.Int64
	}
	// Manager 维护按 (clusterID, version) 缓存的多集群客户端与 Per-Cluster Informer 句柄池。
	Manager struct {
		mu                        sync.RWMutex
		timeout, idleTTL          time.Duration
		maxClusters               int
		syncTimeout, resync       time.Duration
		builder                   ClientBuilder
		useDefaultBuilder, closed bool
		entries                   map[string]*ClusterHandle
		inflightMu                sync.Mutex
		inflight                  map[inflightHandleKey]*inflightHandleCall
		stopReaper                chan struct{}
		closeOnce                 sync.Once
	}
	// ApplyYAMLItemResult 描述多文档 YAML Apply 中单个资源的校验或应用结果。
	ApplyYAMLItemResult struct {
		APIVersion string `json:"api_version"`
		Kind       string `json:"kind"`
		Namespace  string `json:"namespace,omitempty"`
		Name       string `json:"name"`
		Action     string `json:"action"`
	}
	// ApplyYAMLResult 汇总多文档 YAML Apply（或 Dry-Run 预检）结果。
	ApplyYAMLResult struct {
		DryRun bool                  `json:"dry_run"`
		Items  []ApplyYAMLItemResult `json:"items"`
	}
	// ApplyObjectValidator 在 RESTMapping 解析后、实际提交 Apply 前对每个资源对象执行权限/数据范围预检。
	ApplyObjectValidator func(gvk schema.GroupVersionKind, mapping *apimeta.RESTMapping, namespace string, obj *unstructured.Unstructured) error
	inflightHandleKey    struct {
		clusterID, proxyURL   string
		version               int64
		insecureSkipTLSVerify bool
	}
	inflightHandleCall struct {
		done   chan struct{}
		handle *ClusterHandle
		err    error
	}
	discoveryApplyCache struct {
		mu                       sync.Mutex
		dynClient                dynamic.Interface
		mapper                   apimeta.RESTMapper
		expiresAt, lastRefreshAt time.Time
	}
)

// DefaultClientBuilder 使用标准 client-go 构建真实 Kubernetes 客户端。
func DefaultClientBuilder(rawKubeconfig []byte, proxyURL string, insecureSkipTLSVerify bool, timeout time.Duration) (kubernetes.Interface, string, error) {
	restCfg, serverURL, err := ParseAndValidateKubeconfig(rawKubeconfig, proxyURL, insecureSkipTLSVerify, timeout)
	if err != nil {
		return nil, "", err
	}
	clientset, err := kubernetes.NewForConfig(restCfg)
	return clientset, cond(err == nil, serverURL, ""), err
}
func (h *ClusterHandle) matches(v int64, proxy string, insecure bool) bool {
	return h != nil && h.version == v && h.proxyURL == proxy && h.insecureSkipTLSVerify == insecure && h.client != nil
}
func (h *ClusterHandle) resolveCfg(cfg *rest.Config) *rest.Config {
	if cfg != nil || h == nil {
		return cfg
	}
	return h.restCfg
}
func (h *ClusterHandle) lastAccess() time.Time { return time.Unix(0, h.lastAccessUnixNano.Load()) }
func (h *ClusterHandle) touch() {
	if h != nil {
		h.lastAccessUnixNano.Store(time.Now().UnixNano())
	}
}
func (h *ClusterHandle) copyCfg(watch bool) *rest.Config {
	if h == nil {
		return nil
	}
	h.touch()
	cfg := cond(watch, h.watchRestCfg, h.restCfg)
	if cfg == nil {
		return nil
	}
	return rest.CopyConfig(cfg)
}
func closeHandles(handles []*ClusterHandle) {
	for _, h := range handles {
		h.Close()
	}
}

// ApplyMultiDocYAML 复用缓存的 Discovery RESTMapper 与 Dynamic Client 执行多文档 YAML 预检/应用。
func (h *ClusterHandle) ApplyMultiDocYAML(ctx context.Context, restCfg *rest.Config, rawYAML, defaultNamespace string, dryRun bool) (ApplyYAMLResult, error) {
	return h.ApplyMultiDocYAMLWithValidator(ctx, restCfg, rawYAML, defaultNamespace, dryRun, nil)
}

// ApplyMultiDocYAMLWithValidator 复用缓存的 Discovery RESTMapper 与 Dynamic Client 执行带预检回调的多文档 YAML Apply。
func (h *ClusterHandle) ApplyMultiDocYAMLWithValidator(ctx context.Context, restCfg *rest.Config, rawYAML, defaultNamespace string, dryRun bool, validator ApplyObjectValidator) (ApplyYAMLResult, error) {
	h.touch()
	return h.applyCache.ApplyWithValidator(ctx, h.resolveCfg(restCfg), rawYAML, defaultNamespace, dryRun, validator)
}

// DynamicClient 返回该集群缓存的 Kubernetes Dynamic Client。
func (h *ClusterHandle) DynamicClient(restCfg *rest.Config) (dynamic.Interface, error) {
	h.touch()
	c := &h.applyCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dynClient == nil {
		var err error
		if c.dynClient, err = dynamic.NewForConfig(h.resolveCfg(restCfg)); err != nil {
			return nil, err
		}
	}
	return c.dynClient, nil
}

// Client 返回底层的 Kubernetes Clientset。
func (h *ClusterHandle) Client() kubernetes.Interface { h.touch(); return h.client }

// RestConfig 返回该集群句柄缓存的 REST 配置副本。
func (h *ClusterHandle) RestConfig() *rest.Config { return h.copyCfg(false) }

// WatchRestConfig 返回禁用整请求超时的长连接 REST 配置副本。
func (h *ClusterHandle) WatchRestConfig() *rest.Config { return h.copyCfg(true) }

// WatchClient 返回禁用整请求超时的长连接 Clientset。
func (h *ClusterHandle) WatchClient() kubernetes.Interface {
	if h == nil {
		return nil
	}
	h.touch()
	return cmp.Or(h.watchClient, h.client)
}

// Cache 返回该集群的 Per-Cluster SharedInformerFactory 内存缓存。
func (h *ClusterHandle) Cache() *ClusterCache { h.touch(); return h.cache }

// APIServerURL 返回当前句柄对应的 APIServer 地址。
func (h *ClusterHandle) APIServerURL() string { return h.apiServerURL }

// Close 停止该集群下所有 Informer Watch Goroutine。
func (h *ClusterHandle) Close() {
	if h != nil && h.cache != nil {
		h.cache.Close()
	}
}

// NewManager 创建多集群连接池与 Per-Cluster Informer 管理器。
func NewManager(timeout time.Duration, builder ClientBuilder) *Manager {
	return NewManagerWithOptions(timeout, builder, ManagerOptions{defaultIdleClusterTTL, defaultMaxClusters, defaultInformerSyncTimeout, 0})
}

// NewManagerWithOptions 使用自定义生命周期参数创建管理器。
func NewManagerWithOptions(timeout time.Duration, builder ClientBuilder, opts ManagerOptions) *Manager {
	useDefault := builder == nil
	if useDefault {
		builder = DefaultClientBuilder
	}
	m := &Manager{
		timeout: cmp.Or(max(timeout, 0), 10*time.Second), idleTTL: opts.IdleTTL, maxClusters: cmp.Or(max(opts.MaxClusters, 0), defaultMaxClusters),
		syncTimeout: cmp.Or(max(opts.SyncTimeout, 0), defaultInformerSyncTimeout), resync: opts.Resync, builder: builder, useDefaultBuilder: useDefault,
		entries: make(map[string]*ClusterHandle), inflight: make(map[inflightHandleKey]*inflightHandleCall), stopReaper: make(chan struct{}),
	}
	if m.idleTTL > 0 {
		go func() {
			ticker := time.NewTicker(min(max(m.idleTTL/2, 50*time.Millisecond), maxReaperInterval))
			defer ticker.Stop()
			for {
				select {
				case <-m.stopReaper:
					return
				case <-ticker.C:
					now, evicted := time.Now(), []*ClusterHandle(nil)
					m.mu.Lock()
					for id, h := range m.entries {
						if now.Sub(h.lastAccess()) > m.idleTTL {
							evicted = append(evicted, h)
							delete(m.entries, id)
						}
					}
					m.mu.Unlock()
					closeHandles(evicted)
				}
			}
		}()
	}
	return m
}

// BuildTransient 不经过缓存直接构建临时客户端。
func (m *Manager) BuildTransient(rawKubeconfig []byte, proxyURL string, insecureSkipTLSVerify bool) (kubernetes.Interface, string, error) {
	return m.builder(rawKubeconfig, proxyURL, insecureSkipTLSVerify, m.timeout)
}

// GetHandle 获取或重建指定集群的句柄。
func (m *Manager) GetHandle(clusterID string, version int64, rawKubeconfig []byte, proxyURL string, insecureSkipTLSVerify bool) (*ClusterHandle, error) {
	if entry, err := m.LookupHandle(clusterID, version, proxyURL, insecureSkipTLSVerify); err != nil || entry != nil {
		return entry, err
	}
	key := inflightHandleKey{clusterID, proxyURL, version, insecureSkipTLSVerify}
	m.inflightMu.Lock()
	if existing, ok := m.inflight[key]; ok {
		m.inflightMu.Unlock()
		<-existing.done
		if existing.err != nil {
			return nil, existing.err
		}
		m.mu.RLock()
		closed := m.closed
		m.mu.RUnlock()
		if closed {
			return nil, ErrManagerClosed
		}
		existing.handle.touch()
		return existing.handle, nil
	}
	call := &inflightHandleCall{done: make(chan struct{})}
	m.inflight[key] = call
	m.inflightMu.Unlock()
	defer func() { m.inflightMu.Lock(); delete(m.inflight, key); m.inflightMu.Unlock(); close(call.done) }()
	if entry, err := m.LookupHandle(clusterID, version, proxyURL, insecureSkipTLSVerify); err != nil || entry != nil {
		call.handle, call.err = entry, err
		return entry, err
	}
	next, err := m.buildHandle(clusterID, version, rawKubeconfig, proxyURL, insecureSkipTLSVerify)
	if err != nil {
		call.err = err
		return nil, err
	}
	var toClose []*ClusterHandle
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		next.Close()
		call.err = ErrManagerClosed
		return nil, ErrManagerClosed
	}
	if cur := m.entries[clusterID]; cur.matches(version, proxyURL, insecureSkipTLSVerify) {
		cur.touch()
		toClose, next = append(toClose, next), cur
	} else {
		if cur != nil {
			toClose = append(toClose, cur)
		}
		m.entries[clusterID] = next
		if m.maxClusters > 0 && len(m.entries) > m.maxClusters {
			var oldestID string
			var oldest *ClusterHandle
			for id, h := range m.entries {
				if id != clusterID && (oldest == nil || h.lastAccess().Before(oldest.lastAccess())) {
					oldestID, oldest = id, h
				}
			}
			if oldest != nil {
				delete(m.entries, oldestID)
				toClose = append(toClose, oldest)
			}
		}
	}
	m.mu.Unlock()
	closeHandles(toClose)
	call.handle = next
	return next, nil
}
func (m *Manager) buildHandle(clusterID string, version int64, rawKubeconfig []byte, proxyURL string, insecureSkipTLSVerify bool) (*ClusterHandle, error) {
	var client, watchClient kubernetes.Interface
	var restCfg, watchRestCfg *rest.Config
	var serverURL string
	var err error
	if m.useDefaultBuilder {
		var base *rest.Config
		if base, serverURL, err = ParseAndValidateKubeconfig(rawKubeconfig, proxyURL, insecureSkipTLSVerify, m.timeout); err != nil {
			return nil, err
		}
		if client, err = kubernetes.NewForConfig(base); err != nil {
			return nil, err
		}
		restCfg, watchRestCfg = rest.CopyConfig(base), rest.CopyConfig(base)
		if restCfg.Timeout > 0 && restCfg.Timeout < 30*time.Second {
			restCfg.Timeout = 30 * time.Second
		}
		watchRestCfg.Timeout = 0
		if watchClient, err = kubernetes.NewForConfig(watchRestCfg); err != nil {
			return nil, err
		}
	} else if client, serverURL, err = m.builder(rawKubeconfig, proxyURL, insecureSkipTLSVerify, m.timeout); err != nil {
		return nil, err
	} else {
		watchClient = client
	}
	h := &ClusterHandle{clusterID: clusterID, version: version, proxyURL: proxyURL, insecureSkipTLSVerify: insecureSkipTLSVerify, apiServerURL: serverURL, restCfg: restCfg, watchRestCfg: watchRestCfg, client: client, watchClient: watchClient, cache: NewClusterCache(watchClient, m.resync, m.syncTimeout)}
	h.touch()
	return h, nil
}

// LookupHandle 查询内存缓存中版本与连接参数一致的健康句柄。
func (m *Manager) LookupHandle(clusterID string, version int64, proxyURL string, insecureSkipTLSVerify bool) (*ClusterHandle, error) {
	m.mu.RLock()
	closed, entry := m.closed, m.entries[clusterID]
	m.mu.RUnlock()
	if closed {
		return nil, ErrManagerClosed
	}
	if entry.matches(version, proxyURL, insecureSkipTLSVerify) {
		entry.touch()
		return entry, nil
	}
	return nil, nil
}

// GetClient 获取指定集群的 Kubernetes 客户端（刷新闲置活跃时间）。
func (m *Manager) GetClient(clusterID string, version int64, rawKubeconfig []byte, proxyURL string, insecureSkipTLSVerify bool) (kubernetes.Interface, string, error) {
	h, err := m.GetHandle(clusterID, version, rawKubeconfig, proxyURL, insecureSkipTLSVerify)
	if err != nil {
		return nil, "", err
	}
	return h.Client(), h.APIServerURL(), nil
}

// GetClientNoTouch 优先复用已存在的客户端且不刷新 lastAccess。
func (m *Manager) GetClientNoTouch(clusterID string, version int64, rawKubeconfig []byte, proxyURL string, insecureSkipTLSVerify bool) (kubernetes.Interface, string, error) {
	m.mu.RLock()
	entry := m.entries[clusterID]
	m.mu.RUnlock()
	if entry.matches(version, proxyURL, insecureSkipTLSVerify) {
		return entry.client, entry.APIServerURL(), nil
	}
	return m.BuildTransient(rawKubeconfig, proxyURL, insecureSkipTLSVerify)
}

// Invalidate 主动清理指定集群的客户端与 Informer 缓存。
func (m *Manager) Invalidate(clusterID string) {
	m.mu.Lock()
	old := m.entries[clusterID]
	delete(m.entries, clusterID)
	m.mu.Unlock()
	old.Close()
}

// Close 优雅停止后台闲置回收器并关闭全部集群的 Informer 缓存。
func (m *Manager) Close() {
	if m == nil {
		return
	}
	m.closeOnce.Do(func() {
		close(m.stopReaper)
		m.mu.Lock()
		m.closed = true
		handles := make([]*ClusterHandle, 0, len(m.entries))
		for k, h := range m.entries {
			handles = append(handles, h)
			delete(m.entries, k)
		}
		m.mu.Unlock()
		closeHandles(handles)
	})
}

// ParseAndValidateKubeconfig 安全解析并校验直连模式的 KubeConfig 内容。
func ParseAndValidateKubeconfig(raw []byte, proxyURL string, insecureSkipTLSVerify bool, timeout time.Duration) (*rest.Config, string, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, "", fmt.Errorf("%w: kubeconfig content is empty", ErrInvalidKubeconfig)
	}
	cfg, err := clientcmd.Load(raw)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrInvalidKubeconfig, err)
	}
	if cfg == nil || len(cfg.Clusters) == 0 {
		return nil, "", fmt.Errorf("%w: no clusters defined", ErrInvalidKubeconfig)
	}
	ctxName := strings.TrimSpace(cfg.CurrentContext)
	if ctxName == "" && len(cfg.Contexts) == 1 {
		for k := range cfg.Contexts {
			ctxName = k
		}
	}
	if ctxName == "" {
		return nil, "", fmt.Errorf("%w: current-context is empty", ErrInvalidKubeconfig)
	}
	cfg.CurrentContext = ctxName
	activeCtx := cfg.Contexts[ctxName]
	if activeCtx == nil {
		return nil, "", fmt.Errorf("%w: current-context %q not found", ErrInvalidKubeconfig, ctxName)
	}
	for name, c := range cfg.Clusters {
		if c != nil && strings.TrimSpace(c.CertificateAuthority) != "" {
			return nil, "", fmt.Errorf("%w: cluster %q uses local certificate-authority file path", ErrUnsafeKubeconfig, name)
		}
		if c != nil && strings.TrimSpace(c.ProxyURL) != "" {
			if _, err := parseHTTPURL(c.ProxyURL, ErrUnsafeKubeconfig, "proxy_url"); err != nil {
				return nil, "", fmt.Errorf("%w: cluster %q contains invalid proxy-url", ErrUnsafeKubeconfig, name)
			}
		}
	}
	for name, a := range cfg.AuthInfos {
		if a == nil {
			continue
		}
		for _, chk := range []struct {
			bad bool
			msg string
		}{
			{a.Exec != nil, "uses exec plugin"},
			{a.AuthProvider != nil, "uses auth-provider plugin"},
			{strings.TrimSpace(a.ClientCertificate) != "" || strings.TrimSpace(a.ClientKey) != "" || strings.TrimSpace(a.TokenFile) != "", "references local credential file path"},
		} {
			if chk.bad {
				return nil, "", fmt.Errorf("%w: user %q %s", ErrUnsafeKubeconfig, name, chk.msg)
			}
		}
	}
	if target := cfg.Clusters[activeCtx.Cluster]; target == nil || strings.TrimSpace(target.Server) == "" {
		return nil, "", fmt.Errorf("%w: active context references empty cluster server", ErrInvalidKubeconfig)
	}
	restCfg, err := clientcmd.NewDefaultClientConfig(*cfg, &clientcmd.ConfigOverrides{}).ClientConfig()
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrInvalidKubeconfig, err)
	}
	restCfg.Insecure = insecureSkipTLSVerify
	if insecureSkipTLSVerify {
		restCfg.CAData, restCfg.CAFile = nil, ""
	}
	parsedServer, err := parseHTTPURL(restCfg.Host, ErrInvalidKubeconfig, "cluster server URL")
	if err != nil {
		return nil, "", err
	}
	serverURL := strings.TrimRight(parsedServer.String(), "/")
	restCfg.Host = serverURL
	if trimmedProxy := strings.TrimSpace(proxyURL); trimmedProxy != "" {
		parsedProxy, err := parseHTTPURL(trimmedProxy, ErrInvalidKubeconfig, "proxy_url")
		if err != nil {
			return nil, "", err
		}
		restCfg.Proxy = http.ProxyURL(parsedProxy)
	}
	restCfg.Dial = (&net.Dialer{
		Timeout: 30 * time.Second, KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return fmt.Errorf("%w: invalid dial address %q: %w", ErrUnsafeKubeconfig, address, err)
			}
			if addr := ap.Addr(); !addr.IsValid() || slices.ContainsFunc(blockedDialPrefixes, func(p netip.Prefix) bool { return p.Contains(addr.Unmap()) }) {
				return fmt.Errorf("%w: dial target %s is blocked", ErrUnsafeKubeconfig, addr.String())
			}
			return nil
		},
	}).DialContext
	restCfg.Timeout, restCfg.QPS, restCfg.Burst = cond(timeout < 0, 10*time.Second, timeout), 50, 100
	return restCfg, serverURL, nil
}
func parseHTTPURL(raw string, sentinel error, label string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return nil, fmt.Errorf("%w: invalid %s %q", sentinel, label, raw)
	}
	if s := strings.ToLower(parsed.Scheme); s != "http" && s != "https" {
		return nil, fmt.Errorf("%w: unsupported %s scheme %q", sentinel, label, parsed.Scheme)
	}
	return parsed, nil
}

// ParseMultiDocYAML 将包含 `---` 分隔符的多文档 YAML/JSON 解析为 Unstructured 对象切片。
func ParseMultiDocYAML(rawYAML string) ([]*unstructured.Unstructured, error) {
	if rawYAML = strings.TrimSpace(rawYAML); rawYAML == "" {
		return nil, fmt.Errorf("%w: YAML content is empty", ErrInvalidYAMLPayload)
	}
	dec, objs := k8syaml.NewYAMLOrJSONDecoder(bytes.NewReader([]byte(rawYAML)), 4096), make([]*unstructured.Unstructured, 0)
	for {
		var raw map[string]any
		if err := dec.Decode(&raw); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
		}
		if len(raw) == 0 {
			continue
		}
		obj := &unstructured.Unstructured{Object: raw}
		gvk := obj.GroupVersionKind()
		if gvk.Version == "" || gvk.Kind == "" {
			return nil, fmt.Errorf("%w: each YAML document must specify apiVersion and kind", ErrInvalidYAMLPayload)
		}
		if strings.TrimSpace(obj.GetName()) == "" {
			return nil, fmt.Errorf("%w: %s is missing metadata.name", ErrInvalidYAMLPayload, gvk.Kind)
		}
		objs = append(objs, obj)
	}
	if len(objs) == 0 {
		return nil, fmt.Errorf("%w: no valid Kubernetes resource documents found", ErrInvalidYAMLPayload)
	}
	return objs, nil
}
func (c *discoveryApplyCache) getOrBuild(restCfg *rest.Config, forceRefresh bool) (dynamic.Interface, apimeta.RESTMapper, bool, error) {
	now := time.Now()
	c.mu.Lock()
	cachedDyn, cachedMapper := c.dynClient, c.mapper
	if cachedDyn != nil && cachedMapper != nil && ((!forceRefresh && now.Before(c.expiresAt)) || (forceRefresh && !c.lastRefreshAt.IsZero() && now.Sub(c.lastRefreshAt) < discoveryRefreshCooldown)) {
		c.mu.Unlock()
		return cachedDyn, cachedMapper, false, nil
	}
	c.mu.Unlock()
	disco, err := discovery.NewDiscoveryClientForConfig(restCfg)
	if err != nil {
		return nil, nil, false, err
	}
	grs, err := restmapper.GetAPIGroupResources(disco)
	if err != nil && (!discovery.IsGroupDiscoveryFailedError(err) || len(grs) == 0) {
		return nil, nil, false, err
	}
	mapper, dynClient := restmapper.NewDiscoveryRESTMapper(grs), cachedDyn
	if dynClient == nil {
		if dynClient, err = dynamic.NewForConfig(restCfg); err != nil {
			return nil, nil, false, err
		}
	}
	refreshedAt := time.Now()
	c.mu.Lock()
	if c.dynClient == nil {
		c.dynClient = dynClient
	}
	dynClient, c.mapper, c.expiresAt, c.lastRefreshAt = c.dynClient, mapper, refreshedAt.Add(discoveryCacheTTL), refreshedAt
	c.mu.Unlock()
	return dynClient, mapper, true, nil
}
func (c *discoveryApplyCache) ApplyWithValidator(ctx context.Context, restCfg *rest.Config, rawYAML, defaultNamespace string, dryRun bool, validator ApplyObjectValidator) (ApplyYAMLResult, error) {
	if restCfg == nil {
		return ApplyYAMLResult{}, errors.New("kubernetes rest config is nil")
	}
	objs, err := ParseMultiDocYAML(rawYAML)
	return flatMapErr(objs, err, func(objs []*unstructured.Unstructured) (ApplyYAMLResult, error) {
		dyn, mapper, _, err := c.getOrBuild(restCfg, false)
		if err != nil {
			return ApplyYAMLResult{}, err
		}
		res, err := applyUnstructuredObjects(ctx, dyn, mapper, objs, defaultNamespace, dryRun, validator)
		if err != nil && apimeta.IsNoMatchError(err) {
			if dyn, mapper, refreshed, rErr := c.getOrBuild(restCfg, true); rErr == nil && refreshed {
				return applyUnstructuredObjects(ctx, dyn, mapper, objs, defaultNamespace, dryRun, validator)
			}
		}
		return res, err
	})
}

// ApplyMultiDocYAML 使用 Kubernetes Server-Side Apply 执行多文档 YAML 创建/更新或 Dry-Run 预检。
func ApplyMultiDocYAML(ctx context.Context, restCfg *rest.Config, rawYAML, defaultNamespace string, dryRun bool) (ApplyYAMLResult, error) {
	return ApplyMultiDocYAMLWithValidator(ctx, restCfg, rawYAML, defaultNamespace, dryRun, nil)
}

// ApplyMultiDocYAMLWithValidator 使用临时 Discovery 客户端执行带预检回调的多文档 YAML Apply。
func ApplyMultiDocYAMLWithValidator(ctx context.Context, restCfg *rest.Config, rawYAML, defaultNamespace string, dryRun bool, validator ApplyObjectValidator) (ApplyYAMLResult, error) {
	return (&discoveryApplyCache{}).ApplyWithValidator(ctx, restCfg, rawYAML, defaultNamespace, dryRun, validator)
}
func applyUnstructuredObjects(ctx context.Context, dyn dynamic.Interface, mapper apimeta.RESTMapper, objs []*unstructured.Unstructured, defaultNamespace string, dryRun bool, validator ApplyObjectValidator) (ApplyYAMLResult, error) {
	if defaultNamespace = strings.TrimSpace(defaultNamespace); defaultNamespace == "" || defaultNamespace == AllNamespaces {
		defaultNamespace = "default"
	}
	type resolved struct {
		obj     *unstructured.Unstructured
		mapping *apimeta.RESTMapping
		ns      string
	}
	targets := make([]resolved, 0, len(objs))
	for _, obj := range objs {
		gvk := obj.GroupVersionKind()
		mapping, err := mapper.RESTMapping(schema.GroupKind{Group: gvk.Group, Kind: gvk.Kind}, gvk.Version)
		if err != nil {
			return ApplyYAMLResult{DryRun: dryRun}, fmt.Errorf("%w: unknown resource %s/%s: %w", ErrInvalidYAMLPayload, gvk.GroupVersion().String(), gvk.Kind, err)
		}
		ns := cond(mapping.Scope.Name() == apimeta.RESTScopeNameNamespace, cmp.Or(strings.TrimSpace(obj.GetNamespace()), defaultNamespace), "")
		if validator != nil {
			if err := validator(gvk, mapping, ns, obj); err != nil {
				return ApplyYAMLResult{DryRun: dryRun}, err
			}
		}
		targets = append(targets, resolved{obj, mapping, ns})
	}
	applyOpts, action := metav1.ApplyOptions{FieldManager: "aero-kube", Force: true, DryRun: cond(dryRun, []string{metav1.DryRunAll}, nil)}, cond(dryRun, "validated", "applied")
	items := make([]ApplyYAMLItemResult, 0, len(targets))
	for _, t := range targets {
		obj, m := t.obj, t.mapping
		for _, f := range readOnlyApplyMetaFields {
			unstructured.RemoveNestedField(obj.Object, "metadata", f)
		}
		unstructured.RemoveNestedField(obj.Object, "status")
		var dr dynamic.ResourceInterface = dyn.Resource(m.Resource)
		if m.Scope.Name() == apimeta.RESTScopeNameNamespace {
			obj.SetNamespace(t.ns)
			dr = dyn.Resource(m.Resource).Namespace(t.ns)
		} else {
			unstructured.RemoveNestedField(obj.Object, "metadata", "namespace")
		}
		applied, err := dr.Apply(ctx, obj.GetName(), obj, applyOpts)
		if err != nil {
			return ApplyYAMLResult{DryRun: dryRun, Items: items}, err
		}
		items = append(items, ApplyYAMLItemResult{applied.GetAPIVersion(), applied.GetKind(), applied.GetNamespace(), applied.GetName(), action})
	}
	return ApplyYAMLResult{dryRun, items}, nil
}
