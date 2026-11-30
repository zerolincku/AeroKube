// Package logger 提供 slog 初始化。
package logger

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
)

// Init 初始化全局结构化日志。
func Init(level string) error {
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

	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slogLevel})
	slog.SetDefault(slog.New(NewContextHandler(handler)))
	return nil
}
