package app

import (
	"net/http"
	"time"

	"aero-kube/internal/metrics"
	"aero-kube/internal/middleware"
	"aero-kube/internal/response"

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
		if a.cacheRuntime != nil && a.cacheRuntime.Store != nil {
			api.Use(middleware.RateLimit(a.cacheRuntime.Store, "global", 120, time.Minute))
		}
		auth := middleware.RBACAuth(deps.rbacService)
		perm := func(permission string) gin.HandlerFunc {
			return middleware.RBACPermission(deps.rbacService, permission)
		}
		deps.rbacHandler.Register(api, auth)
		deps.clusterHandler.Register(api, auth, perm)
	}
}
