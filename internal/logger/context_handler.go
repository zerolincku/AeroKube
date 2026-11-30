package logger

import (
	"context"
	"log/slog"

	"aero-kube/internal/model"
)

// ContextHandler 包装 slog.Handler，自动从 context 中提取 request_id 和 user_id。
type ContextHandler struct {
	slog.Handler
}

// NewContextHandler 创建带 context 提取能力的 slog.Handler。
func NewContextHandler(h slog.Handler) *ContextHandler {
	return &ContextHandler{Handler: h}
}

// Handle 在日志中自动追加 context 中的 request_id 和 user_id 属性。
func (h *ContextHandler) Handle(ctx context.Context, r slog.Record) error {
	if ctx != nil {
		if reqID := model.RequestIDFromContext(ctx); reqID != "" {
			r.AddAttrs(slog.String("request_id", reqID))
		}
		if u, ok := model.UserFromContext(ctx); ok && u.UserID != "" {
			r.AddAttrs(slog.String("user_id", u.UserID))
		}
	}
	return h.Handler.Handle(ctx, r)
}

// WithAttrs 派生包含固定属性的 ContextHandler。
func (h *ContextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &ContextHandler{Handler: h.Handler.WithAttrs(attrs)}
}

// WithGroup 派生包含属性分组的 ContextHandler。
func (h *ContextHandler) WithGroup(name string) slog.Handler {
	return &ContextHandler{Handler: h.Handler.WithGroup(name)}
}
