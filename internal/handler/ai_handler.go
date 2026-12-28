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
type AIHandler struct{ svc AIService }

// NewAIHandler 创建 AI 接口处理器。
func NewAIHandler(svc AIService) *AIHandler { return &AIHandler{svc: svc} }

func aiGet[Out any](fn func(*gin.Context) (Out, error)) gin.HandlerFunc {
	return func(c *gin.Context) { res, err := fn(c); writeResult(c, http.StatusOK, res, err) }
}

func aiJSON[In, Out any](status int, allowEOF bool, badMsg string, fn func(*gin.Context, In) (Out, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in In
		if err := c.ShouldBindJSON(&in); err != nil && (!allowEOF || !errors.Is(err, io.EOF)) {
			msg := badMsg
			if strings.HasSuffix(msg, ": ") {
				msg += err.Error()
			}
			response.Error(c, response.BadRequest(msg, err))
			return
		}
		res, err := fn(c, in)
		writeResult(c, status, res, err)
	}
}

// Register 在指定 API 路由组下注册全部 AI 运维助手路由。
func (h *AIHandler) Register(api *gin.RouterGroup, auth gin.HandlerFunc, perm func(string) gin.HandlerFunc) {
	s, ai := h.svc, api.Group("/ai", auth)
	use, cfgWrite := perm("ai.use"), perm("ai.config.write")

	ai.GET("/runtime", use, aiGet(func(c *gin.Context) (model.AIRuntimeInfo, error) { return s.GetRuntime(c.Request.Context()) }))
	ai.GET("/sessions", use, aiGet(func(c *gin.Context) (gin.H, error) {
		items, err := s.ListSessions(c.Request.Context())
		return gin.H{"items": items}, err
	}))
	ai.POST("/sessions", use, aiJSON(http.StatusCreated, true, "请求参数非法", func(c *gin.Context, in model.AICreateSessionInput) (model.AISession, error) {
		return s.CreateSession(c.Request.Context(), in)
	}))
	ai.GET("/sessions/:sessionId", use, aiGet(func(c *gin.Context) (model.AISessionDetail, error) {
		return s.GetSession(c.Request.Context(), c.Param("sessionId"))
	}))
	ai.PATCH("/sessions/:sessionId", use, aiJSON(http.StatusOK, false, "请求参数非法", func(c *gin.Context, in model.AIUpdateSessionInput) (model.AISession, error) {
		return s.UpdateSession(c.Request.Context(), c.Param("sessionId"), in)
	}))
	ai.DELETE("/sessions/:sessionId", use, func(c *gin.Context) { writeDeleted(c, s.DeleteSession(c.Request.Context(), c.Param("sessionId"))) })
	ai.POST("/sessions/:sessionId/runs", use, aiJSON(http.StatusAccepted, false, "请输入要发送的消息内容", func(c *gin.Context, in model.AIStartRunInput) (model.AIRun, error) {
		return s.StartRun(c.Request.Context(), c.Param("sessionId"), in)
	}))
	ai.GET("/runs/:runId/events", use, h.streamRunEvents)
	ai.POST("/runs/:runId/cancel", use, func(c *gin.Context) {
		writeResult(c, http.StatusOK, gin.H{"cancelled": true}, s.CancelRun(c.Request.Context(), c.Param("runId")))
	})
	ai.POST("/approvals/:approvalId/decision", use, aiJSON(http.StatusOK, false, "decision 必须为 approve 或 reject", func(c *gin.Context, in model.AIDecideApprovalInput) (model.AIDecideApprovalResult, error) {
		return s.DecideApproval(c.Request.Context(), c.Param("approvalId"), in)
	}))
	ai.GET("/config/policy", use, aiGet(func(c *gin.Context) (model.AIPolicyConfig, error) { return s.GetPolicy(c.Request.Context()) }))
	ai.PUT("/config/policy", cfgWrite, aiJSON(http.StatusOK, false, "策略参数非法: ", func(c *gin.Context, in model.AIUpdatePolicyInput) (model.AIPolicyConfig, error) {
		return s.UpdatePolicy(c.Request.Context(), in)
	}))
	ai.GET("/config/models", cfgWrite, aiGet(func(c *gin.Context) (gin.H, error) {
		items, err := s.ListModels(c.Request.Context())
		return gin.H{"items": items}, err
	}))
	ai.POST("/config/models", cfgWrite, aiJSON(http.StatusCreated, false, "模型配置参数非法: ", func(c *gin.Context, in model.AICreateModelInput) (model.AIModelConfig, error) {
		return s.CreateModel(c.Request.Context(), in)
	}))
	ai.PATCH("/config/models/:modelId", cfgWrite, aiJSON(http.StatusOK, false, "参数非法", func(c *gin.Context, in model.AIUpdateModelInput) (model.AIModelConfig, error) {
		return s.UpdateModel(c.Request.Context(), c.Param("modelId"), in)
	}))
	ai.DELETE("/config/models/:modelId", cfgWrite, func(c *gin.Context) { writeDeleted(c, s.DeleteModel(c.Request.Context(), c.Param("modelId"))) })
	ai.POST("/config/models/:modelId/test", cfgWrite, aiGet(func(c *gin.Context) (model.AIModelTestResult, error) {
		return s.TestModel(c.Request.Context(), c.Param("modelId"))
	}))
}

func (h *AIHandler) streamRunEvents(c *gin.Context) {
	runID := strings.ToLower(strings.TrimSpace(c.Param("runId")))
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
	// 立即发出初始注释帧并刷新响应头，避免无历史事件的运行中任务在反向代理/浏览器侧长时间挂起等待首个心跳。
	if _, err := fmt.Fprint(c.Writer, ": connected\n\n"); err != nil {
		return
	}
	flusher.Flush()
	writeEvent := func(ev model.AIRunEvent) bool {
		if _, err := fmt.Fprintf(c.Writer, "id: %d\nevent: %s\ndata: %s\n\n", ev.Seq, ev.EventType, string(ev.Payload)); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	lastSeq := afterSeq
	for _, ev := range history {
		if !writeEvent(ev) || isAITerminalEvent(ev.EventType) {
			return
		}
		lastSeq = ev.Seq
	}
	if isAITerminalRunStatus(runStatus) {
		return
	}
	heartbeat := time.NewTicker(15 * time.Second)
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
			if !writeEvent(ev) || isAITerminalEvent(ev.EventType) {
				return
			}
			lastSeq = ev.Seq
		}
	}
}

func isAITerminalRunStatus(status string) bool {
	return status == model.AIRunStatusCompleted || status == model.AIRunStatusFailed || status == model.AIRunStatusCancelled || status == model.AIRunStatusWaitingApproval
}

func isAITerminalEvent(t string) bool {
	return t == "run_completed" || t == "run_failed" || t == "run_cancelled" || t == "approval_required"
}
