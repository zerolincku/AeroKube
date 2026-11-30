package repository

import (
	"context"
	"errors"
	"strings"

	"aero-kube/internal/model"
)

// Sessions 返回用户当前有效会话，不暴露令牌摘要。
func (repo *RBACRepository) Sessions(ctx context.Context, userID, currentHash string) ([]model.RBACSessionInfo, error) {
	rows, err := repo.db.Query(ctx, "SELECT id::text,token_hash=$2,created_at,expires_at FROM rbac_sessions WHERE user_id=$1 AND expires_at>statement_timestamp() ORDER BY created_at DESC,id DESC", userID, currentHash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sessions := []model.RBACSessionInfo{}
	for rows.Next() {
		var session model.RBACSessionInfo
		if err := rows.Scan(&session.ID, &session.Current, &session.CreatedAt, &session.ExpiresAt); err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

// DeleteSession 只删除指定用户拥有的会话。
func (repo *RBACRepository) DeleteSession(ctx context.Context, userID, sessionID string) error {
	result, err := repo.db.Exec(ctx, "DELETE FROM rbac_sessions WHERE user_id=$1 AND id=$2", userID, sessionID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrRBACNotFound
	}
	return nil
}

// LoginState 返回十五分钟窗口内的失败次数和锁定时间。
func (repo *RBACRepository) LoginState(ctx context.Context, username string) (model.RBACLoginState, error) {
	var state model.RBACLoginState
	err := repo.db.QueryRow(ctx, "SELECT failures, CASE WHEN failures>=5 THEN window_start+interval '15 minutes' END FROM rbac_login_attempts WHERE username=$1 AND window_start>statement_timestamp()-interval '15 minutes'", username).Scan(&state.Failures, &state.LockedUntil)
	if errors.Is(rbacError(err), ErrRBACNotFound) {
		return state, nil
	}
	return state, err
}

// UnlockLogin 与登录使用相同的账户锁清除失败计数，必须在锁定用户行之前调用。
func (repo *RBACRepository) UnlockLogin(ctx context.Context, username string) error {
	if _, err := repo.db.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 73912))", username); err != nil {
		return err
	}
	_, err := repo.db.Exec(ctx, "DELETE FROM rbac_login_attempts WHERE username=$1", username)
	return err
}

// Snapshot 返回审计需要的公开状态，模型序列化会排除密码哈希。
func (repo *RBACRepository) Snapshot(ctx context.Context, action, target string) (any, error) {
	kind, _, _ := strings.Cut(action, ".")
	if kind == "users" {
		column := "id"
		if action == "users.create" {
			column = "username"
		}
		user, err := scanRBACUser(repo.db.QueryRow(ctx, "SELECT "+rbacUserColumns+" FROM rbac_users WHERE "+column+"=$1 AND deleted_at IS NULL", target))
		if errors.Is(err, ErrRBACNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		roles, err := repo.Bindings(ctx, "users", user.ID)
		return map[string]any{"user": user, "roles": roles}, err
	}
	if kind == "roles" || kind == "permissions" {
		table, err := rbacTable(kind)
		if err != nil {
			return nil, err
		}
		column := "id"
		if action == kind+".create" {
			column = "code"
		}
		entry, err := scanRBACEntry(repo.db.QueryRow(ctx, "SELECT "+rbacEntryColumns+" FROM "+table+" WHERE "+column+"=$1", target))
		if errors.Is(err, ErrRBACNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		state := map[string]any{"resource": entry}
		if kind == "roles" {
			permissions, err := repo.Bindings(ctx, kind, entry.ID)
			if err != nil {
				return nil, err
			}
			state["permissions"] = permissions
		}
		return state, nil
	}
	return nil, nil
}

// EntriesByIDs 批量读取关联目标，任一目标不存在则整体拒绝。
func (repo *RBACRepository) EntriesByIDs(ctx context.Context, kind string, ids []string) ([]model.RBACEntry, error) {
	table, err := rbacTable(kind)
	if err != nil {
		return nil, err
	}
	rows, err := repo.db.Query(ctx, "SELECT "+rbacEntryColumns+" FROM "+table+" WHERE id=ANY($1::text[]::uuid[]) ORDER BY code", ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []model.RBACEntry{}
	for rows.Next() {
		entry, err := scanRBACEntry(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(entries) != len(ids) {
		return nil, ErrRBACNotFound
	}
	return entries, nil
}

// AssignedPermissionCodes 查询角色关联的全部权限，包含停用项，用于防止潜在提权。
func (repo *RBACRepository) AssignedPermissionCodes(ctx context.Context, roleIDs []string) ([]string, error) {
	rows, err := repo.db.Query(ctx, "SELECT DISTINCT p.code FROM rbac_permissions p JOIN rbac_role_permissions rp ON rp.permission_id=p.id WHERE rp.role_id=ANY($1::text[]::uuid[]) ORDER BY p.code", roleIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	codes := []string{}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		codes = append(codes, code)
	}
	return codes, rows.Err()
}
