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
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	// ErrRBACNotFound 表示授权资源不存在。
	ErrRBACNotFound = errors.New("rbac resource not found")
	// ErrRBACConflict 表示资源重复或存在关联约束冲突。
	ErrRBACConflict = errors.New("rbac conflict")
	// ErrRBACUnauthorized 表示登录凭据无效或用户不可用。
	ErrRBACUnauthorized = errors.New("invalid credentials")
	// ErrRBACThrottled 表示登录失败次数达到限流阈值。
	ErrRBACThrottled = errors.New("too many login attempts")
)

const (
	rbacUserColumns  = "id::text, username, display_name, password_hash, enabled, version, created_at, updated_at, must_change_password"
	rbacEntryColumns = "id::text, code, name, description, enabled, builtin, version, created_at, updated_at"
)

// RBACRepository 提供用户、角色、权限及登录会话的数据访问。
type RBACRepository struct {
	db   pgxQuerier
	pool *pgxpool.Pool
}

// NewRBACRepository 使用连接池创建授权仓储。
func NewRBACRepository(pool *pgxpool.Pool) *RBACRepository {
	return &RBACRepository{db: pool, pool: pool}
}

// Write 在持有授权写锁的事务中执行操作，失败时回滚。
func (repo *RBACRepository) Write(ctx context.Context, operation func(*RBACRepository) error) error {
	_, err := withTx(ctx, repo.pool, func(tx pgx.Tx) (struct{}, error) {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(781924036)"); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, operation(&RBACRepository{db: tx})
	})
	return err
}

func scanRBACUser(row pgx.Row) (model.RBACUser, error) {
	var u model.RBACUser
	return u, rbacError(row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.PasswordHash, &u.Enabled, &u.Version, &u.CreatedAt, &u.UpdatedAt, &u.MustChangePassword))
}

func scanRBACEntry(row pgx.Row) (model.RBACEntry, error) {
	var e model.RBACEntry
	return e, rbacError(row.Scan(&e.ID, &e.Code, &e.Name, &e.Description, &e.Enabled, &e.Builtin, &e.Version, &e.CreatedAt, &e.UpdatedAt))
}

func rbacError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrRBACNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "23001" || pgErr.Code == "23505" || pgErr.Code == "23503") {
		return ErrRBACConflict
	}
	return err
}

func rbacTable(kind string) (string, error) {
	if kind == "roles" || kind == "permissions" {
		return "rbac_" + kind, nil
	}
	return "", fmt.Errorf("unsupported RBAC resource: %s", kind)
}

// User 根据 ID 查询未删除的用户。
func (repo *RBACRepository) User(ctx context.Context, id string) (model.RBACUser, error) {
	return scanRBACUser(repo.db.QueryRow(ctx, "SELECT "+rbacUserColumns+" FROM rbac_users WHERE id=$1 AND deleted_at IS NULL", id))
}

// Users 按搜索条件分页查询未删除的用户。
func (repo *RBACRepository) Users(ctx context.Context, q model.RBACQuery) (model.RBACPage[model.RBACUser], error) {
	filter := " FROM rbac_users WHERE deleted_at IS NULL AND ($1='' OR strpos(lower(username), lower($1))>0 OR strpos(lower(display_name), lower($1))>0) AND ($2::boolean IS NULL OR enabled=$2) AND (NULLIF($3,'')::uuid IS NULL OR (id IN (SELECT user_id FROM rbac_user_roles WHERE role_id=NULLIF($3,'')::uuid))=COALESCE($4::boolean,true))"
	return queryPage(ctx, repo.db, rbacUserColumns, filter, "created_at DESC, id DESC", q.Page, q.PageSize, scanRBACUser, q.Search, q.Enabled, q.RoleID, q.Assigned)
}

// CreateUser 使用已校验的输入和密码哈希创建用户。
func (repo *RBACRepository) CreateUser(ctx context.Context, input model.RBACUserInput, hash string) (model.RBACUser, error) {
	return scanRBACUser(repo.db.QueryRow(ctx, "INSERT INTO rbac_users(username, display_name, password_hash, enabled, must_change_password) VALUES($1,$2,$3,$4,$5) RETURNING "+rbacUserColumns,
		input.Username, input.DisplayName, hash, *input.Enabled, *input.MustChangePassword))
}

// UpdateUser 更新用户资料和启用状态，并递增版本。
func (repo *RBACRepository) UpdateUser(ctx context.Context, id string, input model.RBACUserInput) (model.RBACUser, error) {
	return scanRBACUser(repo.db.QueryRow(ctx, "UPDATE rbac_users SET display_name=$2, enabled=$3, version=version+1, updated_at=now() WHERE id=$1 AND deleted_at IS NULL RETURNING "+rbacUserColumns,
		id, input.DisplayName, *input.Enabled))
}

// DeleteUser 软删除用户并移除角色和会话，需在 Write 事务中调用。
func (repo *RBACRepository) DeleteUser(ctx context.Context, id string) error {
	if _, err := repo.db.Exec(ctx, "UPDATE rbac_users SET deleted_at=now(), enabled=false, version=version+1, updated_at=now() WHERE id=$1", id); err != nil {
		return err
	}
	if _, err := repo.db.Exec(ctx, "DELETE FROM rbac_user_roles WHERE user_id=$1", id); err != nil {
		return err
	}
	return repo.RevokeSessions(ctx, id)
}

// SetPassword 更新密码哈希并撤销会话，需在 Write 事务中调用。
func (repo *RBACRepository) SetPassword(ctx context.Context, id, hash string, mustChange bool) error {
	if _, err := repo.db.Exec(ctx, "UPDATE rbac_users SET password_hash=$2, must_change_password=$3, version=version+1, updated_at=now() WHERE id=$1", id, hash, mustChange); err != nil {
		return err
	}
	return repo.RevokeSessions(ctx, id)
}

// Entry 根据资源类型和 ID 查询角色或权限。
func (repo *RBACRepository) Entry(ctx context.Context, kind, id string) (model.RBACEntry, error) {
	table, err := rbacTable(kind)
	if err != nil {
		return model.RBACEntry{}, err
	}
	return scanRBACEntry(repo.db.QueryRow(ctx, "SELECT "+rbacEntryColumns+" FROM "+table+" WHERE id=$1", id))
}

// Entries 按搜索条件分页查询角色或权限。
func (repo *RBACRepository) Entries(ctx context.Context, kind string, q model.RBACQuery) (model.RBACPage[model.RBACEntry], error) {
	table, err := rbacTable(kind)
	if err != nil {
		return model.RBACPage[model.RBACEntry]{Items: []model.RBACEntry{}, Page: q.Page, PageSize: q.PageSize}, err
	}
	filter := " FROM " + table + " WHERE ($1='' OR strpos(lower(code), lower($1))>0 OR strpos(lower(name), lower($1))>0) AND ($2::boolean IS NULL OR enabled=$2)"
	return queryPage(ctx, repo.db, rbacEntryColumns, filter, "created_at DESC, id DESC", q.Page, q.PageSize, scanRBACEntry, q.Search, q.Enabled)
}

// SaveEntry 创建或更新角色或权限，ID 为空时执行创建。
func (repo *RBACRepository) SaveEntry(ctx context.Context, kind, id string, input model.RBACEntryInput) (model.RBACEntry, error) {
	table, err := rbacTable(kind)
	if err != nil {
		return model.RBACEntry{}, err
	}
	if id == "" {
		return scanRBACEntry(repo.db.QueryRow(ctx, "INSERT INTO "+table+"(code,name,description,enabled) VALUES($1,$2,$3,$4) RETURNING "+rbacEntryColumns,
			input.Code, input.Name, input.Description, *input.Enabled))
	}
	return scanRBACEntry(repo.db.QueryRow(ctx, "UPDATE "+table+" SET name=$2, description=$3, enabled=$4, version=version+1, updated_at=now() WHERE id=$1 RETURNING "+rbacEntryColumns,
		id, input.Name, input.Description, *input.Enabled))
}

// DeleteEntry 删除角色或权限，将关联约束错误映射为资源冲突。
func (repo *RBACRepository) DeleteEntry(ctx context.Context, kind, id string) error {
	table, err := rbacTable(kind)
	if err != nil {
		return err
	}
	_, err = repo.db.Exec(ctx, "DELETE FROM "+table+" WHERE id=$1", id)
	return rbacError(err)
}

// Bindings 查询用户关联的角色或角色关联的权限。
func (repo *RBACRepository) Bindings(ctx context.Context, kind, id string) ([]model.RBACEntry, error) {
	var sql string
	switch kind {
	case "users":
		sql = "SELECT " + rbacEntryColumns + " FROM rbac_roles WHERE id IN (SELECT role_id FROM rbac_user_roles WHERE user_id=$1) ORDER BY code"
	case "roles":
		sql = "SELECT " + rbacEntryColumns + " FROM rbac_permissions WHERE id IN (SELECT permission_id FROM rbac_role_permissions WHERE role_id=$1) ORDER BY code"
	default:
		return nil, errors.New("invalid binding resource")
	}
	return queryRows(ctx, repo.db, sql, scanRBACEntry, id)
}

// ReplaceBindings 替换角色或权限关联并递增所属资源版本，需在 Write 事务中调用。
func (repo *RBACRepository) ReplaceBindings(ctx context.Context, kind, id string, ids []string) error {
	var table, owner, target, parent string
	switch kind {
	case "users":
		table, owner, target, parent = "rbac_user_roles", "user_id", "role_id", "rbac_users"
	case "roles":
		table, owner, target, parent = "rbac_role_permissions", "role_id", "permission_id", "rbac_roles"
	default:
		return errors.New("invalid binding resource")
	}
	if _, err := repo.db.Exec(ctx, "DELETE FROM "+table+" WHERE "+owner+"=$1", id); err != nil {
		return err
	}
	if _, err := repo.db.Exec(ctx, "INSERT INTO "+table+"("+owner+","+target+") SELECT $1, unnest($2::text[]::uuid[])", id, ids); err != nil {
		return rbacError(err)
	}
	_, err := repo.db.Exec(ctx, "UPDATE "+parent+" SET version=version+1, updated_at=now() WHERE id=$1", id)
	return err
}

// ChangeRoleMembers 在 Write 事务中增减指定角色成员，并更新角色及用户版本。
func (repo *RBACRepository) ChangeRoleMembers(ctx context.Context, id string, users []string, add bool) error {
	stmt := "DELETE FROM rbac_user_roles WHERE role_id=$1 AND user_id=ANY($2::text[]::uuid[])"
	if add {
		stmt = "INSERT INTO rbac_user_roles(role_id,user_id) SELECT $1,unnest($2::text[]::uuid[])"
	}
	if _, err := repo.db.Exec(ctx, stmt, id, users); err != nil {
		return rbacError(err)
	}
	if _, err := repo.db.Exec(ctx, "UPDATE rbac_users SET version=version+1,updated_at=now() WHERE id=ANY($1::text[]::uuid[])", users); err != nil {
		return err
	}
	_, err := repo.db.Exec(ctx, "UPDATE rbac_roles SET version=version+1,updated_at=now() WHERE id=$1", id)
	return err
}

// IsAdmin 判断用户是否拥有有效的超级管理员角色。
func (repo *RBACRepository) IsAdmin(ctx context.Context, id string) (bool, error) {
	var admin bool
	err := repo.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rbac_users u JOIN rbac_user_roles ur ON ur.user_id=u.id JOIN rbac_roles r ON r.id=ur.role_id WHERE u.id=$1 AND u.enabled AND u.deleted_at IS NULL AND r.enabled AND r.code='superadmin')`, id).Scan(&admin)
	return admin, err
}

// HasPermission 判断用户是否拥有指定权限或超级管理员角色。
func (repo *RBACRepository) HasPermission(ctx context.Context, id, code string) (bool, error) {
	var allowed bool
	err := repo.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rbac_users u JOIN rbac_user_roles ur ON ur.user_id=u.id JOIN rbac_roles r ON r.id=ur.role_id LEFT JOIN rbac_role_permissions rp ON rp.role_id=r.id LEFT JOIN rbac_permissions p ON p.id=rp.permission_id WHERE u.id=$1 AND u.enabled AND u.deleted_at IS NULL AND r.enabled AND (r.code='superadmin' OR (p.enabled AND p.code=$2)))`, id, code).Scan(&allowed)
	return allowed, err
}

// PermissionCodes 查询用户通过有效角色获得的权限编码。
func (repo *RBACRepository) PermissionCodes(ctx context.Context, id string) ([]string, error) {
	rows, err := repo.db.Query(ctx, `SELECT DISTINCT p.code FROM rbac_permissions p WHERE p.enabled AND EXISTS(SELECT 1 FROM rbac_users u JOIN rbac_user_roles ur ON ur.user_id=u.id JOIN rbac_roles r ON r.id=ur.role_id LEFT JOIN rbac_role_permissions rp ON rp.role_id=r.id WHERE u.id=$1 AND u.enabled AND u.deleted_at IS NULL AND r.enabled AND (r.code='superadmin' OR rp.permission_id=p.id)) ORDER BY p.code`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// AdminCount 统计有效的超级管理员用户数。
func (repo *RBACRepository) AdminCount(ctx context.Context) (int, error) {
	var count int
	err := repo.db.QueryRow(ctx, `SELECT count(*) FROM rbac_users u JOIN rbac_user_roles ur ON ur.user_id=u.id JOIN rbac_roles r ON r.id=ur.role_id WHERE u.enabled AND u.deleted_at IS NULL AND r.enabled AND r.code='superadmin'`).Scan(&count)
	return count, err
}

// EntriesByIDs 批量读取关联目标，任一目标不存在则整体拒绝。
func (repo *RBACRepository) EntriesByIDs(ctx context.Context, kind string, ids []string) ([]model.RBACEntry, error) {
	table, err := rbacTable(kind)
	if err != nil {
		return nil, err
	}
	entries, err := queryRows(ctx, repo.db, "SELECT "+rbacEntryColumns+" FROM "+table+" WHERE id=ANY($1::text[]::uuid[]) ORDER BY code", scanRBACEntry, ids)
	if err != nil {
		return nil, err
	}
	if len(entries) != len(ids) {
		return nil, ErrRBACNotFound
	}
	return entries, nil
}

// AssignedPermissionCodes 查询角色关联的全部权限，包含停用项，用于防止潜在提权。
func (repo *RBACRepository) AssignedPermissionCodes(ctx context.Context, roleIDs []string) ([]string, error) {
	return queryRows(ctx, repo.db,
		"SELECT DISTINCT p.code FROM rbac_permissions p JOIN rbac_role_permissions rp ON rp.permission_id=p.id WHERE rp.role_id=ANY($1::text[]::uuid[]) ORDER BY p.code",
		func(row pgx.Row) (string, error) { var c string; return c, row.Scan(&c) }, roleIDs)
}

// Bootstrap 在尚无用户时以事务创建首位超级管理员并记录审计。
func (repo *RBACRepository) Bootstrap(ctx context.Context, input model.RBACUserInput, hash string) (model.RBACUser, error) {
	var user model.RBACUser
	err := repo.Write(ctx, func(txRepo *RBACRepository) error {
		var count int
		if err := txRepo.db.QueryRow(ctx, "SELECT count(*) FROM rbac_users").Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return ErrRBACConflict
		}
		var err error
		if user, err = txRepo.CreateUser(ctx, input, hash); err != nil {
			return err
		}
		if _, err = txRepo.db.Exec(ctx, "INSERT INTO rbac_user_roles(user_id, role_id) SELECT $1,id FROM rbac_roles WHERE code='superadmin'", user.ID); err != nil {
			return err
		}
		return txRepo.Audit(ctx, user.ID, "bootstrap", user.ID)
	})
	return user, err
}

// ---- Sessions & Login ----

// SessionUserWithRole 根据未过期会话的令牌哈希查询有效用户及其有效角色编码（优先 superadmin）。
func (repo *RBACRepository) SessionUserWithRole(ctx context.Context, hash string) (model.RBACUser, string, error) {
	var (
		user model.RBACUser
		role string
	)
	err := repo.db.QueryRow(ctx, `
		SELECT `+rbacUserColumns+`, COALESCE((
			SELECT r.code FROM rbac_user_roles ur JOIN rbac_roles r ON r.id = ur.role_id
			WHERE ur.user_id = rbac_users.id AND r.enabled
			ORDER BY CASE WHEN r.code = 'superadmin' THEN 0 ELSE 1 END, r.created_at ASC, r.id ASC LIMIT 1
		), '')
		FROM rbac_users WHERE enabled AND deleted_at IS NULL
		  AND id=(SELECT user_id FROM rbac_sessions WHERE token_hash=$1 AND expires_at>statement_timestamp())`, hash).Scan(
		&user.ID, &user.Username, &user.DisplayName, &user.PasswordHash,
		&user.Enabled, &user.Version, &user.CreatedAt, &user.UpdatedAt, &user.MustChangePassword, &role)
	return user, role, rbacError(err)
}

// SessionUser 根据未过期会话的令牌哈希查询有效用户。
func (repo *RBACRepository) SessionUser(ctx context.Context, hash string) (model.RBACUser, error) {
	u, _, err := repo.SessionUserWithRole(ctx, hash)
	return u, err
}

// Sessions 返回用户当前有效会话，不暴露令牌摘要。
func (repo *RBACRepository) Sessions(ctx context.Context, userID, currentHash string) ([]model.RBACSessionInfo, error) {
	return queryRows(ctx, repo.db,
		"SELECT id::text,token_hash=$2,created_at,expires_at FROM rbac_sessions WHERE user_id=$1 AND expires_at>statement_timestamp() ORDER BY created_at DESC,id DESC",
		func(row pgx.Row) (model.RBACSessionInfo, error) {
			var s model.RBACSessionInfo
			return s, row.Scan(&s.ID, &s.Current, &s.CreatedAt, &s.ExpiresAt)
		}, userID, currentHash)
}

// DeleteSession 只删除指定用户拥有的会话。
func (repo *RBACRepository) DeleteSession(ctx context.Context, userID, sessionID string) error {
	return execAffected(ctx, repo.db, "DELETE FROM rbac_sessions WHERE user_id=$1 AND id=$2", ErrRBACNotFound, userID, sessionID)
}

// Logout 删除指定令牌哈希对应的会话。
func (repo *RBACRepository) Logout(ctx context.Context, hash string) error {
	_, err := repo.db.Exec(ctx, "DELETE FROM rbac_sessions WHERE token_hash=$1", hash)
	return err
}

// RevokeSessions 撤销指定用户的全部会话。
func (repo *RBACRepository) RevokeSessions(ctx context.Context, id string) error {
	if repo.pool != nil {
		return repo.Write(ctx, func(txRepo *RBACRepository) error { return txRepo.RevokeSessions(ctx, id) })
	}
	if _, err := repo.db.Exec(ctx, "SELECT id FROM rbac_users WHERE id=$1 FOR UPDATE", id); err != nil {
		return err
	}
	_, err := repo.db.Exec(ctx, "DELETE FROM rbac_sessions WHERE user_id=$1", id)
	return err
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

// Login 按用户名串行校验凭据并累计失败次数，成功时以事务写入会话和审计。
func (repo *RBACRepository) Login(ctx context.Context, username, tokenHash string, ttl time.Duration, maxSessions int, verify func(string) bool) (model.RBACSession, error) {
	var session model.RBACSession
	tx, err := repo.pool.Begin(ctx)
	if err != nil {
		return session, err
	}
	defer rollbackTx(tx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 73912))", username); err != nil {
		return session, err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM rbac_login_attempts WHERE username IN (SELECT username FROM rbac_login_attempts WHERE window_start < statement_timestamp()-interval '1 hour' ORDER BY window_start, username LIMIT 100 FOR UPDATE SKIP LOCKED)`); err != nil {
		return session, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO rbac_login_attempts(username, window_start) VALUES($1, statement_timestamp()) ON CONFLICT(username) DO UPDATE SET failures=CASE WHEN rbac_login_attempts.window_start<=statement_timestamp()-interval '15 minutes' THEN 0 ELSE rbac_login_attempts.failures END, window_start=CASE WHEN rbac_login_attempts.window_start<=statement_timestamp()-interval '15 minutes' THEN statement_timestamp() ELSE rbac_login_attempts.window_start END`, username); err != nil {
		return session, err
	}
	var failures int
	if err = tx.QueryRow(ctx, "SELECT failures FROM rbac_login_attempts WHERE username=$1", username).Scan(&failures); err != nil {
		return session, err
	}
	if failures >= 5 {
		return session, ErrRBACThrottled
	}
	user, err := scanRBACUser(tx.QueryRow(ctx, "SELECT "+rbacUserColumns+" FROM rbac_users WHERE username=$1 AND deleted_at IS NULL FOR UPDATE", username))
	if err != nil && !errors.Is(err, ErrRBACNotFound) {
		return session, err
	}
	if !verify(user.PasswordHash) || !user.Enabled || err != nil {
		if _, err = tx.Exec(ctx, "UPDATE rbac_login_attempts SET failures=failures+1 WHERE username=$1", username); err != nil {
			return session, err
		}
		if err = tx.Commit(ctx); err != nil {
			return session, err
		}
		return session, ErrRBACUnauthorized
	}
	if _, err = tx.Exec(ctx, "DELETE FROM rbac_login_attempts WHERE username=$1", username); err != nil {
		return session, err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM rbac_sessions WHERE token_hash IN (SELECT token_hash FROM rbac_sessions WHERE expires_at<=statement_timestamp() ORDER BY expires_at, token_hash LIMIT 100 FOR UPDATE SKIP LOCKED)`); err != nil {
		return session, err
	}
	if maxSessions < 1 || ttl <= 0 {
		return session, errors.New("invalid session policy")
	}
	if _, err = tx.Exec(ctx, "DELETE FROM rbac_sessions WHERE user_id=$1 AND id IN (SELECT id FROM rbac_sessions WHERE user_id=$1 ORDER BY created_at DESC, id DESC OFFSET $2)", user.ID, maxSessions-1); err != nil {
		return session, err
	}
	if err = tx.QueryRow(ctx, "INSERT INTO rbac_sessions(token_hash,user_id,expires_at,created_at) VALUES($1,$2,statement_timestamp()+$3*interval '1 second',statement_timestamp()) RETURNING expires_at", tokenHash, user.ID, int64(ttl/time.Second)).Scan(&session.ExpiresAt); err != nil {
		return session, err
	}
	if err = (&RBACRepository{db: tx}).Audit(ctx, user.ID, "auth.login", user.ID); err != nil {
		return session, err
	}
	session.MustChangePassword = user.MustChangePassword
	return session, tx.Commit(ctx)
}

// ---- Audit & Snapshot ----

// Snapshot 返回审计需要的公开状态，模型序列化会排除密码哈希。
func (repo *RBACRepository) Snapshot(ctx context.Context, action, target string) (any, error) {
	kind, _, _ := strings.Cut(action, ".")
	if kind == "users" {
		col := "id"
		if action == "users.create" {
			col = "username"
		}
		user, err := scanRBACUser(repo.db.QueryRow(ctx, "SELECT "+rbacUserColumns+" FROM rbac_users WHERE "+col+"=$1 AND deleted_at IS NULL", target))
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
		col := "id"
		if action == kind+".create" {
			col = "code"
		}
		entry, err := scanRBACEntry(repo.db.QueryRow(ctx, "SELECT "+rbacEntryColumns+" FROM "+table+" WHERE "+col+"=$1", target))
		if errors.Is(err, ErrRBACNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		state := map[string]any{"resource": entry}
		if kind == "roles" {
			perms, err := repo.Bindings(ctx, kind, entry.ID)
			if err != nil {
				return nil, err
			}
			state["permissions"] = perms
		}
		return state, nil
	}
	return nil, nil
}

func auditIdentity(snapshot json.RawMessage) json.RawMessage {
	var fields map[string]json.RawMessage
	if json.Unmarshal(snapshot, &fields) != nil {
		return nil
	}
	for _, key := range []string{"user", "resource"} {
		if len(fields[key]) > 0 {
			return auditIdentity(fields[key])
		}
	}
	if len(fields["id"]) == 0 {
		return nil
	}
	identity := map[string]json.RawMessage{}
	for _, key := range []string{"id", "username", "display_name", "code", "name"} {
		if v, ok := fields[key]; ok {
			identity[key] = v
		}
	}
	payload, _ := json.Marshal(identity)
	return payload
}

func (repo *RBACRepository) auditUser(ctx context.Context, id string) (json.RawMessage, error) {
	var identifier pgtype.UUID
	if err := identifier.Scan(id); err != nil || !identifier.Valid {
		return nil, nil
	}
	var snapshot json.RawMessage
	err := repo.db.QueryRow(ctx, "SELECT jsonb_build_object('id',id,'username',username,'display_name',display_name) FROM rbac_users WHERE id=$1::uuid", identifier).Scan(&snapshot)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return snapshot, err
}

func (repo *RBACRepository) audit(ctx context.Context, actor, action, target string, actorSnapshot json.RawMessage, details ...any) error {
	data := map[string]json.RawMessage{}
	if len(details) != 0 {
		payload, err := json.Marshal(details[0])
		if err != nil {
			return err
		}
		if err := json.Unmarshal(payload, &data); err != nil {
			return err
		}
	}
	if data == nil {
		data = map[string]json.RawMessage{}
	}
	targetSnapshot := auditIdentity(data["before"])
	if len(targetSnapshot) == 0 {
		targetSnapshot = auditIdentity(data["after"])
	}
	if len(targetSnapshot) == 0 && (strings.HasPrefix(action, "auth.") || strings.HasPrefix(action, "users.") || action == "bootstrap") {
		var err error
		if targetSnapshot, err = repo.auditUser(ctx, target); err != nil {
			return err
		}
	}
	if actor == target && len(targetSnapshot) > 0 {
		actorSnapshot = targetSnapshot
	}
	data["actor_snapshot"], data["target_snapshot"] = actorSnapshot, targetSnapshot
	if aiMeta, ok := model.AIContextFromContext(ctx); ok && aiMeta.Source != "" && aiMeta.Source != model.ExecutionSourceHuman {
		if rawAI, err := json.Marshal(aiMeta); err == nil {
			data["ai"] = rawAI
		}
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = repo.db.Exec(ctx, "INSERT INTO rbac_audit_logs(actor_id,action,target_id,execution_source,request_id,details,created_at) VALUES(NULLIF($1,'')::uuid,$2,$3,$4,$5,$6,statement_timestamp())",
		actor, action, target, model.ExecutionSourceFromContext(ctx), model.RequestIDFromContext(ctx), payload)
	return err
}

// Audit 写入操作审计及上下文中的请求标识。
func (repo *RBACRepository) Audit(ctx context.Context, actor, action, target string, details ...any) error {
	snapshot, err := repo.auditUser(ctx, actor)
	if err != nil {
		return err
	}
	return repo.audit(ctx, actor, action, target, snapshot, details...)
}

// AuditBatch 在调用方事务中复用操作人快照，写入每个目标的独立审计。
func (repo *RBACRepository) AuditBatch(ctx context.Context, actor, action string, targets []string, details []map[string]any) error {
	if len(targets) != len(details) {
		return errors.New("audit targets and details must have equal length")
	}
	snapshot, err := repo.auditUser(ctx, actor)
	if err != nil {
		return err
	}
	for i, target := range targets {
		if err := repo.audit(ctx, actor, action, target, snapshot, details[i]); err != nil {
			return err
		}
	}
	return nil
}

// Audits 按操作、目标标识或执行来源分页查询审计记录。
func (repo *RBACRepository) Audits(ctx context.Context, q model.RBACQuery) (model.RBACPage[model.RBACAudit], error) {
	filter := ` FROM rbac_audit_logs WHERE ($1='' OR EXISTS (
		SELECT 1 FROM jsonb_path_query(details, 'strict $.** ? (@.type() == "object")') AS snapshot(value)
		CROSS JOIN LATERAL (VALUES (value->>'username'), (value->>'display_name'), (value->>'name'), (value->>'code')) AS field(value)
		WHERE strpos(lower(field.value), lower($1))>0
	)) AND (NULLIF($2,'')::uuid IS NULL OR actor_id=NULLIF($2,'')::uuid)
	AND ($3='' OR action=$3) AND ($4='' OR target_id=$4) AND ($5='' OR execution_source=$5)
	AND ($6::timestamptz IS NULL OR created_at >= $6) AND ($7::timestamptz IS NULL OR created_at < $7)`
	return queryPage(ctx, repo.db, "id,actor_id::text,action,target_id,execution_source,request_id,created_at,details", filter, "id DESC", q.Page, q.PageSize,
		func(row pgx.Row) (model.RBACAudit, error) {
			var a model.RBACAudit
			return a, row.Scan(&a.ID, &a.ActorID, &a.Action, &a.TargetID, &a.ExecutionSource, &a.RequestID, &a.CreatedAt, &a.Details)
		}, q.Search, q.ActorID, q.Action, q.TargetID, strings.TrimSpace(q.ExecutionSource), q.From, q.To)
}
