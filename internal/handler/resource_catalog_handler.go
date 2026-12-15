package handler

import (
	"context"
	"net/http"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

// ResourceCatalogService 定义扩展资源配置目录业务服务接口（遵循架构分层解耦约束）。
type ResourceCatalogService interface {
	List(ctx context.Context, q model.ExtendedResourceQuery) ([]model.ExtendedResourceDefinition, error)
	Get(ctx context.Context, id string) (model.ExtendedResourceDefinition, error)
	Create(ctx context.Context, in model.CreateExtendedResourceInput) (model.ExtendedResourceDefinition, error)
	Update(ctx context.Context, id string, in model.UpdateExtendedResourceInput) (model.ExtendedResourceDefinition, error)
	Delete(ctx context.Context, id string) error
	ResetBuiltins(ctx context.Context) (model.ExtendedResourceResetResult, error)
}

// ResourceCatalogHandler 提供 /api/v1/resource-catalog/* 配置目录管理接口。
type ResourceCatalogHandler struct{ svc ResourceCatalogService }

// NewResourceCatalogHandler 创建扩展资源目录处理器。
func NewResourceCatalogHandler(svc ResourceCatalogService) *ResourceCatalogHandler {
	return &ResourceCatalogHandler{svc: svc}
}

// Register 注册扩展资源配置目录路由：所有已认证用户可读（用于全站渲染），写操作受 settings.resources.write 权限保护。
func (h *ResourceCatalogHandler) Register(api *gin.RouterGroup, auth gin.HandlerFunc, perm func(string) gin.HandlerFunc) {
	g := api.Group("/resource-catalog", auth)
	write := perm("settings.resources.write")

	g.GET("", func(c *gin.Context) {
		var q model.ExtendedResourceQuery
		if err := c.ShouldBindQuery(&q); err != nil {
			response.Error(c, response.BadRequest("查询参数不合法", err))
			return
		}
		items, err := h.svc.List(c.Request.Context(), q)
		writeResult(c, http.StatusOK, gin.H{"items": items}, err)
	})

	g.GET("/:id", func(c *gin.Context) {
		item, err := h.svc.Get(c.Request.Context(), c.Param("id"))
		writeResult(c, http.StatusOK, item, err)
	})

	g.POST("", write, func(c *gin.Context) {
		var in model.CreateExtendedResourceInput
		if err := c.ShouldBindJSON(&in); err != nil {
			response.Error(c, response.BadRequest("扩展资源配置参数不合法", err))
			return
		}
		created, err := h.svc.Create(c.Request.Context(), in)
		writeResult(c, http.StatusCreated, created, err)
	})

	g.PATCH("/:id", write, func(c *gin.Context) {
		var in model.UpdateExtendedResourceInput
		if err := c.ShouldBindJSON(&in); err != nil {
			response.Error(c, response.BadRequest("扩展资源配置更新参数不合法", err))
			return
		}
		updated, err := h.svc.Update(c.Request.Context(), c.Param("id"), in)
		writeResult(c, http.StatusOK, updated, err)
	})

	g.DELETE("/:id", write, func(c *gin.Context) {
		writeDeleted(c, h.svc.Delete(c.Request.Context(), c.Param("id")))
	})

	g.POST("/reset-builtins", write, func(c *gin.Context) {
		res, err := h.svc.ResetBuiltins(c.Request.Context())
		writeResult(c, http.StatusOK, res, err)
	})
}
