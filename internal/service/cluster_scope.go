package service

import (
	"context"
	"fmt"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"
)

// ClusterScopeStore 定义可选的角色集群/命名空间数据权限存储接口。
type ClusterScopeStore interface {
	ListRoleClusterScopes(ctx context.Context, roleID string) ([]model.RoleClusterScope, error)
	ReplaceRoleClusterScopes(ctx context.Context, roleID string, rules []model.RoleClusterScopeRuleInput, auditDetails map[string]any) ([]model.RoleClusterScope, error)
	ListUserClusterScopes(ctx context.Context, userID string) (bool, []model.RoleClusterScope, error)
}

// UserDataScope 封装当前用户的有效集群/命名空间数据访问范围（多角色取并集）。
type UserDataScope struct {
	Unrestricted   bool
	clusterRead    map[string]bool
	clusterWrite   map[string]bool // 需要 namespace="*" 且 access_level="write"
	clusterAllNS   map[string]bool // 该集群是否拥有 namespace="*" 读权限
	nsRead         map[string]map[string]bool
	nsWrite        map[string]map[string]bool
}

// BuildUserDataScope 根据用户是否为 superadmin 及其绑定角色的 scope 规则构造数据权限视图。
// 规则：
//   - superadmin 或未绑定任何 scope 规则的角色：Unrestricted = true（向下兼容现有角色）
//   - 只要用户有效角色中配置了至少一条 scope 规则：严格启用白名单模式，write 自动蕴含 read。
func BuildUserDataScope(isSuperAdmin bool, rules []model.RoleClusterScope) UserDataScope {
	if isSuperAdmin || len(rules) == 0 {
		return UserDataScope{Unrestricted: true}
	}
	scope := UserDataScope{
		Unrestricted: false,
		clusterRead:  make(map[string]bool),
		clusterWrite: make(map[string]bool),
		clusterAllNS: make(map[string]bool),
		nsRead:       make(map[string]map[string]bool),
		nsWrite:      make(map[string]map[string]bool),
	}
	for _, r := range rules {
		cid := strings.TrimSpace(r.ClusterID)
		ns := strings.TrimSpace(r.Namespace)
		if cid == "" {
			continue
		}
		if ns == "" {
			ns = model.ScopeAllNamespaces
		}
		isWrite := strings.EqualFold(r.AccessLevel, "write")
		scope.clusterRead[cid] = true

		if ns == model.ScopeAllNamespaces {
			scope.clusterAllNS[cid] = true
			if isWrite {
				scope.clusterWrite[cid] = true
			}
			continue
		}

		if scope.nsRead[cid] == nil {
			scope.nsRead[cid] = make(map[string]bool)
		}
		scope.nsRead[cid][ns] = true
		if isWrite {
			if scope.nsWrite[cid] == nil {
				scope.nsWrite[cid] = make(map[string]bool)
			}
			scope.nsWrite[cid][ns] = true
		}
	}
	return scope
}

// CanReadCluster 判断用户是否拥有指定集群的读取权限。
func (s UserDataScope) CanReadCluster(clusterID string) bool {
	if s.Unrestricted {
		return true
	}
	return s.clusterRead[clusterID]
}

// CanWriteCluster 判断用户是否拥有指定集群级写权限（要求该集群具备 namespace="*" 且 write）。
func (s UserDataScope) CanWriteCluster(clusterID string) bool {
	if s.Unrestricted {
		return true
	}
	return s.clusterWrite[clusterID]
}

// CanReadNamespace 判断用户是否拥有指定集群下指定命名空间（或 _all）的读取权限。
func (s UserDataScope) CanReadNamespace(clusterID, namespace string) bool {
	if s.Unrestricted {
		return true
	}
	if !s.clusterRead[clusterID] {
		return false
	}
	ns := strings.TrimSpace(namespace)
	if ns == "" || ns == kubeclient.AllNamespaces {
		// _all 场景允许进入，但查询层必须按 AllowedReadNamespaces 过滤返回结果
		return true
	}
	if s.clusterAllNS[clusterID] {
		return true
	}
	return s.nsRead[clusterID][ns]
}

// CanWriteNamespace 判断用户是否拥有指定集群下指定命名空间的写入权限。
func (s UserDataScope) CanWriteNamespace(clusterID, namespace string) bool {
	if s.Unrestricted {
		return true
	}
	if s.clusterWrite[clusterID] {
		return true
	}
	ns := strings.TrimSpace(namespace)
	if ns == "" || ns == kubeclient.AllNamespaces {
		return false
	}
	return s.nsWrite[clusterID][ns]
}

// AllowedReadNamespaces 返回用户在指定集群允许读取的命名空间集合；all=true 表示全部命名空间。
func (s UserDataScope) AllowedReadNamespaces(clusterID string) (bool, map[string]bool) {
	if s.Unrestricted || s.clusterAllNS[clusterID] {
		return true, nil
	}
	return false, s.nsRead[clusterID]
}

func (s *ClusterService) resolveDataScope(ctx context.Context) (UserDataScope, error) {
	scopeStore, ok := s.store.(ClusterScopeStore)
	if !ok {
		return UserDataScope{Unrestricted: true}, nil
	}
	user, ok := model.UserFromContext(ctx)
	if !ok || strings.TrimSpace(user.UserID) == "" {
		// 后台巡检等非 HTTP 用户上下文不受限制
		return UserDataScope{Unrestricted: true}, nil
	}
	isSuper, rules, err := scopeStore.ListUserClusterScopes(ctx, user.UserID)
	if err != nil {
		return UserDataScope{}, response.Internal("读取用户数据权限失败", err)
	}
	return BuildUserDataScope(isSuper, rules), nil
}

func (s *ClusterService) requireClusterRead(ctx context.Context, clusterID string) (UserDataScope, error) {
	scope, err := s.resolveDataScope(ctx)
	if err != nil {
		return UserDataScope{}, err
	}
	if !scope.CanReadCluster(clusterID) {
		return UserDataScope{}, response.Forbidden("无权访问该集群的数据范围")
	}
	return scope, nil
}

func (s *ClusterService) requireClusterWrite(ctx context.Context, clusterID string) error {
	scope, err := s.resolveDataScope(ctx)
	if err != nil {
		return err
	}
	if !scope.CanWriteCluster(clusterID) {
		return response.Forbidden("无权对该集群执行集群级写入操作（需具备全命名空间读写数据权限）")
	}
	return nil
}

func (s *ClusterService) requireNamespaceRead(ctx context.Context, clusterID, namespace string) (UserDataScope, error) {
	scope, err := s.resolveDataScope(ctx)
	if err != nil {
		return UserDataScope{}, err
	}
	if !scope.CanReadNamespace(clusterID, namespace) {
		return UserDataScope{}, response.Forbidden(fmt.Sprintf("无权读取命名空间 %q 的资源数据", namespace))
	}
	return scope, nil
}

func (s *ClusterService) requireNamespaceWrite(ctx context.Context, clusterID, namespace string) error {
	scope, err := s.resolveDataScope(ctx)
	if err != nil {
		return err
	}
	if !scope.CanWriteNamespace(clusterID, namespace) {
		return response.Forbidden(fmt.Sprintf("无权修改命名空间 %q 的资源数据", namespace))
	}
	return nil
}

// ListRoleClusterScopes 查询指定角色已配置的集群与命名空间数据权限列表。
func (s *ClusterService) ListRoleClusterScopes(ctx context.Context, roleID string) ([]model.RoleClusterScope, error) {
	scopeStore, ok := s.store.(ClusterScopeStore)
	if !ok {
		return []model.RoleClusterScope{}, nil
	}
	items, err := scopeStore.ListRoleClusterScopes(ctx, strings.TrimSpace(roleID))
	if err != nil {
		return nil, mapStoreErr(err)
	}
	return items, nil
}

// ReplaceRoleClusterScopes 校验并整组替换指定角色的集群/命名空间数据权限规则。
func (s *ClusterService) ReplaceRoleClusterScopes(ctx context.Context, roleID string, input model.RoleClusterScopesUpdateInput) ([]model.RoleClusterScope, error) {
	scopeStore, ok := s.store.(ClusterScopeStore)
	if !ok {
		return nil, response.Internal("当前存储不支持角色数据权限配置", nil)
	}
	clean := make([]model.RoleClusterScopeRuleInput, 0, len(input.Items))
	for _, item := range input.Items {
		cid := strings.TrimSpace(item.ClusterID)
		if cid == "" {
			return nil, response.BadRequest("cluster_id 不能为空", nil)
		}
		ns := strings.TrimSpace(item.Namespace)
		if ns == "" {
			ns = model.ScopeAllNamespaces
		}
		if ns != model.ScopeAllNamespaces {
			if err := kubeclient.ValidateNamespaceName(ns); err != nil {
				return nil, response.BadRequest("命名空间名称不合法: "+ns, nil)
			}
		}
		level := strings.ToLower(strings.TrimSpace(item.AccessLevel))
		if level != "read" && level != "write" {
			return nil, response.BadRequest("access_level 仅支持 read 或 write", nil)
		}
		clean = append(clean, model.RoleClusterScopeRuleInput{
			ClusterID:   cid,
			Namespace:   ns,
			AccessLevel: level,
		})
	}
	audit := map[string]any{
		"role_id": roleID,
		"count":   len(clean),
		"rules":   clean,
	}
	items, err := scopeStore.ReplaceRoleClusterScopes(ctx, strings.TrimSpace(roleID), clean, audit)
	if err != nil {
		if strings.Contains(err.Error(), "superadmin") {
			return nil, response.BadRequest(err.Error(), nil)
		}
		return nil, mapStoreErr(err)
	}
	return items, nil
}
