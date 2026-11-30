package service

import (
	"context"
	"net/http"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/response"
)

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
		key := strings.ToLower(id)
		if seen[key] {
			return response.BadRequest("关联标识不可重复", nil)
		}
		seen[key] = true
	}
	return nil
}

func rbacApplyBindings(
	ctx context.Context,
	transaction *repository.RBACRepository,
	kind, id string,
	ids []string,
) error {
	if err := rbacBindingIDs(kind, ids); err != nil {
		return err
	}
	target := "permissions"
	if kind == "users" {
		target = "roles"
	}
	entries, err := transaction.EntriesByIDs(ctx, target, ids)
	if err != nil {
		return err
	}
	if kind == "users" {
		if err := rbacGrantRoles(ctx, transaction, entries); err != nil {
			return err
		}
	} else {
		codes := make([]string, 0, len(entries))
		for _, entry := range entries {
			codes = append(codes, entry.Code)
		}
		if err := rbacGrantCodes(ctx, transaction, codes); err != nil {
			return err
		}
	}
	return transaction.ReplaceBindings(ctx, kind, id, ids)
}

// ChangeRoleMembers 原子增减角色成员，保留其他角色并检查委派边界及所有资源版本。
func (service *RBACService) ChangeRoleMembers(
	ctx context.Context,
	id string,
	input model.RBACMemberInput,
	add bool,
) error {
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
	return service.mutate(ctx, "rbac.users.write", action, id, func(transaction *repository.RBACRepository) error {
		if err := rbacAuthorize(ctx, transaction, "rbac.roles.read"); err != nil {
			return err
		}
		role, err := transaction.Entry(ctx, "roles", id)
		if err != nil {
			return err
		}
		if err := rbacVersion(role.Version, input.Version); err != nil {
			return err
		}
		if err := rbacGrantRole(ctx, transaction, role); err != nil {
			return err
		}
		before := make(map[string]any, len(input.UserIDs))
		members := make([]model.RBACUser, 0, len(input.UserIDs))
		for _, userID := range input.UserIDs {
			user, err := transaction.User(ctx, userID)
			if err != nil {
				return err
			}
			if err := rbacVersion(user.Version, input.UserVersions[userID]); err != nil {
				return err
			}
			roles, err := transaction.Bindings(ctx, "users", userID)
			if err != nil {
				return err
			}
			if err := rbacGrantRoles(ctx, transaction, roles); err != nil {
				return err
			}
			assigned := false
			for _, current := range roles {
				if strings.EqualFold(current.ID, id) {
					assigned = true
				}
			}
			if assigned == add {
				return response.New(http.StatusConflict, "MEMBERSHIP_CHANGED", "成员关联已变化，请刷新后重试", nil)
			}
			if add && len(roles) >= 100 {
				return response.BadRequest("用户最多100个角色", nil)
			}
			before[userID] = map[string]any{"user": user, "roles": roles}
			members = append(members, user)
		}
		metadata["members"] = members
		if err := transaction.ChangeRoleMembers(ctx, id, input.UserIDs, add); err != nil {
			return err
		}
		actor, _ := model.UserFromContext(ctx)
		details := make([]map[string]any, 0, len(input.UserIDs))
		for _, userID := range input.UserIDs {
			after, err := transaction.Snapshot(ctx, "users.bindings.replace", userID)
			if err != nil {
				return err
			}
			details = append(details, map[string]any{"before": before[userID], "after": after, "role_id": id})
		}
		return transaction.AuditBatch(ctx, actor.UserID, "users.bindings.replace", input.UserIDs, details)
	}, metadata)
}
