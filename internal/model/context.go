package model

import "context"

type contextKey string

const (
	userContextKey      contextKey = "app:user_context"
	requestIDContextKey contextKey = "app:request_id"
)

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
