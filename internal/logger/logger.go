// Package logger 提供 slog 初始化。
package logger

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
)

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
