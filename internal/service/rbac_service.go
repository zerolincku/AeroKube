package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/response"

	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"
)

var rbacUsernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{2,63}$`)
var rbacCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_.:-]{1,63}$`)

const rbacDummyHash = "$2a$12$R9h/cIPz0gi.URNNX3kh2OPST9/PgBkqquzi.Ss7KIUgO2t0jWMUW"

// RBACService 实现实时授权、管理员保护及受限权限委派。
type RBACService struct {
	repo    *repository.RBACRepository
	options RBACOptions
}

// RBACOptions 配置会话策略，零值使用十二小时和十个会话。
type RBACOptions struct {
	SessionTTL  time.Duration
	MaxSessions int
}

// NewRBACService 创建业务服务。
func NewRBACService(repo *repository.RBACRepository, options ...RBACOptions) *RBACService {
	policy := RBACOptions{SessionTTL: 12 * time.Hour, MaxSessions: 10}
	if len(options) > 0 {
		if options[0].SessionTTL > 0 {
			policy.SessionTTL = options[0].SessionTTL
		}
		if options[0].MaxSessions > 0 {
			policy.MaxSessions = options[0].MaxSessions
		}
	}
	return &RBACService{repo: repo, options: policy}
}

func rbacServiceError(err error) error {
	switch {
	case errors.Is(err, repository.ErrRBACNotFound):
		return response.NotFound("资源不存在")
	case errors.Is(err, repository.ErrRBACConflict):
		return response.New(http.StatusConflict, "CONFLICT", "资源已存在、正在被引用或初始化已完成", nil)
	case errors.Is(err, repository.ErrRBACUnauthorized):
		return response.New(http.StatusUnauthorized, "UNAUTHORIZED", "用户名或密码错误", nil)
	case errors.Is(err, repository.ErrRBACThrottled):
		return response.New(http.StatusTooManyRequests, "LOGIN_THROTTLED", "登录尝试过多，请在15分钟后重试", nil)
	default:
		return err
	}
}

func rbacForbidden() error {
	return response.New(http.StatusForbidden, "FORBIDDEN", "没有操作权限", nil)
}

func rbacVersion(actual, expected int64) error {
	if expected < 1 {
		return response.BadRequest("version 必须为正整数", nil)
	}
	if actual != expected {
		return response.New(http.StatusConflict, "VERSION_CONFLICT", "数据已变更，请刷新后重试", nil)
	}
	return nil
}

func rbacID(id string) error {
	var value pgtype.UUID
	if len(id) != 36 || value.Scan(id) != nil {
		return response.BadRequest("无效的 UUID", nil)
	}
	return nil
}

func rbacQuery(query model.RBACQuery) (model.RBACQuery, error) {
	if strings.ContainsRune(query.Search+query.Action+query.TargetID, '\x00') || len(query.Action) > 128 || len(query.TargetID) > 128 {
		return query, response.BadRequest("搜索参数包含非法字符或过长", nil)
	}
	for _, id := range []string{query.RoleID, query.ActorID} {
		if id != "" {
			if err := rbacID(id); err != nil {
				return query, err
			}
		}
	}
	if query.From != nil && query.To != nil && !query.From.Before(*query.To) {
		return query, response.BadRequest("from 必须早于 to", nil)
	}
	if query.Page == 0 {
		query.Page = 1
	}
	if query.PageSize == 0 {
		query.PageSize = 20
	}
	if query.Page < 1 || query.Page > 1000000 || query.PageSize < 1 || query.PageSize > 100 || len(query.Search) > 128 {
		return query, response.BadRequest("分页或搜索参数非法，page_size 范围为1到100", nil)
	}
	return query, nil
}

func rbacPassword(password string) (string, error) {
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 12 || len(password) > 72 || strings.TrimSpace(password) == "" {
		return "", response.BadRequest("密码至少12个字符且不超过72字节", nil)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	return string(hash), err
}

func rbacUserInput(input model.RBACUserInput, create bool) (model.RBACUserInput, error) {
	input.Username = strings.ToLower(strings.TrimSpace(input.Username))
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	if create && !rbacUsernamePattern.MatchString(input.Username) {
		return input, response.BadRequest("用户名需为3到64位小写字母、数字、点、下划线或连字符", nil)
	}
	if !create && (input.Username != "" || input.Password != "" || input.MustChangePassword != nil) {
		return input, response.BadRequest("用户名不可更改，密码请使用专用接口", nil)
	}
	if !rbacText(input.DisplayName, 128) {
		return input, response.BadRequest("display_name 过长", nil)
	}
	if input.Enabled == nil {
		if !create {
			return input, response.BadRequest("enabled 必填", nil)
		}
		enabled := true
		input.Enabled = &enabled
	}
	if create && input.MustChangePassword == nil {
		required := true
		input.MustChangePassword = &required
	}
	return input, nil
}

func rbacText(value string, maxLength int) bool {
	return utf8.ValidString(value) && !strings.ContainsRune(value, '\x00') && utf8.RuneCountInString(value) <= maxLength
}

func rbacEntryInput(input model.RBACEntryInput, create bool) (model.RBACEntryInput, error) {
	input.Name = strings.TrimSpace(input.Name)
	if (create && !rbacCodePattern.MatchString(input.Code)) || (!create && input.Code != "") {
		return input, response.BadRequest("code 创建时必填且需为2到64位小写标识，创建后不可修改", nil)
	}
	if input.Name == "" || !rbacText(input.Name, 128) || !rbacText(input.Description, 1024) {
		return input, response.BadRequest("名称或描述长度非法", nil)
	}
	if input.Enabled == nil {
		if !create {
			return input, response.BadRequest("enabled 必填", nil)
		}
		enabled := true
		input.Enabled = &enabled
	}
	return input, nil
}

// Bootstrap 仅在用户表为空时创建首个管理员，供本地命令使用。
func (service *RBACService) Bootstrap(ctx context.Context, input model.RBACUserInput) (model.RBACUser, error) {
	required := false
	input.MustChangePassword = &required
	input, err := rbacUserInput(input, true)
	if err != nil {
		return model.RBACUser{}, err
	}
	if !*input.Enabled {
		return model.RBACUser{}, response.BadRequest("初始管理员必须启用", nil)
	}
	hash, err := rbacPassword(input.Password)
	if err != nil {
		return model.RBACUser{}, err
	}
	user, err := service.repo.Bootstrap(ctx, input, hash)
	return user, rbacServiceError(err)
}

func rbacTokenHash(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

// Login 验证密码并按配置的期限和数量上限创建随机会话。
func (service *RBACService) Login(ctx context.Context, input model.RBACLogin) (model.RBACSession, error) {
	input.Username = strings.ToLower(strings.TrimSpace(input.Username))
	if !rbacUsernamePattern.MatchString(input.Username) || len(input.Password) > 72 || input.Password == "" {
		return model.RBACSession{}, rbacServiceError(repository.ErrRBACUnauthorized)
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return model.RBACSession{}, err
	}
	token := hex.EncodeToString(secret)
	session, err := service.repo.Login(ctx, input.Username, rbacTokenHash(token), service.options.SessionTTL, service.options.MaxSessions, func(hash string) bool {
		if hash == "" {
			hash = rbacDummyHash
		}
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(input.Password)) == nil
	})
	if err != nil {
		return model.RBACSession{}, rbacServiceError(err)
	}
	session.AccessToken, session.TokenType = token, "Bearer"
	return session, nil
}

// Authenticate 验证令牌、会话有效期及用户启用状态。
func (service *RBACService) Authenticate(ctx context.Context, token string) (model.UserContext, error) {
	if len(token) != 64 {
		return model.UserContext{}, rbacServiceError(repository.ErrRBACUnauthorized)
	}
	if _, err := hex.DecodeString(token); err != nil {
		return model.UserContext{}, rbacServiceError(repository.ErrRBACUnauthorized)
	}
	user, role, err := service.repo.SessionUserWithRole(ctx, rbacTokenHash(token))
	if errors.Is(err, repository.ErrRBACNotFound) {
		err = repository.ErrRBACUnauthorized
	}
	return model.UserContext{
		UserID:             user.ID,
		Username:           user.Username,
		Role:               role,
		SessionHash:        rbacTokenHash(token),
		MustChangePassword: user.MustChangePassword,
	}, rbacServiceError(err)
}

// Authorize 按数据库当前状态检查用户权限。
func (service *RBACService) Authorize(ctx context.Context, permission string) error {
	return rbacAuthorize(ctx, service.repo, permission)
}

func rbacAuthorize(ctx context.Context, repo *repository.RBACRepository, permission string) error {
	if _, err := rbacCurrentUser(ctx, repo, false); err != nil {
		return err
	}
	actor, ok := model.UserFromContext(ctx)
	if !ok || actor.UserID == "" {
		return rbacServiceError(repository.ErrRBACUnauthorized)
	}
	allowed, err := repo.HasPermission(ctx, actor.UserID, permission)
	if err != nil {
		return err
	}
	if !allowed {
		return rbacForbidden()
	}
	return nil
}

func (service *RBACService) mutate(ctx context.Context, permission, action, target string, operation func(*repository.RBACRepository) error, metadata ...map[string]any) error {
	err := service.repo.Write(ctx, func(transaction *repository.RBACRepository) error {
		if err := rbacAuthorize(ctx, transaction, permission); err != nil {
			return err
		}
		before, err := transaction.Snapshot(ctx, action, target)
		if err != nil {
			return err
		}
		if err := operation(transaction); err != nil {
			return err
		}
		count, err := transaction.AdminCount(ctx)
		if err != nil {
			return err
		}
		if count == 0 {
			return response.New(http.StatusConflict, "LAST_ADMIN", "必须保留至少一个启用的超级管理员", nil)
		}
		after, err := transaction.Snapshot(ctx, action, target)
		if err != nil {
			return err
		}
		actor, _ := model.UserFromContext(ctx)
		details := map[string]any{"before": before, "after": after}
		if len(metadata) > 0 {
			details["operation"] = metadata[0]
		}
		return transaction.Audit(ctx, actor.UserID, action, target, details)
	})
	return rbacServiceError(err)
}

// Me 返回当前用户及其角色、有效权限。
func (service *RBACService) Me(ctx context.Context) (model.RBACIdentity, error) {
	actor, ok := model.UserFromContext(ctx)
	if !ok {
		return model.RBACIdentity{}, rbacServiceError(repository.ErrRBACUnauthorized)
	}
	user, err := rbacCurrentUser(ctx, service.repo, true)
	if err != nil {
		return model.RBACIdentity{}, rbacServiceError(err)
	}
	roles, err := service.repo.Bindings(ctx, "users", actor.UserID)
	if err != nil {
		return model.RBACIdentity{}, err
	}
	permissions, err := service.repo.PermissionCodes(ctx, actor.UserID)
	return model.RBACIdentity{User: user, Roles: roles, Permissions: permissions}, err
}

// Logout 撤销当前会话。
func (service *RBACService) Logout(ctx context.Context, token string) error {
	return service.selfWrite(ctx, true, "auth.logout", func(transaction *repository.RBACRepository, _ model.RBACUser) error {
		actor, _ := model.UserFromContext(ctx)
		if rbacTokenHash(token) != actor.SessionHash {
			return rbacForbidden()
		}
		return transaction.Logout(ctx, actor.SessionHash)
	})
}

// Users 返回可过滤的用户分页列表。
func (service *RBACService) Users(ctx context.Context, query model.RBACQuery) (model.RBACPage[model.RBACUser], error) {
	if err := service.Authorize(ctx, "rbac.users.read"); err != nil {
		return model.RBACPage[model.RBACUser]{}, err
	}
	query, err := rbacQuery(query)
	if err != nil {
		return model.RBACPage[model.RBACUser]{}, err
	}
	return service.repo.Users(ctx, query)
}

// User 查询未删除用户详情。
func (service *RBACService) User(ctx context.Context, id string) (model.RBACUser, error) {
	if err := rbacID(id); err != nil {
		return model.RBACUser{}, err
	}
	if err := service.Authorize(ctx, "rbac.users.read"); err != nil {
		return model.RBACUser{}, err
	}
	user, err := service.repo.User(ctx, id)
	return user, rbacServiceError(err)
}

// UserPermissions 查询指定用户当前有效权限。
func (service *RBACService) UserPermissions(ctx context.Context, id string) ([]string, error) {
	if _, err := service.User(ctx, id); err != nil {
		return nil, err
	}
	return service.repo.PermissionCodes(ctx, id)
}

// RevokeUserSessions 撤销指定用户所有会话。
func (service *RBACService) RevokeUserSessions(ctx context.Context, id string, version int64) error {
	if err := rbacID(id); err != nil {
		return err
	}
	return service.mutate(ctx, "rbac.users.write", "users.sessions.revoke", id, func(transaction *repository.RBACRepository) error {
		user, err := transaction.User(ctx, id)
		if err != nil {
			return err
		}
		if err := rbacVersion(user.Version, version); err != nil {
			return err
		}
		if err := rbacManageUser(ctx, transaction, id); err != nil {
			return err
		}
		return transaction.RevokeSessions(ctx, id)
	})
}

// CreateUser 创建用户，默认不分配角色。
func (service *RBACService) CreateUser(ctx context.Context, input model.RBACUserInput) (model.RBACUser, error) {
	if err := service.Authorize(ctx, "rbac.users.write"); err != nil {
		return model.RBACUser{}, err
	}
	input, err := rbacUserInput(input, true)
	if err != nil {
		return model.RBACUser{}, err
	}
	hash, err := rbacPassword(input.Password)
	if err != nil {
		return model.RBACUser{}, err
	}
	var user model.RBACUser
	err = service.mutate(ctx, "rbac.users.write", "users.create", input.Username, func(transaction *repository.RBACRepository) error {
		var err error
		user, err = transaction.CreateUser(ctx, input, hash)
		if err == nil && input.RoleIDs != nil {
			if err = rbacApplyBindings(ctx, transaction, "users", user.ID, *input.RoleIDs); err != nil {
				return err
			}
			user, err = transaction.User(ctx, user.ID)
		}
		return err
	})
	return user, err
}

func rbacManageUser(ctx context.Context, repo *repository.RBACRepository, id string) error {
	roles, err := repo.Bindings(ctx, "users", id)
	if err != nil {
		return err
	}
	return rbacGrantRoles(ctx, repo, roles)
}

func rbacGrantRole(ctx context.Context, repo *repository.RBACRepository, role model.RBACEntry) error {
	return rbacGrantRoles(ctx, repo, []model.RBACEntry{role})
}

func rbacGrantRoles(ctx context.Context, repo *repository.RBACRepository, roles []model.RBACEntry) error {
	actor, _ := model.UserFromContext(ctx)
	admin, err := repo.IsAdmin(ctx, actor.UserID)
	if err != nil {
		return err
	}
	if admin {
		return nil
	}
	ids := make([]string, 0, len(roles))
	for _, role := range roles {
		if role.Builtin {
			return rbacForbidden()
		}
		ids = append(ids, role.ID)
	}
	codes, err := repo.AssignedPermissionCodes(ctx, ids)
	if err != nil {
		return err
	}
	return rbacGrantCodes(ctx, repo, codes)
}

func rbacGrantCodes(ctx context.Context, repo *repository.RBACRepository, codes []string) error {
	actor, _ := model.UserFromContext(ctx)
	admin, err := repo.IsAdmin(ctx, actor.UserID)
	if err != nil {
		return err
	}
	if admin {
		return nil
	}
	allowed, err := repo.PermissionCodes(ctx, actor.UserID)
	if err != nil {
		return err
	}
	set := make(map[string]bool, len(allowed))
	for _, code := range allowed {
		set[code] = true
	}
	for _, code := range codes {
		if !set[code] {
			return rbacForbidden()
		}
	}
	return nil
}

// UpdateUser 更新用户资料和状态，停用时撤销全部会话。
func (service *RBACService) UpdateUser(ctx context.Context, id string, input model.RBACUserInput) (model.RBACUser, error) {
	if err := rbacID(id); err != nil {
		return model.RBACUser{}, err
	}
	input, err := rbacUserInput(input, false)
	if err != nil {
		return model.RBACUser{}, err
	}
	var user model.RBACUser
	err = service.mutate(ctx, "rbac.users.write", "users.update", id, func(transaction *repository.RBACRepository) error {
		current, err := transaction.User(ctx, id)
		if err != nil {
			return err
		}
		if err := rbacVersion(current.Version, input.Version); err != nil {
			return err
		}
		if err := rbacManageUser(ctx, transaction, id); err != nil {
			return err
		}
		if input.RoleIDs != nil {
			if err = rbacApplyBindings(ctx, transaction, "users", id, *input.RoleIDs); err != nil {
				return err
			}
		}
		user, err = transaction.UpdateUser(ctx, id, input)
		if err != nil {
			return err
		}
		if !user.Enabled {
			return transaction.RevokeSessions(ctx, id)
		}
		return nil
	})
	return user, err
}

// DeleteUser 软删除用户并移除角色关联及会话。
func (service *RBACService) DeleteUser(ctx context.Context, id string, version int64) error {
	if err := rbacID(id); err != nil {
		return err
	}
	return service.mutate(ctx, "rbac.users.write", "users.delete", id, func(transaction *repository.RBACRepository) error {
		current, err := transaction.User(ctx, id)
		if err != nil {
			return err
		}
		if err := rbacVersion(current.Version, version); err != nil {
			return err
		}
		if err := rbacManageUser(ctx, transaction, id); err != nil {
			return err
		}
		return transaction.DeleteUser(ctx, id)
	})
}

// Password 修改或重置密码，同时撤销所有旧会话。
func (service *RBACService) Password(ctx context.Context, id string, input model.RBACPasswordInput, self bool) error {
	actor, err := rbacCurrentUser(ctx, service.repo, self)
	if err != nil {
		return err
	}
	if self {
		id = actor.ID
	}
	if err := rbacID(id); err != nil {
		return err
	}
	if self && input.MustChangePassword != nil {
		return response.BadRequest("自主改密不可设置 must_change_password", nil)
	}
	if !self {
		if err := service.Authorize(ctx, "rbac.users.write"); err != nil {
			return err
		}
		if err := rbacManageUser(ctx, service.repo, id); err != nil {
			return rbacServiceError(err)
		}
	}
	current, err := service.repo.User(ctx, id)
	if err != nil {
		return rbacServiceError(err)
	}
	if err := rbacVersion(current.Version, input.Version); err != nil {
		return err
	}
	if self && (len(input.CurrentPassword) > 72 || bcrypt.CompareHashAndPassword([]byte(current.PasswordHash), []byte(input.CurrentPassword)) != nil) {
		return rbacServiceError(repository.ErrRBACUnauthorized)
	}
	if bcrypt.CompareHashAndPassword([]byte(current.PasswordHash), []byte(input.NewPassword)) == nil {
		return response.BadRequest("新密码不可与原密码相同", nil)
	}
	hash, err := rbacPassword(input.NewPassword)
	if err != nil {
		return err
	}
	required := !self
	if !self && input.MustChangePassword != nil {
		required = *input.MustChangePassword
	}
	err = service.repo.Write(ctx, func(transaction *repository.RBACRepository) error {
		if _, err := rbacCurrentUser(ctx, transaction, self); err != nil {
			return err
		}
		if !self {
			if err := rbacAuthorize(ctx, transaction, "rbac.users.write"); err != nil {
				return err
			}
			if err := rbacManageUser(ctx, transaction, id); err != nil {
				return err
			}
		}
		user, err := transaction.User(ctx, id)
		if err != nil {
			return err
		}
		if err := rbacVersion(user.Version, input.Version); err != nil {
			return err
		}
		if user.PasswordHash != current.PasswordHash {
			return response.New(http.StatusConflict, "VERSION_CONFLICT", "密码已变更，请重新登录", nil)
		}
		if err := transaction.UnlockLogin(ctx, user.Username); err != nil {
			return err
		}
		if err := transaction.SetPassword(ctx, id, hash, required); err != nil {
			return err
		}
		action := "users.reset_password"
		if self {
			action = "auth.change_password"
		}
		return transaction.Audit(ctx, actor.ID, action, id, map[string]any{"must_change_password": required, "sessions_revoked": true})
	})
	return rbacServiceError(err)
}

// Entries 分页查询角色或权限。
func (service *RBACService) Entries(ctx context.Context, kind string, query model.RBACQuery) (model.RBACPage[model.RBACEntry], error) {
	if err := service.Authorize(ctx, "rbac."+kind+".read"); err != nil {
		return model.RBACPage[model.RBACEntry]{}, err
	}
	query, err := rbacQuery(query)
	if err != nil {
		return model.RBACPage[model.RBACEntry]{}, err
	}
	return service.repo.Entries(ctx, kind, query)
}

// Entry 查询角色或权限详情。
func (service *RBACService) Entry(ctx context.Context, kind, id string) (model.RBACEntry, error) {
	if err := rbacID(id); err != nil {
		return model.RBACEntry{}, err
	}
	if err := service.Authorize(ctx, "rbac."+kind+".read"); err != nil {
		return model.RBACEntry{}, err
	}
	entry, err := service.repo.Entry(ctx, kind, id)
	return entry, rbacServiceError(err)
}

// SaveEntry 创建或更新角色、权限，保护内置资源及高权限资源。
func (service *RBACService) SaveEntry(ctx context.Context, kind, id string, input model.RBACEntryInput) (model.RBACEntry, error) {
	if kind != "roles" && input.PermissionIDs != nil {
		return model.RBACEntry{}, response.BadRequest("permission_ids 仅适用于角色", nil)
	}
	if id != "" {
		if err := rbacID(id); err != nil {
			return model.RBACEntry{}, err
		}
	}
	input, err := rbacEntryInput(input, id == "")
	if err != nil {
		return model.RBACEntry{}, err
	}
	var entry model.RBACEntry
	action, target := kind+".create", input.Code
	if id != "" {
		action, target = kind+".update", id
	}
	err = service.mutate(ctx, "rbac."+kind+".write", action, target, func(transaction *repository.RBACRepository) error {
		if id != "" {
			current, err := transaction.Entry(ctx, kind, id)
			if err != nil {
				return err
			}
			if err := rbacVersion(current.Version, input.Version); err != nil {
				return err
			}
			if current.Builtin {
				return response.New(http.StatusConflict, "BUILTIN_RESOURCE", "内置角色和权限不可修改或删除", nil)
			}
			if kind == "roles" {
				if err := rbacGrantRole(ctx, transaction, current); err != nil {
					return err
				}
			}
			if kind == "permissions" && current.Enabled != *input.Enabled {
				if err := rbacManagePermission(ctx, transaction, current); err != nil {
					return err
				}
			}
		}
		if id != "" && input.PermissionIDs != nil {
			if err := rbacApplyBindings(ctx, transaction, "roles", id, *input.PermissionIDs); err != nil {
				return err
			}
		}
		var err error
		entry, err = transaction.SaveEntry(ctx, kind, id, input)
		if err == nil && id == "" && input.PermissionIDs != nil {
			if err = rbacApplyBindings(ctx, transaction, "roles", entry.ID, *input.PermissionIDs); err != nil {
				return err
			}
			entry, err = transaction.Entry(ctx, kind, entry.ID)
		}
		return err
	})
	return entry, err
}

func rbacManagePermission(ctx context.Context, repo *repository.RBACRepository, entry model.RBACEntry) error {
	actor, _ := model.UserFromContext(ctx)
	admin, err := repo.IsAdmin(ctx, actor.UserID)
	if err != nil {
		return err
	}
	if admin {
		return nil
	}
	return rbacAuthorize(ctx, repo, entry.Code)
}

// DeleteEntry 删除未被引用的自定义角色或权限。
func (service *RBACService) DeleteEntry(ctx context.Context, kind, id string, version int64) error {
	if err := rbacID(id); err != nil {
		return err
	}
	return service.mutate(ctx, "rbac."+kind+".write", kind+".delete", id, func(transaction *repository.RBACRepository) error {
		current, err := transaction.Entry(ctx, kind, id)
		if err != nil {
			return err
		}
		if err := rbacVersion(current.Version, version); err != nil {
			return err
		}
		if current.Builtin {
			return response.New(http.StatusConflict, "BUILTIN_RESOURCE", "内置角色和权限不可修改或删除", nil)
		}
		if kind == "roles" {
			if err := rbacGrantRole(ctx, transaction, current); err != nil {
				return err
			}
		}
		return transaction.DeleteEntry(ctx, kind, id)
	})
}

// Bindings 查询用户角色或角色权限关联。
func (service *RBACService) Bindings(ctx context.Context, kind, id string) ([]model.RBACEntry, error) {
	if err := rbacID(id); err != nil {
		return nil, err
	}
	if err := service.Authorize(ctx, "rbac."+kind+".read"); err != nil {
		return nil, err
	}
	if kind == "users" {
		if _, err := service.repo.User(ctx, id); err != nil {
			return nil, rbacServiceError(err)
		}
	} else {
		if _, err := service.repo.Entry(ctx, kind, id); err != nil {
			return nil, rbacServiceError(err)
		}
	}
	entries, err := service.repo.Bindings(ctx, kind, id)
	return entries, rbacServiceError(err)
}

// ReplaceBindings 原子替换关联，只允许委派操作者持有的权限。
func (service *RBACService) ReplaceBindings(ctx context.Context, kind, id string, input model.RBACBindingInput) error {
	if err := rbacID(id); err != nil {
		return err
	}
	if err := rbacBindingIDs(kind, input.IDs); err != nil {
		return err
	}
	return service.mutate(ctx, "rbac."+kind+".write", kind+".bindings.replace", id, func(transaction *repository.RBACRepository) error {
		if kind == "users" {
			user, err := transaction.User(ctx, id)
			if err != nil {
				return err
			}
			if err := rbacVersion(user.Version, input.Version); err != nil {
				return err
			}
			if err := rbacManageUser(ctx, transaction, id); err != nil {
				return err
			}
		} else {
			role, err := transaction.Entry(ctx, "roles", id)
			if err != nil {
				return err
			}
			if err := rbacVersion(role.Version, input.Version); err != nil {
				return err
			}
			if role.Builtin {
				return response.New(http.StatusConflict, "BUILTIN_RESOURCE", "内置角色权限不可变更", nil)
			}
			if err := rbacGrantRole(ctx, transaction, role); err != nil {
				return err
			}
		}
		return rbacApplyBindings(ctx, transaction, kind, id, input.IDs)
	})
}

// Audits 分页查询成功操作的事务审计记录。
func (service *RBACService) Audits(ctx context.Context, query model.RBACQuery) (model.RBACPage[model.RBACAudit], error) {
	if err := service.Authorize(ctx, "rbac.audit.read"); err != nil {
		return model.RBACPage[model.RBACAudit]{}, err
	}
	query, err := rbacQuery(query)
	if err != nil {
		return model.RBACPage[model.RBACAudit]{}, err
	}
	return service.repo.Audits(ctx, query)
}
