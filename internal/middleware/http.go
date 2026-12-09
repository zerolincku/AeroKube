// Package middleware 提供 Gin 中间件。
package middleware

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/cache"

	"github.com/gin-gonic/gin"
)

const (
	// RequestIDKey 是请求 ID 在 Gin context 中的 key。
	RequestIDKey = "request_id"
	// RequestIDHeader 是请求 ID 的 HTTP header 名称。
	RequestIDHeader = "X-Request-ID"
)

// RequestID 为请求注入或透传请求 ID。
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(RequestIDHeader)
		if id == "" {
			var b [16]byte
			if _, err := rand.Read(b[:]); err != nil {
				id = time.Now().UTC().Format("20060102150405.000000000")
			} else {
				id = hex.EncodeToString(b[:])
			}
		}
		c.Set(RequestIDKey, id)
		c.Writer.Header().Set(RequestIDHeader, id)
		c.Request = c.Request.WithContext(model.WithRequestID(c.Request.Context(), id))
		c.Next()
	}
}

// Logger 记录 HTTP 请求日志。
func Logger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		slog.Info("request", "request_id", c.GetString(RequestIDKey), "method", c.Request.Method, "path", c.Request.URL.Path, "status", c.Writer.Status(), "latency_ms", time.Since(start).Milliseconds())
	}
}

// Recovery 捕获 panic 并返回统一错误响应。
func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if v := recover(); v != nil {
				err := fmt.Errorf("%v", v)
				slog.Error("panic recovered", "request_id", c.GetString(RequestIDKey), "path", c.Request.URL.Path, "err", err, "stack", string(debug.Stack()))
				abortErr(c, response.New(http.StatusInternalServerError, "INTERNAL", "服务器内部错误", err))
			}
		}()
		c.Next()
	}
}

func abortErr(c *gin.Context, err error) {
	response.Error(c, err)
	c.Abort()
}

// KeyFunc 提取限流维度的唯一标识 key。
type KeyFunc func(*gin.Context) string

// RateLimitOption 配置限流中间件选项。
type RateLimitOption func(*rateLimitConfig)

type rateLimitConfig struct {
	keyFunc KeyFunc
	prefix  string
}

// WithKeyFunc 自定义限流 key 提取策略。
func WithKeyFunc(fn KeyFunc) RateLimitOption {
	return func(c *rateLimitConfig) {
		if fn != nil {
			c.keyFunc = fn
		}
	}
}

// WithRateLimitPrefix 覆盖默认的限流缓存键前缀（完整自定义前缀）。
func WithRateLimitPrefix(prefix string) RateLimitOption {
	return func(c *rateLimitConfig) { c.prefix = prefix }
}

// DefaultKeyFunc 默认优先使用已登录用户 UserID，未登录时回退到客户端 IP。
func DefaultKeyFunc(c *gin.Context) string {
	if u, ok := model.UserFromContext(c.Request.Context()); ok && u.UserID != "" {
		return "u:" + u.UserID
	}
	return "ip:" + c.ClientIP()
}

// RateLimit 提供基于统一 Cache 接口的分布式限流中间件。
func RateLimit(store cache.Cache, scope string, limit int64, window time.Duration, opts ...RateLimitOption) gin.HandlerFunc {
	if scope = strings.TrimSpace(scope); scope == "" {
		scope = "default"
	}
	cfg := rateLimitConfig{keyFunc: DefaultKeyFunc, prefix: "ratelimit:" + scope + ":"}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return func(c *gin.Context) {
		if store == nil || limit <= 0 || window <= 0 {
			c.Next()
			return
		}
		keyID := cfg.keyFunc(c)
		if keyID == "" {
			c.Next()
			return
		}
		cacheKey := cfg.prefix + keyID
		count, remainingTTL, err := store.Incr(c.Request.Context(), cacheKey, window)
		if err != nil {
			slog.Warn("rate limiter check failed, falling back to allow", "key", cacheKey, "err", err)
			c.Next()
			return
		}
		if remainingTTL <= 0 {
			remainingTTL = window
		}
		c.Header("X-RateLimit-Limit", strconv.FormatInt(limit, 10))
		c.Header("X-RateLimit-Remaining", strconv.FormatInt(max(limit-count, 0), 10))
		c.Header("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(remainingTTL).Unix(), 10))
		if count > limit {
			c.Header("Retry-After", strconv.FormatInt(max(int64(math.Ceil(remainingTTL.Seconds())), 1), 10))
			abortErr(c, response.New(http.StatusTooManyRequests, "RATE_LIMIT_EXCEEDED", "请求过于频繁，请稍后重试", nil))
			return
		}
		c.Next()
	}
}
