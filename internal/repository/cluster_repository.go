package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"aero-kube/internal/database"
	"aero-kube/internal/model"

	"github.com/google/uuid"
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
	// ErrNodeSSHProfileNotFound 表示该节点尚未保存 SSH 连接配置。
	ErrNodeSSHProfileNotFound = errors.New("node ssh profile not found")
)

const (
	clusterSelectColumns = `id, code, name, description, environment, region, labels,
		connection_mode, api_server_url, kubeconfig_encrypted, proxy_url, insecure_skip_tls_verify,
		cluster_uid, enabled, status, status_message, kubernetes_version, node_count, node_ready_count, namespace_count, pod_count,
		cpu_capacity_milli, cpu_allocatable_milli, cpu_requested_milli, memory_capacity_bytes, memory_allocatable_bytes, memory_requested_bytes,
		api_latency_ms, last_synced_at, created_by, version, created_at, updated_at`
	roleScopeSelectCols = `s.id, s.role_id, s.cluster_id, COALESCE(c.code, ''), COALESCE(c.name, ''), s.namespace, s.access_level, s.created_at, s.updated_at`
)

// ClusterRepository 提供集群元数据、数据权限、节点 SSH 配置与巡检快照的数据持久化能力。
type ClusterRepository struct{ pool *database.DB }

// NewClusterRepository 创建集群仓储实例。
func NewClusterRepository(pool *database.DB) *ClusterRepository {
	return &ClusterRepository{pool: pool}
}

// SupportsScopedList 表明 ClusterRepository 支持在 SQL 层直接下推数据范围过滤与统计分页。
func (*ClusterRepository) SupportsScopedList() bool { return true }

func scanCluster(row database.Row) (model.Cluster, error) {
	var (
		c         model.Cluster
		labelsRaw json.RawMessage
	)
	if err := row.Scan(
		&c.ID, &c.Code, &c.Name, &c.Description, &c.Environment, &c.Region, database.ScanRawJSON(&labelsRaw),
		&c.ConnectionMode, &c.APIServerURL, &c.KubeconfigEncrypted, &c.ProxyURL, &c.InsecureSkipTLSVerify,
		&c.ClusterUID, &c.Enabled, &c.Status, &c.StatusMessage,
		&c.KubernetesVersion, &c.NodeCount, &c.NodeReadyCount, &c.NamespaceCount, &c.PodCount,
		&c.CPUCapacityMilli, &c.CPUAllocatableMilli, &c.CPURequestedMilli,
		&c.MemoryCapacityBytes, &c.MemoryAllocatableBytes, &c.MemoryRequestedBytes,
		&c.APILatencyMs, database.ScanNullTime(&c.LastSyncedAt), &c.CreatedBy, &c.Version,
		database.ScanTime(&c.CreatedAt), database.ScanTime(&c.UpdatedAt),
	); err != nil {
		return model.Cluster{}, mapClusterErr(err)
	}
	c.Labels = make(map[string]string)
	if len(labelsRaw) > 0 {
		_ = json.Unmarshal(labelsRaw, &c.Labels)
	}
	return c, nil
}

func scanRoleClusterScope(row database.Row) (model.RoleClusterScope, error) {
	var s model.RoleClusterScope
	return s, row.Scan(&s.ID, &s.RoleID, &s.ClusterID, &s.ClusterCode, &s.ClusterName, &s.Namespace, &s.AccessLevel,
		database.ScanTime(&s.CreatedAt), database.ScanTime(&s.UpdatedAt))
}

func mapClusterErr(err error) error {
	if err == nil {
		return nil
	}
	if database.IsNotFound(err) {
		return ErrClusterNotFound
	}
	if database.IsUniqueViolation(err) || database.IsForeignKeyViolation(err) {
		return ErrClusterConflict
	}
	if database.IsCheckViolation(err) {
		return fmt.Errorf("%w: %s", ErrClusterInvalid, err.Error())
	}
	return err
}

// GetByID 根据 UUID 查询活跃集群。
func (r *ClusterRepository) GetByID(ctx context.Context, id string) (model.Cluster, error) {
	return scanCluster(r.pool.QueryRowContext(ctx, "SELECT "+clusterSelectColumns+" FROM clusters WHERE id = $1 AND deleted_at IS NULL", id))
}

// GetByUID 根据 kube-system UID 查询已纳管的活跃集群。
func (r *ClusterRepository) GetByUID(ctx context.Context, clusterUID string) (model.Cluster, error) {
	if strings.TrimSpace(clusterUID) == "" {
		return model.Cluster{}, ErrClusterNotFound
	}
	return scanCluster(r.pool.QueryRowContext(ctx, "SELECT "+clusterSelectColumns+" FROM clusters WHERE cluster_uid = $1 AND deleted_at IS NULL", clusterUID))
}

// List 分页查询集群列表并同时返回全局（或受限作用域内）汇总统计。
func (r *ClusterRepository) List(ctx context.Context, q model.ClusterQuery) (model.ClusterListResult, error) {
	page, pageSize := clampPage(q.Page, q.PageSize)
	result := model.ClusterListResult{Page: page, PageSize: pageSize, Items: []model.Cluster{}}
	if q.FilterAllowedIDs && len(q.AllowedClusterIDs) == 0 {
		return result, nil
	}
	summaryCond, summaryArgs := "WHERE deleted_at IS NULL", []any(nil)
	if q.FilterAllowedIDs {
		summaryCond += " AND id IN (" + inPlaceholders(1, len(q.AllowedClusterIDs)) + ")"
		summaryArgs = stringArgs(q.AllowedClusterIDs)
	}
	if err := r.pool.QueryRowContext(ctx, `SELECT
		COUNT(*), COUNT(*) FILTER (WHERE enabled AND status='ready'),
		COUNT(*) FILTER (WHERE enabled AND status IN ('degraded','unreachable','unknown')),
		COUNT(*) FILTER (WHERE NOT enabled OR status='disabled'),
		COALESCE(SUM(node_count) FILTER (WHERE enabled),0), COALESCE(SUM(node_ready_count) FILTER (WHERE enabled),0),
		COALESCE(SUM(pod_count) FILTER (WHERE enabled),0), COALESCE(SUM(cpu_capacity_milli) FILTER (WHERE enabled),0),
		COALESCE(SUM(cpu_allocatable_milli) FILTER (WHERE enabled),0), COALESCE(SUM(cpu_requested_milli) FILTER (WHERE enabled),0),
		COALESCE(SUM(memory_capacity_bytes) FILTER (WHERE enabled),0), COALESCE(SUM(memory_allocatable_bytes) FILTER (WHERE enabled),0),
		COALESCE(SUM(memory_requested_bytes) FILTER (WHERE enabled),0) FROM clusters `+summaryCond, summaryArgs...).Scan(
		&result.Summary.TotalClusters, &result.Summary.ReadyClusters, &result.Summary.AbnormalClusters, &result.Summary.DisabledClusters,
		&result.Summary.TotalNodes, &result.Summary.ReadyNodes, &result.Summary.TotalPods,
		&result.Summary.CPUCapacityMilli, &result.Summary.CPUAllocatableMilli, &result.Summary.CPURequestedMilli,
		&result.Summary.MemoryCapacityBytes, &result.Summary.MemoryAllocBytes, &result.Summary.MemoryRequestedBytes,
	); err != nil {
		return result, err
	}
	conds := []string{"deleted_at IS NULL"}
	var args []any
	addArg := func(v any) int { args = append(args, v); return len(args) }
	if q.FilterAllowedIDs {
		start := len(args) + 1
		for _, id := range q.AllowedClusterIDs {
			args = append(args, id)
		}
		conds = append(conds, "id IN ("+inPlaceholders(start, len(q.AllowedClusterIDs))+")")
	}
	if env := strings.TrimSpace(q.Environment); env != "" {
		conds = append(conds, fmt.Sprintf("environment = $%d", addArg(env)))
	}
	if st := strings.TrimSpace(q.Status); st != "" {
		if st == "disabled" {
			conds = append(conds, "(enabled = false OR status = 'disabled')")
		} else {
			conds = append(conds, fmt.Sprintf("(enabled = true AND status = $%d)", addArg(st)))
		}
	}
	if search := strings.TrimSpace(q.Search); search != "" {
		i := addArg("%" + strings.ToLower(search) + "%")
		conds = append(conds, fmt.Sprintf("(LOWER(name) LIKE $%d OR LOWER(code) LIKE $%d OR LOWER(api_server_url) LIKE $%d OR LOWER(region) LIKE $%d)", i, i, i, i))
	}
	orderBy := clusterOrderBy(q.SortBy, q.SortOrder)
	p, err := queryPage(ctx, r.pool, clusterSelectColumns, " FROM clusters WHERE "+strings.Join(conds, " AND "), orderBy, page, pageSize, scanCluster, args...)
	result.Items, result.Total = p.Items, p.Total
	return result, err
}

func clusterOrderBy(sortBy, sortOrder string) string {
	dir := "ASC"
	if strings.EqualFold(strings.TrimSpace(sortOrder), "desc") {
		dir = "DESC"
	}
	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case "name":
		return "name " + dir + ", id DESC"
	case "code":
		return "code " + dir + ", id DESC"
	case "environment":
		return "environment " + dir + ", id DESC"
	case "status":
		return "(CASE WHEN NOT enabled THEN 'disabled' ELSE status END) " + dir + ", id DESC"
	case "kubernetes_version":
		return "kubernetes_version " + dir + ", id DESC"
	case "node_count":
		return "node_count " + dir + ", id DESC"
	case "pod_count":
		return "pod_count " + dir + ", id DESC"
	case "last_synced_at":
		return "last_synced_at " + dir + " NULLS LAST, id DESC"
	case "created_at":
		return "created_at " + dir + ", id DESC"
	default:
		return "created_at DESC, id DESC"
	}
}

// ListEnabled 返回所有启用且未删除的集群（含加密凭证，供后台巡检协程使用）。
func (r *ClusterRepository) ListEnabled(ctx context.Context) ([]model.Cluster, error) {
	return queryRows(ctx, r.pool, "SELECT "+clusterSelectColumns+" FROM clusters WHERE enabled = true AND deleted_at IS NULL ORDER BY created_at ASC", scanCluster)
}

func (r *ClusterRepository) saveClusterWithAudit(ctx context.Context, action string, auditDetails map[string]any, run func(*database.Tx) (model.Cluster, error)) (model.Cluster, error) {
	out, err := withTx(ctx, r.pool, func(tx *database.Tx) (model.Cluster, error) {
		saved, err := run(tx)
		if err != nil {
			return model.Cluster{}, err
		}
		return saved, insertAuditExec(ctx, tx, action, saved.ID, auditDetails)
	})
	return out, mapClusterErr(err)
}

// Create 插入新集群并记录审计日志。
func (r *ClusterRepository) Create(ctx context.Context, c model.Cluster, auditDetails map[string]any) (model.Cluster, error) {
	labelsBytes, err := json.Marshal(nonNilLabels(c.Labels))
	if err != nil {
		return model.Cluster{}, err
	}
	var createdBy any
	if c.CreatedBy != nil && strings.TrimSpace(*c.CreatedBy) != "" {
		createdBy = *c.CreatedBy
	}
	id := c.ID
	if strings.TrimSpace(id) == "" {
		id = uuid.NewString()
	}
	return r.saveClusterWithAudit(ctx, "clusters.create", auditDetails, func(tx *database.Tx) (model.Cluster, error) {
		now := dbTime(tx, time.Now().UTC())
		return scanCluster(tx.QueryRowContext(ctx, `INSERT INTO clusters (
			id, code, name, description, environment, region, labels, connection_mode, api_server_url, kubeconfig_encrypted, proxy_url, insecure_skip_tls_verify,
			cluster_uid, enabled, status, status_message, kubernetes_version, node_count, node_ready_count, namespace_count, pod_count,
			cpu_capacity_milli, cpu_allocatable_milli, cpu_requested_milli, memory_capacity_bytes, memory_allocatable_bytes, memory_requested_bytes,
			api_latency_ms, last_synced_at, created_by, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32) RETURNING `+clusterSelectColumns,
			id, c.Code, c.Name, c.Description, c.Environment, c.Region, string(labelsBytes), c.ConnectionMode, c.APIServerURL, c.KubeconfigEncrypted, c.ProxyURL, c.InsecureSkipTLSVerify,
			c.ClusterUID, c.Enabled, c.Status, c.StatusMessage, c.KubernetesVersion, c.NodeCount, c.NodeReadyCount, c.NamespaceCount, c.PodCount,
			c.CPUCapacityMilli, c.CPUAllocatableMilli, c.CPURequestedMilli, c.MemoryCapacityBytes, c.MemoryAllocatableBytes, c.MemoryRequestedBytes,
			c.APILatencyMs, dbNullTime(tx, c.LastSyncedAt), createdBy, now, now))
	})
}

// UpdateMetadata 使用乐观锁更新集群基础信息或启停状态。
func (r *ClusterRepository) UpdateMetadata(ctx context.Context, u model.Cluster, expectedVersion int64, auditDetails map[string]any) (model.Cluster, error) {
	labelsBytes, err := json.Marshal(nonNilLabels(u.Labels))
	if err != nil {
		return model.Cluster{}, err
	}
	return r.saveClusterWithAudit(ctx, "clusters.update", auditDetails, func(tx *database.Tx) (model.Cluster, error) {
		now := dbTime(tx, time.Now().UTC())
		saved, err := scanCluster(tx.QueryRowContext(ctx, `UPDATE clusters SET name=$1, description=$2, environment=$3, region=$4, labels=$5,
			proxy_url=$6, insecure_skip_tls_verify=$7, enabled=$8, status=$9, status_message=$10, version=version+1, updated_at=$13
			WHERE id=$11 AND version=$12 AND deleted_at IS NULL RETURNING `+clusterSelectColumns,
			u.Name, u.Description, u.Environment, u.Region, string(labelsBytes), u.ProxyURL, u.InsecureSkipTLSVerify, u.Enabled, u.Status, u.StatusMessage, u.ID, expectedVersion, now))
		if errors.Is(err, ErrClusterNotFound) {
			return model.Cluster{}, resolveMissingOrVersionConflict(ctx, tx, u.ID)
		}
		return saved, err
	})
}

// UpdateCredential 使用乐观锁更新集群直连凭证与最新巡检快照。
func (r *ClusterRepository) UpdateCredential(ctx context.Context, u model.Cluster, expectedVersion int64, auditDetails map[string]any) (model.Cluster, error) {
	return r.saveClusterWithAudit(ctx, "clusters.credential.update", auditDetails, func(tx *database.Tx) (model.Cluster, error) {
		now := dbTime(tx, time.Now().UTC())
		saved, err := scanCluster(tx.QueryRowContext(ctx, `UPDATE clusters SET api_server_url=$1, kubeconfig_encrypted=$2, proxy_url=$3,
			insecure_skip_tls_verify=$4, cluster_uid=$5, status=$6, status_message=$7, kubernetes_version=$8, node_count=$9, node_ready_count=$10,
			namespace_count=$11, pod_count=$12, cpu_capacity_milli=$13, cpu_allocatable_milli=$14, cpu_requested_milli=$15,
			memory_capacity_bytes=$16, memory_allocatable_bytes=$17, memory_requested_bytes=$18, api_latency_ms=$19, last_synced_at=$20,
			version=version+1, updated_at=$23 WHERE id=$21 AND version=$22 AND deleted_at IS NULL RETURNING `+clusterSelectColumns,
			u.APIServerURL, u.KubeconfigEncrypted, u.ProxyURL, u.InsecureSkipTLSVerify, u.ClusterUID, u.Status, u.StatusMessage, u.KubernetesVersion,
			u.NodeCount, u.NodeReadyCount, u.NamespaceCount, u.PodCount, u.CPUCapacityMilli, u.CPUAllocatableMilli, u.CPURequestedMilli,
			u.MemoryCapacityBytes, u.MemoryAllocatableBytes, u.MemoryRequestedBytes, u.APILatencyMs, dbNullTime(tx, u.LastSyncedAt), u.ID, expectedVersion, now))
		if errors.Is(err, ErrClusterNotFound) {
			return model.Cluster{}, resolveMissingOrVersionConflict(ctx, tx, u.ID)
		}
		return saved, err
	})
}

// UpdateSnapshot 更新集群健康与容量水位快照，不递增业务乐观锁 version。
func (r *ClusterRepository) UpdateSnapshot(ctx context.Context, s model.Cluster) (model.Cluster, error) {
	now := time.Now().UTC()
	syncedAt := s.LastSyncedAt
	if syncedAt == nil {
		syncedAt = &now
	}
	return scanCluster(r.pool.QueryRowContext(ctx, `UPDATE clusters SET status=$1, status_message=$2,
		cluster_uid=CASE WHEN $3<>'' THEN $3 ELSE cluster_uid END, kubernetes_version=CASE WHEN $4<>'' THEN $4 ELSE kubernetes_version END,
		node_count=$5, node_ready_count=$6, namespace_count=$7, pod_count=$8, cpu_capacity_milli=$9, cpu_allocatable_milli=$10, cpu_requested_milli=$11,
		memory_capacity_bytes=$12, memory_allocatable_bytes=$13, memory_requested_bytes=$14, api_latency_ms=$15, last_synced_at=$16, updated_at=$18
		WHERE id=$17 AND deleted_at IS NULL RETURNING `+clusterSelectColumns,
		s.Status, s.StatusMessage, s.ClusterUID, s.KubernetesVersion, s.NodeCount, s.NodeReadyCount, s.NamespaceCount, s.PodCount,
		s.CPUCapacityMilli, s.CPUAllocatableMilli, s.CPURequestedMilli, s.MemoryCapacityBytes, s.MemoryAllocatableBytes, s.MemoryRequestedBytes,
		s.APILatencyMs, dbNullTime(r.pool, syncedAt), s.ID, dbTime(r.pool, now)))
}

// SoftDelete 软删除集群记录并写入审计。
func (r *ClusterRepository) SoftDelete(ctx context.Context, id string, expectedVersion int64, auditDetails map[string]any) error {
	_, err := withTx(ctx, r.pool, func(tx *database.Tx) (struct{}, error) {
		now := dbTime(tx, time.Now().UTC())
		changed, err := execChanged(ctx, tx, "UPDATE clusters SET deleted_at=$3, updated_at=$3, version=version+1 WHERE id=$1 AND version=$2 AND deleted_at IS NULL", id, expectedVersion, now)
		if err != nil {
			return struct{}{}, mapClusterErr(err)
		}
		if !changed {
			return struct{}{}, resolveMissingOrVersionConflict(ctx, tx, id)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM cluster_node_ssh_profiles WHERE cluster_id = $1", id); err != nil {
			return struct{}{}, mapClusterErr(err)
		}
		return struct{}{}, insertAuditExec(ctx, tx, "clusters.delete", id, auditDetails)
	})
	return err
}

// RecordAudit 单独记录一条平台审计日志（用于原生命名空间等直接落 K8s 的操作）。
func (r *ClusterRepository) RecordAudit(ctx context.Context, action, targetID string, details map[string]any) error {
	if r == nil || r.pool == nil {
		return nil
	}
	return insertAuditExec(ctx, r.pool, action, targetID, details)
}

func resolveMissingOrVersionConflict(ctx context.Context, q database.Querier, id string) error {
	var exists bool
	if err := q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM clusters WHERE id = $1 AND deleted_at IS NULL)", id).Scan(&exists); err == nil && exists {
		return ErrClusterConflict
	}
	return ErrClusterNotFound
}

func insertAuditExec(ctx context.Context, db database.Querier, action, targetID string, details map[string]any) error {
	if details == nil {
		details = make(map[string]any)
	}
	var actorID any
	if u, ok := model.UserFromContext(ctx); ok && strings.TrimSpace(u.UserID) != "" {
		actorID = u.UserID
		if _, has := details["actor_snapshot"]; !has {
			details["actor_snapshot"] = map[string]any{"id": u.UserID, "username": u.Username}
		}
	}
	if aiMeta, ok := model.AIContextFromContext(ctx); ok && aiMeta.Source != "" && aiMeta.Source != model.ExecutionSourceHuman {
		details["ai"] = aiMeta
	}
	rawDetails, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx,
		"INSERT INTO rbac_audit_logs (actor_id, action, target_id, execution_source, request_id, details, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7)",
		actorID, action, targetID, model.ExecutionSourceFromContext(ctx), model.RequestIDFromContext(ctx), string(rawDetails), dbTime(db, time.Now().UTC()))
	return err
}

func nonNilLabels(in map[string]string) map[string]string {
	if in == nil {
		return map[string]string{}
	}
	return in
}

// ---- Cluster Scopes ----

// ListRoleClusterScopes 查询指定角色已配置的集群与命名空间数据权限列表。
func (r *ClusterRepository) ListRoleClusterScopes(ctx context.Context, roleID string) ([]model.RoleClusterScope, error) {
	if r == nil || r.pool == nil {
		return nil, errNilPool
	}
	return queryRows(ctx, r.pool, "SELECT "+roleScopeSelectCols+" FROM rbac_role_cluster_scopes s JOIN clusters c ON c.id=s.cluster_id AND c.deleted_at IS NULL WHERE s.role_id=$1 ORDER BY c.code ASC, s.namespace ASC", scanRoleClusterScope, roleID)
}

// ReplaceRoleClusterScopes 在同一事务中替换指定角色的全部数据权限规则并记录审计日志。
func (r *ClusterRepository) ReplaceRoleClusterScopes(ctx context.Context, roleID string, rules []model.RoleClusterScopeRuleInput, auditDetails map[string]any) ([]model.RoleClusterScope, error) {
	if r == nil || r.pool == nil {
		return nil, errNilPool
	}
	if _, err := withTx(ctx, r.pool, func(tx *database.Tx) (struct{}, error) {
		var (
			roleCode  string
			isBuiltin bool
		)
		if err := tx.QueryRowContext(ctx, `SELECT code, builtin FROM rbac_roles WHERE id = $1`, roleID).Scan(&roleCode, &isBuiltin); err != nil {
			if database.IsNotFound(err) {
				return struct{}{}, ErrRoleNotFound
			}
			return struct{}{}, err
		}
		if roleCode == "superadmin" && len(rules) > 0 {
			return struct{}{}, errors.New("superadmin 角色默认拥有全集群读写权限，不支持配置受限数据范围")
		}
		if actor, hasActor := model.UserFromContext(ctx); isBuiltin && hasActor && strings.TrimSpace(actor.UserID) != "" && actor.Role != "superadmin" {
			var isActorAdmin bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM rbac_users u JOIN rbac_user_roles ur ON ur.user_id=u.id JOIN rbac_roles r ON r.id=ur.role_id WHERE u.id=$1 AND u.enabled AND u.deleted_at IS NULL AND r.enabled AND r.code='superadmin')`,
				strings.TrimSpace(actor.UserID)).Scan(&isActorAdmin); err != nil || !isActorAdmin {
				return struct{}{}, errors.New("内置角色的数据权限仅允许超级管理员修改")
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM rbac_role_cluster_scopes WHERE role_id = $1`, roleID); err != nil {
			return struct{}{}, err
		}
		now := dbTime(tx, time.Now().UTC())
		for _, rule := range rules {
			if _, err := tx.ExecContext(ctx, `INSERT INTO rbac_role_cluster_scopes (id, role_id, cluster_id, namespace, access_level, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$6)
				ON CONFLICT (role_id, cluster_id, namespace) DO UPDATE SET
				access_level=CASE WHEN rbac_role_cluster_scopes.access_level='write' OR EXCLUDED.access_level='write' THEN 'write' ELSE 'read' END, updated_at=$6`,
				uuid.NewString(), roleID, rule.ClusterID, rule.Namespace, rule.AccessLevel, now); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, insertAuditExec(ctx, tx, "rbac.role.scopes.update", roleID, auditDetails)
	}); err != nil {
		return nil, err
	}
	return r.ListRoleClusterScopes(ctx, roleID)
}

// ListUserClusterScopes 查询指定用户通过已启用角色获得的数据权限集合，以及是否拥有不受限数据范围。
func (r *ClusterRepository) ListUserClusterScopes(ctx context.Context, userID string) (bool, []model.RoleClusterScope, error) {
	if r == nil || r.pool == nil {
		return false, nil, errNilPool
	}
	var isUnrestricted bool
	if err := r.pool.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM rbac_user_roles ur JOIN rbac_roles ro ON ro.id=ur.role_id AND ro.enabled
		WHERE ur.user_id=$1 AND (ro.code='superadmin' OR NOT EXISTS (SELECT 1 FROM rbac_role_cluster_scopes s WHERE s.role_id=ro.id)))`, userID).Scan(&isUnrestricted); err != nil {
		return false, nil, err
	}
	if isUnrestricted {
		return true, nil, nil
	}
	items, err := queryRows(ctx, r.pool, "SELECT "+roleScopeSelectCols+" FROM rbac_user_roles ur JOIN rbac_roles ro ON ro.id=ur.role_id AND ro.enabled JOIN rbac_role_cluster_scopes s ON s.role_id=ro.id JOIN clusters c ON c.id=s.cluster_id AND c.deleted_at IS NULL WHERE ur.user_id=$1", scanRoleClusterScope, userID)
	return false, items, err
}

// ---- Node SSH Profiles ----

// GetNodeSSHProfile 查询指定集群节点保存的加密 SSH 配置。
func (r *ClusterRepository) GetNodeSSHProfile(ctx context.Context, clusterID, nodeName string) (model.NodeSSHProfileRecord, error) {
	return queryOne(ctx, r.pool, `SELECT cluster_id, node_name, host, port, username, auth_type, secret_encrypted, passphrase_encrypted, host_key_fingerprint, updated_by, created_at, updated_at FROM cluster_node_ssh_profiles WHERE cluster_id=$1 AND node_name=$2`,
		func(row database.Row) (model.NodeSSHProfileRecord, error) {
			var rec model.NodeSSHProfileRecord
			return rec, row.Scan(&rec.ClusterID, &rec.NodeName, &rec.Host, &rec.Port, &rec.Username, &rec.AuthType, &rec.SecretEncrypted, &rec.PassphraseEncrypted, &rec.HostKeyFingerprint, &rec.UpdatedBy,
				database.ScanTime(&rec.CreatedAt), database.ScanTime(&rec.UpdatedAt))
		}, ErrNodeSSHProfileNotFound, clusterID, nodeName)
}

// UpsertNodeSSHProfile 保存或更新指定集群节点的加密 SSH 配置。
func (r *ClusterRepository) UpsertNodeSSHProfile(ctx context.Context, rec model.NodeSSHProfileRecord) error {
	var updatedBy any
	if user, ok := model.UserFromContext(ctx); ok && user.UserID != "" {
		updatedBy = user.UserID
	}
	now := dbTime(r.pool, time.Now().UTC())
	_, err := r.pool.ExecContext(ctx, `INSERT INTO cluster_node_ssh_profiles (cluster_id, node_name, host, port, username, auth_type, secret_encrypted, passphrase_encrypted, host_key_fingerprint, updated_by, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$11)
		ON CONFLICT (cluster_id, node_name) DO UPDATE SET host=EXCLUDED.host, port=EXCLUDED.port, username=EXCLUDED.username, auth_type=EXCLUDED.auth_type,
		secret_encrypted=EXCLUDED.secret_encrypted, passphrase_encrypted=EXCLUDED.passphrase_encrypted,
		host_key_fingerprint=CASE WHEN EXCLUDED.host_key_fingerprint<>'' THEN EXCLUDED.host_key_fingerprint ELSE cluster_node_ssh_profiles.host_key_fingerprint END,
		updated_by=EXCLUDED.updated_by, updated_at=$11`,
		rec.ClusterID, rec.NodeName, rec.Host, rec.Port, rec.Username, rec.AuthType, rec.SecretEncrypted, rec.PassphraseEncrypted, rec.HostKeyFingerprint, updatedBy, now)
	return err
}

// DeleteNodeSSHProfile 清除指定集群节点已保存的 SSH 配置与密文凭证。
func (r *ClusterRepository) DeleteNodeSSHProfile(ctx context.Context, clusterID, nodeName string) error {
	_, err := r.pool.ExecContext(ctx, `DELETE FROM cluster_node_ssh_profiles WHERE cluster_id = $1 AND node_name = $2`, clusterID, nodeName)
	return err
}
