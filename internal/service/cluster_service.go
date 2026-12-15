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

var (
	clusterCodeRegex = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}[a-z0-9]$`)

	workloadCacheResourceMap = map[kubeclient.WorkloadKind][]kubeclient.CacheResource{
		kubeclient.WorkloadKindDeployments:  {kubeclient.CacheResourceDeployments, kubeclient.CacheResourceReplicaSets, kubeclient.CacheResourcePods},
		kubeclient.WorkloadKindStatefulSets: {kubeclient.CacheResourceStatefulSets, kubeclient.CacheResourcePods},
		kubeclient.WorkloadKindDaemonSets:   {kubeclient.CacheResourceDaemonSets, kubeclient.CacheResourcePods},
		kubeclient.WorkloadKindJobs:         {kubeclient.CacheResourceJobs, kubeclient.CacheResourcePods},
		kubeclient.WorkloadKindCronJobs:     {kubeclient.CacheResourceCronJobs, kubeclient.CacheResourceJobs},
	}

	appliedCacheResourceMap = map[string][]kubeclient.CacheResource{
		"deployment":            {kubeclient.CacheResourceDeployments, kubeclient.CacheResourceReplicaSets, kubeclient.CacheResourcePods},
		"statefulset":           {kubeclient.CacheResourceStatefulSets, kubeclient.CacheResourcePods},
		"daemonset":             {kubeclient.CacheResourceDaemonSets, kubeclient.CacheResourcePods},
		"job":                   {kubeclient.CacheResourceJobs, kubeclient.CacheResourcePods},
		"cronjob":               {kubeclient.CacheResourceCronJobs, kubeclient.CacheResourceJobs},
		"pod":                   {kubeclient.CacheResourcePods},
		"service":               {kubeclient.CacheResourceServices},
		"ingress":               {kubeclient.CacheResourceIngresses},
		"configmap":             {kubeclient.CacheResourceConfigMaps},
		"persistentvolumeclaim": {kubeclient.CacheResourcePVCs},
		"storageclass":          {kubeclient.CacheResourceStorageClasses},
		"namespace":             {kubeclient.CacheResourceNamespaces},
		"resourcequota":         {kubeclient.CacheResourceResourceQuotas},
		"node":                  {kubeclient.CacheResourceNodes},
	}
)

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
	timeout, syncInterval, idleTTL := opts.RequestTimeout, opts.SyncInterval, opts.IdleClusterTTL
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if syncInterval <= 0 {
		syncInterval = 30 * time.Second
	}
	mgr := opts.ClientManager
	if mgr == nil {
		if idleTTL <= 0 {
			idleTTL = 30 * time.Minute
		}
		mgr = kubeclient.NewManagerWithOptions(timeout, nil, kubeclient.ManagerOptions{IdleTTL: idleTTL, MaxClusters: opts.MaxCachedClusters})
	}
	return &ClusterService{store: store, cipher: ciph, clients: mgr, locker: opts.Locker, authorizer: opts.Authorizer, syncInterval: syncInterval}, nil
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
		lease, acquired, err := s.locker.TryLock(ctx, "cluster:reconciler", max(s.syncInterval, 15*time.Second))
		if err != nil || !acquired {
			if err != nil {
				slog.Warn("cluster reconciler lock failed", "err", err)
			}
			return
		}
		defer func() {
			uCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = s.locker.Unlock(uCtx, *lease)
		}()
	}
	clusters, err := s.store.ListEnabled(ctx)
	if err != nil {
		slog.Warn("list enabled clusters for reconcile failed", "err", err)
		return
	}
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for _, c := range clusters {
		wg.Add(1)
		sem <- struct{}{}
		go func(rec model.Cluster) {
			defer func() { <-sem; wg.Done() }()
			subCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			_, _ = s.syncClusterRecord(subCtx, rec)
		}(c)
	}
	wg.Wait()
}

func applyInspectSnapshot(dst *model.Cluster, snap kubeclient.ClusterSnapshot, updateStatus bool) {
	now := time.Now()
	if snap.ClusterUID != "" {
		dst.ClusterUID = snap.ClusterUID
	}
	if updateStatus {
		dst.Status, dst.StatusMessage = snap.Status, snap.StatusMessage
	}
	dst.KubernetesVersion = snap.KubernetesVersion
	dst.NodeCount, dst.NodeReadyCount, dst.NamespaceCount, dst.PodCount = snap.NodeCount, snap.NodeReadyCount, snap.NamespaceCount, snap.PodCount
	dst.CPUCapacityMilli, dst.CPUAllocatableMilli, dst.CPURequestedMilli = snap.CPUCapacityMilli, snap.CPUAllocatableMilli, snap.CPURequestedMilli
	dst.MemoryCapacityBytes, dst.MemoryAllocatableBytes, dst.MemoryRequestedBytes = snap.MemoryCapacityBytes, snap.MemoryAllocatableBytes, snap.MemoryRequestedBytes
	dst.APILatencyMs, dst.LastSyncedAt = snap.APILatencyMs, &now
}

func clusterAuditFields(c model.Cluster, includeAPIServer bool) map[string]any {
	m := map[string]any{"code": c.Code, "name": c.Name, "environment": c.Environment, "region": c.Region, "description": c.Description, "enabled": c.Enabled}
	if includeAPIServer {
		m["api_server_url"] = c.APIServerURL
	}
	return m
}

// TestConnection 校验 KubeConfig 安全性并实时探测目标集群。
func (s *ClusterService) TestConnection(ctx context.Context, input model.ClusterTestConnectionInput) (model.ClusterTestConnectionResult, error) {
	client, serverURL, err := s.clients.BuildTransient([]byte(input.Kubeconfig), input.ProxyURL, input.InsecureSkipTLSVerify)
	if err != nil {
		return model.ClusterTestConnectionResult{}, mapKubeconfigErr(err)
	}
	snap, inspectErr := kubeclient.InspectCluster(ctx, client, serverURL)
	if inspectErr != nil {
		return model.ClusterTestConnectionResult{Reachable: false, APIServerURL: serverURL, APILatencyMs: snap.APILatencyMs, Status: "unreachable", Message: snap.StatusMessage}, nil
	}
	res := model.ClusterTestConnectionResult{
		Reachable: true, APIServerURL: snap.APIServerURL, KubernetesVersion: snap.KubernetesVersion,
		ClusterUID: snap.ClusterUID, NodeCount: snap.NodeCount, NodeReadyCount: snap.NodeReadyCount,
		NamespaceCount: snap.NamespaceCount, PodCount: snap.PodCount, APILatencyMs: snap.APILatencyMs, Status: snap.Status, Message: snap.StatusMessage,
	}
	if snap.ClusterUID != "" && s.store != nil {
		if existing, err := s.store.GetByUID(ctx, snap.ClusterUID); err == nil && existing.ID != strings.TrimSpace(input.ExcludeClusterID) {
			res.DuplicateClusterCode, res.DuplicateClusterName = existing.Code, existing.Name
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
	if capStore, ok := s.store.(interface{ SupportsScopedList() bool }); ok && capStore.SupportsScopedList() {
		scoped := query
		scoped.FilterAllowedIDs, scoped.AllowedClusterIDs = true, scope.AllowedReadClusterIDs()
		return s.store.List(ctx, scoped)
	}
	const scanPageSize = 100
	allowed, seen := make([]model.Cluster, 0), make(map[string]struct{})
	var summary model.ClusterOverviewSummary
	for p := 1; ; p++ {
		bq := query
		bq.Page, bq.PageSize = p, scanPageSize
		batch, err := s.store.List(ctx, bq)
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
			if !c.Enabled {
				summary.DisabledClusters++
				continue
			}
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
		}
		if added == 0 || len(batch.Items) < scanPageSize || int64(p*scanPageSize) >= batch.Total {
			break
		}
	}
	paged := paginateSortedItems(allowed, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder)
	return model.ClusterListResult{Items: paged.Items, Total: paged.Total, Page: paged.Page, PageSize: paged.PageSize, Summary: summary}, nil
}

// Get 查询单个集群详情。
func (s *ClusterService) Get(ctx context.Context, id string) (model.Cluster, error) {
	if _, err := s.requireClusterRead(ctx, id); err != nil {
		return model.Cluster{}, err
	}
	c, err := s.store.GetByID(ctx, id)
	return c, mapStoreErrIfErr(err)
}

func (s *ClusterService) inspectAndEncryptKubeconfig(ctx context.Context, kubeconfig, proxyURL string, insecureTLS bool, excludeID, connectErrPrefix, dupCode string, dupMsg func(model.Cluster) string) (string, kubeclient.ClusterSnapshot, []byte, error) {
	client, serverURL, err := s.clients.BuildTransient([]byte(kubeconfig), proxyURL, insecureTLS)
	if err != nil {
		return "", kubeclient.ClusterSnapshot{}, nil, mapKubeconfigErr(err)
	}
	snap, err := kubeclient.InspectCluster(ctx, client, serverURL)
	if err != nil {
		return "", kubeclient.ClusterSnapshot{}, nil, response.BadRequest(fmt.Sprintf("%s: %v", connectErrPrefix, err), err)
	}
	if snap.ClusterUID != "" {
		if existing, dupErr := s.store.GetByUID(ctx, snap.ClusterUID); dupErr == nil && existing.ID != excludeID {
			return "", kubeclient.ClusterSnapshot{}, nil, response.New(http.StatusConflict, dupCode, dupMsg(existing), nil)
		}
	}
	encrypted, err := s.cipher.Encrypt([]byte(kubeconfig))
	if err != nil {
		return "", kubeclient.ClusterSnapshot{}, nil, response.Internal("加密集群凭证失败", err)
	}
	return serverURL, snap, encrypted, nil
}

// Create 校验连通性后加密保存直连集群。
func (s *ClusterService) Create(ctx context.Context, input model.ClusterCreateInput) (model.Cluster, error) {
	code, name, env := strings.TrimSpace(input.Code), strings.TrimSpace(input.Name), firstNonEmpty(input.Environment, "dev")
	if !clusterCodeRegex.MatchString(code) {
		return model.Cluster{}, response.BadRequest("集群编码必须为 2-64 位小写字母、数字或连字符，且以字母开头、字母或数字结尾", nil)
	}
	if name == "" || len([]rune(name)) > 128 {
		return model.Cluster{}, response.BadRequest("集群名称不能为空且长度不能超过 128 个字符", nil)
	}
	if !isValidEnvironment(env) {
		return model.Cluster{}, response.BadRequest("环境标识必须为 dev、test、staging 或 prod", nil)
	}
	serverURL, snap, encrypted, err := s.inspectAndEncryptKubeconfig(ctx, input.Kubeconfig, input.ProxyURL, input.InsecureSkipTLSVerify, "",
		"无法连接目标 Kubernetes 集群", "CLUSTER_ALREADY_IMPORTED",
		func(e model.Cluster) string {
			return fmt.Sprintf("该 Kubernetes 集群已接入（编码：%s，名称：%s）", e.Code, e.Name)
		})
	if err != nil {
		return model.Cluster{}, err
	}
	var createdBy *string
	if u, ok := model.UserFromContext(ctx); ok && u.UserID != "" {
		uid := u.UserID
		createdBy = &uid
	}
	toCreate := model.Cluster{
		Code: code, Name: name, Description: strings.TrimSpace(input.Description), Environment: env,
		Region: strings.TrimSpace(input.Region), Labels: cleanStringMap(input.Labels), ConnectionMode: "direct",
		APIServerURL: serverURL, KubeconfigEncrypted: encrypted, ProxyURL: strings.TrimSpace(input.ProxyURL),
		InsecureSkipTLSVerify: input.InsecureSkipTLSVerify, Enabled: true, CreatedBy: createdBy,
	}
	applyInspectSnapshot(&toCreate, snap, true)
	created, err := s.store.Create(ctx, toCreate, map[string]any{"target_snapshot": map[string]any{"code": code, "name": name}, "after": clusterAuditFields(toCreate, true)})
	return created, mapStoreErrIfErr(err)
}

func (s *ClusterService) loadClusterForWrite(ctx context.Context, id string, version int64) (model.Cluster, error) {
	if err := s.requireClusterWrite(ctx, id); err != nil {
		return model.Cluster{}, err
	}
	if version < 1 {
		return model.Cluster{}, response.BadRequest("缺少有效的资源版本号 version", nil)
	}
	c, err := s.store.GetByID(ctx, id)
	return c, mapStoreErrIfErr(err)
}

// Patch 更新集群基础属性与启停开关。
func (s *ClusterService) Patch(ctx context.Context, id string, input model.ClusterPatchInput) (model.Cluster, error) {
	current, err := s.loadClusterForWrite(ctx, id, input.Version)
	if err != nil {
		return model.Cluster{}, err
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
	needInvalidate, reEnabled := false, false
	if input.ProxyURL != nil {
		if proxy := strings.TrimSpace(*input.ProxyURL); proxy != updated.ProxyURL {
			updated.ProxyURL, needInvalidate = proxy, true
		}
	}
	if input.InsecureSkipTLSVerify != nil && *input.InsecureSkipTLSVerify != updated.InsecureSkipTLSVerify {
		updated.InsecureSkipTLSVerify, needInvalidate = *input.InsecureSkipTLSVerify, true
	}
	if input.Enabled != nil && *input.Enabled != current.Enabled {
		updated.Enabled = *input.Enabled
		if !updated.Enabled {
			updated.Status, updated.StatusMessage, needInvalidate = "disabled", "集群已停用巡检与操作", true
		} else {
			updated.Status, updated.StatusMessage, reEnabled = "unknown", "", true
		}
	}
	saved, err := s.store.UpdateMetadata(ctx, updated, input.Version, map[string]any{
		"target_snapshot": map[string]any{"code": current.Code, "name": updated.Name},
		"before":          clusterAuditFields(current, false),
		"after":           clusterAuditFields(updated, false),
	})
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
	current, err := s.loadClusterForWrite(ctx, id, input.Version)
	if err != nil {
		return model.Cluster{}, err
	}
	proxyURL, insecureTLS := current.ProxyURL, current.InsecureSkipTLSVerify
	if input.ProxyURL != nil {
		proxyURL = strings.TrimSpace(*input.ProxyURL)
	}
	if input.InsecureSkipTLSVerify != nil {
		insecureTLS = *input.InsecureSkipTLSVerify
	}
	serverURL, snap, encrypted, err := s.inspectAndEncryptKubeconfig(ctx, input.Kubeconfig, proxyURL, insecureTLS, current.ID,
		"新凭证无法连接目标集群", "CLUSTER_UID_CONFLICT",
		func(e model.Cluster) string {
			return fmt.Sprintf("新凭证指向了另一已接入集群（%s）", e.Name)
		})
	if err != nil {
		return model.Cluster{}, err
	}
	updated := current
	updated.APIServerURL, updated.ProxyURL, updated.InsecureSkipTLSVerify, updated.KubeconfigEncrypted = serverURL, proxyURL, insecureTLS, encrypted
	applyInspectSnapshot(&updated, snap, current.Enabled)
	saved, err := s.store.UpdateCredential(ctx, updated, input.Version, map[string]any{"target_snapshot": map[string]any{"code": current.Code, "name": current.Name}})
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
	_ = s.store.RecordAudit(ctx, "clusters.sync", current.Code, map[string]any{"target_snapshot": map[string]any{"code": current.Code, "name": current.Name, "status": synced.Status}})
	return synced, nil
}

// Delete 软删除解除集群纳管。
func (s *ClusterService) Delete(ctx context.Context, id string, version int64) error {
	current, err := s.loadClusterForWrite(ctx, id, version)
	if err != nil {
		return err
	}
	if err := s.store.SoftDelete(ctx, id, version, map[string]any{
		"target_snapshot": map[string]any{"code": current.Code, "name": current.Name},
		"before":          map[string]any{"code": current.Code, "name": current.Name, "enabled": current.Enabled},
	}); err != nil {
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
	nodes, err := fetchWithCache(ctx,
		func() ([]kubeclient.NodeSummary, error) { return handle.Cache().ListNodes(ctx) },
		func() ([]kubeclient.NodeSummary, error) { return kubeclient.ListNodes(ctx, handle.Client()) })
	if err != nil {
		return nil, mapK8sAPIErr(err)
	}
	return mapSlice(nodes, toModelClusterNode), nil
}

// GetNode 查询单个集群节点的完整详情、运行条件、资源水位与干净 YAML。
func (s *ClusterService) GetNode(ctx context.Context, clusterID, nodeName string) (model.ClusterNodeDetail, error) {
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ClusterNodeDetail{}, err
	}
	detail, err := kubeclient.GetNode(ctx, client, strings.TrimSpace(nodeName))
	if err != nil {
		return model.ClusterNodeDetail{}, mapK8sAPIErr(err)
	}
	return toModelClusterNodeDetail(detail), nil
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
	_ = s.store.RecordAudit(ctx, "clusters.node.cordon", fmt.Sprintf("%s/%s", cluster.Code, updated.Name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "node": updated.Name, "unschedulable": input.Unschedulable},
	})
	return toModelClusterNode(updated), nil
}

// ListNamespaces 分页查询目标集群的命名空间列表（按用户数据权限过滤）。
func (s *ClusterService) ListNamespaces(ctx context.Context, clusterID string, query model.NamespaceQuery) (model.RBACPage[model.ClusterNamespace], error) {
	scope, err := s.requireClusterRead(ctx, clusterID)
	if err != nil {
		return model.RBACPage[model.ClusterNamespace]{}, err
	}
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return model.RBACPage[model.ClusterNamespace]{}, err
	}
	rawItems, err := fetchWithCache(ctx,
		func() ([]kubeclient.NamespaceSummary, error) { return handle.Cache().ListNamespaces(ctx) },
		func() ([]kubeclient.NamespaceSummary, error) { return kubeclient.ListNamespaces(ctx, handle.Client()) })
	if err != nil {
		return model.RBACPage[model.ClusterNamespace]{}, mapK8sAPIErr(err)
	}
	search, statusFilter := strings.ToLower(strings.TrimSpace(query.Search)), strings.ToLower(strings.TrimSpace(query.Status))
	filtered := make([]model.ClusterNamespace, 0, len(rawItems))
	for i := range rawItems {
		item := toModelNamespace(rawItems[i])
		if !scope.CanReadNamespace(clusterID, item.Name) || (query.HideSystem && item.IsSystem) {
			continue
		}
		if (statusFilter == "" || strings.ToLower(item.Status) == statusFilter) && containsAnyFold(search, item.Name, item.DisplayName, item.Description) {
			filtered = append(filtered, item)
		}
	}
	return paginateSortedItems(filtered, query.Page, query.PageSize, 200, query.SortBy, query.SortOrder), nil
}

// GetNamespace 查询单个原生命名空间的完整详情（含 LimitRange、扩展配额、PSA 标签、Finalizers/Conditions 与资源统计）及 YAML。
func (s *ClusterService) GetNamespace(ctx context.Context, clusterID, name string) (model.ClusterNamespaceDetail, error) {
	return getScopedResource(ctx, s, clusterID, name,
		func(c kubernetes.Interface) (kubeclient.NamespaceExtendedDetail, error) {
			return kubeclient.GetNamespaceExtendedDetail(ctx, c, strings.TrimSpace(name))
		},
		ToModelNamespaceExtended)
}

func (s *ClusterService) auditNamespace(ctx context.Context, action, code, nsName, display string, before, after map[string]any) {
	target := fmt.Sprintf("%s/%s", code, nsName)
	details := map[string]any{"target_snapshot": map[string]any{"code": target, "name": firstNonEmpty(display, nsName)}}
	if before != nil {
		details["before"] = before
	}
	if after != nil {
		details["after"] = after
	}
	_ = s.store.RecordAudit(ctx, action, target, details)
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
	u, _ := model.UserFromContext(ctx)
	var quotaCfg *kubeclient.QuotaConfig
	if input.Quota != nil {
		qc := kubeclient.QuotaConfig(*input.Quota)
		quotaCfg = &qc
	}
	created, err := kubeclient.CreateNamespace(ctx, client, kubeclient.CreateNamespaceParams{
		Name: nsName, DisplayName: input.DisplayName, Description: input.Description, Creator: u.Username, Labels: input.Labels, Quota: quotaCfg,
	})
	if err != nil {
		return model.ClusterNamespaceDetail{}, mapK8sAPIErr(err)
	}
	res := []kubeclient.CacheResource{kubeclient.CacheResourceNamespaces}
	if quotaCfg != nil {
		res = append(res, kubeclient.CacheResourceResourceQuotas)
	}
	s.invalidateHandleCache(cluster, "", res...)
	target := fmt.Sprintf("%s/%s", cluster.Code, nsName)
	s.auditNamespace(ctx, "namespaces.create", cluster.Code, nsName, created.DisplayName, nil, map[string]any{"code": target, "name": firstNonEmpty(created.DisplayName, nsName), "description": created.Description})
	if detail, extErr := kubeclient.GetNamespaceExtendedDetail(ctx, client, nsName); extErr == nil {
		return ToModelNamespaceExtended(detail), nil
	}
	return toModelNamespaceDetail(created), nil
}

// PatchNamespace 更新原生命名空间别名、描述与标签。
func (s *ClusterService) PatchNamespace(ctx context.Context, clusterID, name string, input model.NamespacePatchInput) (model.ClusterNamespaceDetail, error) {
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
		DisplayName: input.DisplayName, Description: input.Description, Labels: labelsMap,
	})
	if err != nil {
		return model.ClusterNamespaceDetail{}, mapK8sAPIErr(err)
	}
	s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceNamespaces)
	target := fmt.Sprintf("%s/%s", cluster.Code, nsName)
	s.auditNamespace(ctx, "namespaces.update", cluster.Code, nsName, updated.DisplayName,
		map[string]any{"code": target, "name": firstNonEmpty(before.DisplayName, nsName), "description": before.Description},
		map[string]any{"code": target, "name": firstNonEmpty(updated.DisplayName, nsName), "description": updated.Description})
	if detail, extErr := kubeclient.GetNamespaceExtendedDetail(ctx, client, nsName); extErr == nil {
		return ToModelNamespaceExtended(detail), nil
	}
	return toModelNamespaceDetail(updated), nil
}

// UpdateNamespaceQuota 创建、更新或清空命名空间受管的 ResourceQuota 与 LimitRange。
func (s *ClusterService) UpdateNamespaceQuota(ctx context.Context, clusterID, name string, input model.NamespaceQuotaConfig) (model.ClusterNamespaceDetail, error) {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return model.ClusterNamespaceDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ClusterNamespaceDetail{}, err
	}
	nsName := strings.TrimSpace(name)
	if err := kubeclient.UpsertOrDeleteManagedQuota(ctx, client, nsName, kubeclient.QuotaConfig(input)); err != nil {
		return model.ClusterNamespaceDetail{}, mapK8sAPIErr(err)
	}
	s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceNamespaces, kubeclient.CacheResourceResourceQuotas)
	detail, err := kubeclient.GetNamespaceExtendedDetail(ctx, client, nsName)
	if err != nil {
		return model.ClusterNamespaceDetail{}, mapK8sAPIErr(err)
	}
	s.auditNamespace(ctx, "namespaces.quota.update", cluster.Code, nsName, detail.DisplayName, nil, nil)
	return ToModelNamespaceExtended(detail), nil
}

// DeleteNamespace 删除非系统保护的原生命名空间。
func (s *ClusterService) DeleteNamespace(ctx context.Context, clusterID, name string) error {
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
	s.auditNamespace(ctx, "namespaces.delete", cluster.Code, nsName, nsName, nil, nil)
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
	return cluster, handle, err
}

func (s *ClusterService) decryptRestConfig(cluster model.Cluster, timeout time.Duration) (*rest.Config, error) {
	rawCfg, err := s.cipher.Decrypt(cluster.KubeconfigEncrypted)
	if err != nil {
		return nil, response.Internal("解密集群凭证失败", err)
	}
	restCfg, _, err := kubeclient.ParseAndValidateKubeconfig(rawCfg, cluster.ProxyURL, cluster.InsecureSkipTLSVerify, timeout)
	if err != nil {
		return nil, mapKubeconfigErr(err)
	}
	return restCfg, nil
}

func (s *ClusterService) activeClusterRestConfig(ctx context.Context, clusterID string) (model.Cluster, *kubeclient.ClusterHandle, *rest.Config, error) {
	cluster, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return model.Cluster{}, nil, nil, err
	}
	if restCfg := handle.RestConfig(); restCfg != nil {
		return cluster, handle, restCfg, nil
	}
	restCfg, err := s.decryptRestConfig(cluster, 30*time.Second)
	return cluster, handle, restCfg, err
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
	restCfg, err := s.decryptRestConfig(cluster, 0)
	if err != nil {
		return model.Cluster{}, nil, nil, err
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
	return ctx.Err() == nil && (errors.Is(err, kubeclient.ErrCacheClosed) || errors.Is(err, kubeclient.ErrCacheSyncUnavailable) ||
		errors.Is(err, kubeclient.ErrCacheStale) || errors.Is(err, context.DeadlineExceeded))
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
	return workloadCacheResourceMap[kind]
}
func appliedCacheResources(kind string) []kubeclient.CacheResource {
	return appliedCacheResourceMap[strings.ToLower(strings.TrimSpace(kind))]
}

func (s *ClusterService) syncClusterRecord(ctx context.Context, cluster model.Cluster) (model.Cluster, error) {
	rawCfg, err := s.cipher.Decrypt(cluster.KubeconfigEncrypted)
	if err != nil {
		cluster.Status, cluster.StatusMessage = "unreachable", "凭证解密失败"
		if saved, saveErr := s.store.UpdateSnapshot(ctx, cluster); saveErr == nil {
			return saved, err
		}
		return cluster, err
	}
	client, serverURL, err := s.clients.GetClientNoTouch(cluster.ID, cluster.Version, rawCfg, cluster.ProxyURL, cluster.InsecureSkipTLSVerify)
	if err != nil {
		cluster.Status, cluster.StatusMessage = "unreachable", err.Error()
		saved, _ := s.store.UpdateSnapshot(ctx, cluster)
		return saved, err
	}
	snap, inspectErr := kubeclient.InspectCluster(ctx, client, serverURL)
	if inspectErr != nil {
		now := time.Now()
		cluster.Status, cluster.StatusMessage, cluster.APILatencyMs, cluster.LastSyncedAt = "unreachable", snap.StatusMessage, snap.APILatencyMs, &now
		saved, saveErr := s.store.UpdateSnapshot(ctx, cluster)
		if saveErr != nil {
			return cluster, saveErr
		}
		return saved, nil
	}
	applyInspectSnapshot(&cluster, snap, true)
	saved, err := s.store.UpdateSnapshot(ctx, cluster)
	if err != nil {
		return cluster, mapStoreErr(err)
	}
	return saved, nil
}

func toModelNamespace(n kubeclient.NamespaceSummary) model.ClusterNamespace {
	return model.ClusterNamespace{
		Name: n.Name, DisplayName: n.DisplayName, Description: n.Description, Creator: n.Creator,
		Status: n.Status, IsSystem: n.IsSystem, Labels: nonNilMap(n.Labels),
		PSALabels: kubeclient.ExtractNamespacePSALabels(n.Labels), CreatedAt: n.CreatedAt,
		QuotaUsage: model.NamespaceQuotaUsage(n.QuotaUsage),
	}
}

func toModelNamespaceDetail(d kubeclient.NamespaceDetail) model.ClusterNamespaceDetail {
	return model.ClusterNamespaceDetail{
		ClusterNamespace: toModelNamespace(d.NamespaceSummary), Annotations: nonNilMap(d.Annotations),
		ManagedQuota: model.NamespaceQuotaConfig(d.ManagedQuota), YAML: d.YAML,
	}
}

func mapKubeconfigErr(err error) error {
	switch {
	case errors.Is(err, kubeclient.ErrUnsafeKubeconfig):
		return response.BadRequest("安全限制：KubeConfig 禁止引用本地文件路径、exec 命令插件或 auth-provider，请使用包含内联证书或 Token 的自包含配置", err)
	case errors.Is(err, kubeclient.ErrInvalidKubeconfig):
		return response.BadRequest("KubeConfig 格式不合法或缺少当前有效上下文", err)
	default:
		return response.BadRequest("解析 KubeConfig 失败", err)
	}
}

func mapStoreErrIfErr(err error) error {
	if err == nil {
		return nil
	}
	return mapStoreErr(err)
}

func mapStoreErr(err error) error {
	switch {
	case errors.Is(err, repository.ErrClusterNotFound):
		return response.NotFound("集群不存在")
	case errors.Is(err, repository.ErrRoleNotFound):
		return response.NotFound("角色不存在")
	case errors.Is(err, repository.ErrClusterConflict):
		return response.New(http.StatusConflict, "CONFLICT", "集群编码已存在或数据版本已变更，请刷新后重试", err)
	case errors.Is(err, repository.ErrClusterInvalid):
		return response.BadRequest("集群数据不符合校验规范", err)
	default:
		return response.Internal("集群数据存储操作失败", err)
	}
}

func mapK8sAPIErr(err error) error {
	switch {
	case errors.Is(err, kubeclient.ErrProtectedNamespace):
		return response.New(http.StatusConflict, "PROTECTED_NAMESPACE", "系统内置命名空间受保护，禁止删除", err)
	case errors.Is(err, kubeclient.ErrInvalidNamespaceName):
		return response.BadRequest("命名空间名称不合法（需满足 DNS-1123 小写字母数字连字符规范）", err)
	case errors.Is(err, kubeclient.ErrInvalidResourceQuantity):
		return response.BadRequest("资源配额数值格式非法（示例：CPU 填 500m 或 2，内存填 512Mi 或 4Gi）", err)
	case errors.Is(err, kubeclient.ErrInvalidQuotaRange):
		return response.BadRequest("资源配额或容器默认限制的 Request 不能大于 Limit", err)
	case apierrors.IsNotFound(err):
		return response.NotFound("目标集群中的资源不存在")
	case apierrors.IsAlreadyExists(err):
		return response.New(http.StatusConflict, "ALREADY_EXISTS", "同名命名空间在集群中已存在", err)
	case apierrors.IsConflict(err):
		return response.New(http.StatusConflict, "CONFLICT", "目标 Kubernetes 资源版本已变更，请刷新后重试", err)
	case apierrors.IsUnauthorized(err):
		return response.New(http.StatusBadGateway, "K8S_UNAUTHORIZED", "目标集群 KubeConfig 凭据已失效或未通过认证，请更新连接凭证", err)
	case apierrors.IsForbidden(err):
		return response.New(http.StatusForbidden, "K8S_FORBIDDEN", "当前集群 KubeConfig 凭据缺少执行该操作的 Kubernetes RBAC 权限", err)
	case apierrors.IsInvalid(err) || apierrors.IsBadRequest(err):
		return response.BadRequest(fmt.Sprintf("Kubernetes 参数校验未通过: %v", err), err)
	default:
		return response.New(http.StatusBadGateway, "CLUSTER_UNREACHABLE", fmt.Sprintf("访问目标 Kubernetes 集群失败: %v", err), err)
	}
}

func isValidEnvironment(env string) bool {
	return env == "dev" || env == "test" || env == "staging" || env == "prod"
}

func isValidStatusFilter(st string) bool {
	return st == "ready" || st == "degraded" || st == "unreachable" || st == "disabled" || st == "unknown"
}

func cleanStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		if tk := strings.TrimSpace(k); tk != "" {
			out[tk] = strings.TrimSpace(v)
		}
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
		if tv := strings.TrimSpace(v); tv != "" {
			return tv
		}
	}
	return ""
}
