package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"aero-kube/internal/model"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	// ErrClusterNotFound 表示集群不存在或已软删除。
	ErrClusterNotFound = errors.New("cluster not found")
	// ErrRoleNotFound 表示角色不存在。
	ErrRoleNotFound = errors.New("role not found")
	// ErrClusterConflict 表示集群编码、UID 重复或乐观锁版本冲突。
	ErrClusterConflict = errors.New("cluster conflict")
	// ErrClusterInvalid 表示集群输入违反约束或字段格式不合法。
	ErrClusterInvalid = errors.New("invalid cluster input")
)

const clusterSelectColumns = `
  id::text, code, name, description, environment, region, labels,
  connection_mode, api_server_url, kubeconfig_encrypted, proxy_url, insecure_skip_tls_verify,
  cluster_uid, enabled, status, status_message,
  kubernetes_version, node_count, node_ready_count, namespace_count, pod_count,
  cpu_capacity_milli, cpu_allocatable_milli, cpu_requested_milli,
  memory_capacity_bytes, memory_allocatable_bytes, memory_requested_bytes,
  api_latency_ms, last_synced_at,
  created_by::text, version, created_at, updated_at
`

// ClusterRepository 提供集群元数据与巡检快照的数据持久化能力。
type ClusterRepository struct {
	pool *pgxpool.Pool
}

// NewClusterRepository 创建集群仓储实例。
func NewClusterRepository(pool *pgxpool.Pool) *ClusterRepository {
	return &ClusterRepository{pool: pool}
}

func scanCluster(row pgx.Row) (model.Cluster, error) {
	var (
		c         model.Cluster
		labelsRaw []byte
	)
	err := row.Scan(
		&c.ID, &c.Code, &c.Name, &c.Description, &c.Environment, &c.Region, &labelsRaw,
		&c.ConnectionMode, &c.APIServerURL, &c.KubeconfigEncrypted, &c.ProxyURL, &c.InsecureSkipTLSVerify,
		&c.ClusterUID, &c.Enabled, &c.Status, &c.StatusMessage,
		&c.KubernetesVersion, &c.NodeCount, &c.NodeReadyCount, &c.NamespaceCount, &c.PodCount,
		&c.CPUCapacityMilli, &c.CPUAllocatableMilli, &c.CPURequestedMilli,
		&c.MemoryCapacityBytes, &c.MemoryAllocatableBytes, &c.MemoryRequestedBytes,
		&c.APILatencyMs, &c.LastSyncedAt,
		&c.CreatedBy, &c.Version, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return model.Cluster{}, mapClusterErr(err)
	}
	c.Labels = make(map[string]string)
	if len(labelsRaw) > 0 {
		_ = json.Unmarshal(labelsRaw, &c.Labels)
	}
	return c, nil
}

func mapClusterErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrClusterNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505", "23503", "23001":
			return ErrClusterConflict
		case "23514", "22001", "22P02":
			return fmt.Errorf("%w: %s", ErrClusterInvalid, pgErr.Message)
		}
	}
	return err
}

// GetByID 根据 UUID 查询活跃集群。
func (r *ClusterRepository) GetByID(ctx context.Context, id string) (model.Cluster, error) {
	return scanCluster(r.pool.QueryRow(ctx,
		"SELECT "+clusterSelectColumns+" FROM clusters WHERE id = $1::uuid AND deleted_at IS NULL", id))
}

// GetByUID 根据 kube-system UID 查询已纳管的活跃集群。
func (r *ClusterRepository) GetByUID(ctx context.Context, clusterUID string) (model.Cluster, error) {
	if strings.TrimSpace(clusterUID) == "" {
		return model.Cluster{}, ErrClusterNotFound
	}
	return scanCluster(r.pool.QueryRow(ctx,
		"SELECT "+clusterSelectColumns+" FROM clusters WHERE cluster_uid = $1 AND deleted_at IS NULL", clusterUID))
}

// SupportsScopedList 表明 ClusterRepository 支持在 SQL 层直接下推数据范围过滤与统计分页。
func (*ClusterRepository) SupportsScopedList() bool {
	return true
}

// List 分页查询集群列表并同时返回全局（或受限作用域内）汇总统计。
func (r *ClusterRepository) List(ctx context.Context, q model.ClusterQuery) (model.ClusterListResult, error) {
	page := max(q.Page, 1)
	pageSize := q.PageSize
	if pageSize <= 0 {
		pageSize = 20
	} else if pageSize > 100 {
		pageSize = 100
	}

	var result model.ClusterListResult
	result.Page = page
	result.PageSize = pageSize
	result.Items = []model.Cluster{}

	if q.FilterAllowedIDs && len(q.AllowedClusterIDs) == 0 {
		return result, nil
	}

	// 1. 查询当前数据权限范围内活跃集群汇总指标
	summaryCond := "WHERE deleted_at IS NULL"
	var summaryArgs []any
	if q.FilterAllowedIDs {
		summaryCond += " AND id = ANY($1::text[]::uuid[])"
		summaryArgs = append(summaryArgs, q.AllowedClusterIDs)
	}
	summarySQL := `
SELECT
  COUNT(*)::bigint,
  COUNT(*) FILTER (WHERE enabled = true AND status = 'ready')::bigint,
  COUNT(*) FILTER (WHERE enabled = true AND status IN ('degraded', 'unreachable', 'unknown'))::bigint,
  COUNT(*) FILTER (WHERE enabled = false OR status = 'disabled')::bigint,
  COALESCE(SUM(node_count) FILTER (WHERE enabled = true), 0)::bigint,
  COALESCE(SUM(node_ready_count) FILTER (WHERE enabled = true), 0)::bigint,
  COALESCE(SUM(pod_count) FILTER (WHERE enabled = true), 0)::bigint,
  COALESCE(SUM(cpu_capacity_milli) FILTER (WHERE enabled = true), 0)::bigint,
  COALESCE(SUM(cpu_allocatable_milli) FILTER (WHERE enabled = true), 0)::bigint,
  COALESCE(SUM(cpu_requested_milli) FILTER (WHERE enabled = true), 0)::bigint,
  COALESCE(SUM(memory_capacity_bytes) FILTER (WHERE enabled = true), 0)::bigint,
  COALESCE(SUM(memory_allocatable_bytes) FILTER (WHERE enabled = true), 0)::bigint,
  COALESCE(SUM(memory_requested_bytes) FILTER (WHERE enabled = true), 0)::bigint
FROM clusters
` + summaryCond
	if err := r.pool.QueryRow(ctx, summarySQL, summaryArgs...).Scan(
		&result.Summary.TotalClusters,
		&result.Summary.ReadyClusters,
		&result.Summary.AbnormalClusters,
		&result.Summary.DisabledClusters,
		&result.Summary.TotalNodes,
		&result.Summary.ReadyNodes,
		&result.Summary.TotalPods,
		&result.Summary.CPUCapacityMilli,
		&result.Summary.CPUAllocatableMilli,
		&result.Summary.CPURequestedMilli,
		&result.Summary.MemoryCapacityBytes,
		&result.Summary.MemoryAllocBytes,
		&result.Summary.MemoryRequestedBytes,
	); err != nil {
		return result, err
	}

	// 2. 构建筛选条件
	conditions := []string{"deleted_at IS NULL"}
	var args []any
	if q.FilterAllowedIDs {
		args = append(args, q.AllowedClusterIDs)
		conditions = append(conditions, fmt.Sprintf("id = ANY($%d::text[]::uuid[])", len(args)))
	}

	if env := strings.TrimSpace(q.Environment); env != "" {
		args = append(args, env)
		conditions = append(conditions, fmt.Sprintf("environment = $%d", len(args)))
	}
	if status := strings.TrimSpace(q.Status); status != "" {
		if status == "disabled" {
			conditions = append(conditions, "(enabled = false OR status = 'disabled')")
		} else {
			args = append(args, status)
			conditions = append(conditions, fmt.Sprintf("(enabled = true AND status = $%d)", len(args)))
		}
	}
	if search := strings.TrimSpace(q.Search); search != "" {
		args = append(args, "%"+search+"%")
		idx := len(args)
		conditions = append(conditions, fmt.Sprintf("(name ILIKE $%d OR code ILIKE $%d OR api_server_url ILIKE $%d OR region ILIKE $%d)", idx, idx, idx, idx))
	}

	whereClause := "WHERE " + strings.Join(conditions, " AND ")
	if err := r.pool.QueryRow(ctx, "SELECT COUNT(*)::bigint FROM clusters "+whereClause, args...).Scan(&result.Total); err != nil {
		return result, err
	}

	args = append(args, pageSize, (page-1)*pageSize)
	querySQL := fmt.Sprintf(
		"SELECT %s FROM clusters %s ORDER BY created_at DESC, id DESC LIMIT $%d OFFSET $%d",
		clusterSelectColumns, whereClause, len(args)-1, len(args),
	)
	rows, err := r.pool.Query(ctx, querySQL, args...)
	if err != nil {
		return result, err
	}
	defer rows.Close()

	for rows.Next() {
		item, scanErr := scanCluster(rows)
		if scanErr != nil {
			return result, scanErr
		}
		result.Items = append(result.Items, item)
	}
	return result, rows.Err()
}

// ListEnabled 返回所有启用且未删除的集群（含加密凭证，供后台巡检协程使用）。
func (r *ClusterRepository) ListEnabled(ctx context.Context) ([]model.Cluster, error) {
	rows, err := r.pool.Query(ctx,
		"SELECT "+clusterSelectColumns+" FROM clusters WHERE enabled = true AND deleted_at IS NULL ORDER BY created_at ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []model.Cluster
	for rows.Next() {
		c, scanErr := scanCluster(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, c)
	}
	return items, rows.Err()
}

// Create 插入新集群并记录审计日志。
func (r *ClusterRepository) Create(ctx context.Context, c model.Cluster, auditDetails map[string]any) (model.Cluster, error) {
	labelsBytes, err := json.Marshal(nonNilLabels(c.Labels))
	if err != nil {
		return model.Cluster{}, err
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return model.Cluster{}, err
	}
	defer rollbackRBAC(tx)

	var createdBy any
	if c.CreatedBy != nil && strings.TrimSpace(*c.CreatedBy) != "" {
		createdBy = *c.CreatedBy
	}

	const insertSQL = `
INSERT INTO clusters (
  code, name, description, environment, region, labels,
  connection_mode, api_server_url, kubeconfig_encrypted, proxy_url, insecure_skip_tls_verify,
  cluster_uid, enabled, status, status_message,
  kubernetes_version, node_count, node_ready_count, namespace_count, pod_count,
  cpu_capacity_milli, cpu_allocatable_milli, cpu_requested_milli,
  memory_capacity_bytes, memory_allocatable_bytes, memory_requested_bytes,
  api_latency_ms, last_synced_at, created_by
) VALUES (
  $1, $2, $3, $4, $5, $6,
  $7, $8, $9, $10, $11,
  $12, $13, $14, $15,
  $16, $17, $18, $19, $20,
  $21, $22, $23,
  $24, $25, $26,
  $27, $28, $29::uuid
)
RETURNING ` + clusterSelectColumns

	created, err := scanCluster(tx.QueryRow(ctx, insertSQL,
		c.Code, c.Name, c.Description, c.Environment, c.Region, labelsBytes,
		c.ConnectionMode, c.APIServerURL, c.KubeconfigEncrypted, c.ProxyURL, c.InsecureSkipTLSVerify,
		c.ClusterUID, c.Enabled, c.Status, c.StatusMessage,
		c.KubernetesVersion, c.NodeCount, c.NodeReadyCount, c.NamespaceCount, c.PodCount,
		c.CPUCapacityMilli, c.CPUAllocatableMilli, c.CPURequestedMilli,
		c.MemoryCapacityBytes, c.MemoryAllocatableBytes, c.MemoryRequestedBytes,
		c.APILatencyMs, c.LastSyncedAt, createdBy,
	))
	if err != nil {
		return model.Cluster{}, err
	}

	if err := insertAuditTx(ctx, tx, "clusters.create", created.ID, auditDetails); err != nil {
		return model.Cluster{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return model.Cluster{}, mapClusterErr(err)
	}
	return created, nil
}

// UpdateMetadata 使用乐观锁更新集群基础信息或启停状态。
func (r *ClusterRepository) UpdateMetadata(ctx context.Context, updated model.Cluster, expectedVersion int64, auditDetails map[string]any) (model.Cluster, error) {
	labelsBytes, err := json.Marshal(nonNilLabels(updated.Labels))
	if err != nil {
		return model.Cluster{}, err
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return model.Cluster{}, err
	}
	defer rollbackRBAC(tx)

	const updateSQL = `
UPDATE clusters
SET
  name = $1,
  description = $2,
  environment = $3,
  region = $4,
  labels = $5,
  proxy_url = $6,
  insecure_skip_tls_verify = $7,
  enabled = $8,
  status = $9,
  status_message = $10,
  version = version + 1,
  updated_at = now()
WHERE id = $11::uuid AND version = $12 AND deleted_at IS NULL
RETURNING ` + clusterSelectColumns

	saved, err := scanCluster(tx.QueryRow(ctx, updateSQL,
		updated.Name, updated.Description, updated.Environment, updated.Region, labelsBytes,
		updated.ProxyURL, updated.InsecureSkipTLSVerify, updated.Enabled, updated.Status, updated.StatusMessage,
		updated.ID, expectedVersion,
	))
	if errors.Is(err, ErrClusterNotFound) {
		return model.Cluster{}, r.resolveMissingOrVersionConflict(ctx, updated.ID)
	}
	if err != nil {
		return model.Cluster{}, err
	}

	if err := insertAuditTx(ctx, tx, "clusters.update", saved.ID, auditDetails); err != nil {
		return model.Cluster{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return model.Cluster{}, mapClusterErr(err)
	}
	return saved, nil
}

// UpdateCredential 使用乐观锁更新集群直连凭证与最新巡检快照。
func (r *ClusterRepository) UpdateCredential(ctx context.Context, updated model.Cluster, expectedVersion int64, auditDetails map[string]any) (model.Cluster, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return model.Cluster{}, err
	}
	defer rollbackRBAC(tx)

	const sqlText = `
UPDATE clusters
SET
  api_server_url = $1,
  kubeconfig_encrypted = $2,
  proxy_url = $3,
  insecure_skip_tls_verify = $4,
  cluster_uid = $5,
  status = $6,
  status_message = $7,
  kubernetes_version = $8,
  node_count = $9,
  node_ready_count = $10,
  namespace_count = $11,
  pod_count = $12,
  cpu_capacity_milli = $13,
  cpu_allocatable_milli = $14,
  cpu_requested_milli = $15,
  memory_capacity_bytes = $16,
  memory_allocatable_bytes = $17,
  memory_requested_bytes = $18,
  api_latency_ms = $19,
  last_synced_at = $20,
  version = version + 1,
  updated_at = now()
WHERE id = $21::uuid AND version = $22 AND deleted_at IS NULL
RETURNING ` + clusterSelectColumns

	saved, err := scanCluster(tx.QueryRow(ctx, sqlText,
		updated.APIServerURL, updated.KubeconfigEncrypted, updated.ProxyURL, updated.InsecureSkipTLSVerify, updated.ClusterUID,
		updated.Status, updated.StatusMessage, updated.KubernetesVersion,
		updated.NodeCount, updated.NodeReadyCount, updated.NamespaceCount, updated.PodCount,
		updated.CPUCapacityMilli, updated.CPUAllocatableMilli, updated.CPURequestedMilli,
		updated.MemoryCapacityBytes, updated.MemoryAllocatableBytes, updated.MemoryRequestedBytes,
		updated.APILatencyMs, updated.LastSyncedAt,
		updated.ID, expectedVersion,
	))
	if errors.Is(err, ErrClusterNotFound) {
		return model.Cluster{}, r.resolveMissingOrVersionConflict(ctx, updated.ID)
	}
	if err != nil {
		return model.Cluster{}, err
	}

	if err := insertAuditTx(ctx, tx, "clusters.credential.update", saved.ID, auditDetails); err != nil {
		return model.Cluster{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return model.Cluster{}, mapClusterErr(err)
	}
	return saved, nil
}

// UpdateSnapshot 更新集群健康与容量水位快照，不递增业务乐观锁 version。
func (r *ClusterRepository) UpdateSnapshot(ctx context.Context, snap model.Cluster) (model.Cluster, error) {
	const sqlText = `
UPDATE clusters
SET
  status = $1,
  status_message = $2,
  cluster_uid = CASE WHEN $3 <> '' THEN $3 ELSE cluster_uid END,
  kubernetes_version = CASE WHEN $4 <> '' THEN $4 ELSE kubernetes_version END,
  node_count = $5,
  node_ready_count = $6,
  namespace_count = $7,
  pod_count = $8,
  cpu_capacity_milli = $9,
  cpu_allocatable_milli = $10,
  cpu_requested_milli = $11,
  memory_capacity_bytes = $12,
  memory_allocatable_bytes = $13,
  memory_requested_bytes = $14,
  api_latency_ms = $15,
  last_synced_at = $16,
  updated_at = now()
WHERE id = $17::uuid AND deleted_at IS NULL
RETURNING ` + clusterSelectColumns

	now := time.Now()
	syncedAt := snap.LastSyncedAt
	if syncedAt == nil {
		syncedAt = &now
	}
	return scanCluster(r.pool.QueryRow(ctx, sqlText,
		snap.Status, snap.StatusMessage, snap.ClusterUID, snap.KubernetesVersion,
		snap.NodeCount, snap.NodeReadyCount, snap.NamespaceCount, snap.PodCount,
		snap.CPUCapacityMilli, snap.CPUAllocatableMilli, snap.CPURequestedMilli,
		snap.MemoryCapacityBytes, snap.MemoryAllocatableBytes, snap.MemoryRequestedBytes,
		snap.APILatencyMs, syncedAt, snap.ID,
	))
}

// SoftDelete 软删除集群记录并写入审计。
func (r *ClusterRepository) SoftDelete(ctx context.Context, id string, expectedVersion int64, auditDetails map[string]any) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer rollbackRBAC(tx)

	tag, err := tx.Exec(ctx,
		"UPDATE clusters SET deleted_at = now(), updated_at = now(), version = version + 1 WHERE id = $1::uuid AND version = $2 AND deleted_at IS NULL",
		id, expectedVersion,
	)
	if err != nil {
		return mapClusterErr(err)
	}
	if tag.RowsAffected() == 0 {
		return r.resolveMissingOrVersionConflict(ctx, id)
	}
	// 软删除集群时同步清理残留的加密节点 SSH 凭证（不删 rbac_role_cluster_scopes 以保持受限角色的 fail-closed 语义）
	if _, err := tx.Exec(ctx, "DELETE FROM cluster_node_ssh_profiles WHERE cluster_id = $1::uuid", id); err != nil {
		return mapClusterErr(err)
	}
	if err := insertAuditTx(ctx, tx, "clusters.delete", id, auditDetails); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RecordAudit 单独记录一条平台审计日志（用于原生命名空间等直接落 K8s 的操作）。
func (r *ClusterRepository) RecordAudit(ctx context.Context, action string, targetID string, details map[string]any) error {
	if r == nil || r.pool == nil {
		return nil
	}
	return insertAuditExec(ctx, r.pool, action, targetID, details)
}

func (r *ClusterRepository) resolveMissingOrVersionConflict(ctx context.Context, id string) error {
	var exists bool
	if err := r.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM clusters WHERE id = $1::uuid AND deleted_at IS NULL)", id).Scan(&exists); err == nil && exists {
		return ErrClusterConflict
	}
	return ErrClusterNotFound
}

func insertAuditTx(ctx context.Context, tx pgx.Tx, action string, targetID string, details map[string]any) error {
	return insertAuditExec(ctx, tx, action, targetID, details)
}

func insertAuditExec(ctx context.Context, db rbacDB, action string, targetID string, details map[string]any) error {
	var actorID any
	if u, ok := model.UserFromContext(ctx); ok && strings.TrimSpace(u.UserID) != "" {
		actorID = u.UserID
		if details == nil {
			details = make(map[string]any)
		}
		if _, has := details["actor_snapshot"]; !has {
			details["actor_snapshot"] = map[string]any{
				"id":       u.UserID,
				"username": u.Username,
			}
		}
	}
	if details == nil {
		details = make(map[string]any)
	}
	executionSource := model.ExecutionSourceFromContext(ctx)
	if aiMeta, ok := model.AIContextFromContext(ctx); ok && aiMeta.Source != "" && aiMeta.Source != model.ExecutionSourceHuman {
		details["ai"] = aiMeta
	}
	rawDetails, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx,
		"INSERT INTO rbac_audit_logs (actor_id, action, target_id, execution_source, request_id, details) VALUES ($1::uuid, $2, $3, $4, $5, $6::jsonb)",
		actorID, action, targetID, executionSource, model.RequestIDFromContext(ctx), string(rawDetails),
	)
	return err
}

func nonNilLabels(in map[string]string) map[string]string {
	if in == nil {
		return map[string]string{}
	}
	return in
}
