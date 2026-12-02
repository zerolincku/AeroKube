package model

import "time"

// ScopeAllNamespaces 表示授予目标集群下全部命名空间的数据权限通配符。
const ScopeAllNamespaces = "*"

// RoleClusterScope 表示分配给 RBAC 角色的单条集群/命名空间数据权限规则。
type RoleClusterScope struct {
	ID          string    `json:"id"`
	RoleID      string    `json:"role_id"`
	ClusterID   string    `json:"cluster_id"`
	ClusterCode string    `json:"cluster_code,omitempty"`
	ClusterName string    `json:"cluster_name,omitempty"`
	Namespace   string    `json:"namespace"`    // "*" 或具体命名空间名
	AccessLevel string    `json:"access_level"` // "read" | "write"
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// RoleClusterScopeRuleInput 表示管理员提交的单条数据权限规则。
type RoleClusterScopeRuleInput struct {
	ClusterID   string `json:"cluster_id"`
	Namespace   string `json:"namespace"`
	AccessLevel string `json:"access_level"`
}

// RoleClusterScopesUpdateInput 表示整组替换角色数据权限规则的请求体。
type RoleClusterScopesUpdateInput struct {
	Items []RoleClusterScopeRuleInput `json:"items"`
}
