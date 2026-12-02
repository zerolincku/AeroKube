package handler

import (
	"context"
	"net/http"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

// AsyncTaskService 定义异步任务中心的 HTTP 层依赖接口。
type AsyncTaskService interface {
	ListTasks(ctx context.Context, query model.AsyncTaskQuery) (model.RBACPage[model.AsyncTask], error)
	GetTask(ctx context.Context, taskID string) (model.AsyncTask, error)
	SubmitNodeDrain(ctx context.Context, req model.AsyncNodeDrainRequest) (model.AsyncTask, error)
	SubmitApplyYAML(ctx context.Context, req model.AsyncApplyYAMLRequest) (model.AsyncTask, error)
	SubmitClusterSync(ctx context.Context, req model.AsyncClusterSyncRequest) (model.AsyncTask, error)
}

// TaskHandler 提供异步运维任务中心的 REST 接口。
type TaskHandler struct {
	service AsyncTaskService
}

// NewTaskHandler 创建异步任务处理器。
func NewTaskHandler(service AsyncTaskService) *TaskHandler {
	return &TaskHandler{service: service}
}

// Register 在 /api/v1 下注册异步任务中心路由。
func (h *TaskHandler) Register(api *gin.RouterGroup, auth gin.HandlerFunc, perm PermissionGuard) {
	if h == nil || h.service == nil {
		return
	}
	tasks := api.Group("/tasks", auth)

	tasks.GET("", perm("clusters.read"), func(ctx *gin.Context) {
		var query model.AsyncTaskQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListTasks(ctx.Request.Context(), query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	tasks.GET("/:taskId", perm("clusters.read"), func(ctx *gin.Context) {
		taskID := strings.TrimSpace(ctx.Param("taskId"))
		if !uuidPathRegex.MatchString(taskID) {
			response.Error(ctx, response.BadRequest("任务 ID 格式非法", nil))
			return
		}
		res, err := h.service.GetTask(ctx.Request.Context(), taskID)
		writeResult(ctx, http.StatusOK, res, err)
	})

	tasks.POST("/node-drain", perm("clusters.write"), func(ctx *gin.Context) {
		var req model.AsyncNodeDrainRequest
		if !bindClusterJSON(ctx, &req, 64<<10) {
			return
		}
		res, err := h.service.SubmitNodeDrain(ctx.Request.Context(), req)
		if err != nil {
			response.Error(ctx, err)
			return
		}
		ctx.JSON(http.StatusAccepted, res)
	})

	tasks.POST("/apply-yaml", perm("workloads.write"), func(ctx *gin.Context) {
		var req model.AsyncApplyYAMLRequest
		if !bindClusterJSON(ctx, &req, 1<<20) {
			return
		}
		res, err := h.service.SubmitApplyYAML(ctx.Request.Context(), req)
		if err != nil {
			response.Error(ctx, err)
			return
		}
		ctx.JSON(http.StatusAccepted, res)
	})

	tasks.POST("/cluster-sync", perm("clusters.read"), func(ctx *gin.Context) {
		var req model.AsyncClusterSyncRequest
		if !bindClusterJSON(ctx, &req, 64<<10) {
			return
		}
		res, err := h.service.SubmitClusterSync(ctx.Request.Context(), req)
		if err != nil {
			response.Error(ctx, err)
			return
		}
		ctx.JSON(http.StatusAccepted, res)
	})
}
