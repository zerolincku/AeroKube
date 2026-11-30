package middleware

import (
	"context"
	"net/http"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

// TokenValidator 用于验证 Bearer Token 并提取合法用户上下文。
type TokenValidator func(ctx context.Context, token string) (model.UserContext, error)

// AuthOption 配置认证中间件选项。
type AuthOption func(*authConfig)

type authConfig struct {
	required       bool
	tokenValidator TokenValidator
	trustGateway   bool
}

// WithRequiredAuth 设置是否强制需要身份认证。
func WithRequiredAuth(required bool) AuthOption {
	return func(c *authConfig) {
		c.required = required
	}
}

// WithTokenValidator 设置 Bearer Token 校验器。
func WithTokenValidator(validator TokenValidator) AuthOption {
	return func(c *authConfig) {
		c.tokenValidator = validator
	}
}

// WithTrustGateway 设置是否信任网关透传的身份头部（X-User-ID / X-Username / X-Role）。
// 默认不信任，防止外部客户端直接伪造头部身份。
func WithTrustGateway(trust bool) AuthOption {
	return func(c *authConfig) {
		c.trustGateway = trust
	}
}

// Auth 提供身份认证中间件脚手架。
// 支持从 Authorization Bearer 头（配合 TokenValidator）或受信任的网关透传头提取用户身份信息。
func Auth(opts ...AuthOption) gin.HandlerFunc {
	cfg := authConfig{
		required:     false,
		trustGateway: false,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	return func(c *gin.Context) {
		var user model.UserContext

		// 1. 若显式开启网关信任，优先从网关透传头部获取
		if cfg.trustGateway {
			if userID := strings.TrimSpace(c.GetHeader("X-User-ID")); userID != "" {
				user.UserID = userID
				user.Username = strings.TrimSpace(c.GetHeader("X-Username"))
				user.Role = strings.TrimSpace(c.GetHeader("X-Role"))
			}
		}

		// 2. 其次从 Authorization Bearer 提取并验证
		if user.UserID == "" {
			authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
			if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
				token := strings.TrimSpace(authHeader[7:])
				if token != "" {
					if cfg.tokenValidator != nil {
						validatedUser, err := cfg.tokenValidator(c.Request.Context(), token)
						if err != nil {
							response.Error(c, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "身份凭证无效", nil))
							c.Abort()
							return
						}
						user = validatedUser
					} else if cfg.required {
						response.Error(c, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "未配置身份验证服务或未提供有效凭证", nil))
						c.Abort()
						return
					}
				}
			}
		}

		// 3. 校验强制认证规则
		if cfg.required && user.UserID == "" {
			response.Error(c, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "未提供有效身份凭证", nil))
			c.Abort()
			return
		}

		// 4. 注入 Gin 上下文及 Request Context
		if user.UserID != "" {
			c.Set("user", user)
			c.Request = c.Request.WithContext(model.WithUser(c.Request.Context(), user))
		}

		c.Next()
	}
}
