// Package logger 提供与主控制面一致的结构化 JSON 日志初始化。
package logger

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
)

type requestIDCtxKey struct{}

// WithRequestID 将 request_id 写入 context。
func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDCtxKey{}, requestID)
}

// RequestIDFromContext 从 context 中读取 request_id。
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(requestIDCtxKey{}).(string); ok {
		return v
	}
	return ""
}

// ContextHandler 自动从 context 中提取 request_id 注入结构化日志。
type ContextHandler struct {
	next slog.Handler
}

// NewContextHandler 包装底层 slog.Handler。
func NewContextHandler(next slog.Handler) slog.Handler {
	return &ContextHandler{next: next}
}

// Enabled 透传日志级别判断。
func (h *ContextHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

// Handle 附加 request_id 后交由底层 Handler 输出。
func (h *ContextHandler) Handle(ctx context.Context, r slog.Record) error {
	if reqID := RequestIDFromContext(ctx); reqID != "" {
		hasReqID := false
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == "request_id" {
				hasReqID = true
				return false
			}
			return true
		})
		if !hasReqID {
			r.AddAttrs(slog.String("request_id", reqID))
		}
	}
	return h.next.Handle(ctx, r)
}

// WithAttrs 透传属性附加。
func (h *ContextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &ContextHandler{next: h.next.WithAttrs(attrs)}
}

// WithGroup 透传分组附加。
func (h *ContextHandler) WithGroup(name string) slog.Handler {
	return &ContextHandler{next: h.next.WithGroup(name)}
}

// Init 初始化全局结构化 JSON 日志。
func Init(level string) error {
	return InitWithFormat(level, "json")
}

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
	var handler slog.Handler
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "text", "console":
		handler = slog.NewTextHandler(os.Stdout, opts)
	default:
		handler = slog.NewJSONHandler(os.Stdout, opts)
	}
	slog.SetDefault(slog.New(NewContextHandler(handler)))
	return nil
}
