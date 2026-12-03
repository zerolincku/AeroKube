package kubeclient

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

const (
	defaultIdleClusterTTL = 30 * time.Minute
	defaultMaxClusters    = 50
	maxReaperInterval     = 5 * time.Minute
)

// ErrManagerClosed 表示多集群客户端管理器已关闭，不再接受新连接请求。
var ErrManagerClosed = errors.New("cluster manager is closed")

type inflightHandleKey struct {
	clusterID             string
	version               int64
	proxyURL              string
	insecureSkipTLSVerify bool
}

type inflightHandleCall struct {
	done   chan struct{}
	handle *ClusterHandle
	err    error
}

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

// ManagerOptions 配置多集群连接池与 Informer 缓存的生命周期参数。
type ManagerOptions struct {
	IdleTTL     time.Duration
	MaxClusters int
	SyncTimeout time.Duration
	Resync      time.Duration
}

// ClusterHandle 封装单集群的 Clientset 与按需懒加载的 ClusterCache，生命周期随集群版本/停用/淘汰统一回收。
type ClusterHandle struct {
	clusterID             string
	version               int64
	proxyURL              string
	insecureSkipTLSVerify bool
	apiServerURL          string
	client                kubernetes.Interface
	cache                 *ClusterCache
	applyCache            discoveryApplyCache
	lastAccessUnixNano    atomic.Int64
}

// ApplyMultiDocYAML 复用该集群带 5 分钟 TTL 的 Discovery RESTMapper 与 Dynamic Client 执行多文档 YAML 预检/应用。
func (h *ClusterHandle) ApplyMultiDocYAML(
	ctx context.Context,
	restCfg *rest.Config,
	rawYAML string,
	defaultNamespace string,
	dryRun bool,
) (ApplyYAMLResult, error) {
	return h.ApplyMultiDocYAMLWithValidator(ctx, restCfg, rawYAML, defaultNamespace, dryRun, nil)
}

// ApplyMultiDocYAMLWithValidator 复用缓存的 Discovery RESTMapper 与 Dynamic Client 执行带权限/范围预检的多文档 YAML Apply。
func (h *ClusterHandle) ApplyMultiDocYAMLWithValidator(
	ctx context.Context,
	restCfg *rest.Config,
	rawYAML string,
	defaultNamespace string,
	dryRun bool,
	validator ApplyObjectValidator,
) (ApplyYAMLResult, error) {
	h.touch()
	return h.applyCache.ApplyWithValidator(ctx, restCfg, rawYAML, defaultNamespace, dryRun, validator)
}

// DynamicClient 返回该集群缓存的 Kubernetes Dynamic Client，用于 CRD 与任意 CR 实例的通用访问。
func (h *ClusterHandle) DynamicClient(restCfg *rest.Config) (dynamic.Interface, error) {
	h.touch()
	return h.applyCache.getDynamicClient(restCfg)
}

func (h *ClusterHandle) touch() {
	if h != nil {
		h.lastAccessUnixNano.Store(time.Now().UnixNano())
	}
}

func (h *ClusterHandle) lastAccess() time.Time {
	return time.Unix(0, h.lastAccessUnixNano.Load())
}

// Client 返回底层的 Kubernetes Clientset（用于写操作、详情 Get、Secret、Events 与流式接口）。
func (h *ClusterHandle) Client() kubernetes.Interface {
	h.touch()
	return h.client
}

// Cache 返回该集群的 Per-Cluster SharedInformerFactory 内存缓存。
func (h *ClusterHandle) Cache() *ClusterCache {
	h.touch()
	return h.cache
}

// APIServerURL 返回当前句柄对应的 APIServer 地址。
func (h *ClusterHandle) APIServerURL() string {
	return h.apiServerURL
}

// Close 停止该集群下所有 Informer Watch Goroutine。
func (h *ClusterHandle) Close() {
	if h != nil && h.cache != nil {
		h.cache.Close()
	}
}

// Manager 维护按 (clusterID, version) 缓存的多集群客户端与 Per-Cluster Informer 句柄池。
type Manager struct {
	mu                sync.RWMutex
	timeout           time.Duration
	idleTTL           time.Duration
	maxClusters       int
	syncTimeout       time.Duration
	resync            time.Duration
	builder           ClientBuilder
	useDefaultBuilder bool
	entries           map[string]*ClusterHandle
	closed            bool

	inflightMu sync.Mutex
	inflight   map[inflightHandleKey]*inflightHandleCall

	stopReaper chan struct{}
	closeOnce  sync.Once
}

// NewManager 创建多集群连接池与 Per-Cluster Informer 管理器（默认 30 分钟闲置回收，最多缓存 50 个集群）。
func NewManager(timeout time.Duration, builder ClientBuilder) *Manager {
	return NewManagerWithOptions(timeout, builder, ManagerOptions{
		IdleTTL:     defaultIdleClusterTTL,
		MaxClusters: defaultMaxClusters,
		SyncTimeout: defaultInformerSyncTimeout,
	})
}

// NewManagerWithOptions 使用自定义生命周期参数创建管理器（便于测试短 IdleTTL 与 SyncTimeout）。
func NewManagerWithOptions(timeout time.Duration, builder ClientBuilder, opts ManagerOptions) *Manager {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	useDefault := builder == nil
	if useDefault {
		builder = DefaultClientBuilder
	}
	maxClusters := opts.MaxClusters
	if maxClusters <= 0 {
		maxClusters = defaultMaxClusters
	}
	syncTimeout := opts.SyncTimeout
	if syncTimeout <= 0 {
		syncTimeout = defaultInformerSyncTimeout
	}
	m := &Manager{
		timeout:           timeout,
		idleTTL:           opts.IdleTTL,
		maxClusters:       maxClusters,
		syncTimeout:       syncTimeout,
		resync:            opts.Resync,
		builder:           builder,
		useDefaultBuilder: useDefault,
		entries:           make(map[string]*ClusterHandle),
		inflight:          make(map[inflightHandleKey]*inflightHandleCall),
		stopReaper:        make(chan struct{}),
	}
	if m.idleTTL > 0 {
		go m.reapIdleLoop()
	}
	return m
}

// BuildTransient 不经过缓存直接构建临时客户端（用于导入前连通性预检）。
func (m *Manager) BuildTransient(rawKubeconfig []byte, proxyURL string, insecureSkipTLSVerify bool) (kubernetes.Interface, string, error) {
	return m.builder(rawKubeconfig, proxyURL, insecureSkipTLSVerify, m.timeout)
}

// GetHandle 获取或重建指定集群的句柄（含 Clientset + Per-Cluster Informer 缓存）。
// 当集群 version 或连接参数变化时，自动淘汰并关闭旧句柄的 Informer。
func (m *Manager) GetHandle(clusterID string, version int64, rawKubeconfig []byte, proxyURL string, insecureSkipTLSVerify bool) (*ClusterHandle, error) {
	if entry, err := m.lookupHandle(clusterID, version, proxyURL, insecureSkipTLSVerify); err != nil {
		return nil, err
	} else if entry != nil {
		return entry, nil
	}

	key := inflightHandleKey{
		clusterID:             clusterID,
		version:               version,
		proxyURL:              proxyURL,
		insecureSkipTLSVerify: insecureSkipTLSVerify,
	}

	m.inflightMu.Lock()
	if existingCall, ok := m.inflight[key]; ok {
		m.inflightMu.Unlock()
		<-existingCall.done
		if existingCall.err != nil {
			return nil, existingCall.err
		}
		m.mu.RLock()
		closed := m.closed
		m.mu.RUnlock()
		if closed {
			return nil, ErrManagerClosed
		}
		existingCall.handle.touch()
		return existingCall.handle, nil
	}
	call := &inflightHandleCall{done: make(chan struct{})}
	m.inflight[key] = call
	m.inflightMu.Unlock()

	defer func() {
		m.inflightMu.Lock()
		delete(m.inflight, key)
		m.inflightMu.Unlock()
		close(call.done)
	}()

	// 再次检查缓存，防止前序并发构建刚写入完成
	if entry, err := m.lookupHandle(clusterID, version, proxyURL, insecureSkipTLSVerify); err != nil {
		call.err = err
		return nil, err
	} else if entry != nil {
		call.handle = entry
		return entry, nil
	}

	client, serverURL, err := m.builder(rawKubeconfig, proxyURL, insecureSkipTLSVerify, m.timeout)
	if err != nil {
		call.err = err
		return nil, err
	}
	// Informer Watch 为长连接，生产默认客户端必须使用 timeout=0，避免每 10s 被强制断连重连。
	watchClient := client
	if m.useDefaultBuilder {
		wc, _, watchErr := DefaultClientBuilder(rawKubeconfig, proxyURL, insecureSkipTLSVerify, 0)
		if watchErr != nil {
			call.err = watchErr
			return nil, watchErr
		}
		watchClient = wc
	}

	next := &ClusterHandle{
		clusterID:             clusterID,
		version:               version,
		proxyURL:              proxyURL,
		insecureSkipTLSVerify: insecureSkipTLSVerify,
		apiServerURL:          serverURL,
		client:                client,
		cache:                 NewClusterCache(watchClient, m.resync, m.syncTimeout),
	}
	next.touch()

	var toClose []*ClusterHandle
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		next.Close()
		call.err = ErrManagerClosed
		return nil, ErrManagerClosed
	}
	if cur, exists := m.entries[clusterID]; exists &&
		cur.version == version &&
		cur.proxyURL == proxyURL &&
		cur.insecureSkipTLSVerify == insecureSkipTLSVerify &&
		cur.client != nil {
		// 并发构建去重：沿用已生效的句柄，回收本次冗余实例
		cur.touch()
		toClose = append(toClose, next)
		next = cur
	} else {
		if cur != nil {
			toClose = append(toClose, cur)
		}
		m.entries[clusterID] = next
		// LRU 容量上限治理：当缓存集群数超过 maxClusters 时淘汰最久未访问的集群句柄
		if m.maxClusters > 0 && len(m.entries) > m.maxClusters {
			var oldestID string
			var oldest *ClusterHandle
			for id, h := range m.entries {
				if id == clusterID {
					continue
				}
				if oldest == nil || h.lastAccess().Before(oldest.lastAccess()) {
					oldestID = id
					oldest = h
				}
			}
			if oldest != nil {
				delete(m.entries, oldestID)
				toClose = append(toClose, oldest)
			}
		}
	}
	m.mu.Unlock()

	for _, h := range toClose {
		h.Close()
	}
	call.handle = next
	return next, nil
}

func (m *Manager) lookupHandle(clusterID string, version int64, proxyURL string, insecureSkipTLSVerify bool) (*ClusterHandle, error) {
	m.mu.RLock()
	if m.closed {
		m.mu.RUnlock()
		return nil, ErrManagerClosed
	}
	entry, ok := m.entries[clusterID]
	m.mu.RUnlock()
	if ok &&
		entry.version == version &&
		entry.proxyURL == proxyURL &&
		entry.insecureSkipTLSVerify == insecureSkipTLSVerify &&
		entry.client != nil {
		entry.touch()
		return entry, nil
	}
	return nil, nil
}

// GetClient 兼容接口：获取指定集群的 Kubernetes 客户端（刷新闲置活跃时间）。
func (m *Manager) GetClient(clusterID string, version int64, rawKubeconfig []byte, proxyURL string, insecureSkipTLSVerify bool) (kubernetes.Interface, string, error) {
	handle, err := m.GetHandle(clusterID, version, rawKubeconfig, proxyURL, insecureSkipTLSVerify)
	if err != nil {
		return nil, "", err
	}
	return handle.Client(), handle.APIServerURL(), nil
}

// GetClientNoTouch 用于后台定时巡检：优先复用已存在的客户端且不刷新 lastAccess；
// 若集群当前未热加载 Informer，则直接构建轻量临时客户端，确保 30 分钟 IdleTTL 闲置回收真正生效。
func (m *Manager) GetClientNoTouch(clusterID string, version int64, rawKubeconfig []byte, proxyURL string, insecureSkipTLSVerify bool) (kubernetes.Interface, string, error) {
	m.mu.RLock()
	entry, ok := m.entries[clusterID]
	m.mu.RUnlock()
	if ok &&
		entry.version == version &&
		entry.proxyURL == proxyURL &&
		entry.insecureSkipTLSVerify == insecureSkipTLSVerify &&
		entry.client != nil {
		return entry.client, entry.APIServerURL(), nil
	}
	return m.BuildTransient(rawKubeconfig, proxyURL, insecureSkipTLSVerify)
}

// Invalidate 主动清理指定集群的客户端与 Informer 缓存并停止所有 Watch Goroutine。
func (m *Manager) Invalidate(clusterID string) {
	m.mu.Lock()
	old := m.entries[clusterID]
	delete(m.entries, clusterID)
	m.mu.Unlock()

	if old != nil {
		old.Close()
	}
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

		for _, h := range handles {
			h.Close()
		}
	})
}

func (m *Manager) reapIdleLoop() {
	interval := min(max(m.idleTTL/2, 50*time.Millisecond), maxReaperInterval)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopReaper:
			return
		case <-ticker.C:
			m.evictIdleHandles()
		}
	}
}

func (m *Manager) evictIdleHandles() {
	now := time.Now()
	var evicted []*ClusterHandle

	m.mu.Lock()
	for id, h := range m.entries {
		if now.Sub(h.lastAccess()) > m.idleTTL {
			evicted = append(evicted, h)
			delete(m.entries, id)
		}
	}
	m.mu.Unlock()

	for _, h := range evicted {
		h.Close()
	}
}

var _ *rest.Config
