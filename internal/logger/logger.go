// Package logger 提供 slog 初始化与上下文属性注入。
package logger

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"aero-kube/internal/model"
)

// ContextHandler 包装 slog.Handler，自动从 context 中提取 request_id 和 user_id。
type ContextHandler struct{ slog.Handler }

// NewContextHandler 创建带 context 提取能力的 slog.Handler。
func NewContextHandler(h slog.Handler) *ContextHandler { return &ContextHandler{Handler: h} }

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

// Init 初始化全局结构化 JSON 日志。
func Init(level string) error { return InitWithFormat(level, "json") }

// InitWithFormat 按指定级别和格式（json / text）初始化全局 slog 日志。
func InitWithFormat(level, format string) error {
	var slogLevel slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "", "info":
		slogLevel = slog.LevelInfo
	case "debug":
		slogLevel = slog.LevelDebug
	case "warn", "warning":
		slogLevel = slog.LevelWarn
	case "error":
		slogLevel = slog.LevelError
	default:
		return fmt.Errorf("unsupported log level: %s", level)
	}
	opts := &slog.HandlerOptions{Level: slogLevel}
	var h slog.Handler = slog.NewJSONHandler(os.Stdout, opts)
	if f := strings.ToLower(strings.TrimSpace(format)); f == "text" || f == "console" {
		h = slog.NewTextHandler(os.Stdout, opts)
	}
	slog.SetDefault(slog.New(NewContextHandler(h)))
	return nil
}
