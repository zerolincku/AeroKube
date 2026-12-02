package middleware

import (
	"context"
	"net/http"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

// RBACAuthorizer 定义会话认证及实时权限检查能力。
type RBACAuthorizer interface {
	Authenticate(context.Context, string) (model.UserContext, error)
	Authorize(context.Context, string) error
}

// RBACAuth 校验服务端会话，不信任客户端传入的用户或角色头。
func RBACAuth(authorizer RBACAuthorizer) gin.HandlerFunc {
	return RBACAuthWithWSTickets(authorizer, nil)
}

// RBACAuthWithWSTickets 校验服务端会话；对 WebSocket 握手优先接受一次性短效 ?ticket=，避免长期 Token 出现在 URL 与代理日志中。
func RBACAuthWithWSTickets(authorizer RBACAuthorizer, tickets *WSTicketStore) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		ctx.Header("Cache-Control", "no-store")
		isWS := ctx.Request.Method == http.MethodGet &&
			strings.EqualFold(ctx.GetHeader("Upgrade"), "websocket")

		if isWS && tickets != nil {
			if ticket := strings.TrimSpace(ctx.Query("ticket")); ticket != "" {
				user, ok := tickets.ConsumeCtx(ctx.Request.Context(), ticket)
				if !ok {
					response.Error(ctx, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "WebSocket 握手票据无效或已过期", nil))
					ctx.Abort()
					return
				}
				ctx.Set("user", user)
				ctx.Request = ctx.Request.WithContext(model.WithUser(ctx.Request.Context(), user))
				ctx.Next()
				return
			}
		}

		parts := strings.Fields(ctx.GetHeader("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			ctx.Header("WWW-Authenticate", "Bearer")
			response.Error(ctx, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "需要 Bearer 身份凭证", nil))
			ctx.Abort()
			return
		}
		user, err := authorizer.Authenticate(ctx.Request.Context(), parts[1])
		if err != nil {
			response.Error(ctx, err)
			ctx.Abort()
			return
		}
		ctx.Set("user", user)
		ctx.Request = ctx.Request.WithContext(model.WithUser(ctx.Request.Context(), user))
		ctx.Next()
	}
}

// RBACPermission 在执行请求前检查指定权限。
func RBACPermission(authorizer RBACAuthorizer, permission string) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if err := authorizer.Authorize(ctx.Request.Context(), permission); err != nil {
			response.Error(ctx, err)
			ctx.Abort()
			return
		}
		ctx.Next()
	}
}
