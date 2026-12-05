package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/response"
	"aero-kube/pkg/crypto"
	"aero-kube/pkg/kubeclient"
	"aero-kube/pkg/lock"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

const devFallbackEncryptionKey = "aero-kube-default-dev-cluster-key-do-not-use-in-prod"

var clusterCodeRegex = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}[a-z0-9]$`)

// ClusterStore 抽象集群持久化仓储接口，便于单元测试解耦。
type ClusterStore interface {
	GetByID(ctx context.Context, id string) (model.Cluster, error)
	GetByUID(ctx context.Context, clusterUID string) (model.Cluster, error)
	List(ctx context.Context, q model.ClusterQuery) (model.ClusterListResult, error)
	ListEnabled(ctx context.Context) ([]model.Cluster, error)
	Create(ctx context.Context, c model.Cluster, auditDetails map[string]any) (model.Cluster, error)
	UpdateMetadata(ctx context.Context, updated model.Cluster, expectedVersion int64, auditDetails map[string]any) (model.Cluster, error)
	UpdateCredential(ctx context.Context, updated model.Cluster, expectedVersion int64, auditDetails map[string]any) (model.Cluster, error)
	UpdateSnapshot(ctx context.Context, snap model.Cluster) (model.Cluster, error)
	SoftDelete(ctx context.Context, id string, expectedVersion int64, auditDetails map[string]any) error
	RecordAudit(ctx context.Context, action string, targetID string, details map[string]any) error
}

// PermissionAuthorizer 抽象细粒度 RBAC 权限校验器（由 RBACService 实现），用于 Apply YAML 等跨资源类型接口的按 GVK 鉴权。
type PermissionAuthorizer interface {
	Authorize(ctx context.Context, permission string) error
}

// ClusterOptions 配置集群管理服务的密钥、超时、后台巡检与 Informer 内存治理参数。
type ClusterOptions struct {
	EncryptionKey        string
	RequireEncryptionKey bool
	SyncInterval         time.Duration
	RequestTimeout       time.Duration
	IdleClusterTTL       time.Duration
	MaxCachedClusters    int
	Locker               lock.DistributedLock
	ClientManager        *kubeclient.Manager
	Authorizer           PermissionAuthorizer
}

type crdListCacheEntry struct {
	items     []kubeclient.CRDSummary
	expiresAt time.Time
}

// ClusterService 提供多集群纳管、后台健康巡检以及集群原生命名空间编排逻辑。
type ClusterService struct {
	store        ClusterStore
	cipher       *crypto.Cipher
	clients      *kubeclient.Manager
	locker       lock.DistributedLock
	authorizer   PermissionAuthorizer
	syncInterval time.Duration
	crdCacheMu   sync.RWMutex
	crdCache     map[string]crdListCacheEntry
}

// NewClusterService 创建集群与命名空间业务服务实例。
func NewClusterService(store ClusterStore, opts ClusterOptions) (*ClusterService, error) {
	rawKey := strings.TrimSpace(opts.EncryptionKey)
	if rawKey == "" {
		if opts.RequireEncryptionKey {
			return nil, errors.New("cluster.encryption_key must be configured in release mode")
		}
		slog.Warn("cluster.encryption_key is empty; falling back to development key")
		rawKey = devFallbackEncryptionKey
	}
	ciph, err := crypto.NewCipher(rawKey)
	if err != nil {
		return nil, fmt.Errorf("init cluster cipher: %w", err)
	}

	timeout := opts.RequestTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	syncInterval := opts.SyncInterval
	if syncInterval <= 0 {
		syncInterval = 30 * time.Second
	}
	mgr := opts.ClientManager
	if mgr == nil {
		idleTTL := opts.IdleClusterTTL
		if idleTTL <= 0 {
			idleTTL = 30 * time.Minute
		}
		mgr = kubeclient.NewManagerWithOptions(timeout, nil, kubeclient.ManagerOptions{
			IdleTTL:     idleTTL,
			MaxClusters: opts.MaxCachedClusters,
		})
	}

	return &ClusterService{
		store:        store,
		cipher:       ciph,
		clients:      mgr,
		locker:       opts.Locker,
		authorizer:   opts.Authorizer,
		syncInterval: syncInterval,
	}, nil
}

// StartReconciler 启动后台集群状态与容量巡检循环。
func (s *ClusterService) StartReconciler(ctx context.Context) {
	if s == nil || s.store == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(s.syncInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.reconcileAllOnce(ctx)
			}
		}
	}()
}

func (s *ClusterService) reconcileAllOnce(ctx context.Context) {
	if s.locker != nil {
		leaseTTL := max(s.syncInterval, 15*time.Second)
		lease, acquired, err := s.locker.TryLock(ctx, "cluster:reconciler", leaseTTL)
		if err != nil {
			slog.Warn("cluster reconciler lock failed", "err", err)
			return
		}
		if !acquired {
			return
		}
		defer func() {
			unlockCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = s.locker.Unlock(unlockCtx, *lease)
		}()
	}

	clusters, err := s.store.ListEnabled(ctx)
	if err != nil {
		slog.Warn("list enabled clusters for reconcile failed", "err", err)
		return
	}

	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for i := range clusters {
		c := clusters[i]
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			subCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			_, _ = s.syncClusterRecord(subCtx, c)
		}()
	}
	wg.Wait()
}

// TestConnection 校验 KubeConfig 安全性并实时探测目标集群。
func (s *ClusterService) TestConnection(ctx context.Context, input model.ClusterTestConnectionInput) (model.ClusterTestConnectionResult, error) {
	client, serverURL, err := s.clients.BuildTransient([]byte(input.Kubeconfig), input.ProxyURL, input.InsecureSkipTLSVerify)
	if err != nil {
		return model.ClusterTestConnectionResult{}, mapKubeconfigErr(err)
	}

	snap, inspectErr := kubeclient.InspectCluster(ctx, client, serverURL)
	if inspectErr != nil {
		return model.ClusterTestConnectionResult{
			Reachable:    false,
			APIServerURL: serverURL,
			APILatencyMs: snap.APILatencyMs,
			Status:       "unreachable",
			Message:      snap.StatusMessage,
		}, nil
	}

	res := model.ClusterTestConnectionResult{
		Reachable:         true,
		APIServerURL:      snap.APIServerURL,
		KubernetesVersion: snap.KubernetesVersion,
		ClusterUID:        snap.ClusterUID,
		NodeCount:         snap.NodeCount,
		NodeReadyCount:    snap.NodeReadyCount,
		NamespaceCount:    snap.NamespaceCount,
		PodCount:          snap.PodCount,
		APILatencyMs:      snap.APILatencyMs,
		Status:            snap.Status,
		Message:           snap.StatusMessage,
	}

	if snap.ClusterUID != "" && s.store != nil {
		if existing, dupErr := s.store.GetByUID(ctx, snap.ClusterUID); dupErr == nil && existing.ID != strings.TrimSpace(input.ExcludeClusterID) {
			res.DuplicateClusterCode = existing.Code
			res.DuplicateClusterName = existing.Name
		}
	}
	return res, nil
}

// List 分页查询集群列表（按当前用户数据权限自动过滤可访问集群并重算统计）。
func (s *ClusterService) List(ctx context.Context, query model.ClusterQuery) (model.ClusterListResult, error) {
	if env := strings.TrimSpace(query.Environment); env != "" && !isValidEnvironment(env) {
		return model.ClusterListResult{}, response.BadRequest("环境筛选参数非法", nil)
	}
	if st := strings.TrimSpace(query.Status); st != "" && !isValidStatusFilter(st) {
		return model.ClusterListResult{}, response.BadRequest("状态筛选参数非法", nil)
	}
	scope, err := s.resolveDataScope(ctx)
	if err != nil {
		return model.ClusterListResult{}, err
	}
	if scope.Unrestricted {
		return s.store.List(ctx, query)
	}

	type scopedListCapable interface {
		SupportsScopedList() bool
	}
	if capStore, ok := s.store.(scopedListCapable); ok && capStore.SupportsScopedList() {
		scopedQuery := query
		scopedQuery.FilterAllowedIDs = true
		scopedQuery.AllowedClusterIDs = scope.AllowedReadClusterIDs()
		return s.store.List(ctx, scopedQuery)
	}

	// 受限用户（内存存储兜底路径）：按分页步长循环拉取匹配条件的集群，避免被 PageSize 上限截断
	const scanPageSize = 100
	allowed := make([]model.Cluster, 0)
	seen := make(map[string]struct{})
	var summary model.ClusterOverviewSummary
	for p := 1; ; p++ {
		batchQuery := query
		batchQuery.Page = p
		batchQuery.PageSize = scanPageSize
		batch, err := s.store.List(ctx, batchQuery)
		if err != nil {
			return model.ClusterListResult{}, err
		}
		added := 0
		for _, c := range batch.Items {
			if _, dup := seen[c.ID]; dup {
				continue
			}
			seen[c.ID] = struct{}{}
			added++
			if !scope.CanReadCluster(c.ID) {
				continue
			}
			allowed = append(allowed, c)
			summary.TotalClusters++
			if c.Enabled {
				switch c.Status {
				case "ready":
					summary.ReadyClusters++
				case "degraded", "unreachable":
					summary.AbnormalClusters++
				}
				summary.TotalNodes += int64(c.NodeCount)
				summary.ReadyNodes += int64(c.NodeReadyCount)
				summary.TotalPods += int64(c.PodCount)
				summary.CPUCapacityMilli += c.CPUCapacityMilli
				summary.CPUAllocatableMilli += c.CPUAllocatableMilli
				summary.CPURequestedMilli += c.CPURequestedMilli
				summary.MemoryCapacityBytes += c.MemoryCapacityBytes
				summary.MemoryAllocBytes += c.MemoryAllocatableBytes
				summary.MemoryRequestedBytes += c.MemoryRequestedBytes
			} else {
				summary.DisabledClusters++
			}
		}
		if added == 0 || len(batch.Items) < scanPageSize || int64(p*scanPageSize) >= batch.Total {
			break
		}
	}
	paged := paginateItems(allowed, query.Page, query.PageSize, 20)
	return model.ClusterListResult{
		Items:    paged.Items,
		Total:    paged.Total,
		Page:     paged.Page,
		PageSize: paged.PageSize,
		Summary:  summary,
	}, nil
}

// Get 查询单个集群详情。
func (s *ClusterService) Get(ctx context.Context, id string) (model.Cluster, error) {
	if _, err := s.requireClusterRead(ctx, id); err != nil {
		return model.Cluster{}, err
	}
	c, err := s.store.GetByID(ctx, id)
	if err != nil {
		return model.Cluster{}, mapStoreErr(err)
	}
	return c, nil
}

// Create 校验连通性后加密保存直连集群。
func (s *ClusterService) Create(ctx context.Context, input model.ClusterCreateInput) (model.Cluster, error) {
	code := strings.TrimSpace(input.Code)
	if !clusterCodeRegex.MatchString(code) {
		return model.Cluster{}, response.BadRequest("集群编码必须为 2-64 位小写字母、数字或连字符，且以字母开头、字母或数字结尾", nil)
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len([]rune(name)) > 128 {
		return model.Cluster{}, response.BadRequest("集群名称不能为空且长度不能超过 128 个字符", nil)
	}
	env := strings.TrimSpace(input.Environment)
	if env == "" {
		env = "dev"
	}
	if !isValidEnvironment(env) {
		return model.Cluster{}, response.BadRequest("环境标识必须为 dev、test、staging 或 prod", nil)
	}

	client, serverURL, err := s.clients.BuildTransient([]byte(input.Kubeconfig), input.ProxyURL, input.InsecureSkipTLSVerify)
	if err != nil {
		return model.Cluster{}, mapKubeconfigErr(err)
	}

	snap, inspectErr := kubeclient.InspectCluster(ctx, client, serverURL)
	if inspectErr != nil {
		return model.Cluster{}, response.BadRequest(fmt.Sprintf("无法连接目标 Kubernetes 集群: %v", inspectErr), inspectErr)
	}

	if snap.ClusterUID != "" {
		if existing, dupErr := s.store.GetByUID(ctx, snap.ClusterUID); dupErr == nil {
			return model.Cluster{}, response.New(http.StatusConflict, "CLUSTER_ALREADY_IMPORTED",
				fmt.Sprintf("该 Kubernetes 集群已接入（编码：%s，名称：%s）", existing.Code, existing.Name), nil)
		}
	}

	encrypted, err := s.cipher.Encrypt([]byte(input.Kubeconfig))
	if err != nil {
		return model.Cluster{}, response.Internal("加密集群凭证失败", err)
	}

	now := time.Now()
	var createdBy *string
	if u, ok := model.UserFromContext(ctx); ok && u.UserID != "" {
		uid := u.UserID
		createdBy = &uid
	}

	toCreate := model.Cluster{
		Code:                   code,
		Name:                   name,
		Description:            strings.TrimSpace(input.Description),
		Environment:            env,
		Region:                 strings.TrimSpace(input.Region),
		Labels:                 cleanStringMap(input.Labels),
		ConnectionMode:         "direct",
		APIServerURL:           serverURL,
		KubeconfigEncrypted:    encrypted,
		ProxyURL:               strings.TrimSpace(input.ProxyURL),
		InsecureSkipTLSVerify:  input.InsecureSkipTLSVerify,
		ClusterUID:             snap.ClusterUID,
		Enabled:                true,
		Status:                 snap.Status,
		StatusMessage:          snap.StatusMessage,
		KubernetesVersion:      snap.KubernetesVersion,
		NodeCount:              snap.NodeCount,
		NodeReadyCount:         snap.NodeReadyCount,
		NamespaceCount:         snap.NamespaceCount,
		PodCount:               snap.PodCount,
		CPUCapacityMilli:       snap.CPUCapacityMilli,
		CPUAllocatableMilli:    snap.CPUAllocatableMilli,
		CPURequestedMilli:      snap.CPURequestedMilli,
		MemoryCapacityBytes:    snap.MemoryCapacityBytes,
		MemoryAllocatableBytes: snap.MemoryAllocatableBytes,
		MemoryRequestedBytes:   snap.MemoryRequestedBytes,
		APILatencyMs:           snap.APILatencyMs,
		LastSyncedAt:           &now,
		CreatedBy:              createdBy,
	}

	audit := map[string]any{
		"target_snapshot": map[string]any{"code": code, "name": name},
		"after": map[string]any{
			"code":           code,
			"name":           name,
			"environment":    toCreate.Environment,
			"region":         toCreate.Region,
			"api_server_url": toCreate.APIServerURL,
			"description":    toCreate.Description,
			"enabled":        true,
		},
	}

	created, err := s.store.Create(ctx, toCreate, audit)
	if err != nil {
		return model.Cluster{}, mapStoreErr(err)
	}
	return created, nil
}

// Patch 更新集群基础属性与启停开关。
func (s *ClusterService) Patch(ctx context.Context, id string, input model.ClusterPatchInput) (model.Cluster, error) {
	if err := s.requireClusterWrite(ctx, id); err != nil {
		return model.Cluster{}, err
	}
	if input.Version < 1 {
		return model.Cluster{}, response.BadRequest("缺少有效的资源版本号 version", nil)
	}
	current, err := s.store.GetByID(ctx, id)
	if err != nil {
		return model.Cluster{}, mapStoreErr(err)
	}

	updated := current
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" || len([]rune(name)) > 128 {
			return model.Cluster{}, response.BadRequest("集群名称不能为空且不超过 128 个字符", nil)
		}
		updated.Name = name
	}
	if input.Description != nil {
		updated.Description = strings.TrimSpace(*input.Description)
	}
	if input.Environment != nil {
		env := strings.TrimSpace(*input.Environment)
		if !isValidEnvironment(env) {
			return model.Cluster{}, response.BadRequest("环境标识必须为 dev、test、staging 或 prod", nil)
		}
		updated.Environment = env
	}
	if input.Region != nil {
		updated.Region = strings.TrimSpace(*input.Region)
	}
	if input.Labels != nil {
		updated.Labels = cleanStringMap(*input.Labels)
	}
	needInvalidate := false
	if input.ProxyURL != nil {
		proxy := strings.TrimSpace(*input.ProxyURL)
		if proxy != updated.ProxyURL {
			updated.ProxyURL = proxy
			needInvalidate = true
		}
	}
	if input.InsecureSkipTLSVerify != nil && *input.InsecureSkipTLSVerify != updated.InsecureSkipTLSVerify {
		updated.InsecureSkipTLSVerify = *input.InsecureSkipTLSVerify
		needInvalidate = true
	}
	reEnabled := false
	if input.Enabled != nil && *input.Enabled != current.Enabled {
		updated.Enabled = *input.Enabled
		if !updated.Enabled {
			updated.Status = "disabled"
			updated.StatusMessage = "集群已停用巡检与操作"
			needInvalidate = true
		} else {
			updated.Status = "unknown"
			updated.StatusMessage = ""
			reEnabled = true
		}
	}

	audit := map[string]any{
		"target_snapshot": map[string]any{"code": current.Code, "name": updated.Name},
		"before": map[string]any{
			"code":        current.Code,
			"name":        current.Name,
			"environment": current.Environment,
			"region":      current.Region,
			"description": current.Description,
			"enabled":     current.Enabled,
		},
		"after": map[string]any{
			"code":        updated.Code,
			"name":        updated.Name,
			"environment": updated.Environment,
			"region":      updated.Region,
			"description": updated.Description,
			"enabled":     updated.Enabled,
		},
	}

	saved, err := s.store.UpdateMetadata(ctx, updated, input.Version, audit)
	if err != nil {
		return model.Cluster{}, mapStoreErr(err)
	}
	if needInvalidate {
		s.clients.Invalidate(id)
	}
	if reEnabled {
		if synced, syncErr := s.syncClusterRecord(ctx, saved); syncErr == nil {
			return synced, nil
		}
	}
	return saved, nil
}

// UpdateCredential 校验并轮换集群直连 KubeConfig 凭证。
func (s *ClusterService) UpdateCredential(ctx context.Context, id string, input model.ClusterCredentialInput) (model.Cluster, error) {
	if err := s.requireClusterWrite(ctx, id); err != nil {
		return model.Cluster{}, err
	}
	if input.Version < 1 {
		return model.Cluster{}, response.BadRequest("缺少有效的资源版本号 version", nil)
	}
	current, err := s.store.GetByID(ctx, id)
	if err != nil {
		return model.Cluster{}, mapStoreErr(err)
	}

	proxyURL := current.ProxyURL
	if input.ProxyURL != nil {
		proxyURL = strings.TrimSpace(*input.ProxyURL)
	}
	insecureTLS := current.InsecureSkipTLSVerify
	if input.InsecureSkipTLSVerify != nil {
		insecureTLS = *input.InsecureSkipTLSVerify
	}

	client, serverURL, err := s.clients.BuildTransient([]byte(input.Kubeconfig), proxyURL, insecureTLS)
	if err != nil {
		return model.Cluster{}, mapKubeconfigErr(err)
	}

	snap, inspectErr := kubeclient.InspectCluster(ctx, client, serverURL)
	if inspectErr != nil {
		return model.Cluster{}, response.BadRequest(fmt.Sprintf("新凭证无法连接目标集群: %v", inspectErr), inspectErr)
	}
	if snap.ClusterUID != "" {
		if existing, dupErr := s.store.GetByUID(ctx, snap.ClusterUID); dupErr == nil && existing.ID != current.ID {
			return model.Cluster{}, response.New(http.StatusConflict, "CLUSTER_UID_CONFLICT",
				fmt.Sprintf("新凭证指向了另一已接入集群（%s）", existing.Name), nil)
		}
	}

	encrypted, err := s.cipher.Encrypt([]byte(input.Kubeconfig))
	if err != nil {
		return model.Cluster{}, response.Internal("加密集群凭证失败", err)
	}

	now := time.Now()
	updated := current
	updated.APIServerURL = serverURL
	updated.ProxyURL = proxyURL
	updated.InsecureSkipTLSVerify = insecureTLS
	updated.KubeconfigEncrypted = encrypted
	if snap.ClusterUID != "" {
		updated.ClusterUID = snap.ClusterUID
	}
	if current.Enabled {
		updated.Status = snap.Status
		updated.StatusMessage = snap.StatusMessage
	}
	updated.KubernetesVersion = snap.KubernetesVersion
	updated.NodeCount = snap.NodeCount
	updated.NodeReadyCount = snap.NodeReadyCount
	updated.NamespaceCount = snap.NamespaceCount
	updated.PodCount = snap.PodCount
	updated.CPUCapacityMilli = snap.CPUCapacityMilli
	updated.CPUAllocatableMilli = snap.CPUAllocatableMilli
	updated.CPURequestedMilli = snap.CPURequestedMilli
	updated.MemoryCapacityBytes = snap.MemoryCapacityBytes
	updated.MemoryAllocatableBytes = snap.MemoryAllocatableBytes
	updated.MemoryRequestedBytes = snap.MemoryRequestedBytes
	updated.APILatencyMs = snap.APILatencyMs
	updated.LastSyncedAt = &now

	audit := map[string]any{
		"target_snapshot": map[string]any{"code": current.Code, "name": current.Name},
	}

	saved, err := s.store.UpdateCredential(ctx, updated, input.Version, audit)
	if err != nil {
		return model.Cluster{}, mapStoreErr(err)
	}
	s.clients.Invalidate(id)
	return saved, nil
}

// Sync 手动触发单个集群的状态与容量同步。
func (s *ClusterService) Sync(ctx context.Context, id string) (model.Cluster, error) {
	if _, err := s.requireClusterRead(ctx, id); err != nil {
		return model.Cluster{}, err
	}
	current, err := s.store.GetByID(ctx, id)
	if err != nil {
		return model.Cluster{}, mapStoreErr(err)
	}
	if !current.Enabled {
		return model.Cluster{}, response.BadRequest("集群当前处于停用状态，请先启用后再同步", nil)
	}
	synced, err := s.syncClusterRecord(ctx, current)
	if err != nil {
		return synced, err
	}
	_ = s.store.RecordAudit(ctx, "clusters.sync", current.Code, map[string]any{
		"target_snapshot": map[string]any{
			"code":   current.Code,
			"name":   current.Name,
			"status": synced.Status,
		},
	})
	return synced, nil
}

// Delete 软删除解除集群纳管。
func (s *ClusterService) Delete(ctx context.Context, id string, version int64) error {
	if err := s.requireClusterWrite(ctx, id); err != nil {
		return err
	}
	if version < 1 {
		return response.BadRequest("缺少有效的资源版本号 version", nil)
	}
	current, err := s.store.GetByID(ctx, id)
	if err != nil {
		return mapStoreErr(err)
	}
	audit := map[string]any{
		"target_snapshot": map[string]any{"code": current.Code, "name": current.Name},
		"before": map[string]any{
			"code":    current.Code,
			"name":    current.Name,
			"enabled": current.Enabled,
		},
	}
	if err := s.store.SoftDelete(ctx, id, version, audit); err != nil {
		return mapStoreErr(err)
	}
	s.clients.Invalidate(id)
	return nil
}

// ListNodes 优先从 Per-Cluster Informer 缓存聚合节点列表，缓存同步超时或回收时自动回退直连查询。
func (s *ClusterService) ListNodes(ctx context.Context, clusterID string) ([]model.ClusterNode, error) {
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	nodes, err := handle.Cache().ListNodes(ctx)
	if err != nil && shouldFallbackFromCache(ctx, err) {
		nodes, err = kubeclient.ListNodes(ctx, handle.Client())
	}
	if err != nil {
		return nil, mapK8sAPIErr(err)
	}
	items := make([]model.ClusterNode, 0, len(nodes))
	for i := range nodes {
		n := nodes[i]
		taints := make([]model.NodeTaint, 0, len(n.Taints))
		for _, t := range n.Taints {
			taints = append(taints, model.NodeTaint{Key: t.Key, Value: t.Value, Effect: t.Effect})
		}
		items = append(items, model.ClusterNode{
			Name:                   n.Name,
			Roles:                  n.Roles,
			Status:                 n.Status,
			Unschedulable:          n.Unschedulable,
			Taints:                 taints,
			InternalIP:             n.InternalIP,
			KubeletVersion:         n.KubeletVersion,
			ContainerRuntime:       n.ContainerRuntime,
			OSImage:                n.OSImage,
			KernelVersion:          n.KernelVersion,
			Architecture:           n.Architecture,
			PodCount:               n.PodCount,
			PodCapacity:            n.PodCapacity,
			CPUCapacityMilli:       n.CPUCapacityMilli,
			CPUAllocatableMilli:    n.CPUAllocatableMilli,
			CPURequestedMilli:      n.CPURequestedMilli,
			MemoryCapacityBytes:    n.MemoryCapacityBytes,
			MemoryAllocatableBytes: n.MemoryAllocatableBytes,
			MemoryRequestedBytes:   n.MemoryRequestedBytes,
			Labels:                 n.Labels,
			CreatedAt:              n.CreatedAt,
		})
	}
	return items, nil
}

// SetNodeUnschedulable 对节点执行 Cordon（禁止调度）或 Uncordon（恢复调度）并写入操作审计。
func (s *ClusterService) SetNodeUnschedulable(ctx context.Context, clusterID, nodeName string, input model.NodeCordonInput) (model.ClusterNode, error) {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return model.ClusterNode{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ClusterNode{}, err
	}
	updated, err := kubeclient.SetNodeUnschedulable(ctx, client, nodeName, input.Unschedulable)
	if err != nil {
		return model.ClusterNode{}, mapK8sAPIErr(err)
	}
	s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceNodes)
	taints := make([]model.NodeTaint, 0, len(updated.Taints))
	for _, t := range updated.Taints {
		taints = append(taints, model.NodeTaint{Key: t.Key, Value: t.Value, Effect: t.Effect})
	}
	_ = s.store.RecordAudit(ctx, "clusters.node.cordon", fmt.Sprintf("%s/%s", cluster.Code, updated.Name), map[string]any{
		"target_snapshot": map[string]any{
			"cluster":       cluster.Code,
			"node":          updated.Name,
			"unschedulable": input.Unschedulable,
		},
	})
	return model.ClusterNode{
		Name:                   updated.Name,
		Roles:                  updated.Roles,
		Status:                 updated.Status,
		Unschedulable:          updated.Unschedulable,
		Taints:                 taints,
		InternalIP:             updated.InternalIP,
		KubeletVersion:         updated.KubeletVersion,
		ContainerRuntime:       updated.ContainerRuntime,
		OSImage:                updated.OSImage,
		KernelVersion:          updated.KernelVersion,
		Architecture:           updated.Architecture,
		PodCount:               updated.PodCount,
		PodCapacity:            updated.PodCapacity,
		CPUCapacityMilli:       updated.CPUCapacityMilli,
		CPUAllocatableMilli:    updated.CPUAllocatableMilli,
		CPURequestedMilli:      updated.CPURequestedMilli,
		MemoryCapacityBytes:    updated.MemoryCapacityBytes,
		MemoryAllocatableBytes: updated.MemoryAllocatableBytes,
		MemoryRequestedBytes:   updated.MemoryRequestedBytes,
		Labels:                 updated.Labels,
		CreatedAt:              updated.CreatedAt,
	}, nil
}

// ListNamespaces 分页查询目标集群的命名空间列表（按用户数据权限过滤）。
func (s *ClusterService) ListNamespaces(ctx context.Context, clusterID string, query model.NamespaceQuery) (model.RBACPage[model.ClusterNamespace], error) {
	var page model.RBACPage[model.ClusterNamespace]
	scope, err := s.requireClusterRead(ctx, clusterID)
	if err != nil {
		return page, err
	}
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return page, err
	}

	rawItems, err := handle.Cache().ListNamespaces(ctx)
	if err != nil && shouldFallbackFromCache(ctx, err) {
		rawItems, err = kubeclient.ListNamespaces(ctx, handle.Client())
	}
	if err != nil {
		return page, mapK8sAPIErr(err)
	}

	search := strings.ToLower(strings.TrimSpace(query.Search))
	statusFilter := strings.ToLower(strings.TrimSpace(query.Status))

	filtered := make([]model.ClusterNamespace, 0, len(rawItems))
	for i := range rawItems {
		item := toModelNamespace(rawItems[i])
		if !scope.CanReadNamespace(clusterID, item.Name) {
			continue
		}
		if query.HideSystem && item.IsSystem {
			continue
		}
		if statusFilter != "" && strings.ToLower(item.Status) != statusFilter {
			continue
		}
		if search != "" {
			matched := strings.Contains(strings.ToLower(item.Name), search) ||
				strings.Contains(strings.ToLower(item.DisplayName), search) ||
				strings.Contains(strings.ToLower(item.Description), search)
			if !matched {
				continue
			}
		}
		filtered = append(filtered, item)
	}

	pageNum := max(query.Page, 1)
	if pageNum > 1_000_000 {
		pageNum = 1_000_000
	}
	pageSize := query.PageSize
	if pageSize <= 0 {
		pageSize = 20
	} else if pageSize > 200 {
		pageSize = 200
	}

	total := len(filtered)
	offset := int64(pageNum-1) * int64(pageSize)
	start := total
	if offset >= 0 && offset < int64(total) {
		start = int(offset)
	}
	end := min(start+pageSize, total)

	page.Items = filtered[start:end]
	page.Total = int64(total)
	page.Page = pageNum
	page.PageSize = pageSize
	return page, nil
}

// GetNamespace 查询单个原生命名空间的详情与 YAML。
func (s *ClusterService) GetNamespace(ctx context.Context, clusterID string, name string) (model.ClusterNamespaceDetail, error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, name); err != nil {
		return model.ClusterNamespaceDetail{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ClusterNamespaceDetail{}, err
	}
	detail, err := kubeclient.GetNamespace(ctx, client, strings.TrimSpace(name))
	if err != nil {
		return model.ClusterNamespaceDetail{}, mapK8sAPIErr(err)
	}
	return toModelNamespaceDetail(detail), nil
}

// CreateNamespace 在目标集群中创建原生命名空间及可选受管配额。
func (s *ClusterService) CreateNamespace(ctx context.Context, clusterID string, input model.NamespaceCreateInput) (model.ClusterNamespaceDetail, error) {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return model.ClusterNamespaceDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ClusterNamespaceDetail{}, err
	}

	nsName := strings.TrimSpace(input.Name)
	if err := kubeclient.ValidateNamespaceName(nsName); err != nil {
		return model.ClusterNamespaceDetail{}, response.BadRequest("命名空间名称必须为 1-63 位小写字母、数字或连字符，且首尾为字母或数字", err)
	}

	var creator string
	if u, ok := model.UserFromContext(ctx); ok {
		creator = u.Username
	}

	var quotaCfg *kubeclient.QuotaConfig
	if input.Quota != nil {
		qc := toKubeQuotaConfig(*input.Quota)
		quotaCfg = &qc
	}

	created, err := kubeclient.CreateNamespace(ctx, client, kubeclient.CreateNamespaceParams{
		Name:        nsName,
		DisplayName: input.DisplayName,
		Description: input.Description,
		Creator:     creator,
		Labels:      input.Labels,
		Quota:       quotaCfg,
	})
	if err != nil {
		return model.ClusterNamespaceDetail{}, mapK8sAPIErr(err)
	}
	s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceNamespaces)
	if quotaCfg != nil {
		s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceNamespaces, kubeclient.CacheResourceResourceQuotas)
	}

	targetCode := fmt.Sprintf("%s/%s", cluster.Code, nsName)
	_ = s.store.RecordAudit(ctx, "namespaces.create", targetCode, map[string]any{
		"target_snapshot": map[string]any{
			"code": targetCode,
			"name": firstNonEmpty(created.DisplayName, nsName),
		},
		"after": map[string]any{
			"code":        targetCode,
			"name":        firstNonEmpty(created.DisplayName, nsName),
			"description": created.Description,
		},
	})
	return toModelNamespaceDetail(created), nil
}

// PatchNamespace 更新原生命名空间别名、描述与标签。
func (s *ClusterService) PatchNamespace(ctx context.Context, clusterID string, name string, input model.NamespacePatchInput) (model.ClusterNamespaceDetail, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, name); err != nil {
		return model.ClusterNamespaceDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ClusterNamespaceDetail{}, err
	}
	nsName := strings.TrimSpace(name)
	before, err := kubeclient.GetNamespace(ctx, client, nsName)
	if err != nil {
		return model.ClusterNamespaceDetail{}, mapK8sAPIErr(err)
	}

	var labelsMap map[string]string
	if input.Labels != nil {
		labelsMap = cleanStringMap(*input.Labels)
	}
	updated, err := kubeclient.UpdateNamespaceMetadata(ctx, client, nsName, kubeclient.UpdateNamespaceParams{
		DisplayName: input.DisplayName,
		Description: input.Description,
		Labels:      labelsMap,
	})
	if err != nil {
		return model.ClusterNamespaceDetail{}, mapK8sAPIErr(err)
	}
	s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceNamespaces)

	targetCode := fmt.Sprintf("%s/%s", cluster.Code, nsName)
	_ = s.store.RecordAudit(ctx, "namespaces.update", targetCode, map[string]any{
		"target_snapshot": map[string]any{
			"code": targetCode,
			"name": firstNonEmpty(updated.DisplayName, nsName),
		},
		"before": map[string]any{
			"code":        targetCode,
			"name":        firstNonEmpty(before.DisplayName, nsName),
			"description": before.Description,
		},
		"after": map[string]any{
			"code":        targetCode,
			"name":        firstNonEmpty(updated.DisplayName, nsName),
			"description": updated.Description,
		},
	})
	return toModelNamespaceDetail(updated), nil
}

// UpdateNamespaceQuota 创建、更新或清空命名空间受管的 ResourceQuota 与 LimitRange。
func (s *ClusterService) UpdateNamespaceQuota(ctx context.Context, clusterID string, name string, input model.NamespaceQuotaConfig) (model.ClusterNamespaceDetail, error) {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return model.ClusterNamespaceDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ClusterNamespaceDetail{}, err
	}
	nsName := strings.TrimSpace(name)
	if err := kubeclient.UpsertOrDeleteManagedQuota(ctx, client, nsName, toKubeQuotaConfig(input)); err != nil {
		return model.ClusterNamespaceDetail{}, mapK8sAPIErr(err)
	}
	s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceNamespaces, kubeclient.CacheResourceResourceQuotas)
	detail, err := kubeclient.GetNamespace(ctx, client, nsName)
	if err != nil {
		return model.ClusterNamespaceDetail{}, mapK8sAPIErr(err)
	}

	targetCode := fmt.Sprintf("%s/%s", cluster.Code, nsName)
	_ = s.store.RecordAudit(ctx, "namespaces.quota.update", targetCode, map[string]any{
		"target_snapshot": map[string]any{
			"code": targetCode,
			"name": firstNonEmpty(detail.DisplayName, nsName),
		},
	})
	return toModelNamespaceDetail(detail), nil
}

// DeleteNamespace 删除非系统保护的原生命名空间。
func (s *ClusterService) DeleteNamespace(ctx context.Context, clusterID string, name string) error {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return err
	}
	nsName := strings.TrimSpace(name)
	if err := kubeclient.DeleteNamespace(ctx, client, nsName); err != nil {
		return mapK8sAPIErr(err)
	}
	s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceNamespaces)

	targetCode := fmt.Sprintf("%s/%s", cluster.Code, nsName)
	_ = s.store.RecordAudit(ctx, "namespaces.delete", targetCode, map[string]any{
		"target_snapshot": map[string]any{
			"code": targetCode,
			"name": nsName,
		},
	})
	return nil
}

// Close 释放所有集群的客户端与 Per-Cluster Informer 缓存资源。
func (s *ClusterService) Close() {
	if s != nil && s.clients != nil {
		s.clients.Close()
	}
}

func (s *ClusterService) clusterHandleForRecord(cluster model.Cluster) (*kubeclient.ClusterHandle, error) {
	if cached, err := s.clients.LookupHandle(cluster.ID, cluster.Version, cluster.ProxyURL, cluster.InsecureSkipTLSVerify); err != nil {
		return nil, mapKubeconfigErr(err)
	} else if cached != nil {
		return cached, nil
	}
	rawCfg, err := s.cipher.Decrypt(cluster.KubeconfigEncrypted)
	if err != nil {
		return nil, response.Internal("解密集群凭证失败，请检查服务端主密钥或重新配置集群凭证", err)
	}
	handle, err := s.clients.GetHandle(cluster.ID, cluster.Version, rawCfg, cluster.ProxyURL, cluster.InsecureSkipTLSVerify)
	if err != nil {
		return nil, mapKubeconfigErr(err)
	}
	return handle, nil
}

func (s *ClusterService) activeClusterHandle(ctx context.Context, clusterID string) (model.Cluster, *kubeclient.ClusterHandle, error) {
	if _, err := s.requireClusterRead(ctx, clusterID); err != nil {
		return model.Cluster{}, nil, err
	}
	cluster, err := s.store.GetByID(ctx, clusterID)
	if err != nil {
		return model.Cluster{}, nil, mapStoreErr(err)
	}
	if !cluster.Enabled {
		return model.Cluster{}, nil, response.BadRequest("该集群已停用，请先启用后再访问集群资源", nil)
	}
	handle, err := s.clusterHandleForRecord(cluster)
	if err != nil {
		return model.Cluster{}, nil, err
	}
	return cluster, handle, nil
}

func (s *ClusterService) activeClusterRestConfig(ctx context.Context, clusterID string) (model.Cluster, *kubeclient.ClusterHandle, *rest.Config, error) {
	cluster, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return model.Cluster{}, nil, nil, err
	}
	if restCfg := handle.RestConfig(); restCfg != nil {
		return cluster, handle, restCfg, nil
	}
	// 自定义 ClientBuilder 测试替身可能未构造 restCfg，回落按需解密解析。
	rawCfg, err := s.cipher.Decrypt(cluster.KubeconfigEncrypted)
	if err != nil {
		return model.Cluster{}, nil, nil, response.Internal("解密集群凭证失败", err)
	}
	restCfg, _, err := kubeclient.ParseAndValidateKubeconfig(rawCfg, cluster.ProxyURL, cluster.InsecureSkipTLSVerify, 30*time.Second)
	if err != nil {
		return model.Cluster{}, nil, nil, mapKubeconfigErr(err)
	}
	return cluster, handle, restCfg, nil
}

func (s *ClusterService) activeClusterWatchClients(ctx context.Context, clusterID, disabledMsg string) (model.Cluster, *rest.Config, kubernetes.Interface, error) {
	cluster, err := s.store.GetByID(ctx, clusterID)
	if err != nil {
		return model.Cluster{}, nil, nil, mapStoreErr(err)
	}
	if !cluster.Enabled || cluster.Status == "disabled" {
		return model.Cluster{}, nil, nil, response.BadRequest(disabledMsg, nil)
	}
	handle, err := s.clusterHandleForRecord(cluster)
	if err != nil {
		return model.Cluster{}, nil, nil, err
	}
	if watchCfg, watchClient := handle.WatchRestConfig(), handle.WatchClient(); watchCfg != nil && watchClient != nil {
		return cluster, watchCfg, watchClient, nil
	}
	rawCfg, err := s.cipher.Decrypt(cluster.KubeconfigEncrypted)
	if err != nil {
		return model.Cluster{}, nil, nil, response.Internal("解密集群凭证失败", err)
	}
	restCfg, _, err := kubeclient.ParseAndValidateKubeconfig(rawCfg, cluster.ProxyURL, cluster.InsecureSkipTLSVerify, 0)
	if err != nil {
		return model.Cluster{}, nil, nil, mapKubeconfigErr(err)
	}
	client, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		return model.Cluster{}, nil, nil, response.Internal("初始化 Kubernetes 客户端失败", err)
	}
	return cluster, restCfg, client, nil
}

func (s *ClusterService) activeClusterClient(ctx context.Context, clusterID string) (model.Cluster, kubernetes.Interface, error) {
	cluster, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return model.Cluster{}, nil, err
	}
	return cluster, handle.Client(), nil
}

func shouldFallbackFromCache(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	return errors.Is(err, kubeclient.ErrCacheClosed) ||
		errors.Is(err, kubeclient.ErrCacheSyncUnavailable) ||
		errors.Is(err, kubeclient.ErrCacheStale) ||
		errors.Is(err, context.DeadlineExceeded)
}

func (s *ClusterService) invalidateHandleCache(cluster model.Cluster, namespace string, resources ...kubeclient.CacheResource) {
	if s == nil || s.clients == nil || len(resources) == 0 {
		return
	}
	if handle, err := s.clients.LookupHandle(cluster.ID, cluster.Version, cluster.ProxyURL, cluster.InsecureSkipTLSVerify); err == nil && handle != nil {
		handle.Cache().MarkStale(namespace, resources...)
	}
}

func workloadCacheResources(kind kubeclient.WorkloadKind) []kubeclient.CacheResource {
	switch kind {
	case kubeclient.WorkloadKindDeployments:
		return []kubeclient.CacheResource{kubeclient.CacheResourceDeployments, kubeclient.CacheResourceReplicaSets, kubeclient.CacheResourcePods}
	case kubeclient.WorkloadKindStatefulSets:
		return []kubeclient.CacheResource{kubeclient.CacheResourceStatefulSets, kubeclient.CacheResourcePods}
	case kubeclient.WorkloadKindDaemonSets:
		return []kubeclient.CacheResource{kubeclient.CacheResourceDaemonSets, kubeclient.CacheResourcePods}
	case kubeclient.WorkloadKindJobs:
		return []kubeclient.CacheResource{kubeclient.CacheResourceJobs, kubeclient.CacheResourcePods}
	case kubeclient.WorkloadKindCronJobs:
		return []kubeclient.CacheResource{kubeclient.CacheResourceCronJobs, kubeclient.CacheResourceJobs}
	default:
		return nil
	}
}

func appliedCacheResources(kind string) []kubeclient.CacheResource {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "deployment":
		return []kubeclient.CacheResource{kubeclient.CacheResourceDeployments, kubeclient.CacheResourceReplicaSets, kubeclient.CacheResourcePods}
	case "statefulset":
		return []kubeclient.CacheResource{kubeclient.CacheResourceStatefulSets, kubeclient.CacheResourcePods}
	case "daemonset":
		return []kubeclient.CacheResource{kubeclient.CacheResourceDaemonSets, kubeclient.CacheResourcePods}
	case "job":
		return []kubeclient.CacheResource{kubeclient.CacheResourceJobs, kubeclient.CacheResourcePods}
	case "cronjob":
		return []kubeclient.CacheResource{kubeclient.CacheResourceCronJobs, kubeclient.CacheResourceJobs}
	case "pod":
		return []kubeclient.CacheResource{kubeclient.CacheResourcePods}
	case "service":
		return []kubeclient.CacheResource{kubeclient.CacheResourceServices}
	case "ingress":
		return []kubeclient.CacheResource{kubeclient.CacheResourceIngresses}
	case "configmap":
		return []kubeclient.CacheResource{kubeclient.CacheResourceConfigMaps}
	case "persistentvolumeclaim":
		return []kubeclient.CacheResource{kubeclient.CacheResourcePVCs}
	case "storageclass":
		return []kubeclient.CacheResource{kubeclient.CacheResourceStorageClasses}
	case "namespace":
		return []kubeclient.CacheResource{kubeclient.CacheResourceNamespaces}
	case "resourcequota":
		return []kubeclient.CacheResource{kubeclient.CacheResourceResourceQuotas}
	case "node":
		return []kubeclient.CacheResource{kubeclient.CacheResourceNodes}
	default:
		return nil
	}
}

func (s *ClusterService) syncClusterRecord(ctx context.Context, cluster model.Cluster) (model.Cluster, error) {
	rawCfg, err := s.cipher.Decrypt(cluster.KubeconfigEncrypted)
	if err != nil {
		cluster.Status = "unreachable"
		cluster.StatusMessage = "凭证解密失败"
		saved, saveErr := s.store.UpdateSnapshot(ctx, cluster)
		if saveErr != nil {
			return cluster, saveErr
		}
		return saved, err
	}

	client, serverURL, err := s.clients.GetClientNoTouch(cluster.ID, cluster.Version, rawCfg, cluster.ProxyURL, cluster.InsecureSkipTLSVerify)
	if err != nil {
		cluster.Status = "unreachable"
		cluster.StatusMessage = err.Error()
		saved, _ := s.store.UpdateSnapshot(ctx, cluster)
		return saved, err
	}

	snap, inspectErr := kubeclient.InspectCluster(ctx, client, serverURL)
	now := time.Now()
	cluster.LastSyncedAt = &now
	cluster.APILatencyMs = snap.APILatencyMs
	if inspectErr != nil {
		cluster.Status = "unreachable"
		cluster.StatusMessage = snap.StatusMessage
		saved, saveErr := s.store.UpdateSnapshot(ctx, cluster)
		if saveErr != nil {
			return cluster, saveErr
		}
		return saved, nil
	}

	cluster.Status = snap.Status
	cluster.StatusMessage = snap.StatusMessage
	cluster.ClusterUID = snap.ClusterUID
	cluster.KubernetesVersion = snap.KubernetesVersion
	cluster.NodeCount = snap.NodeCount
	cluster.NodeReadyCount = snap.NodeReadyCount
	cluster.NamespaceCount = snap.NamespaceCount
	cluster.PodCount = snap.PodCount
	cluster.CPUCapacityMilli = snap.CPUCapacityMilli
	cluster.CPUAllocatableMilli = snap.CPUAllocatableMilli
	cluster.CPURequestedMilli = snap.CPURequestedMilli
	cluster.MemoryCapacityBytes = snap.MemoryCapacityBytes
	cluster.MemoryAllocatableBytes = snap.MemoryAllocatableBytes
	cluster.MemoryRequestedBytes = snap.MemoryRequestedBytes

	saved, err := s.store.UpdateSnapshot(ctx, cluster)
	if err != nil {
		return cluster, mapStoreErr(err)
	}
	return saved, nil
}

func toModelNamespace(n kubeclient.NamespaceSummary) model.ClusterNamespace {
	return model.ClusterNamespace{
		Name:        n.Name,
		DisplayName: n.DisplayName,
		Description: n.Description,
		Creator:     n.Creator,
		Status:      n.Status,
		IsSystem:    n.IsSystem,
		Labels:      nonNilMap(n.Labels),
		QuotaUsage: model.NamespaceQuotaUsage{
			Configured:          n.QuotaUsage.Configured,
			CPURequestHardMilli: n.QuotaUsage.CPURequestHardMilli,
			CPURequestUsedMilli: n.QuotaUsage.CPURequestUsedMilli,
			CPULimitHardMilli:   n.QuotaUsage.CPULimitHardMilli,
			CPULimitUsedMilli:   n.QuotaUsage.CPULimitUsedMilli,
			MemRequestHardBytes: n.QuotaUsage.MemRequestHardBytes,
			MemRequestUsedBytes: n.QuotaUsage.MemRequestUsedBytes,
			MemLimitHardBytes:   n.QuotaUsage.MemLimitHardBytes,
			MemLimitUsedBytes:   n.QuotaUsage.MemLimitUsedBytes,
			PodsHard:            n.QuotaUsage.PodsHard,
			PodsUsed:            n.QuotaUsage.PodsUsed,
		},
		CreatedAt: n.CreatedAt,
	}
}

func toModelNamespaceDetail(d kubeclient.NamespaceDetail) model.ClusterNamespaceDetail {
	return model.ClusterNamespaceDetail{
		ClusterNamespace: toModelNamespace(d.NamespaceSummary),
		Annotations:      nonNilMap(d.Annotations),
		ManagedQuota: model.NamespaceQuotaConfig{
			Enabled:           d.ManagedQuota.Enabled,
			CPURequest:        d.ManagedQuota.CPURequest,
			CPULimit:          d.ManagedQuota.CPULimit,
			MemoryRequest:     d.ManagedQuota.MemoryRequest,
			MemoryLimit:       d.ManagedQuota.MemoryLimit,
			PodLimit:          d.ManagedQuota.PodLimit,
			DefaultCPURequest: d.ManagedQuota.DefaultCPURequest,
			DefaultCPULimit:   d.ManagedQuota.DefaultCPULimit,
			DefaultMemRequest: d.ManagedQuota.DefaultMemRequest,
			DefaultMemLimit:   d.ManagedQuota.DefaultMemLimit,
		},
		YAML: d.YAML,
	}
}

func toKubeQuotaConfig(in model.NamespaceQuotaConfig) kubeclient.QuotaConfig {
	return kubeclient.QuotaConfig{
		Enabled:           in.Enabled,
		CPURequest:        in.CPURequest,
		CPULimit:          in.CPULimit,
		MemoryRequest:     in.MemoryRequest,
		MemoryLimit:       in.MemoryLimit,
		PodLimit:          in.PodLimit,
		DefaultCPURequest: in.DefaultCPURequest,
		DefaultCPULimit:   in.DefaultCPULimit,
		DefaultMemRequest: in.DefaultMemRequest,
		DefaultMemLimit:   in.DefaultMemLimit,
	}
}

func mapKubeconfigErr(err error) error {
	if errors.Is(err, kubeclient.ErrUnsafeKubeconfig) {
		return response.BadRequest("安全限制：KubeConfig 禁止引用本地文件路径、exec 命令插件或 auth-provider，请使用包含内联证书或 Token 的自包含配置", err)
	}
	if errors.Is(err, kubeclient.ErrInvalidKubeconfig) {
		return response.BadRequest("KubeConfig 格式不合法或缺少当前有效上下文", err)
	}
	return response.BadRequest("解析 KubeConfig 失败", err)
}

func mapStoreErr(err error) error {
	if errors.Is(err, repository.ErrClusterNotFound) {
		return response.NotFound("集群不存在")
	}
	if errors.Is(err, repository.ErrRoleNotFound) {
		return response.NotFound("角色不存在")
	}
	if errors.Is(err, repository.ErrClusterConflict) {
		return response.New(http.StatusConflict, "CONFLICT", "集群编码已存在或数据版本已变更，请刷新后重试", err)
	}
	if errors.Is(err, repository.ErrClusterInvalid) {
		return response.BadRequest("集群数据不符合校验规范", err)
	}
	return response.Internal("集群数据存储操作失败", err)
}

func mapK8sAPIErr(err error) error {
	if errors.Is(err, kubeclient.ErrProtectedNamespace) {
		return response.New(http.StatusConflict, "PROTECTED_NAMESPACE", "系统内置命名空间受保护，禁止删除", err)
	}
	if errors.Is(err, kubeclient.ErrInvalidNamespaceName) {
		return response.BadRequest("命名空间名称不合法（需满足 DNS-1123 小写字母数字连字符规范）", err)
	}
	if errors.Is(err, kubeclient.ErrInvalidResourceQuantity) {
		return response.BadRequest("资源配额数值格式非法（示例：CPU 填 500m 或 2，内存填 512Mi 或 4Gi）", err)
	}
	if errors.Is(err, kubeclient.ErrInvalidQuotaRange) {
		return response.BadRequest("资源配额或容器默认限制的 Request 不能大于 Limit", err)
	}
	if apierrors.IsNotFound(err) {
		return response.NotFound("目标集群中的资源不存在")
	}
	if apierrors.IsAlreadyExists(err) {
		return response.New(http.StatusConflict, "ALREADY_EXISTS", "同名命名空间在集群中已存在", err)
	}
	if apierrors.IsConflict(err) {
		return response.New(http.StatusConflict, "CONFLICT", "目标 Kubernetes 资源版本已变更，请刷新后重试", err)
	}
	if apierrors.IsUnauthorized(err) {
		return response.New(http.StatusBadGateway, "K8S_UNAUTHORIZED", "目标集群 KubeConfig 凭据已失效或未通过认证，请更新连接凭证", err)
	}
	if apierrors.IsForbidden(err) {
		return response.New(http.StatusForbidden, "K8S_FORBIDDEN", "当前集群 KubeConfig 凭据缺少执行该操作的 Kubernetes RBAC 权限", err)
	}
	if apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) {
		return response.BadRequest(fmt.Sprintf("Kubernetes 参数校验未通过: %v", err), err)
	}
	return response.New(http.StatusBadGateway, "CLUSTER_UNREACHABLE", fmt.Sprintf("访问目标 Kubernetes 集群失败: %v", err), err)
}

func isValidEnvironment(env string) bool {
	switch env {
	case "dev", "test", "staging", "prod":
		return true
	}
	return false
}

func isValidStatusFilter(st string) bool {
	switch st {
	case "ready", "degraded", "unreachable", "disabled", "unknown":
		return true
	}
	return false
}

func cleanStringMap(in map[string]string) map[string]string {
	out := make(map[string]string)
	for k, v := range in {
		tk := strings.TrimSpace(k)
		if tk == "" {
			continue
		}
		out[tk] = strings.TrimSpace(v)
	}
	return out
}

func nonNilMap(in map[string]string) map[string]string {
	if in == nil {
		return map[string]string{}
	}
	return in
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
