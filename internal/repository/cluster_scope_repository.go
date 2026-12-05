package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"aero-kube/internal/model"

	"github.com/jackc/pgx/v5"
)

// ListRoleClusterScopes 查询指定角色已配置的集群与命名空间数据权限列表。
func (r *ClusterRepository) ListRoleClusterScopes(ctx context.Context, roleID string) ([]model.RoleClusterScope, error) {
	if r == nil || r.pool == nil {
		return nil, errors.New("cluster repository database pool is nil")
	}
	rows, err := r.pool.Query(ctx, `
		SELECT s.id::text, s.role_id::text, s.cluster_id::text,
		       COALESCE(c.code, ''), COALESCE(c.name, ''),
		       s.namespace, s.access_level, s.created_at, s.updated_at
		FROM rbac_role_cluster_scopes s
		JOIN clusters c ON c.id = s.cluster_id AND c.deleted_at IS NULL
		WHERE s.role_id = $1::uuid
		ORDER BY c.code ASC, s.namespace ASC
	`, roleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]model.RoleClusterScope, 0)
	for rows.Next() {
		var item model.RoleClusterScope
		if scanErr := rows.Scan(
			&item.ID, &item.RoleID, &item.ClusterID,
			&item.ClusterCode, &item.ClusterName,
			&item.Namespace, &item.AccessLevel, &item.CreatedAt, &item.UpdatedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ReplaceRoleClusterScopes 在同一事务中替换指定角色的全部数据权限规则并记录审计日志。
func (r *ClusterRepository) ReplaceRoleClusterScopes(
	ctx context.Context,
	roleID string,
	rules []model.RoleClusterScopeRuleInput,
	auditDetails map[string]any,
) ([]model.RoleClusterScope, error) {
	if r == nil || r.pool == nil {
		return nil, errors.New("cluster repository database pool is nil")
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 校验角色存在、禁止给 superadmin 绑定受限数据范围，且非超管禁止修改内置角色的数据范围
	var (
		roleCode  string
		isBuiltin bool
	)
	if err := tx.QueryRow(ctx, `SELECT code, is_builtin FROM rbac_roles WHERE id = $1::uuid`, roleID).Scan(&roleCode, &isBuiltin); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrRoleNotFound
		}
		return nil, err
	}
	if roleCode == "superadmin" && len(rules) > 0 {
		return nil, errors.New("superadmin 角色默认拥有全集群读写权限，不支持配置受限数据范围")
	}
	actorID, hasActor := model.UserFromContext(ctx)
	if isBuiltin && hasActor && strings.TrimSpace(actorID.UserID) != "" && actorID.Role != "superadmin" {
		// 若调用方上下文未携带 Role，直接在当前事务内依据最新数据库角色关系二次核验是否具备启用的 superadmin 角色
		var isActorAdmin bool
		if adminErr := tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1
				FROM rbac_users u
				JOIN rbac_user_roles ur ON ur.user_id = u.id
				JOIN rbac_roles r ON r.id = ur.role_id
				WHERE u.id = $1::uuid AND u.enabled AND u.deleted_at IS NULL
				  AND r.enabled AND r.code = 'superadmin'
			)
		`, strings.TrimSpace(actorID.UserID)).Scan(&isActorAdmin); adminErr != nil || !isActorAdmin {
			return nil, errors.New("内置角色的数据权限仅允许超级管理员修改")
		}
	}

	if _, err := tx.Exec(ctx, `DELETE FROM rbac_role_cluster_scopes WHERE role_id = $1::uuid`, roleID); err != nil {
		return nil, err
	}

	for _, rule := range rules {
		_, err := tx.Exec(ctx, `
			INSERT INTO rbac_role_cluster_scopes (role_id, cluster_id, namespace, access_level)
			VALUES ($1::uuid, $2::uuid, $3, $4)
			ON CONFLICT (role_id, cluster_id, namespace)
			DO UPDATE SET access_level = CASE
				WHEN rbac_role_cluster_scopes.access_level = 'write' OR EXCLUDED.access_level = 'write' THEN 'write'
				ELSE 'read'
			END, updated_at = now()
		`, roleID, rule.ClusterID, rule.Namespace, rule.AccessLevel)
		if err != nil {
			return nil, err
		}
	}

	executionSource := model.ExecutionSourceFromContext(ctx)
	if aiMeta, ok := model.AIContextFromContext(ctx); ok && aiMeta.Source != "" && aiMeta.Source != model.ExecutionSourceHuman {
		auditDetails["ai"] = aiMeta
	}
	detailsBytes, _ := json.Marshal(auditDetails)
	_, err = tx.Exec(ctx, `
		INSERT INTO rbac_audit_logs (actor_id, action, target_id, execution_source, request_id, details)
		VALUES (NULLIF($1, '')::uuid, $2, $3, $4, $5, $6::jsonb)
	`, strings.TrimSpace(actorID.UserID), "rbac.role.scopes.update", roleID, executionSource, model.RequestIDFromContext(ctx), string(detailsBytes))
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.ListRoleClusterScopes(ctx, roleID)
}

// ListUserClusterScopes 查询指定用户通过已启用角色获得的数据权限集合，以及是否拥有不受限数据范围。
// 语义：
//   - 若用户任一已启用角色为 superadmin，或该角色未配置任何 rbac_role_cluster_scopes 规则（含已软删集群的规则），则 unrestricted = true（多角色取并集）。
//   - 若用户所有已启用角色均配置了 scope 规则（即使所绑定的集群已被软删除），则 unrestricted = false，并仅返回未软删集群的有效规则（全部软删时返回空切片 -> fail-closed 拒绝访问）。
func (r *ClusterRepository) ListUserClusterScopes(ctx context.Context, userID string) (bool, []model.RoleClusterScope, error) {
	if r == nil || r.pool == nil {
		return false, nil, errors.New("cluster repository database pool is nil")
	}
	var isUnrestricted bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1
			FROM rbac_user_roles ur
			JOIN rbac_roles ro ON ro.id = ur.role_id AND ro.enabled = true
			WHERE ur.user_id = $1::uuid
			  AND (
				  ro.code = 'superadmin'
				  OR NOT EXISTS (
					  SELECT 1 FROM rbac_role_cluster_scopes s WHERE s.role_id = ro.id
				  )
			  )
		)
	`, userID).Scan(&isUnrestricted)
	if err != nil {
		return false, nil, err
	}
	if isUnrestricted {
		return true, nil, nil
	}

	rows, err := r.pool.Query(ctx, `
		SELECT s.id::text, s.role_id::text, s.cluster_id::text,
		       COALESCE(c.code, ''), COALESCE(c.name, ''),
		       s.namespace, s.access_level, s.created_at, s.updated_at
		FROM rbac_user_roles ur
		JOIN rbac_roles ro ON ro.id = ur.role_id AND ro.enabled = true
		JOIN rbac_role_cluster_scopes s ON s.role_id = ro.id
		JOIN clusters c ON c.id = s.cluster_id AND c.deleted_at IS NULL
		WHERE ur.user_id = $1::uuid
	`, userID)
	if err != nil {
		return false, nil, err
	}
	defer rows.Close()

	items := make([]model.RoleClusterScope, 0)
	for rows.Next() {
		var item model.RoleClusterScope
		if scanErr := rows.Scan(
			&item.ID, &item.RoleID, &item.ClusterID,
			&item.ClusterCode, &item.ClusterName,
			&item.Namespace, &item.AccessLevel, &item.CreatedAt, &item.UpdatedAt,
		); scanErr != nil {
			return false, nil, scanErr
		}
		items = append(items, item)
	}
	return false, items, rows.Err()
}
