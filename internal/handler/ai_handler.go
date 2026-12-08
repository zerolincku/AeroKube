package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

// AIService 抽象 AI 自主运维助手的业务服务接口（按架构约束与 service 实现解耦）。
type AIService interface {
	GetRuntime(ctx context.Context) (model.AIRuntimeInfo, error)

	ListSessions(ctx context.Context) ([]model.AISession, error)
	CreateSession(ctx context.Context, in model.AICreateSessionInput) (model.AISession, error)
	GetSession(ctx context.Context, sessionID string) (model.AISessionDetail, error)
	UpdateSession(ctx context.Context, sessionID string, in model.AIUpdateSessionInput) (model.AISession, error)
	DeleteSession(ctx context.Context, sessionID string) error

	StartRun(ctx context.Context, sessionID string, in model.AIStartRunInput) (model.AIRun, error)
	GetRun(ctx context.Context, runID string) (model.AIRun, error)
	ListRunEventsAfter(ctx context.Context, runID string, afterSeq int) ([]model.AIRunEvent, error)
	SubscribeRunEvents(runID string) (<-chan model.AIRunEvent, func())
	CancelRun(ctx context.Context, runID string) error

	DecideApproval(ctx context.Context, approvalID string, in model.AIDecideApprovalInput) (model.AIDecideApprovalResult, error)

	GetPolicy(ctx context.Context) (model.AIPolicyConfig, error)
	UpdatePolicy(ctx context.Context, in model.AIUpdatePolicyInput) (model.AIPolicyConfig, error)

	ListModels(ctx context.Context) ([]model.AIModelConfig, error)
	CreateModel(ctx context.Context, in model.AICreateModelInput) (model.AIModelConfig, error)
	UpdateModel(ctx context.Context, modelID string, in model.AIUpdateModelInput) (model.AIModelConfig, error)
	DeleteModel(ctx context.Context, modelID string) error
	TestModel(ctx context.Context, modelID string) (model.AIModelTestResult, error)
}

// AIHandler 提供一体化后端服务内的全部 /api/v1/ai/* REST 与 SSE 接口。
type AIHandler struct {
	svc AIService
}

// NewAIHandler 创建 AI 接口处理器。
func NewAIHandler(svc AIService) *AIHandler {
	return &AIHandler{svc: svc}
}

// Register 在指定 API 路由组下注册全部 AI 运维助手路由。
func (h *AIHandler) Register(api *gin.RouterGroup, auth gin.HandlerFunc, perm func(string) gin.HandlerFunc) {
	ai := api.Group("/ai", auth)
	use := perm("ai.use")
	cfgWrite := perm("ai.config.write")

	ai.GET("/runtime", use, h.getRuntime)

	ai.GET("/sessions", use, h.listSessions)
	ai.POST("/sessions", use, h.createSession)
	ai.GET("/sessions/:sessionId", use, h.getSession)
	ai.PATCH("/sessions/:sessionId", use, h.updateSession)
	ai.DELETE("/sessions/:sessionId", use, h.deleteSession)

	ai.POST("/sessions/:sessionId/runs", use, h.startRun)
	ai.GET("/runs/:runId/events", use, h.streamRunEvents)
	ai.POST("/runs/:runId/cancel", use, h.cancelRun)

	ai.POST("/approvals/:approvalId/decision", use, h.decideApproval)

	ai.GET("/config/policy", use, h.getPolicy)
	ai.PUT("/config/policy", cfgWrite, h.updatePolicy)

	ai.GET("/config/models", cfgWrite, h.listModels)
	ai.POST("/config/models", cfgWrite, h.createModel)
	ai.PATCH("/config/models/:modelId", cfgWrite, h.updateModel)
	ai.DELETE("/config/models/:modelId", cfgWrite, h.deleteModel)
	ai.POST("/config/models/:modelId/test", cfgWrite, h.testModel)
}

func (h *AIHandler) getRuntime(c *gin.Context) {
	info, err := h.svc.GetRuntime(c.Request.Context())
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, info)
}

func (h *AIHandler) listSessions(c *gin.Context) {
	items, err := h.svc.ListSessions(c.Request.Context())
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

func (h *AIHandler) createSession(c *gin.Context) {
	var in model.AICreateSessionInput
	if err := c.ShouldBindJSON(&in); err != nil && !errors.Is(err, io.EOF) {
		response.Error(c, response.BadRequest("请求参数非法", err))
		return
	}
	sess, err := h.svc.CreateSession(c.Request.Context(), in)
	if err != nil {
		response.Error(c, err)
		return
	}
	c.JSON(http.StatusCreated, sess)
}

func (h *AIHandler) getSession(c *gin.Context) {
	detail, err := h.svc.GetSession(c.Request.Context(), c.Param("sessionId"))
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, detail)
}

func (h *AIHandler) updateSession(c *gin.Context) {
	var in model.AIUpdateSessionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, response.BadRequest("请求参数非法", err))
		return
	}
	updated, err := h.svc.UpdateSession(c.Request.Context(), c.Param("sessionId"), in)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, updated)
}

func (h *AIHandler) deleteSession(c *gin.Context) {
	if err := h.svc.DeleteSession(c.Request.Context(), c.Param("sessionId")); err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

func (h *AIHandler) startRun(c *gin.Context) {
	var in model.AIStartRunInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, response.BadRequest("请输入要发送的消息内容", err))
		return
	}
	run, err := h.svc.StartRun(c.Request.Context(), c.Param("sessionId"), in)
	if err != nil {
		response.Error(c, err)
		return
	}
	c.JSON(http.StatusAccepted, run)
}

func (h *AIHandler) streamRunEvents(c *gin.Context) {
	runID := strings.ToLower(strings.TrimSpace(c.Param("runId")))

	// 先订阅再查库，避免在 GetRun 与 Subscribe 之间错过终态事件导致 SSE 永久挂起。
	ch, unsub := h.svc.SubscribeRunEvents(runID)
	defer unsub()

	run, err := h.svc.GetRun(c.Request.Context(), runID)
	if err != nil {
		response.Error(c, err)
		return
	}

	afterSeq, _ := strconv.Atoi(c.Query("after_seq"))
	history, _ := h.svc.ListRunEventsAfter(c.Request.Context(), run.ID, afterSeq)
	streamAISSE(c, run.Status, afterSeq, history, ch)
}

func streamAISSE(c *gin.Context, runStatus string, afterSeq int, history []model.AIRunEvent, ch <-chan model.AIRunEvent) {
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		response.Error(c, response.Internal("不支持 SSE 流式输出", nil))
		return
	}

	writeEvent := func(ev model.AIRunEvent) bool {
		if _, err := fmt.Fprintf(c.Writer, "id: %d\nevent: %s\ndata: %s\n\n", ev.Seq, ev.EventType, string(ev.Payload)); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	lastSeq := afterSeq
	for _, ev := range history {
		if !writeEvent(ev) {
			return
		}
		lastSeq = ev.Seq
		if isAITerminalEvent(ev.EventType) {
			return
		}
	}

	if isAITerminalRunStatus(runStatus) {
		return
	}

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(c.Writer, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if ev.Seq <= lastSeq {
				continue
			}
			if !writeEvent(ev) {
				return
			}
			lastSeq = ev.Seq
			if isAITerminalEvent(ev.EventType) {
				return
			}
		}
	}
}

func isAITerminalRunStatus(status string) bool {
	return status == model.AIRunStatusCompleted ||
		status == model.AIRunStatusFailed ||
		status == model.AIRunStatusCancelled ||
		status == model.AIRunStatusWaitingApproval
}

func isAITerminalEvent(t string) bool {
	return t == "run_completed" || t == "run_failed" || t == "run_cancelled" || t == "approval_required"
}

func (h *AIHandler) cancelRun(c *gin.Context) {
	if err := h.svc.CancelRun(c.Request.Context(), c.Param("runId")); err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, gin.H{"cancelled": true})
}

func (h *AIHandler) decideApproval(c *gin.Context) {
	var in model.AIDecideApprovalInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, response.BadRequest("decision 必须为 approve 或 reject", err))
		return
	}
	result, err := h.svc.DecideApproval(c.Request.Context(), c.Param("approvalId"), in)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, result)
}

func (h *AIHandler) getPolicy(c *gin.Context) {
	p, err := h.svc.GetPolicy(c.Request.Context())
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, p)
}

func (h *AIHandler) updatePolicy(c *gin.Context) {
	var in model.AIUpdatePolicyInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, response.BadRequest("策略参数非法: "+err.Error(), err))
		return
	}
	out, err := h.svc.UpdatePolicy(c.Request.Context(), in)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, out)
}

func (h *AIHandler) listModels(c *gin.Context) {
	items, err := h.svc.ListModels(c.Request.Context())
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

func (h *AIHandler) createModel(c *gin.Context) {
	var in model.AICreateModelInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, response.BadRequest("模型配置参数非法: "+err.Error(), err))
		return
	}
	created, err := h.svc.CreateModel(c.Request.Context(), in)
	if err != nil {
		response.Error(c, err)
		return
	}
	c.JSON(http.StatusCreated, created)
}

func (h *AIHandler) updateModel(c *gin.Context) {
	var in model.AIUpdateModelInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, response.BadRequest("参数非法", err))
		return
	}
	updated, err := h.svc.UpdateModel(c.Request.Context(), c.Param("modelId"), in)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, updated)
}

func (h *AIHandler) deleteModel(c *gin.Context) {
	if err := h.svc.DeleteModel(c.Request.Context(), c.Param("modelId")); err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

func (h *AIHandler) testModel(c *gin.Context) {
	res, err := h.svc.TestModel(c.Request.Context(), c.Param("modelId"))
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, res)
}
