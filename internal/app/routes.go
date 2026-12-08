package app

import (
	"context"
	"net/http"
	"strings"
	"time"

	"aero-kube/internal/metrics"
	"aero-kube/internal/middleware"
	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/cache"

	"github.com/gin-gonic/gin"
)

func (a *App) registerRoutes(r *gin.Engine) {
	deps := a.wire()

	r.GET("/healthz", func(c *gin.Context) {
		response.Success(c, gin.H{"status": "ok"})
	})
	r.GET("/readyz", func(c *gin.Context) {
		ready, components := a.CheckReadiness(c.Request.Context())
		if !ready {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"status":     "not_ready",
				"components": components,
			})
			return
		}
		response.Success(c, gin.H{
			"status":     "ready",
			"components": components,
		})
	})
	r.GET("/metrics", metrics.Handler())

	api := r.Group("/api/v1")
	{
		var rateLimitStore cache.Cache
		if a.cacheRuntime != nil && a.cacheRuntime.Store != nil {
			if a.cfg != nil && strings.EqualFold(strings.TrimSpace(a.cfg.Cache.Provider), "redis") {
				rateLimitStore = a.cacheRuntime.Store
			} else {
				// PG 模式下全局高频限流改为进程内内存计数器，避免每次请求写入 PostgreSQL 造成写放大；
				// ws-ticket 与登录失败计数等强一致安全状态仍使用共享 PG 存储。
				memLimiter := cache.NewMemoryCache()
				cleanupCtx, cancel := context.WithCancel(context.Background())
				done := memLimiter.StartCleanup(cleanupCtx, time.Minute)
				a.registerCloser(func() {
					cancel()
					<-done
				})
				rateLimitStore = memLimiter
			}
		}
		if rateLimitStore != nil {
			readLimiter := middleware.RateLimit(rateLimitStore, "global-read", 600, time.Minute)
			writeLimiter := middleware.RateLimit(rateLimitStore, "global-write", 120, time.Minute)
			api.Use(func(c *gin.Context) {
				switch c.Request.Method {
				case http.MethodGet, http.MethodHead, http.MethodOptions:
					readLimiter(c)
				default:
					writeLimiter(c)
				}
			})
		}
		var wsTicketCache cache.Cache
		if a.cacheRuntime != nil {
			wsTicketCache = a.cacheRuntime.Store
		}
		wsTickets := middleware.NewWSTicketStoreWithCache(30*time.Second, wsTicketCache)
		auth := middleware.RBACAuthWithWSTickets(deps.rbacService, wsTickets)
		perm := func(permission string) gin.HandlerFunc {
			return middleware.RBACPermission(deps.rbacService, permission)
		}
		var aiSharedSecret string
		if a.cfg != nil {
			aiSharedSecret = a.cfg.AI.SharedSecret
		}
		standardAPI := api.Group("")
		standardAPI.Use(middleware.AISignature(aiSharedSecret, model.ExecutionSourceHuman))
		standardAPI.POST("/auth/ws-ticket", auth, middleware.IssueWSTicketHandler(wsTickets))
		deps.rbacHandler.Register(standardAPI, auth)
		deps.clusterHandler.Register(standardAPI, auth, perm)
		deps.taskHandler.Register(standardAPI, auth, perm)
		deps.aiHandler.Register(standardAPI, auth, perm)
		deps.mcpServer.Register(api, auth, middleware.AISignature(aiSharedSecret, model.ExecutionSourceMCP))
	}
}
