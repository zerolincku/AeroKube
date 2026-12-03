package model

import (
	"encoding/json"
	"time"
)

// RBACUser 表示用户公开信息，密码摘要不参与 JSON 序列化。
type RBACUser struct {
	ID                 string    `json:"id"`
	Username           string    `json:"username"`
	DisplayName        string    `json:"display_name"`
	PasswordHash       string    `json:"-"`
	Enabled            bool      `json:"enabled"`
	MustChangePassword bool      `json:"must_change_password"`
	Version            int64     `json:"version"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// RBACEntry 表示角色或权限的管理信息。
type RBACEntry struct {
	ID          string    `json:"id"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Enabled     bool      `json:"enabled"`
	Builtin     bool      `json:"builtin"`
	Version     int64     `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// RBACUserInput 定义用户创建和更新参数。
type RBACUserInput struct {
	RoleIDs            *[]string `json:"role_ids,omitempty"`
	Username           string    `json:"username"`
	DisplayName        string    `json:"display_name"`
	Password           string    `json:"password"`
	Enabled            *bool     `json:"enabled,omitempty"`
	Version            int64     `json:"version"`
	MustChangePassword *bool     `json:"must_change_password,omitempty"`
}

// RBACEntryInput 定义角色和权限的创建、更新参数。
type RBACEntryInput struct {
	PermissionIDs *[]string `json:"permission_ids,omitempty"`
	Code          string    `json:"code"`
	Name          string    `json:"name"`
	Description   string    `json:"description"`
	Enabled       *bool     `json:"enabled,omitempty"`
	Version       int64     `json:"version"`
}

// RBACBindingInput 用父资源版本保护全量关联替换。
type RBACBindingInput struct {
	IDs     []string `json:"ids"`
	Version int64    `json:"version"`
}

// RBACQuery 定义分页和过滤条件。
type RBACQuery struct {
	Assigned        *bool      `form:"assigned"`
	Page            int        `form:"page"`
	PageSize        int        `form:"page_size"`
	Search          string     `form:"search"`
	Enabled         *bool      `form:"enabled"`
	RoleID          string     `form:"role_id"`
	ActorID         string     `form:"actor_id"`
	Action          string     `form:"action"`
	TargetID        string     `form:"target_id"`
	ExecutionSource string     `form:"execution_source"`
	From            *time.Time `form:"from" time_format:"2006-01-02T15:04:05Z07:00"`
	To              *time.Time `form:"to" time_format:"2006-01-02T15:04:05Z07:00"`
}

// RBACPage 保存分页结果。
type RBACPage[T any] struct {
	Items    []T   `json:"items"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
}

// RBACIdentity 包含用户、已分配角色及当前有效权限。
type RBACIdentity struct {
	User        RBACUser    `json:"user"`
	Roles       []RBACEntry `json:"roles"`
	Permissions []string    `json:"permissions"`
}

// RBACLogin 定义密码登录参数。
type RBACLogin struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// RBACSession 返回一次性展示的会话令牌及有效期。
type RBACSession struct {
	AccessToken        string    `json:"access_token"`
	TokenType          string    `json:"token_type"`
	ExpiresAt          time.Time `json:"expires_at"`
	MustChangePassword bool      `json:"must_change_password"`
}

// RBACPasswordInput 定义自主改密和管理员重置密码参数。
type RBACPasswordInput struct {
	CurrentPassword    string `json:"current_password"`
	NewPassword        string `json:"new_password"`
	Version            int64  `json:"version"`
	MustChangePassword *bool  `json:"must_change_password,omitempty"`
}

// RBACAudit 保存不含凭证的授权操作审计记录。
type RBACAudit struct {
	ID              int64           `json:"id"`
	ActorID         *string         `json:"actor_id"`
	Action          string          `json:"action"`
	TargetID        string          `json:"target_id"`
	ExecutionSource string          `json:"execution_source"`
	RequestID       string          `json:"request_id"`
	CreatedAt       time.Time       `json:"created_at"`
	Details         json.RawMessage `json:"details"`
}

// RBACUserPatch 定义仅修改显式提供字段的用户更新请求。
type RBACUserPatch struct {
	RoleIDs     *[]string `json:"role_ids,omitempty"`
	DisplayName *string   `json:"display_name,omitempty"`
	Enabled     *bool     `json:"enabled,omitempty"`
	Version     int64     `json:"version"`
}

// RBACEntryPatch 定义仅修改显式提供字段的角色或权限更新请求。
type RBACEntryPatch struct {
	PermissionIDs *[]string `json:"permission_ids,omitempty"`
	Name          *string   `json:"name,omitempty"`
	Description   *string   `json:"description,omitempty"`
	Enabled       *bool     `json:"enabled,omitempty"`
	Version       int64     `json:"version"`
}

// RBACProfileInput 仅允许用户修改自己的展示资料。
type RBACProfileInput struct {
	DisplayName *string `json:"display_name,omitempty"`
	Version     int64   `json:"version"`
}

// RBACSessionInfo 表示可管理的会话，不包含令牌或摘要。
type RBACSessionInfo struct {
	ID        string    `json:"id"`
	Current   bool      `json:"current"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// RBACLoginState 表示账号登录失败次数及锁定截止时间。
type RBACLoginState struct {
	Failures    int        `json:"failures"`
	LockedUntil *time.Time `json:"locked_until"`
}

// RBACMemberInput 定义角色成员批量增减及其乐观锁版本。
type RBACMemberInput struct {
	UserIDs      []string         `json:"user_ids"`
	UserVersions map[string]int64 `json:"user_versions"`
	Version      int64            `json:"version"`
}
