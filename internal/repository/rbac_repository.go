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
	// ErrRBACNotFound 表示授权资源不存在。
	ErrRBACNotFound = errors.New("rbac resource not found")
	// ErrRBACConflict 表示资源重复或存在关联约束冲突。
	ErrRBACConflict = errors.New("rbac conflict")
	// ErrRBACUnauthorized 表示登录凭据无效或用户不可用。
	ErrRBACUnauthorized = errors.New("invalid credentials")
	// ErrRBACThrottled 表示登录失败次数达到限流阈值。
	ErrRBACThrottled = errors.New("too many login attempts")
)

type rbacDB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// RBACRepository 提供用户、角色、权限及登录会话的数据访问。
type RBACRepository struct {
	db   rbacDB
	pool *pgxpool.Pool
}

// NewRBACRepository 使用连接池创建授权仓储。
func NewRBACRepository(pool *pgxpool.Pool) *RBACRepository {
	return &RBACRepository{db: pool, pool: pool}
}

// Write 在持有授权写锁的事务中执行操作，失败时回滚。
func (repo *RBACRepository) Write(ctx context.Context, operation func(*RBACRepository) error) error {
	transaction, err := repo.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer rollbackRBAC(transaction)
	if _, err = transaction.Exec(ctx, "SELECT pg_advisory_xact_lock(781924036)"); err != nil {
		return err
	}
	if err = operation(&RBACRepository{db: transaction}); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func rollbackRBAC(transaction pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = transaction.Rollback(ctx)
}

const rbacUserColumns = "id::text, username, display_name, password_hash, enabled, version, created_at, updated_at, must_change_password"
const rbacEntryColumns = "id::text, code, name, description, enabled, builtin, version, created_at, updated_at"

func scanRBACUser(row pgx.Row) (model.RBACUser, error) {
	var user model.RBACUser
	err := row.Scan(&user.ID, &user.Username, &user.DisplayName, &user.PasswordHash, &user.Enabled, &user.Version, &user.CreatedAt, &user.UpdatedAt, &user.MustChangePassword)
	return user, rbacError(err)
}

func scanRBACEntry(row pgx.Row) (model.RBACEntry, error) {
	var entry model.RBACEntry
	err := row.Scan(&entry.ID, &entry.Code, &entry.Name, &entry.Description, &entry.Enabled, &entry.Builtin, &entry.Version, &entry.CreatedAt, &entry.UpdatedAt)
	return entry, rbacError(err)
}

func rbacError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrRBACNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23001", "23505", "23503":
			return ErrRBACConflict
		}
	}
	return err
}

func rbacTable(kind string) (string, error) {
	switch kind {
	case "roles":
		return "rbac_roles", nil
	case "permissions":
		return "rbac_permissions", nil
	default:
		return "", fmt.Errorf("unsupported RBAC resource: %s", kind)
	}
}

// User 根据 ID 查询未删除的用户。
func (repo *RBACRepository) User(ctx context.Context, id string) (model.RBACUser, error) {
	return scanRBACUser(repo.db.QueryRow(ctx, "SELECT "+rbacUserColumns+" FROM rbac_users WHERE id=$1 AND deleted_at IS NULL", id))
}

// Users 按搜索条件分页查询未删除的用户。
func (repo *RBACRepository) Users(ctx context.Context, query model.RBACQuery) (model.RBACPage[model.RBACUser], error) {
	page := model.RBACPage[model.RBACUser]{Items: []model.RBACUser{}, Page: query.Page, PageSize: query.PageSize}
	filter := " FROM rbac_users WHERE deleted_at IS NULL AND ($1='' OR strpos(lower(username), lower($1))>0 OR strpos(lower(display_name), lower($1))>0) AND ($2::boolean IS NULL OR enabled=$2) AND (NULLIF($3,'')::uuid IS NULL OR (id IN (SELECT user_id FROM rbac_user_roles WHERE role_id=NULLIF($3,'')::uuid))=COALESCE($4::boolean,true))"
	if err := repo.db.QueryRow(ctx, "SELECT count(*)"+filter, query.Search, query.Enabled, query.RoleID, query.Assigned).Scan(&page.Total); err != nil {
		return page, err
	}
	rows, err := repo.db.Query(ctx, "SELECT "+rbacUserColumns+filter+" ORDER BY created_at DESC, id DESC LIMIT $5 OFFSET $6", query.Search, query.Enabled, query.RoleID, query.Assigned, query.PageSize, (query.Page-1)*query.PageSize)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		user, err := scanRBACUser(rows)
		if err != nil {
			return page, err
		}
		page.Items = append(page.Items, user)
	}
	return page, rows.Err()
}

// CreateUser 使用已校验的输入和密码哈希创建用户。
func (repo *RBACRepository) CreateUser(ctx context.Context, input model.RBACUserInput, hash string) (model.RBACUser, error) {
	return scanRBACUser(repo.db.QueryRow(ctx, "INSERT INTO rbac_users(username, display_name, password_hash, enabled, must_change_password) VALUES($1,$2,$3,$4,$5) RETURNING "+rbacUserColumns, input.Username, input.DisplayName, hash, *input.Enabled, *input.MustChangePassword))
}

// UpdateUser 更新用户资料和启用状态，并递增版本。
func (repo *RBACRepository) UpdateUser(ctx context.Context, id string, input model.RBACUserInput) (model.RBACUser, error) {
	return scanRBACUser(repo.db.QueryRow(ctx, "UPDATE rbac_users SET display_name=$2, enabled=$3, version=version+1, updated_at=now() WHERE id=$1 AND deleted_at IS NULL RETURNING "+rbacUserColumns, id, input.DisplayName, *input.Enabled))
}

// DeleteUser 软删除用户并移除角色和会话，需在 Write 事务中调用。
func (repo *RBACRepository) DeleteUser(ctx context.Context, id string) error {
	_, err := repo.db.Exec(ctx, "UPDATE rbac_users SET deleted_at=now(), enabled=false, version=version+1, updated_at=now() WHERE id=$1", id)
	if err != nil {
		return err
	}
	if _, err = repo.db.Exec(ctx, "DELETE FROM rbac_user_roles WHERE user_id=$1", id); err != nil {
		return err
	}
	return repo.RevokeSessions(ctx, id)
}

// SetPassword 更新密码哈希并撤销会话，需在 Write 事务中调用。
func (repo *RBACRepository) SetPassword(ctx context.Context, id, hash string, mustChange bool) error {
	_, err := repo.db.Exec(ctx, "UPDATE rbac_users SET password_hash=$2, must_change_password=$3, version=version+1, updated_at=now() WHERE id=$1", id, hash, mustChange)
	if err != nil {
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
func (repo *RBACRepository) Entries(ctx context.Context, kind string, query model.RBACQuery) (model.RBACPage[model.RBACEntry], error) {
	page := model.RBACPage[model.RBACEntry]{Items: []model.RBACEntry{}, Page: query.Page, PageSize: query.PageSize}
	table, err := rbacTable(kind)
	if err != nil {
		return page, err
	}
	filter := " FROM " + table + " WHERE ($1='' OR strpos(lower(code), lower($1))>0 OR strpos(lower(name), lower($1))>0) AND ($2::boolean IS NULL OR enabled=$2)"
	if err = repo.db.QueryRow(ctx, "SELECT count(*)"+filter, query.Search, query.Enabled).Scan(&page.Total); err != nil {
		return page, err
	}
	rows, err := repo.db.Query(ctx, "SELECT "+rbacEntryColumns+filter+" ORDER BY created_at DESC, id DESC LIMIT $3 OFFSET $4", query.Search, query.Enabled, query.PageSize, (query.Page-1)*query.PageSize)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		entry, err := scanRBACEntry(rows)
		if err != nil {
			return page, err
		}
		page.Items = append(page.Items, entry)
	}
	return page, rows.Err()
}

// SaveEntry 创建或更新角色或权限，ID 为空时执行创建。
func (repo *RBACRepository) SaveEntry(ctx context.Context, kind, id string, input model.RBACEntryInput) (model.RBACEntry, error) {
	table, err := rbacTable(kind)
	if err != nil {
		return model.RBACEntry{}, err
	}
	if id == "" {
		return scanRBACEntry(repo.db.QueryRow(ctx, "INSERT INTO "+table+"(code,name,description,enabled) VALUES($1,$2,$3,$4) RETURNING "+rbacEntryColumns, input.Code, input.Name, input.Description, *input.Enabled))
	}
	return scanRBACEntry(repo.db.QueryRow(ctx, "UPDATE "+table+" SET name=$2, description=$3, enabled=$4, version=version+1, updated_at=now() WHERE id=$1 RETURNING "+rbacEntryColumns, id, input.Name, input.Description, *input.Enabled))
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
	var statement string
	switch kind {
	case "users":
		statement = "SELECT " + rbacEntryColumns + " FROM rbac_roles WHERE id IN (SELECT role_id FROM rbac_user_roles WHERE user_id=$1) ORDER BY code"
	case "roles":
		statement = "SELECT " + rbacEntryColumns + " FROM rbac_permissions WHERE id IN (SELECT permission_id FROM rbac_role_permissions WHERE role_id=$1) ORDER BY code"
	default:
		return nil, errors.New("invalid binding resource")
	}
	rows, err := repo.db.Query(ctx, statement, id)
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
	return entries, rows.Err()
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

// Bootstrap 在尚无用户时以事务创建首位超级管理员并记录审计。
func (repo *RBACRepository) Bootstrap(ctx context.Context, input model.RBACUserInput, hash string) (model.RBACUser, error) {
	var user model.RBACUser
	err := repo.Write(ctx, func(transaction *RBACRepository) error {
		var count int
		if err := transaction.db.QueryRow(ctx, "SELECT count(*) FROM rbac_users").Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return ErrRBACConflict
		}
		var err error
		user, err = transaction.CreateUser(ctx, input, hash)
		if err != nil {
			return err
		}
		if _, err = transaction.db.Exec(ctx, "INSERT INTO rbac_user_roles(user_id, role_id) SELECT $1,id FROM rbac_roles WHERE code='superadmin'", user.ID); err != nil {
			return err
		}
		return transaction.Audit(ctx, user.ID, "bootstrap", user.ID)
	})
	return user, err
}

// Audit 写入操作审计及上下文中的请求标识。
func (repo *RBACRepository) Audit(ctx context.Context, actor, action, target string, details ...any) error {
	snapshot, err := repo.auditUser(ctx, actor)
	if err != nil {
		return err
	}
	return repo.audit(ctx, actor, action, target, snapshot, details...)
}

func (repo *RBACRepository) audit(ctx context.Context, actor, action, target string, snapshot json.RawMessage, details ...any) error {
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
	if err := repo.auditIdentities(ctx, actor, action, target, data, snapshot); err != nil {
		return err
	}
	executionSource := model.ExecutionSourceFromContext(ctx)
	if aiMeta, ok := model.AIContextFromContext(ctx); ok && aiMeta.Source != "" && aiMeta.Source != model.ExecutionSourceHuman {
		if rawAI, marshalErr := json.Marshal(aiMeta); marshalErr == nil {
			data["ai"] = rawAI
		}
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = repo.db.Exec(ctx, "INSERT INTO rbac_audit_logs(actor_id,action,target_id,execution_source,request_id,details,created_at) VALUES(NULLIF($1,'')::uuid,$2,$3,$4,$5,$6,statement_timestamp())", actor, action, target, executionSource, model.RequestIDFromContext(ctx), payload)
	return err
}

// Audits 按操作、目标标识或执行来源分页查询审计记录。
func (repo *RBACRepository) Audits(ctx context.Context, query model.RBACQuery) (model.RBACPage[model.RBACAudit], error) {
	page := model.RBACPage[model.RBACAudit]{Items: []model.RBACAudit{}, Page: query.Page, PageSize: query.PageSize}
	filter := ` FROM rbac_audit_logs WHERE ($1='' OR EXISTS (
		SELECT 1 FROM jsonb_path_query(details, 'strict $.** ? (@.type() == "object")') AS snapshot(value)
		CROSS JOIN LATERAL (VALUES (value->>'username'), (value->>'display_name'), (value->>'name'), (value->>'code')) AS field(value)
		WHERE strpos(lower(field.value), lower($1))>0
	)) AND (NULLIF($2,'')::uuid IS NULL OR actor_id=NULLIF($2,'')::uuid)
	AND ($3='' OR action=$3) AND ($4='' OR target_id=$4)
	AND ($5='' OR execution_source=$5)
	AND ($6::timestamptz IS NULL OR created_at >= $6) AND ($7::timestamptz IS NULL OR created_at < $7)`
	args := []any{query.Search, query.ActorID, query.Action, query.TargetID, strings.TrimSpace(query.ExecutionSource), query.From, query.To}
	if err := repo.db.QueryRow(ctx, "SELECT count(*)"+filter, args...).Scan(&page.Total); err != nil {
		return page, err
	}
	rows, err := repo.db.Query(ctx, "SELECT id,actor_id::text,action,target_id,execution_source,request_id,created_at,details"+filter+" ORDER BY id DESC LIMIT $8 OFFSET $9", append(args, query.PageSize, (query.Page-1)*query.PageSize)...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var audit model.RBACAudit
		if err := rows.Scan(&audit.ID, &audit.ActorID, &audit.Action, &audit.TargetID, &audit.ExecutionSource, &audit.RequestID, &audit.CreatedAt, &audit.Details); err != nil {
			return page, err
		}
		page.Items = append(page.Items, audit)
	}
	return page, rows.Err()
}

// SessionUserWithRole 根据未过期会话的令牌哈希查询有效用户及其有效角色编码（优先 superadmin）。
func (repo *RBACRepository) SessionUserWithRole(ctx context.Context, hash string) (model.RBACUser, string, error) {
	row := repo.db.QueryRow(ctx, `
		SELECT `+rbacUserColumns+`, COALESCE((
			SELECT r.code
			FROM rbac_user_roles ur
			JOIN rbac_roles r ON r.id = ur.role_id
			WHERE ur.user_id = rbac_users.id AND r.enabled
			ORDER BY CASE WHEN r.code = 'superadmin' THEN 0 ELSE 1 END, r.created_at ASC, r.id ASC
			LIMIT 1
		), '')
		FROM rbac_users
		WHERE enabled AND deleted_at IS NULL
		  AND id=(SELECT user_id FROM rbac_sessions WHERE token_hash=$1 AND expires_at>statement_timestamp())
	`, hash)
	var (
		user model.RBACUser
		role string
	)
	err := row.Scan(
		&user.ID, &user.Username, &user.DisplayName, &user.PasswordHash,
		&user.Enabled, &user.Version, &user.CreatedAt, &user.UpdatedAt, &user.MustChangePassword,
		&role,
	)
	return user, role, rbacError(err)
}

// SessionUser 根据未过期会话的令牌哈希查询有效用户。
func (repo *RBACRepository) SessionUser(ctx context.Context, hash string) (model.RBACUser, error) {
	user, _, err := repo.SessionUserWithRole(ctx, hash)
	return user, err
}

// Logout 删除指定令牌哈希对应的会话。
func (repo *RBACRepository) Logout(ctx context.Context, hash string) error {
	_, err := repo.db.Exec(ctx, "DELETE FROM rbac_sessions WHERE token_hash=$1", hash)
	return err
}

// RevokeSessions 撤销指定用户的全部会话。
func (repo *RBACRepository) RevokeSessions(ctx context.Context, id string) error {
	if repo.pool != nil {
		return repo.Write(ctx, func(transaction *RBACRepository) error { return transaction.RevokeSessions(ctx, id) })
	}
	if _, err := repo.db.Exec(ctx, "SELECT id FROM rbac_users WHERE id=$1 FOR UPDATE", id); err != nil {
		return err
	}
	_, err := repo.db.Exec(ctx, "DELETE FROM rbac_sessions WHERE user_id=$1", id)
	return err
}

// Login 按用户名串行校验凭据并累计失败次数，成功时以事务写入会话和审计。
func (repo *RBACRepository) Login(ctx context.Context, username, tokenHash string, ttl time.Duration, maxSessions int, verify func(string) bool) (model.RBACSession, error) {
	var session model.RBACSession
	transaction, err := repo.pool.Begin(ctx)
	if err != nil {
		return session, err
	}
	defer rollbackRBAC(transaction)
	if _, err = transaction.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 73912))", username); err != nil {
		return session, err
	}
	if _, err = transaction.Exec(ctx, `DELETE FROM rbac_login_attempts WHERE username IN (SELECT username FROM rbac_login_attempts WHERE window_start < statement_timestamp()-interval '1 hour' ORDER BY window_start, username LIMIT 100 FOR UPDATE SKIP LOCKED)`); err != nil {
		return session, err
	}
	if _, err = transaction.Exec(ctx, `INSERT INTO rbac_login_attempts(username, window_start) VALUES($1, statement_timestamp()) ON CONFLICT(username) DO UPDATE SET failures=CASE WHEN rbac_login_attempts.window_start<=statement_timestamp()-interval '15 minutes' THEN 0 ELSE rbac_login_attempts.failures END, window_start=CASE WHEN rbac_login_attempts.window_start<=statement_timestamp()-interval '15 minutes' THEN statement_timestamp() ELSE rbac_login_attempts.window_start END`, username); err != nil {
		return session, err
	}
	var failures int
	if err = transaction.QueryRow(ctx, "SELECT failures FROM rbac_login_attempts WHERE username=$1", username).Scan(&failures); err != nil {
		return session, err
	}
	if failures >= 5 {
		return session, ErrRBACThrottled
	}
	user, err := scanRBACUser(transaction.QueryRow(ctx, "SELECT "+rbacUserColumns+" FROM rbac_users WHERE username=$1 AND deleted_at IS NULL FOR UPDATE", username))
	if err != nil && !errors.Is(err, ErrRBACNotFound) {
		return session, err
	}
	valid := verify(user.PasswordHash)
	if !valid || !user.Enabled || err != nil {
		if _, err = transaction.Exec(ctx, "UPDATE rbac_login_attempts SET failures=failures+1 WHERE username=$1", username); err != nil {
			return session, err
		}
		if err = transaction.Commit(ctx); err != nil {
			return session, err
		}
		return session, ErrRBACUnauthorized
	}
	if _, err = transaction.Exec(ctx, "DELETE FROM rbac_login_attempts WHERE username=$1", username); err != nil {
		return session, err
	}
	if _, err = transaction.Exec(ctx, `DELETE FROM rbac_sessions WHERE token_hash IN (SELECT token_hash FROM rbac_sessions WHERE expires_at<=statement_timestamp() ORDER BY expires_at, token_hash LIMIT 100 FOR UPDATE SKIP LOCKED)`); err != nil {
		return session, err
	}
	if maxSessions < 1 || ttl <= 0 {
		return session, errors.New("invalid session policy")
	}
	if _, err = transaction.Exec(ctx, "DELETE FROM rbac_sessions WHERE user_id=$1 AND id IN (SELECT id FROM rbac_sessions WHERE user_id=$1 ORDER BY created_at DESC, id DESC OFFSET $2)", user.ID, maxSessions-1); err != nil {
		return session, err
	}
	if err = transaction.QueryRow(ctx, "INSERT INTO rbac_sessions(token_hash,user_id,expires_at,created_at) VALUES($1,$2,statement_timestamp()+$3*interval '1 second',statement_timestamp()) RETURNING expires_at", tokenHash, user.ID, int64(ttl/time.Second)).Scan(&session.ExpiresAt); err != nil {
		return session, err
	}
	if err = (&RBACRepository{db: transaction}).Audit(ctx, user.ID, "auth.login", user.ID); err != nil {
		return session, err
	}
	session.MustChangePassword = user.MustChangePassword
	return session, transaction.Commit(ctx)
}
