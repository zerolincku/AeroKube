package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"aero-kube/internal/database"
	"aero-kube/internal/model"

	"github.com/google/uuid"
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
	rbacUserColumns  = "id, username, display_name, password_hash, enabled, version, created_at, updated_at, must_change_password"
	rbacEntryColumns = "id, code, name, description, enabled, builtin, version, created_at, updated_at"
	maxInBatchSize   = 500
)

// RBACRepository 提供用户、角色、权限及登录会话的数据访问。
type RBACRepository struct {
	db   database.Querier
	pool *database.DB
}

// NewRBACRepository 使用统一数据库连接池创建授权仓储。
func NewRBACRepository(pool *database.DB) *RBACRepository {
	return &RBACRepository{db: pool, pool: pool}
}

// Write 在持有授权写锁的事务中执行操作，失败时回滚。
func (repo *RBACRepository) Write(ctx context.Context, operation func(*RBACRepository) error) error {
	_, err := withTx(ctx, repo.pool, func(tx *database.Tx) (struct{}, error) {
		if lockSQL := tx.Dialect().AdvisoryXactLockSQL(); lockSQL != "" {
			if _, err := tx.ExecContext(ctx, lockSQL, int64(781924036)); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, operation(&RBACRepository{db: tx})
	})
	return err
}

func scanRBACUser(row database.Row) (model.RBACUser, error) {
	var u model.RBACUser
	return u, rbacError(row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.PasswordHash, &u.Enabled, &u.Version,
		database.ScanTime(&u.CreatedAt), database.ScanTime(&u.UpdatedAt), &u.MustChangePassword))
}

func scanRBACEntry(row database.Row) (model.RBACEntry, error) {
	var e model.RBACEntry
	return e, rbacError(row.Scan(&e.ID, &e.Code, &e.Name, &e.Description, &e.Enabled, &e.Builtin, &e.Version,
		database.ScanTime(&e.CreatedAt), database.ScanTime(&e.UpdatedAt)))
}

func rbacError(err error) error {
	if database.IsNotFound(err) {
		return ErrRBACNotFound
	}
	if database.IsUniqueViolation(err) || database.IsForeignKeyViolation(err) {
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
	return scanRBACUser(repo.db.QueryRowContext(ctx, "SELECT "+rbacUserColumns+" FROM rbac_users WHERE id=$1 AND deleted_at IS NULL", id))
}

// Users 按搜索条件分页查询未删除的用户。
func (repo *RBACRepository) Users(ctx context.Context, q model.RBACQuery) (model.RBACPage[model.RBACUser], error) {
	d := repo.db.Dialect()
	conds := []string{"deleted_at IS NULL"}
	var args []any
	addArg := func(v any) int { args = append(args, v); return len(args) }
	if q.Search != "" {
		i := addArg(q.Search)
		conds = append(conds, "("+d.ContainsExpr("username", i)+" OR "+d.ContainsExpr("display_name", i)+")")
	}
	if q.Enabled != nil {
		conds = append(conds, fmt.Sprintf("enabled = $%d", addArg(*q.Enabled)))
	}
	if q.RoleID != "" {
		wantAssigned := true
		if q.Assigned != nil {
			wantAssigned = *q.Assigned
		}
		i := addArg(q.RoleID)
		if wantAssigned {
			conds = append(conds, fmt.Sprintf("id IN (SELECT user_id FROM rbac_user_roles WHERE role_id=$%d)", i))
		} else {
			conds = append(conds, fmt.Sprintf("id NOT IN (SELECT user_id FROM rbac_user_roles WHERE role_id=$%d)", i))
		}
	}
	filter := " FROM rbac_users WHERE " + strings.Join(conds, " AND ")
	return queryPage(ctx, repo.db, rbacUserColumns, filter, "created_at DESC, id DESC", q.Page, q.PageSize, scanRBACUser, args...)
}

// CreateUser 使用已校验的输入和密码哈希创建用户。
func (repo *RBACRepository) CreateUser(ctx context.Context, input model.RBACUserInput, hash string) (model.RBACUser, error) {
	now := dbTime(repo.db, time.Now().UTC())
	return scanRBACUser(repo.db.QueryRowContext(ctx,
		"INSERT INTO rbac_users(id, username, display_name, password_hash, enabled, must_change_password, created_at, updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING "+rbacUserColumns,
		uuid.NewString(), input.Username, input.DisplayName, hash, *input.Enabled, *input.MustChangePassword, now, now))
}

// UpdateUser 更新用户资料和启用状态，并递增版本。
func (repo *RBACRepository) UpdateUser(ctx context.Context, id string, input model.RBACUserInput) (model.RBACUser, error) {
	now := dbTime(repo.db, time.Now().UTC())
	return scanRBACUser(repo.db.QueryRowContext(ctx,
		"UPDATE rbac_users SET display_name=$2, enabled=$3, version=version+1, updated_at=$4 WHERE id=$1 AND deleted_at IS NULL RETURNING "+rbacUserColumns,
		id, input.DisplayName, *input.Enabled, now))
}

// DeleteUser 软删除用户并移除角色和会话，需在 Write 事务中调用。
func (repo *RBACRepository) DeleteUser(ctx context.Context, id string) error {
	now := dbTime(repo.db, time.Now().UTC())
	if _, err := repo.db.ExecContext(ctx, "UPDATE rbac_users SET deleted_at=$2, enabled=false, version=version+1, updated_at=$2 WHERE id=$1", id, now); err != nil {
		return err
	}
	if _, err := repo.db.ExecContext(ctx, "DELETE FROM rbac_user_roles WHERE user_id=$1", id); err != nil {
		return err
	}
	return repo.RevokeSessions(ctx, id)
}

// SetPassword 更新密码哈希并撤销会话，需在 Write 事务中调用。
func (repo *RBACRepository) SetPassword(ctx context.Context, id, hash string, mustChange bool) error {
	now := dbTime(repo.db, time.Now().UTC())
	if _, err := repo.db.ExecContext(ctx, "UPDATE rbac_users SET password_hash=$2, must_change_password=$3, version=version+1, updated_at=$4 WHERE id=$1", id, hash, mustChange, now); err != nil {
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
	return scanRBACEntry(repo.db.QueryRowContext(ctx, "SELECT "+rbacEntryColumns+" FROM "+table+" WHERE id=$1", id))
}

// Entries 按搜索条件分页查询角色或权限。
func (repo *RBACRepository) Entries(ctx context.Context, kind string, q model.RBACQuery) (model.RBACPage[model.RBACEntry], error) {
	table, err := rbacTable(kind)
	if err != nil {
		return model.RBACPage[model.RBACEntry]{Items: []model.RBACEntry{}, Page: q.Page, PageSize: q.PageSize}, err
	}
	d := repo.db.Dialect()
	conds := []string{"1=1"}
	var args []any
	addArg := func(v any) int { args = append(args, v); return len(args) }
	if q.Search != "" {
		i := addArg(q.Search)
		conds = append(conds, "("+d.ContainsExpr("code", i)+" OR "+d.ContainsExpr("name", i)+")")
	}
	if q.Enabled != nil {
		conds = append(conds, fmt.Sprintf("enabled = $%d", addArg(*q.Enabled)))
	}
	filter := " FROM " + table + " WHERE " + strings.Join(conds, " AND ")
	return queryPage(ctx, repo.db, rbacEntryColumns, filter, "created_at DESC, id DESC", q.Page, q.PageSize, scanRBACEntry, args...)
}

// SaveEntry 创建或更新角色或权限，ID 为空时执行创建。
func (repo *RBACRepository) SaveEntry(ctx context.Context, kind, id string, input model.RBACEntryInput) (model.RBACEntry, error) {
	table, err := rbacTable(kind)
	if err != nil {
		return model.RBACEntry{}, err
	}
	now := dbTime(repo.db, time.Now().UTC())
	if id == "" {
		return scanRBACEntry(repo.db.QueryRowContext(ctx,
			"INSERT INTO "+table+"(id,code,name,description,enabled,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING "+rbacEntryColumns,
			uuid.NewString(), input.Code, input.Name, input.Description, *input.Enabled, now, now))
	}
	return scanRBACEntry(repo.db.QueryRowContext(ctx,
		"UPDATE "+table+" SET name=$2, description=$3, enabled=$4, version=version+1, updated_at=$5 WHERE id=$1 RETURNING "+rbacEntryColumns,
		id, input.Name, input.Description, *input.Enabled, now))
}

// DeleteEntry 删除角色或权限，将关联约束错误映射为资源冲突。
func (repo *RBACRepository) DeleteEntry(ctx context.Context, kind, id string) error {
	table, err := rbacTable(kind)
	if err != nil {
		return err
	}
	_, err = repo.db.ExecContext(ctx, "DELETE FROM "+table+" WHERE id=$1", id)
	return rbacError(err)
}

// Bindings 查询用户关联的角色或角色关联的权限。
func (repo *RBACRepository) Bindings(ctx context.Context, kind, id string) ([]model.RBACEntry, error) {
	var sqlStr string
	switch kind {
	case "users":
		sqlStr = "SELECT " + rbacEntryColumns + " FROM rbac_roles WHERE id IN (SELECT role_id FROM rbac_user_roles WHERE user_id=$1) ORDER BY code"
	case "roles":
		sqlStr = "SELECT " + rbacEntryColumns + " FROM rbac_permissions WHERE id IN (SELECT permission_id FROM rbac_role_permissions WHERE role_id=$1) ORDER BY code"
	default:
		return nil, errors.New("invalid binding resource")
	}
	return queryRows(ctx, repo.db, sqlStr, scanRBACEntry, id)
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
	if _, err := repo.db.ExecContext(ctx, "DELETE FROM "+table+" WHERE "+owner+"=$1", id); err != nil {
		return err
	}
	insertSQL := "INSERT INTO " + table + "(" + owner + "," + target + ") VALUES($1,$2)"
	for _, targetID := range ids {
		if _, err := repo.db.ExecContext(ctx, insertSQL, id, targetID); err != nil {
			return rbacError(err)
		}
	}
	now := dbTime(repo.db, time.Now().UTC())
	_, err := repo.db.ExecContext(ctx, "UPDATE "+parent+" SET version=version+1, updated_at=$2 WHERE id=$1", id, now)
	return err
}

// ChangeRoleMembers 在 Write 事务中增减指定角色成员，并更新角色及用户版本。
func (repo *RBACRepository) ChangeRoleMembers(ctx context.Context, id string, users []string, add bool) error {
	if len(users) == 0 {
		return nil
	}
	if add {
		for _, uid := range users {
			if _, err := repo.db.ExecContext(ctx, "INSERT INTO rbac_user_roles(role_id,user_id) VALUES($1,$2)", id, uid); err != nil {
				return rbacError(err)
			}
		}
	} else {
		for start := 0; start < len(users); start += maxInBatchSize {
			batch := users[start:min(start+maxInBatchSize, len(users))]
			args := append([]any{id}, stringArgs(batch)...)
			if _, err := repo.db.ExecContext(ctx, "DELETE FROM rbac_user_roles WHERE role_id=$1 AND user_id IN ("+inPlaceholders(2, len(batch))+")", args...); err != nil {
				return rbacError(err)
			}
		}
	}
	now := dbTime(repo.db, time.Now().UTC())
	for start := 0; start < len(users); start += maxInBatchSize {
		batch := users[start:min(start+maxInBatchSize, len(users))]
		args := append([]any{now}, stringArgs(batch)...)
		if _, err := repo.db.ExecContext(ctx, "UPDATE rbac_users SET version=version+1, updated_at=$1 WHERE id IN ("+inPlaceholders(2, len(batch))+")", args...); err != nil {
			return err
		}
	}
	_, err := repo.db.ExecContext(ctx, "UPDATE rbac_roles SET version=version+1, updated_at=$2 WHERE id=$1", id, now)
	return err
}

// IsAdmin 判断用户是否拥有有效的超级管理员角色。
func (repo *RBACRepository) IsAdmin(ctx context.Context, id string) (bool, error) {
	var admin bool
	err := repo.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM rbac_users u JOIN rbac_user_roles ur ON ur.user_id=u.id JOIN rbac_roles r ON r.id=ur.role_id WHERE u.id=$1 AND u.enabled AND u.deleted_at IS NULL AND r.enabled AND r.code='superadmin')`, id).Scan(&admin)
	return admin, err
}

// HasPermission 判断用户是否拥有指定权限或超级管理员角色。
func (repo *RBACRepository) HasPermission(ctx context.Context, id, code string) (bool, error) {
	var allowed bool
	err := repo.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM rbac_users u JOIN rbac_user_roles ur ON ur.user_id=u.id JOIN rbac_roles r ON r.id=ur.role_id LEFT JOIN rbac_role_permissions rp ON rp.role_id=r.id LEFT JOIN rbac_permissions p ON p.id=rp.permission_id WHERE u.id=$1 AND u.enabled AND u.deleted_at IS NULL AND r.enabled AND (r.code='superadmin' OR (p.enabled AND p.code=$2)))`, id, code).Scan(&allowed)
	return allowed, err
}

// PermissionCodes 查询用户通过有效角色获得的权限编码。
func (repo *RBACRepository) PermissionCodes(ctx context.Context, id string) ([]string, error) {
	return queryRows(ctx, repo.db,
		`SELECT DISTINCT p.code FROM rbac_permissions p WHERE p.enabled AND EXISTS(SELECT 1 FROM rbac_users u JOIN rbac_user_roles ur ON ur.user_id=u.id JOIN rbac_roles r ON r.id=ur.role_id LEFT JOIN rbac_role_permissions rp ON rp.role_id=r.id WHERE u.id=$1 AND u.enabled AND u.deleted_at IS NULL AND r.enabled AND (r.code='superadmin' OR rp.permission_id=p.id)) ORDER BY p.code`,
		func(row database.Row) (string, error) { var c string; return c, row.Scan(&c) }, id)
}

// AdminCount 统计有效的超级管理员用户数。
func (repo *RBACRepository) AdminCount(ctx context.Context) (int, error) {
	var count int
	err := repo.db.QueryRowContext(ctx, `SELECT count(*) FROM rbac_users u JOIN rbac_user_roles ur ON ur.user_id=u.id JOIN rbac_roles r ON r.id=ur.role_id WHERE u.enabled AND u.deleted_at IS NULL AND r.enabled AND r.code='superadmin'`).Scan(&count)
	return count, err
}

// EntriesByIDs 批量读取关联目标，任一目标不存在则整体拒绝。
func (repo *RBACRepository) EntriesByIDs(ctx context.Context, kind string, ids []string) ([]model.RBACEntry, error) {
	table, err := rbacTable(kind)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []model.RBACEntry{}, nil
	}
	entries := make([]model.RBACEntry, 0, len(ids))
	for start := 0; start < len(ids); start += maxInBatchSize {
		batch := ids[start:min(start+maxInBatchSize, len(ids))]
		chunk, err := queryRows(ctx, repo.db,
			"SELECT "+rbacEntryColumns+" FROM "+table+" WHERE id IN ("+inPlaceholders(1, len(batch))+") ORDER BY code",
			scanRBACEntry, stringArgs(batch)...)
		if err != nil {
			return nil, err
		}
		entries = append(entries, chunk...)
	}
	if len(entries) != len(ids) {
		return nil, ErrRBACNotFound
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Code < entries[j].Code })
	return entries, nil
}

// AssignedPermissionCodes 查询角色关联的全部权限，包含停用项，用于防止潜在提权。
func (repo *RBACRepository) AssignedPermissionCodes(ctx context.Context, roleIDs []string) ([]string, error) {
	if len(roleIDs) == 0 {
		return []string{}, nil
	}
	seen := make(map[string]struct{})
	for start := 0; start < len(roleIDs); start += maxInBatchSize {
		batch := roleIDs[start:min(start+maxInBatchSize, len(roleIDs))]
		codes, err := queryRows(ctx, repo.db,
			"SELECT DISTINCT p.code FROM rbac_permissions p JOIN rbac_role_permissions rp ON rp.permission_id=p.id WHERE rp.role_id IN ("+inPlaceholders(1, len(batch))+") ORDER BY p.code",
			func(row database.Row) (string, error) { var c string; return c, row.Scan(&c) }, stringArgs(batch)...)
		if err != nil {
			return nil, err
		}
		for _, c := range codes {
			seen[c] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for c := range seen {
		out = append(out, c)
	}
	sort.Strings(out)
	return out, nil
}

// Bootstrap 在尚无用户时以事务创建首位超级管理员并记录审计。
func (repo *RBACRepository) Bootstrap(ctx context.Context, input model.RBACUserInput, hash string) (model.RBACUser, error) {
	var user model.RBACUser
	err := repo.Write(ctx, func(txRepo *RBACRepository) error {
		var count int
		if err := txRepo.db.QueryRowContext(ctx, "SELECT count(*) FROM rbac_users").Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return ErrRBACConflict
		}
		var err error
		if user, err = txRepo.CreateUser(ctx, input, hash); err != nil {
			return err
		}
		if _, err = txRepo.db.ExecContext(ctx, "INSERT INTO rbac_user_roles(user_id, role_id) SELECT $1,id FROM rbac_roles WHERE code='superadmin'", user.ID); err != nil {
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
	now := dbTime(repo.db, time.Now().UTC())
	err := repo.db.QueryRowContext(ctx, `
		SELECT `+rbacUserColumns+`, COALESCE((
			SELECT r.code FROM rbac_user_roles ur JOIN rbac_roles r ON r.id = ur.role_id
			WHERE ur.user_id = rbac_users.id AND r.enabled
			ORDER BY CASE WHEN r.code = 'superadmin' THEN 0 ELSE 1 END, r.created_at ASC, r.id ASC LIMIT 1
		), '')
		FROM rbac_users WHERE enabled AND deleted_at IS NULL
		  AND id=(SELECT user_id FROM rbac_sessions WHERE token_hash=$1 AND expires_at>$2)`, hash, now).Scan(
		&user.ID, &user.Username, &user.DisplayName, &user.PasswordHash,
		&user.Enabled, &user.Version, database.ScanTime(&user.CreatedAt), database.ScanTime(&user.UpdatedAt), &user.MustChangePassword, &role)
	return user, role, rbacError(err)
}

// SessionUser 根据未过期会话的令牌哈希查询有效用户。
func (repo *RBACRepository) SessionUser(ctx context.Context, hash string) (model.RBACUser, error) {
	u, _, err := repo.SessionUserWithRole(ctx, hash)
	return u, err
}

// Sessions 返回用户当前有效会话，不暴露令牌摘要。
func (repo *RBACRepository) Sessions(ctx context.Context, userID, currentHash string) ([]model.RBACSessionInfo, error) {
	now := dbTime(repo.db, time.Now().UTC())
	return queryRows(ctx, repo.db,
		"SELECT id, token_hash=$2, created_at, expires_at FROM rbac_sessions WHERE user_id=$1 AND expires_at>$3 ORDER BY created_at DESC, id DESC",
		func(row database.Row) (model.RBACSessionInfo, error) {
			var s model.RBACSessionInfo
			return s, row.Scan(&s.ID, &s.Current, database.ScanTime(&s.CreatedAt), database.ScanTime(&s.ExpiresAt))
		}, userID, currentHash, now)
}

// DeleteSession 只删除指定用户拥有的会话。
func (repo *RBACRepository) DeleteSession(ctx context.Context, userID, sessionID string) error {
	return execAffected(ctx, repo.db, "DELETE FROM rbac_sessions WHERE user_id=$1 AND id=$2", ErrRBACNotFound, userID, sessionID)
}

// Logout 删除指定令牌哈希对应的会话。
func (repo *RBACRepository) Logout(ctx context.Context, hash string) error {
	_, err := repo.db.ExecContext(ctx, "DELETE FROM rbac_sessions WHERE token_hash=$1", hash)
	return err
}

// RevokeSessions 撤销指定用户的全部会话。
func (repo *RBACRepository) RevokeSessions(ctx context.Context, id string) error {
	if repo.pool != nil {
		return repo.Write(ctx, func(txRepo *RBACRepository) error { return txRepo.RevokeSessions(ctx, id) })
	}
	if forUp := repo.db.Dialect().ForUpdate(); forUp != "" {
		if _, err := repo.db.ExecContext(ctx, "SELECT id FROM rbac_users WHERE id=$1"+forUp, id); err != nil {
			return err
		}
	}
	_, err := repo.db.ExecContext(ctx, "DELETE FROM rbac_sessions WHERE user_id=$1", id)
	return err
}

// LoginState 返回十五分钟窗口内的失败次数和锁定时间。
func (repo *RBACRepository) LoginState(ctx context.Context, username string) (model.RBACLoginState, error) {
	var (
		state       model.RBACLoginState
		windowStart time.Time
	)
	cutoff := dbTime(repo.db, time.Now().UTC().Add(-15*time.Minute))
	err := repo.db.QueryRowContext(ctx,
		"SELECT failures, window_start FROM rbac_login_attempts WHERE username=$1 AND window_start>$2",
		username, cutoff).Scan(&state.Failures, database.ScanTime(&windowStart))
	if errors.Is(rbacError(err), ErrRBACNotFound) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if state.Failures >= 5 {
		lockedUntil := windowStart.Add(15 * time.Minute)
		state.LockedUntil = &lockedUntil
	}
	return state, nil
}

// UnlockLogin 与登录使用相同的账户锁清除失败计数，必须在锁定用户行之前调用。
func (repo *RBACRepository) UnlockLogin(ctx context.Context, username string) error {
	if lockSQL := repo.db.Dialect().AdvisoryXactLockKeyedSQL(); lockSQL != "" {
		if _, err := repo.db.ExecContext(ctx, lockSQL, username, int64(73912)); err != nil {
			return err
		}
	}
	_, err := repo.db.ExecContext(ctx, "DELETE FROM rbac_login_attempts WHERE username=$1", username)
	return err
}

// Login 按用户名串行校验凭据并累计失败次数，成功时以事务写入会话和审计。
func (repo *RBACRepository) Login(ctx context.Context, username, tokenHash string, ttl time.Duration, maxSessions int, verify func(string) bool) (model.RBACSession, error) {
	var session model.RBACSession
	if repo.pool == nil {
		return session, errNilPool
	}
	tx, err := repo.pool.BeginTx(ctx, nil)
	if err != nil {
		return session, err
	}
	defer func() { _ = tx.Rollback() }()
	d := tx.Dialect()
	now := time.Now().UTC()
	nowArg := database.TimeArg(d, now)
	cutoff15m := database.TimeArg(d, now.Add(-15*time.Minute))
	cutoff1h := database.TimeArg(d, now.Add(-time.Hour))

	if lockSQL := d.AdvisoryXactLockKeyedSQL(); lockSQL != "" {
		if _, err = tx.ExecContext(ctx, lockSQL, username, int64(73912)); err != nil {
			return session, err
		}
	}
	if _, err = tx.ExecContext(ctx,
		"DELETE FROM rbac_login_attempts WHERE username IN (SELECT username FROM rbac_login_attempts WHERE window_start < $1 ORDER BY window_start, username LIMIT 100"+d.ForUpdateSkipLocked()+")",
		cutoff1h); err != nil {
		return session, err
	}
	if _, err = tx.ExecContext(ctx,
		"INSERT INTO rbac_login_attempts(username, failures, window_start) VALUES($1, 0, $2) ON CONFLICT(username) DO UPDATE SET failures=CASE WHEN rbac_login_attempts.window_start<=$3 THEN 0 ELSE rbac_login_attempts.failures END, window_start=CASE WHEN rbac_login_attempts.window_start<=$3 THEN $2 ELSE rbac_login_attempts.window_start END",
		username, nowArg, cutoff15m); err != nil {
		return session, err
	}
	var failures int
	if err = tx.QueryRowContext(ctx, "SELECT failures FROM rbac_login_attempts WHERE username=$1", username).Scan(&failures); err != nil {
		return session, err
	}
	if failures >= 5 {
		return session, ErrRBACThrottled
	}
	user, err := scanRBACUser(tx.QueryRowContext(ctx,
		"SELECT "+rbacUserColumns+" FROM rbac_users WHERE username=$1 AND deleted_at IS NULL"+d.ForUpdate(), username))
	if err != nil && !errors.Is(err, ErrRBACNotFound) {
		return session, err
	}
	if !verify(user.PasswordHash) || !user.Enabled || err != nil {
		if _, err = tx.ExecContext(ctx, "UPDATE rbac_login_attempts SET failures=failures+1 WHERE username=$1", username); err != nil {
			return session, err
		}
		if err = tx.Commit(); err != nil {
			return session, err
		}
		return session, ErrRBACUnauthorized
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM rbac_login_attempts WHERE username=$1", username); err != nil {
		return session, err
	}
	if _, err = tx.ExecContext(ctx,
		"DELETE FROM rbac_sessions WHERE token_hash IN (SELECT token_hash FROM rbac_sessions WHERE expires_at<=$1 ORDER BY expires_at, token_hash LIMIT 100"+d.ForUpdateSkipLocked()+")",
		nowArg); err != nil {
		return session, err
	}
	if maxSessions < 1 || ttl <= 0 {
		return session, errors.New("invalid session policy")
	}
	if _, err = tx.ExecContext(ctx,
		"DELETE FROM rbac_sessions WHERE user_id=$1 AND id IN (SELECT id FROM rbac_sessions WHERE user_id=$1 ORDER BY created_at DESC, id DESC "+d.OffsetOnlyClause(2)+")",
		user.ID, maxSessions-1); err != nil {
		return session, err
	}
	expiresAt := now.Add(ttl)
	if err = tx.QueryRowContext(ctx,
		"INSERT INTO rbac_sessions(id, token_hash, user_id, expires_at, created_at) VALUES($1,$2,$3,$4,$5) RETURNING expires_at",
		uuid.NewString(), tokenHash, user.ID, database.TimeArg(d, expiresAt), nowArg).Scan(database.ScanTime(&session.ExpiresAt)); err != nil {
		return session, err
	}
	if err = (&RBACRepository{db: tx}).Audit(ctx, user.ID, "auth.login", user.ID); err != nil {
		return session, err
	}
	session.MustChangePassword = user.MustChangePassword
	return session, tx.Commit()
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
		user, err := scanRBACUser(repo.db.QueryRowContext(ctx, "SELECT "+rbacUserColumns+" FROM rbac_users WHERE "+col+"=$1 AND deleted_at IS NULL", target))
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
		entry, err := scanRBACEntry(repo.db.QueryRowContext(ctx, "SELECT "+rbacEntryColumns+" FROM "+table+" WHERE "+col+"=$1", target))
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
	if _, err := uuid.Parse(id); err != nil {
		return nil, nil
	}
	var uid, username, displayName string
	err := repo.db.QueryRowContext(ctx, "SELECT id, username, display_name FROM rbac_users WHERE id=$1", id).Scan(&uid, &username, &displayName)
	if database.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(map[string]string{
		"id":           uid,
		"username":     username,
		"display_name": displayName,
	})
	return payload, err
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
	_, err = repo.db.ExecContext(ctx,
		"INSERT INTO rbac_audit_logs(actor_id,action,target_id,execution_source,request_id,details,created_at) VALUES($1,$2,$3,$4,$5,$6,$7)",
		trimNullArg(actor), action, target, model.ExecutionSourceFromContext(ctx), model.RequestIDFromContext(ctx), string(payload), dbTime(repo.db, time.Now().UTC()))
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
	d := repo.db.Dialect()
	conds := []string{"1=1"}
	var args []any
	addArg := func(v any) int { args = append(args, v); return len(args) }
	if q.Search != "" {
		conds = append(conds, d.AuditSearchExpr(addArg(q.Search)))
	}
	if q.ActorID != "" {
		conds = append(conds, fmt.Sprintf("actor_id = $%d", addArg(q.ActorID)))
	}
	if q.Action != "" {
		conds = append(conds, fmt.Sprintf("action = $%d", addArg(q.Action)))
	}
	if q.TargetID != "" {
		conds = append(conds, fmt.Sprintf("target_id = $%d", addArg(q.TargetID)))
	}
	if src := strings.TrimSpace(q.ExecutionSource); src != "" {
		conds = append(conds, fmt.Sprintf("execution_source = $%d", addArg(src)))
	}
	if q.From != nil {
		conds = append(conds, fmt.Sprintf("created_at >= $%d", addArg(database.TimeArg(d, *q.From))))
	}
	if q.To != nil {
		conds = append(conds, fmt.Sprintf("created_at < $%d", addArg(database.TimeArg(d, *q.To))))
	}
	filter := " FROM rbac_audit_logs WHERE " + strings.Join(conds, " AND ")
	return queryPage(ctx, repo.db, "id,actor_id,action,target_id,execution_source,request_id,created_at,details", filter, "id DESC", q.Page, q.PageSize,
		func(row database.Row) (model.RBACAudit, error) {
			var a model.RBACAudit
			return a, row.Scan(&a.ID, &a.ActorID, &a.Action, &a.TargetID, &a.ExecutionSource, &a.RequestID,
				database.ScanTime(&a.CreatedAt), database.ScanRawJSON(&a.Details))
		}, args...)
}
