// Package middleware 提供 Gin 中间件。
package middleware

import (
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/cache"

	"github.com/gin-gonic/gin"
)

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
	return func(c *rateLimitConfig) {
		c.prefix = prefix
	}
}

// DefaultKeyFunc 默认优先使用已登录用户 UserID，未登录时回退到客户端 IP。
// 注意：基于 IP 的限流依赖 Gin 的信任代理配置；在直连部署下必须禁用可信代理（r.SetTrustedProxies(nil)），
// 防止攻击者伪造 X-Forwarded-For 篡改客户端 IP 绕过限流。
func DefaultKeyFunc(c *gin.Context) string {
	if u, ok := model.UserFromContext(c.Request.Context()); ok && u.UserID != "" {
		return "u:" + u.UserID
	}
	return "ip:" + c.ClientIP()
}

// RateLimit 提供基于统一 Cache 接口的分布式限流中间件。
// scope: 限流策略的业务作用域/命名空间（如 "global"、"orders"、"auth:login"），不同 scope 计数器互相隔离。
// limit: 单个窗口内允许的最大请求数。
// window: 限流时间窗口。
func RateLimit(store cache.Cache, scope string, limit int64, window time.Duration, opts ...RateLimitOption) gin.HandlerFunc {
	cleanScope := strings.TrimSpace(scope)
	if cleanScope == "" {
		cleanScope = "default"
	}
	cfg := rateLimitConfig{
		keyFunc: DefaultKeyFunc,
		prefix:  fmt.Sprintf("ratelimit:%s:", cleanScope),
	}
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

		keyIdentifier := cfg.keyFunc(c)
		if keyIdentifier == "" {
			c.Next()
			return
		}

		cacheKey := fmt.Sprintf("%s%s", cfg.prefix, keyIdentifier)
		count, remainingTTL, err := store.Incr(c.Request.Context(), cacheKey, window)
		if err != nil {
			slog.Warn("rate limiter check failed, falling back to allow", "key", cacheKey, "err", err)
			c.Next()
			return
		}

		remaining := limit - count
		if remaining < 0 {
			remaining = 0
		}

		if remainingTTL <= 0 {
			remainingTTL = window
		}

		resetTime := time.Now().Add(remainingTTL).Unix()
		retryAfterSec := int64(math.Ceil(remainingTTL.Seconds()))
		if retryAfterSec <= 0 {
			retryAfterSec = 1
		}

		c.Header("X-RateLimit-Limit", strconv.FormatInt(limit, 10))
		c.Header("X-RateLimit-Remaining", strconv.FormatInt(remaining, 10))
		c.Header("X-RateLimit-Reset", strconv.FormatInt(resetTime, 10))

		if count > limit {
			c.Header("Retry-After", strconv.FormatInt(retryAfterSec, 10))
			response.Error(c, response.New(http.StatusTooManyRequests, "RATE_LIMIT_EXCEEDED", "请求过于频繁，请稍后重试", nil))
			c.Abort()
			return
		}

		c.Next()
	}
}
