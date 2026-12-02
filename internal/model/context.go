package model

import "context"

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
	meta, ok := AIContextFromContext(ctx)
	if !ok {
		return ExecutionSourceHuman
	}
	switch meta.Source {
	case ExecutionSourceAI, ExecutionSourceMCP:
		return meta.Source
	default:
		return ExecutionSourceHuman
	}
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
