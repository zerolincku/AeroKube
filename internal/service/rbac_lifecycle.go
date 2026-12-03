package service

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/response"
)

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

func (service *RBACService) selfWrite(ctx context.Context, allowPasswordChange bool, action string, operation func(*repository.RBACRepository, model.RBACUser) error, metadata ...map[string]any) error {
	err := service.repo.Write(ctx, func(transaction *repository.RBACRepository) error {
		user, err := rbacCurrentUser(ctx, transaction, allowPasswordChange)
		if err != nil {
			return err
		}
		if err := operation(transaction, user); err != nil {
			return err
		}
		after, err := transaction.User(ctx, user.ID)
		if err != nil {
			return err
		}
		details := map[string]any{"before": user, "after": after}
		if len(metadata) > 0 {
			details["operation"] = metadata[0]
		}
		return transaction.Audit(ctx, user.ID, action, user.ID, details)
	})
	return rbacServiceError(err)
}

// Profile 仅更新当前用户显示名，不需要用户管理权限。
func (service *RBACService) Profile(ctx context.Context, input model.RBACProfileInput) (model.RBACUser, error) {
	var updated model.RBACUser
	if input.DisplayName == nil {
		return updated, response.BadRequest("display_name 必填，使用空字符串清空", nil)
	}
	displayName := strings.TrimSpace(*input.DisplayName)
	if !rbacText(displayName, 128) {
		return updated, response.BadRequest("display_name 非法或过长", nil)
	}
	err := service.selfWrite(ctx, false, "auth.profile.update", func(transaction *repository.RBACRepository, user model.RBACUser) error {
		if err := rbacVersion(user.Version, input.Version); err != nil {
			return err
		}
		var err error
		updated, err = transaction.UpdateUser(ctx, user.ID, model.RBACUserInput{DisplayName: displayName, Enabled: &user.Enabled})
		return err
	})
	return updated, err
}

// PatchUser 保留未提供字段，版本冲突时不进行更新。
func (service *RBACService) PatchUser(ctx context.Context, id string, input model.RBACUserPatch) (model.RBACUser, error) {
	if err := rbacID(id); err != nil {
		return model.RBACUser{}, err
	}
	if err := service.Authorize(ctx, "rbac.users.write"); err != nil {
		return model.RBACUser{}, err
	}
	if input.DisplayName == nil && input.Enabled == nil && input.RoleIDs == nil {
		return model.RBACUser{}, response.BadRequest("至少提供一个需要更新的字段", nil)
	}
	user, err := service.repo.User(ctx, id)
	if err != nil {
		return model.RBACUser{}, rbacServiceError(err)
	}
	if input.DisplayName != nil {
		user.DisplayName = *input.DisplayName
	}
	if input.Enabled != nil {
		user.Enabled = *input.Enabled
	}
	return service.UpdateUser(ctx, id, model.RBACUserInput{
		DisplayName: user.DisplayName, Enabled: &user.Enabled, Version: input.Version, RoleIDs: input.RoleIDs,
	})
}

// PatchEntry 保留未提供的名称、描述和状态。
func (service *RBACService) PatchEntry(ctx context.Context, kind, id string, input model.RBACEntryPatch) (model.RBACEntry, error) {
	if err := rbacID(id); err != nil {
		return model.RBACEntry{}, err
	}
	if err := service.Authorize(ctx, "rbac."+kind+".write"); err != nil {
		return model.RBACEntry{}, err
	}
	if input.Name == nil && input.Description == nil && input.Enabled == nil && input.PermissionIDs == nil {
		return model.RBACEntry{}, response.BadRequest("至少提供一个需要更新的字段", nil)
	}
	entry, err := service.repo.Entry(ctx, kind, id)
	if err != nil {
		return model.RBACEntry{}, rbacServiceError(err)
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
	return service.SaveEntry(ctx, kind, id, model.RBACEntryInput{
		Name: entry.Name, Description: entry.Description, Enabled: &entry.Enabled,
		Version: input.Version, PermissionIDs: input.PermissionIDs,
	})
}

// RoleUsers 查询角色成员，要求同时具有角色和用户读取权限。
func (service *RBACService) RoleUsers(ctx context.Context, id string, query model.RBACQuery) (model.RBACPage[model.RBACUser], error) {
	if _, err := service.Entry(ctx, "roles", id); err != nil {
		return model.RBACPage[model.RBACUser]{}, err
	}
	query.RoleID = id
	return service.Users(ctx, query)
}

// LoginState 查询用户账号的登录锁定状态。
func (service *RBACService) LoginState(ctx context.Context, id string) (model.RBACLoginState, error) {
	user, err := service.User(ctx, id)
	if err != nil {
		return model.RBACLoginState{}, err
	}
	return service.repo.LoginState(ctx, user.Username)
}

// UnlockUser 清除登录失败窗口，不改变用户启停状态或密码。
func (service *RBACService) UnlockUser(ctx context.Context, id string, version int64) error {
	if err := rbacID(id); err != nil {
		return err
	}
	return service.mutate(ctx, "rbac.users.write", "users.unlock", id, func(transaction *repository.RBACRepository) error {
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
		return transaction.UnlockLogin(ctx, user.Username)
	})
}

// Sessions 查询自己的有效会话，或在具有用户读取权限时查询指定用户。
func (service *RBACService) Sessions(ctx context.Context, id string) ([]model.RBACSessionInfo, error) {
	actor, _ := model.UserFromContext(ctx)
	if id == "" {
		user, err := rbacCurrentUser(ctx, service.repo, true)
		if err != nil {
			return nil, err
		}
		id = user.ID
	} else if _, err := service.User(ctx, id); err != nil {
		return nil, err
	}
	return service.repo.Sessions(ctx, id, actor.SessionHash)
}

// RevokeOwnSession 撤销自己的单个会话；空 ID 表示撤销全部会话。
func (service *RBACService) RevokeOwnSession(ctx context.Context, id string) error {
	if id != "" {
		if err := rbacID(id); err != nil {
			return err
		}
	}
	return service.selfWrite(ctx, true, "auth.sessions.revoke", func(transaction *repository.RBACRepository, user model.RBACUser) error {
		if id == "" {
			return transaction.RevokeSessions(ctx, user.ID)
		}
		return transaction.DeleteSession(ctx, user.ID, id)
	}, map[string]any{"session_id": id, "all": id == ""})
}

// AuthorizeUser 按数据库当前状态校验指定已启用用户的权限（用于异步任务等无 HTTP 会话的内部执行路径）。
// HTTP 中间件与同步接口仍必须通过 Authorize 校验实时会话，严禁绕过会话校验。
func (service *RBACService) AuthorizeUser(ctx context.Context, userID, permission string) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return response.New(http.StatusUnauthorized, "UNAUTHORIZED", "缺少有效执行用户身份", nil)
	}
	user, err := service.repo.User(ctx, userID)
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
	allowed, err := service.repo.HasPermission(ctx, user.ID, permission)
	if err != nil {
		return err
	}
	if !allowed {
		return rbacForbidden()
	}
	return nil
}
