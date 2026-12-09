// Package model 定义请求、响应和业务数据结构。
package model

import (
	"context"
	"encoding/json"
	"time"
)

type contextKey string

const (
	userContextKey      contextKey = "app:user_context"
	requestIDContextKey contextKey = "app:request_id"
	aiContextKey        contextKey = "app:ai_context"
)

// ExecutionSource 标识操作审计的执行来源。
const (
	ExecutionSourceHuman = "human"
	ExecutionSourceAI    = "ai"
	ExecutionSourceMCP   = "mcp"
)

// ScopeAllNamespaces 表示授予目标集群下全部命名空间的数据权限通配符。
const ScopeAllNamespaces = "*"

// 异步任务状态与任务类型常量。
const (
	TaskStatusPending   = "pending"
	TaskStatusRunning   = "running"
	TaskStatusSucceeded = "succeeded"
	TaskStatusFailed    = "failed"
	TaskTypeNodeDrain   = "cluster.node.drain"
	TaskTypeApplyYAML   = "cluster.apply_yaml"
	TaskTypeClusterSync = "cluster.sync"
)

// AIContext 保存经 HMAC 验签通过的 AI 助手或外部 MCP 调用元数据。
type AIContext struct {
	Source     string `json:"source"`
	SessionID  string `json:"session_id,omitempty"`
	RunID      string `json:"run_id,omitempty"`
	ApprovalID string `json:"approval_id,omitempty"`
	Mode       string `json:"mode,omitempty"`
	Tool       string `json:"tool,omitempty"`
}

// WithAIContext 将 AI/MCP 调用元数据存入 context。
func WithAIContext(ctx context.Context, meta AIContext) context.Context {
	return context.WithValue(ctx, aiContextKey, meta)
}

// AIContextFromContext 从 context 提取 AI/MCP 调用元数据。
func AIContextFromContext(ctx context.Context) (AIContext, bool) {
	if ctx == nil {
		return AIContext{}, false
	}
	meta, ok := ctx.Value(aiContextKey).(AIContext)
	return meta, ok
}

// ExecutionSourceFromContext 返回当前请求的审计执行来源（默认 human）。
func ExecutionSourceFromContext(ctx context.Context) string {
	if meta, ok := AIContextFromContext(ctx); ok && (meta.Source == ExecutionSourceAI || meta.Source == ExecutionSourceMCP) {
		return meta.Source
	}
	return ExecutionSourceHuman
}

// UserContext 保存已认证的用户上下文信息。
type UserContext struct {
	UserID             string `json:"user_id"`
	Username           string `json:"username"`
	Role               string `json:"role"`
	SessionHash        string `json:"-"`
	MustChangePassword bool   `json:"-"`
}

// WithUser 将用户信息存入 context。
func WithUser(ctx context.Context, u UserContext) context.Context {
	return context.WithValue(ctx, userContextKey, u)
}

// UserFromContext 从 context 获取已认证的用户信息。
func UserFromContext(ctx context.Context) (UserContext, bool) {
	if ctx == nil {
		return UserContext{}, false
	}
	u, ok := ctx.Value(userContextKey).(UserContext)
	return u, ok
}

// WithRequestID 将请求 ID 存入 context。
func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDContextKey, requestID)
}

// RequestIDFromContext 从 context 获取请求 ID。
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(requestIDContextKey).(string)
	return id
}

// EventEnvelope 定义跨组件、跨服务的标准事件信封，承载全链路上下文元数据。
type EventEnvelope[T any] struct {
	EventID   string `json:"event_id,omitempty"`
	EventType string `json:"event_type"`
	Timestamp int64  `json:"timestamp"`
	RequestID string `json:"request_id,omitempty"`
	UserID    string `json:"user_id,omitempty"`
	Data      T      `json:"data"`
}

// NewEventEnvelope 创建一个标准事件信封。
func NewEventEnvelope[T any](eventType, requestID, userID string, data T) EventEnvelope[T] {
	return EventEnvelope[T]{EventType: eventType, Timestamp: time.Now().UnixMilli(), RequestID: requestID, UserID: userID, Data: data}
}

// PageQuery 表示分页查询参数。
type PageQuery struct {
	PageNum  int32 `form:"page_num,default=1" binding:"gte=1"`
	PageSize int32 `form:"page_size,default=20" binding:"gte=1,lte=1000"`
}

// PageResponse 表示分页响应结构。
type PageResponse[T any] struct {
	Total    int64 `json:"total"`
	PageNum  int32 `json:"page_num"`
	PageSize int32 `json:"page_size"`
	Data     []T   `json:"data"`
}

// RoleClusterScope 表示分配给 RBAC 角色的单条集群/命名空间数据权限规则。
type RoleClusterScope struct {
	ID          string    `json:"id"`
	RoleID      string    `json:"role_id"`
	ClusterID   string    `json:"cluster_id"`
	ClusterCode string    `json:"cluster_code,omitempty"`
	ClusterName string    `json:"cluster_name,omitempty"`
	Namespace   string    `json:"namespace"`
	AccessLevel string    `json:"access_level"`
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

// RemoteFileEntry 描述节点或 Pod 容器目录中的单个文件/目录条目。
type RemoteFileEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Mode      string `json:"mode"`
	Size      int64  `json:"size"`
	ModTime   string `json:"mod_time"`
	IsDir     bool   `json:"is_dir"`
	IsSymlink bool   `json:"is_symlink"`
}

// RemoteFileListResult 返回远程目录路径及条目列表。
type RemoteFileListResult struct {
	Path  string            `json:"path"`
	Items []RemoteFileEntry `json:"items"`
}

// RemoteFileUploadResult 返回文件上传成功后的远程路径与字节大小。
type RemoteFileUploadResult struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// RemoteCommandResult 表示在节点宿主机或 Pod 容器中执行非交互式命令的结果。
type RemoteCommandResult struct {
	Target    string `json:"target"`
	Container string `json:"container,omitempty"`
	Command   string `json:"command"`
	ExitCode  int    `json:"exit_code"`
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	Truncated bool   `json:"truncated,omitempty"`
}

// AsyncTask 表示平台持久化与可追踪的异步运维任务。
type AsyncTask struct {
	ID            string          `json:"id"`
	TaskID        string          `json:"task_id"`
	Type          string          `json:"type"`
	Status        string          `json:"status"`
	ClusterID     string          `json:"cluster_id,omitempty"`
	Target        string          `json:"target"`
	Payload       json.RawMessage `json:"payload,omitempty"`
	Result        json.RawMessage `json:"result,omitempty"`
	ErrorMessage  string          `json:"error_message,omitempty"`
	Progress      int             `json:"progress"`
	CreatedBy     string          `json:"created_by,omitempty"`
	CreatedByName string          `json:"created_by_name,omitempty"`
	StartedAt     *time.Time      `json:"started_at,omitempty"`
	FinishedAt    *time.Time      `json:"finished_at,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

// AsyncTaskQuery 表示异步任务分页筛选参数。
type AsyncTaskQuery struct {
	Page                   int      `form:"page"`
	PageSize               int      `form:"page_size"`
	Status                 string   `form:"status"`
	Type                   string   `form:"type"`
	ClusterID              string   `form:"cluster_id"`
	Search                 string   `form:"search"`
	FilterScope            bool     `form:"-" json:"-"`
	ViewerUserID           string   `form:"-" json:"-"`
	AllowedClusterIDs      []string `form:"-" json:"-"`
	AllowedAllNSClusterIDs []string `form:"-" json:"-"`
}

// AsyncTaskQueueMessage 表示投递到 PGMQ/RabbitMQ 队列的任务载荷。
type AsyncTaskQueueMessage struct {
	TaskID   string      `json:"task_id"`
	Operator UserContext `json:"operator"`
}

// AsyncNodeDrainRequest 表示异步节点驱逐任务提交参数。
type AsyncNodeDrainRequest struct {
	ClusterID          string `json:"cluster_id" binding:"required,uuid"`
	NodeName           string `json:"node_name" binding:"required,max=253"`
	IgnoreDaemonSets   bool   `json:"ignore_daemonsets"`
	DeleteEmptyDirData bool   `json:"delete_emptydir_data"`
	Force              bool   `json:"force"`
	GracePeriodSeconds *int64 `json:"grace_period_seconds"`
	TimeoutSeconds     int    `json:"timeout_seconds"`
}

// AsyncApplyYAMLRequest 表示异步多文档 Apply YAML 任务提交参数。
type AsyncApplyYAMLRequest struct {
	ClusterID        string `json:"cluster_id" binding:"required,uuid"`
	YAML             string `json:"yaml" binding:"required"`
	DefaultNamespace string `json:"default_namespace"`
	DryRun           bool   `json:"dry_run"`
}

// AsyncClusterSyncRequest 表示异步集群同步任务提交参数。
type AsyncClusterSyncRequest struct {
	ClusterID string `json:"cluster_id" binding:"required,uuid"`
}
