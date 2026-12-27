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

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

var (
	rbacUsernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{2,63}$`)
	rbacCodePattern     = regexp.MustCompile(`^[a-z][a-z0-9_.:-]{1,63}$`)
)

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
	if len(id) != 36 {
		return response.BadRequest("无效的 UUID", nil)
	}
	if _, err := uuid.Parse(id); err != nil {
		return response.BadRequest("无效的 UUID", nil)
	}
	return nil
}

func rbacText(value string, maxLen int) bool {
	return utf8.ValidString(value) && !strings.ContainsRune(value, '\x00') && utf8.RuneCountInString(value) <= maxLen
}

func rbacQuery(q model.RBACQuery) (model.RBACQuery, error) {
	if strings.ContainsRune(q.Search+q.Action+q.TargetID, '\x00') || len(q.Action) > 128 || len(q.TargetID) > 128 {
		return q, response.BadRequest("搜索参数包含非法字符或过长", nil)
	}
	for _, id := range []string{q.RoleID, q.ActorID} {
		if id != "" {
			if err := rbacID(id); err != nil {
				return q, err
			}
		}
	}
	if q.From != nil && q.To != nil && !q.From.Before(*q.To) {
		return q, response.BadRequest("from 必须早于 to", nil)
	}
	if q.Page == 0 {
		q.Page = 1
	}
	if q.PageSize == 0 {
		q.PageSize = 20
	}
	if q.Page < 1 || q.Page > 1000000 || q.PageSize < 1 || q.PageSize > 100 || len(q.Search) > 128 {
		return q, response.BadRequest("分页或搜索参数非法，page_size 范围为1到100", nil)
	}
	return q, nil
}

func rbacPassword(password string) (string, error) {
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 12 || len(password) > 72 || strings.TrimSpace(password) == "" {
		return "", response.BadRequest("密码至少12个字符且不超过72字节", nil)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	return string(hash), err
}

func rbacDefaultBool(p **bool, create bool, errMsg string) error {
	if *p != nil {
		return nil
	}
	if !create {
		return response.BadRequest(errMsg, nil)
	}
	t := true
	*p = &t
	return nil
}

func rbacUserInput(in model.RBACUserInput, create bool) (model.RBACUserInput, error) {
	in.Username, in.DisplayName = strings.ToLower(strings.TrimSpace(in.Username)), strings.TrimSpace(in.DisplayName)
	if create && !rbacUsernamePattern.MatchString(in.Username) {
		return in, response.BadRequest("用户名需为3到64位小写字母、数字、点、下划线或连字符", nil)
	}
	if !create && (in.Username != "" || in.Password != "" || in.MustChangePassword != nil) {
		return in, response.BadRequest("用户名不可更改，密码请使用专用接口", nil)
	}
	if !rbacText(in.DisplayName, 128) {
		return in, response.BadRequest("display_name 过长", nil)
	}
	if err := rbacDefaultBool(&in.Enabled, create, "enabled 必填"); err != nil {
		return in, err
	}
	if create {
		_ = rbacDefaultBool(&in.MustChangePassword, true, "")
	}
	return in, nil
}

func rbacEntryInput(in model.RBACEntryInput, create bool) (model.RBACEntryInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	if (create && !rbacCodePattern.MatchString(in.Code)) || (!create && in.Code != "") {
		return in, response.BadRequest("code 创建时必填且需为2到64位小写标识，创建后不可修改", nil)
	}
	if in.Name == "" || !rbacText(in.Name, 128) || !rbacText(in.Description, 1024) {
		return in, response.BadRequest("名称或描述长度非法", nil)
	}
	return in, rbacDefaultBool(&in.Enabled, create, "enabled 必填")
}

func rbacTokenHash(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func rbacCurrentUser(ctx context.Context, repo *repository.RBACRepository, allowPasswordChange bool) (model.RBACUser, error) {
	actor, ok := model.UserFromContext(ctx)
	if !ok || actor.UserID == "" || actor.SessionHash == "" {
		return model.RBACUser{}, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "需要有效会话", nil)
	}
	user, err := repo.SessionUser(ctx, actor.SessionHash)
	if errors.Is(err, repository.ErrRBACNotFound) || (err == nil && user.ID != actor.UserID) {
		return model.RBACUser{}, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "会话已失效，请重新登录", nil)
	}
	if err != nil {
		return model.RBACUser{}, err
	}
	if user.MustChangePassword && !allowPasswordChange {
		return model.RBACUser{}, response.New(http.StatusForbidden, "PASSWORD_CHANGE_REQUIRED", "请先修改初始或重置密码", nil)
	}
	return user, nil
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
	if err == nil && !allowed {
		return rbacForbidden()
	}
	return err
}

// Bootstrap 仅在用户表为空时创建首个管理员，供本地命令使用。
func (s *RBACService) Bootstrap(ctx context.Context, input model.RBACUserInput) (model.RBACUser, error) {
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
	user, err := s.repo.Bootstrap(ctx, input, hash)
	return user, rbacServiceError(err)
}

// Login 验证密码并按配置的期限和数量上限创建随机会话。
func (s *RBACService) Login(ctx context.Context, input model.RBACLogin) (model.RBACSession, error) {
	input.Username = strings.ToLower(strings.TrimSpace(input.Username))
	if !rbacUsernamePattern.MatchString(input.Username) || len(input.Password) > 72 || input.Password == "" {
		return model.RBACSession{}, rbacServiceError(repository.ErrRBACUnauthorized)
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return model.RBACSession{}, err
	}
	token := hex.EncodeToString(secret)
	session, err := s.repo.Login(ctx, input.Username, rbacTokenHash(token), s.options.SessionTTL, s.options.MaxSessions, func(hash string) bool {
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
func (s *RBACService) Authenticate(ctx context.Context, token string) (model.UserContext, error) {
	if len(token) != 64 {
		return model.UserContext{}, rbacServiceError(repository.ErrRBACUnauthorized)
	}
	if _, err := hex.DecodeString(token); err != nil {
		return model.UserContext{}, rbacServiceError(repository.ErrRBACUnauthorized)
	}
	hash := rbacTokenHash(token)
	user, role, err := s.repo.SessionUserWithRole(ctx, hash)
	if errors.Is(err, repository.ErrRBACNotFound) {
		err = repository.ErrRBACUnauthorized
	}
	return model.UserContext{UserID: user.ID, Username: user.Username, Role: role, SessionHash: hash, MustChangePassword: user.MustChangePassword}, rbacServiceError(err)
}

// Authorize 按数据库当前状态检查用户权限。
func (s *RBACService) Authorize(ctx context.Context, permission string) error {
	return rbacAuthorize(ctx, s.repo, permission)
}

// AuthorizeUser 按数据库当前状态校验指定已启用用户的权限（用于异步任务等无 HTTP 会话的内部执行路径）。
func (s *RBACService) AuthorizeUser(ctx context.Context, userID, permission string) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return response.New(http.StatusUnauthorized, "UNAUTHORIZED", "缺少有效执行用户身份", nil)
	}
	user, err := s.repo.User(ctx, userID)
	if err != nil {
		if errors.Is(err, repository.ErrRBACNotFound) {
			return response.New(http.StatusUnauthorized, "UNAUTHORIZED", "用户不存在或已删除", nil)
		}
		return err
	}
	if !user.Enabled {
		return response.New(http.StatusUnauthorized, "UNAUTHORIZED", "用户已停用", nil)
	}
	if user.MustChangePassword {
		return response.New(http.StatusForbidden, "PASSWORD_CHANGE_REQUIRED", "请先修改初始或重置密码", nil)
	}
	allowed, err := s.repo.HasPermission(ctx, user.ID, permission)
	if err == nil && !allowed {
		return rbacForbidden()
	}
	return err
}

func (s *RBACService) mutate(ctx context.Context, permission, action, target string, operation func(*repository.RBACRepository) error, metadata ...map[string]any) error {
	return rbacServiceError(s.repo.Write(ctx, func(tx *repository.RBACRepository) error {
		if err := rbacAuthorize(ctx, tx, permission); err != nil {
			return err
		}
		before, err := tx.Snapshot(ctx, action, target)
		if err != nil {
			return err
		}
		if err := operation(tx); err != nil {
			return err
		}
		if count, err := tx.AdminCount(ctx); err != nil {
			return err
		} else if count == 0 {
			return response.New(http.StatusConflict, "LAST_ADMIN", "必须保留至少一个启用的超级管理员", nil)
		}
		after, err := tx.Snapshot(ctx, action, target)
		if err != nil {
			return err
		}
		actor, _ := model.UserFromContext(ctx)
		details := map[string]any{"before": before, "after": after}
		if len(metadata) > 0 {
			details["operation"] = metadata[0]
		}
		return tx.Audit(ctx, actor.UserID, action, target, details)
	}))
}

func (s *RBACService) selfWrite(ctx context.Context, allowPasswordChange bool, action string, operation func(*repository.RBACRepository, model.RBACUser) error, metadata ...map[string]any) error {
	return rbacServiceError(s.repo.Write(ctx, func(tx *repository.RBACRepository) error {
		user, err := rbacCurrentUser(ctx, tx, allowPasswordChange)
		if err != nil {
			return err
		}
		if err := operation(tx, user); err != nil {
			return err
		}
		after, err := tx.User(ctx, user.ID)
		if err != nil {
			return err
		}
		details := map[string]any{"before": user, "after": after}
		if len(metadata) > 0 {
			details["operation"] = metadata[0]
		}
		return tx.Audit(ctx, user.ID, action, user.ID, details)
	}))
}

func (s *RBACService) mutateManagedUser(ctx context.Context, action, id string, version int64, fn func(*repository.RBACRepository, model.RBACUser) error) error {
	if err := rbacID(id); err != nil {
		return err
	}
	return s.mutate(ctx, "rbac.users.write", action, id, func(tx *repository.RBACRepository) error {
		user, err := tx.User(ctx, id)
		if err != nil {
			return err
		}
		if err := rbacVersion(user.Version, version); err != nil {
			return err
		}
		if err := rbacManageUser(ctx, tx, id); err != nil {
			return err
		}
		return fn(tx, user)
	})
}

func listRBACPage[T any](ctx context.Context, s *RBACService, perm string, q model.RBACQuery, fetch func(model.RBACQuery) (model.RBACPage[T], error)) (model.RBACPage[T], error) {
	if err := s.Authorize(ctx, perm); err != nil {
		return model.RBACPage[T]{}, err
	}
	q, err := rbacQuery(q)
	if err != nil {
		return model.RBACPage[T]{}, err
	}
	return fetch(q)
}

func readRBACByID[T any](ctx context.Context, s *RBACService, perm, id string, fetch func(string) (T, error)) (T, error) {
	var zero T
	if err := rbacID(id); err != nil {
		return zero, err
	}
	if err := s.Authorize(ctx, perm); err != nil {
		return zero, err
	}
	v, err := fetch(id)
	return v, rbacServiceError(err)
}

// Me 返回当前用户及其角色、有效权限。
func (s *RBACService) Me(ctx context.Context) (model.RBACIdentity, error) {
	actor, ok := model.UserFromContext(ctx)
	if !ok {
		return model.RBACIdentity{}, rbacServiceError(repository.ErrRBACUnauthorized)
	}
	user, err := rbacCurrentUser(ctx, s.repo, true)
	if err != nil {
		return model.RBACIdentity{}, rbacServiceError(err)
	}
	roles, err := s.repo.Bindings(ctx, "users", actor.UserID)
	if err != nil {
		return model.RBACIdentity{}, err
	}
	permissions, err := s.repo.PermissionCodes(ctx, actor.UserID)
	return model.RBACIdentity{User: user, Roles: roles, Permissions: permissions}, err
}

// Logout 撤销当前会话。
func (s *RBACService) Logout(ctx context.Context, token string) error {
	return s.selfWrite(ctx, true, "auth.logout", func(tx *repository.RBACRepository, _ model.RBACUser) error {
		actor, _ := model.UserFromContext(ctx)
		if rbacTokenHash(token) != actor.SessionHash {
			return rbacForbidden()
		}
		return tx.Logout(ctx, actor.SessionHash)
	})
}

// Profile 仅更新当前用户显示名，不需要用户管理权限。
func (s *RBACService) Profile(ctx context.Context, input model.RBACProfileInput) (model.RBACUser, error) {
	var updated model.RBACUser
	if input.DisplayName == nil {
		return updated, response.BadRequest("display_name 必填，使用空字符串清空", nil)
	}
	displayName := strings.TrimSpace(*input.DisplayName)
	if !rbacText(displayName, 128) {
		return updated, response.BadRequest("display_name 非法或过长", nil)
	}
	err := s.selfWrite(ctx, false, "auth.profile.update", func(tx *repository.RBACRepository, user model.RBACUser) error {
		if err := rbacVersion(user.Version, input.Version); err != nil {
			return err
		}
		var err error
		updated, err = tx.UpdateUser(ctx, user.ID, model.RBACUserInput{DisplayName: displayName, Enabled: &user.Enabled})
		return err
	})
	return updated, err
}

// Users 返回可过滤的用户分页列表。
func (s *RBACService) Users(ctx context.Context, q model.RBACQuery) (model.RBACPage[model.RBACUser], error) {
	return listRBACPage(ctx, s, "rbac.users.read", q, func(q model.RBACQuery) (model.RBACPage[model.RBACUser], error) { return s.repo.Users(ctx, q) })
}

// User 查询未删除用户详情。
func (s *RBACService) User(ctx context.Context, id string) (model.RBACUser, error) {
	return readRBACByID(ctx, s, "rbac.users.read", id, func(id string) (model.RBACUser, error) { return s.repo.User(ctx, id) })
}

// UserPermissions 查询指定用户当前有效权限。
func (s *RBACService) UserPermissions(ctx context.Context, id string) ([]string, error) {
	if _, err := s.User(ctx, id); err != nil {
		return nil, err
	}
	return s.repo.PermissionCodes(ctx, id)
}

// RevokeUserSessions 撤销指定用户所有会话。
func (s *RBACService) RevokeUserSessions(ctx context.Context, id string, version int64) error {
	return s.mutateManagedUser(ctx, "users.sessions.revoke", id, version, func(tx *repository.RBACRepository, _ model.RBACUser) error { return tx.RevokeSessions(ctx, id) })
}

// UnlockUser 清除登录失败窗口，不改变用户启停状态或密码。
func (s *RBACService) UnlockUser(ctx context.Context, id string, version int64) error {
	return s.mutateManagedUser(ctx, "users.unlock", id, version, func(tx *repository.RBACRepository, u model.RBACUser) error { return tx.UnlockLogin(ctx, u.Username) })
}

// CreateUser 创建用户，默认不分配角色。
func (s *RBACService) CreateUser(ctx context.Context, input model.RBACUserInput) (model.RBACUser, error) {
	if err := s.Authorize(ctx, "rbac.users.write"); err != nil {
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
	err = s.mutate(ctx, "rbac.users.write", "users.create", input.Username, func(tx *repository.RBACRepository) error {
		var err error
		if user, err = tx.CreateUser(ctx, input, hash); err == nil && input.RoleIDs != nil {
			if err = rbacApplyBindings(ctx, tx, "users", user.ID, *input.RoleIDs); err == nil {
				user, err = tx.User(ctx, user.ID)
			}
		}
		return err
	})
	return user, err
}

// UpdateUser 更新用户资料和状态，停用时撤销全部会话。
func (s *RBACService) UpdateUser(ctx context.Context, id string, input model.RBACUserInput) (model.RBACUser, error) {
	input, err := rbacUserInput(input, false)
	if err != nil {
		return model.RBACUser{}, err
	}
	var user model.RBACUser
	err = s.mutateManagedUser(ctx, "users.update", id, input.Version, func(tx *repository.RBACRepository, _ model.RBACUser) error {
		if input.RoleIDs != nil {
			if err := rbacApplyBindings(ctx, tx, "users", id, *input.RoleIDs); err != nil {
				return err
			}
		}
		var err error
		if user, err = tx.UpdateUser(ctx, id, input); err != nil {
			return err
		}
		if !user.Enabled {
			return tx.RevokeSessions(ctx, id)
		}
		return nil
	})
	return user, err
}

// PatchUser 保留未提供字段，版本冲突时不进行更新。
func (s *RBACService) PatchUser(ctx context.Context, id string, input model.RBACUserPatch) (model.RBACUser, error) {
	if input.DisplayName == nil && input.Enabled == nil && input.RoleIDs == nil {
		if err := rbacID(id); err != nil {
			return model.RBACUser{}, err
		}
		if err := s.Authorize(ctx, "rbac.users.write"); err != nil {
			return model.RBACUser{}, err
		}
		return model.RBACUser{}, response.BadRequest("至少提供一个需要更新的字段", nil)
	}
	user, err := readRBACByID(ctx, s, "rbac.users.write", id, func(id string) (model.RBACUser, error) { return s.repo.User(ctx, id) })
	if err != nil {
		return model.RBACUser{}, err
	}
	if input.DisplayName != nil {
		user.DisplayName = *input.DisplayName
	}
	if input.Enabled != nil {
		user.Enabled = *input.Enabled
	}
	return s.UpdateUser(ctx, id, model.RBACUserInput{DisplayName: user.DisplayName, Enabled: &user.Enabled, Version: input.Version, RoleIDs: input.RoleIDs})
}

// DeleteUser 软删除用户并移除角色关联及会话。
func (s *RBACService) DeleteUser(ctx context.Context, id string, version int64) error {
	return s.mutateManagedUser(ctx, "users.delete", id, version, func(tx *repository.RBACRepository, _ model.RBACUser) error { return tx.DeleteUser(ctx, id) })
}

func checkPasswordAccess(ctx context.Context, repo *repository.RBACRepository, self bool, id string) error {
	if _, err := rbacCurrentUser(ctx, repo, self); err != nil {
		return err
	}
	if self {
		return nil
	}
	if err := rbacAuthorize(ctx, repo, "rbac.users.write"); err != nil {
		return err
	}
	return rbacManageUser(ctx, repo, id)
}

// Password 修改或重置密码，同时撤销所有旧会话。
func (s *RBACService) Password(ctx context.Context, id string, input model.RBACPasswordInput, self bool) error {
	actor, err := rbacCurrentUser(ctx, s.repo, self)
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
	if err := checkPasswordAccess(ctx, s.repo, self, id); err != nil {
		return rbacServiceError(err)
	}
	current, err := s.repo.User(ctx, id)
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
	required, action := !self, "users.reset_password"
	if self {
		action = "auth.change_password"
	} else if input.MustChangePassword != nil {
		required = *input.MustChangePassword
	}
	return rbacServiceError(s.repo.Write(ctx, func(tx *repository.RBACRepository) error {
		if err := checkPasswordAccess(ctx, tx, self, id); err != nil {
			return err
		}
		user, err := tx.User(ctx, id)
		if err != nil {
			return err
		}
		if err := rbacVersion(user.Version, input.Version); err != nil {
			return err
		}
		if user.PasswordHash != current.PasswordHash {
			return response.New(http.StatusConflict, "VERSION_CONFLICT", "密码已变更，请重新登录", nil)
		}
		if err := tx.UnlockLogin(ctx, user.Username); err != nil {
			return err
		}
		if err := tx.SetPassword(ctx, id, hash, required); err != nil {
			return err
		}
		return tx.Audit(ctx, actor.ID, action, id, map[string]any{"must_change_password": required, "sessions_revoked": true})
	}))
}

// Entries 分页查询角色或权限。
func (s *RBACService) Entries(ctx context.Context, kind string, q model.RBACQuery) (model.RBACPage[model.RBACEntry], error) {
	return listRBACPage(ctx, s, "rbac."+kind+".read", q, func(q model.RBACQuery) (model.RBACPage[model.RBACEntry], error) { return s.repo.Entries(ctx, kind, q) })
}

// Entry 查询角色或权限详情。
func (s *RBACService) Entry(ctx context.Context, kind, id string) (model.RBACEntry, error) {
	return readRBACByID(ctx, s, "rbac."+kind+".read", id, func(id string) (model.RBACEntry, error) { return s.repo.Entry(ctx, kind, id) })
}

func checkManagedEntry(ctx context.Context, tx *repository.RBACRepository, kind, id string, version int64, builtinMsg string) (model.RBACEntry, error) {
	cur, err := tx.Entry(ctx, kind, id)
	if err != nil {
		return cur, err
	}
	if err := rbacVersion(cur.Version, version); err != nil {
		return cur, err
	}
	if cur.Builtin {
		return cur, response.New(http.StatusConflict, "BUILTIN_RESOURCE", builtinMsg, nil)
	}
	if kind == "roles" {
		if err := rbacGrantRoles(ctx, tx, []model.RBACEntry{cur}); err != nil {
			return cur, err
		}
	}
	return cur, nil
}

// SaveEntry 创建或更新角色、权限，保护内置资源及高权限资源。
func (s *RBACService) SaveEntry(ctx context.Context, kind, id string, input model.RBACEntryInput) (model.RBACEntry, error) {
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
	err = s.mutate(ctx, "rbac."+kind+".write", action, target, func(tx *repository.RBACRepository) error {
		if id != "" {
			cur, err := checkManagedEntry(ctx, tx, kind, id, input.Version, "内置角色和权限不可修改或删除")
			if err != nil {
				return err
			}
			if kind == "permissions" && cur.Enabled != *input.Enabled {
				if err := rbacManagePermission(ctx, tx, cur); err != nil {
					return err
				}
			}
			if input.PermissionIDs != nil {
				if err := rbacApplyBindings(ctx, tx, "roles", id, *input.PermissionIDs); err != nil {
					return err
				}
			}
		}
		var err error
		if entry, err = tx.SaveEntry(ctx, kind, id, input); err == nil && id == "" && input.PermissionIDs != nil {
			if err = rbacApplyBindings(ctx, tx, "roles", entry.ID, *input.PermissionIDs); err == nil {
				entry, err = tx.Entry(ctx, kind, entry.ID)
			}
		}
		return err
	})
	return entry, err
}

// PatchEntry 保留未提供的名称、描述和状态。
func (s *RBACService) PatchEntry(ctx context.Context, kind, id string, input model.RBACEntryPatch) (model.RBACEntry, error) {
	if input.Name == nil && input.Description == nil && input.Enabled == nil && input.PermissionIDs == nil {
		if err := rbacID(id); err != nil {
			return model.RBACEntry{}, err
		}
		if err := s.Authorize(ctx, "rbac."+kind+".write"); err != nil {
			return model.RBACEntry{}, err
		}
		return model.RBACEntry{}, response.BadRequest("至少提供一个需要更新的字段", nil)
	}
	entry, err := readRBACByID(ctx, s, "rbac."+kind+".write", id, func(id string) (model.RBACEntry, error) { return s.repo.Entry(ctx, kind, id) })
	if err != nil {
		return model.RBACEntry{}, err
	}
	if input.Name != nil {
		entry.Name = *input.Name
	}
	if input.Description != nil {
		entry.Description = *input.Description
	}
	if input.Enabled != nil {
		entry.Enabled = *input.Enabled
	}
	return s.SaveEntry(ctx, kind, id, model.RBACEntryInput{
		Name: entry.Name, Description: entry.Description, Enabled: &entry.Enabled, Version: input.Version, PermissionIDs: input.PermissionIDs,
	})
}

// DeleteEntry 删除未被引用的自定义角色或权限。
func (s *RBACService) DeleteEntry(ctx context.Context, kind, id string, version int64) error {
	if err := rbacID(id); err != nil {
		return err
	}
	return s.mutate(ctx, "rbac."+kind+".write", kind+".delete", id, func(tx *repository.RBACRepository) error {
		if _, err := checkManagedEntry(ctx, tx, kind, id, version, "内置角色和权限不可修改或删除"); err != nil {
			return err
		}
		return tx.DeleteEntry(ctx, kind, id)
	})
}

// Bindings 查询用户角色或角色权限关联。
func (s *RBACService) Bindings(ctx context.Context, kind, id string) ([]model.RBACEntry, error) {
	if _, err := readRBACByID(ctx, s, "rbac."+kind+".read", id, func(id string) (struct{}, error) {
		if kind == "users" {
			_, err := s.repo.User(ctx, id)
			return struct{}{}, err
		}
		_, err := s.repo.Entry(ctx, kind, id)
		return struct{}{}, err
	}); err != nil {
		return nil, err
	}
	entries, err := s.repo.Bindings(ctx, kind, id)
	return entries, rbacServiceError(err)
}

// ReplaceBindings 原子替换关联，只允许委派操作者持有的权限。
func (s *RBACService) ReplaceBindings(ctx context.Context, kind, id string, input model.RBACBindingInput) error {
	if err := rbacID(id); err != nil {
		return err
	}
	if err := rbacBindingIDs(kind, input.IDs); err != nil {
		return err
	}
	return s.mutate(ctx, "rbac."+kind+".write", kind+".bindings.replace", id, func(tx *repository.RBACRepository) error {
		if kind == "users" {
			user, err := tx.User(ctx, id)
			if err != nil {
				return err
			}
			if err := rbacVersion(user.Version, input.Version); err != nil {
				return err
			}
			if err := rbacManageUser(ctx, tx, id); err != nil {
				return err
			}
		} else if _, err := checkManagedEntry(ctx, tx, "roles", id, input.Version, "内置角色权限不可变更"); err != nil {
			return err
		}
		return rbacApplyBindings(ctx, tx, kind, id, input.IDs)
	})
}

// RoleUsers 查询角色成员，要求同时具有角色和用户读取权限。
func (s *RBACService) RoleUsers(ctx context.Context, id string, query model.RBACQuery) (model.RBACPage[model.RBACUser], error) {
	if _, err := s.Entry(ctx, "roles", id); err != nil {
		return model.RBACPage[model.RBACUser]{}, err
	}
	query.RoleID = id
	return s.Users(ctx, query)
}

// ChangeRoleMembers 原子增减角色成员，保留其他角色并检查委派边界及所有资源版本。
func (s *RBACService) ChangeRoleMembers(ctx context.Context, id string, input model.RBACMemberInput, add bool) error {
	if err := rbacID(id); err != nil {
		return err
	}
	if err := rbacBindingIDs("users", input.UserIDs); err != nil {
		return err
	}
	if len(input.UserIDs) == 0 || len(input.UserIDs) != len(input.UserVersions) {
		return response.BadRequest("请选择1至100个用户，并提供每个用户的版本", nil)
	}
	action := "roles.members.remove"
	if add {
		action = "roles.members.add"
	}
	metadata := map[string]any{}
	return s.mutate(ctx, "rbac.users.write", action, id, func(tx *repository.RBACRepository) error {
		if err := rbacAuthorize(ctx, tx, "rbac.roles.read"); err != nil {
			return err
		}
		role, err := tx.Entry(ctx, "roles", id)
		if err != nil {
			return err
		}
		if err := rbacVersion(role.Version, input.Version); err != nil {
			return err
		}
		if err := rbacGrantRoles(ctx, tx, []model.RBACEntry{role}); err != nil {
			return err
		}
		before, members := make(map[string]any, len(input.UserIDs)), make([]model.RBACUser, 0, len(input.UserIDs))
		for _, uid := range input.UserIDs {
			user, err := tx.User(ctx, uid)
			if err != nil {
				return err
			}
			if err := rbacVersion(user.Version, input.UserVersions[uid]); err != nil {
				return err
			}
			roles, err := tx.Bindings(ctx, "users", uid)
			if err != nil {
				return err
			}
			if err := rbacGrantRoles(ctx, tx, roles); err != nil {
				return err
			}
			assigned := false
			for _, cur := range roles {
				if strings.EqualFold(cur.ID, id) {
					assigned = true
				}
			}
			if assigned == add {
				return response.New(http.StatusConflict, "MEMBERSHIP_CHANGED", "成员关联已变化，请刷新后重试", nil)
			}
			if add && len(roles) >= 100 {
				return response.BadRequest("用户最多100个角色", nil)
			}
			before[uid] = map[string]any{"user": user, "roles": roles}
			members = append(members, user)
		}
		metadata["members"] = members
		if err := tx.ChangeRoleMembers(ctx, id, input.UserIDs, add); err != nil {
			return err
		}
		actor, _ := model.UserFromContext(ctx)
		details := make([]map[string]any, 0, len(input.UserIDs))
		for _, uid := range input.UserIDs {
			after, err := tx.Snapshot(ctx, "users.bindings.replace", uid)
			if err != nil {
				return err
			}
			details = append(details, map[string]any{"before": before[uid], "after": after, "role_id": id})
		}
		return tx.AuditBatch(ctx, actor.UserID, "users.bindings.replace", input.UserIDs, details)
	}, metadata)
}

// LoginState 查询用户账号的登录锁定状态。
func (s *RBACService) LoginState(ctx context.Context, id string) (model.RBACLoginState, error) {
	user, err := s.User(ctx, id)
	if err != nil {
		return model.RBACLoginState{}, err
	}
	return s.repo.LoginState(ctx, user.Username)
}

// Sessions 查询自己的有效会话，或在具有用户读取权限时查询指定用户。
func (s *RBACService) Sessions(ctx context.Context, id string) ([]model.RBACSessionInfo, error) {
	actor, _ := model.UserFromContext(ctx)
	if id == "" {
		user, err := rbacCurrentUser(ctx, s.repo, true)
		if err != nil {
			return nil, err
		}
		id = user.ID
	} else if _, err := s.User(ctx, id); err != nil {
		return nil, err
	}
	return s.repo.Sessions(ctx, id, actor.SessionHash)
}

// RevokeOwnSession 撤销自己的单个会话；空 ID 表示撤销全部会话。
func (s *RBACService) RevokeOwnSession(ctx context.Context, id string) error {
	if id != "" {
		if err := rbacID(id); err != nil {
			return err
		}
	}
	return s.selfWrite(ctx, true, "auth.sessions.revoke", func(tx *repository.RBACRepository, user model.RBACUser) error {
		if id == "" {
			return tx.RevokeSessions(ctx, user.ID)
		}
		return tx.DeleteSession(ctx, user.ID, id)
	}, map[string]any{"session_id": id, "all": id == ""})
}

// Audits 分页查询成功操作的事务审计记录。
func (s *RBACService) Audits(ctx context.Context, q model.RBACQuery) (model.RBACPage[model.RBACAudit], error) {
	return listRBACPage(ctx, s, "rbac.audit.read", q, func(q model.RBACQuery) (model.RBACPage[model.RBACAudit], error) { return s.repo.Audits(ctx, q) })
}

func rbacIfNotAdmin(ctx context.Context, repo *repository.RBACRepository, fn func(userID string) error) error {
	actor, _ := model.UserFromContext(ctx)
	if admin, err := repo.IsAdmin(ctx, actor.UserID); err != nil || admin {
		return err
	}
	return fn(actor.UserID)
}

func rbacManageUser(ctx context.Context, repo *repository.RBACRepository, id string) error {
	roles, err := repo.Bindings(ctx, "users", id)
	if err != nil {
		return err
	}
	return rbacGrantRoles(ctx, repo, roles)
}

func rbacGrantRoles(ctx context.Context, repo *repository.RBACRepository, roles []model.RBACEntry) error {
	return rbacIfNotAdmin(ctx, repo, func(_ string) error {
		ids := make([]string, 0, len(roles))
		for _, r := range roles {
			if r.Builtin {
				return rbacForbidden()
			}
			ids = append(ids, r.ID)
		}
		codes, err := repo.AssignedPermissionCodes(ctx, ids)
		if err != nil {
			return err
		}
		return rbacGrantCodes(ctx, repo, codes)
	})
}

func rbacGrantCodes(ctx context.Context, repo *repository.RBACRepository, codes []string) error {
	return rbacIfNotAdmin(ctx, repo, func(actorID string) error {
		allowed, err := repo.PermissionCodes(ctx, actorID)
		if err != nil {
			return err
		}
		set := make(map[string]bool, len(allowed))
		for _, c := range allowed {
			set[c] = true
		}
		for _, c := range codes {
			if !set[c] {
				return rbacForbidden()
			}
		}
		return nil
	})
}

func rbacManagePermission(ctx context.Context, repo *repository.RBACRepository, entry model.RBACEntry) error {
	return rbacIfNotAdmin(ctx, repo, func(_ string) error { return rbacAuthorize(ctx, repo, entry.Code) })
}

func rbacBindingIDs(kind string, ids []string) error {
	limit := 100
	if kind == "roles" {
		limit = 1000
	}
	if ids == nil || len(ids) > limit {
		return response.BadRequest("关联列表必填，用户最多100个角色，角色最多1000项权限", nil)
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if err := rbacID(id); err != nil {
			return err
		}
		k := strings.ToLower(id)
		if seen[k] {
			return response.BadRequest("关联标识不可重复", nil)
		}
		seen[k] = true
	}
	return nil
}

func rbacApplyBindings(ctx context.Context, tx *repository.RBACRepository, kind, id string, ids []string) error {
	if err := rbacBindingIDs(kind, ids); err != nil {
		return err
	}
	target := "permissions"
	if kind == "users" {
		target = "roles"
	}
	entries, err := tx.EntriesByIDs(ctx, target, ids)
	if err != nil {
		return err
	}
	if kind == "users" {
		err = rbacGrantRoles(ctx, tx, entries)
	} else {
		err = rbacGrantCodes(ctx, tx, mapSlice(entries, func(e model.RBACEntry) string { return e.Code }))
	}
	if err != nil {
		return err
	}
	return tx.ReplaceBindings(ctx, kind, id, ids)
}
