package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aero-kube/ai-agent/internal/auth"
	"aero-kube/ai-agent/internal/crypto"
	"aero-kube/ai-agent/internal/llm"
	"aero-kube/ai-agent/internal/policy"
	"aero-kube/ai-agent/internal/runner"
	"aero-kube/ai-agent/internal/store"

	"github.com/gin-gonic/gin"
)

// Handler 提供独立 ai-agent 服务的全部 /api/v1/ai/* REST 与 SSE 接口。
type Handler struct {
	store   *store.Store
	cipher  *crypto.Cipher
	manager *runner.Manager
}

func New(st *store.Store, cipher *crypto.Cipher, mgr *runner.Manager) *Handler {
	return &Handler{store: st, cipher: cipher, manager: mgr}
}

func (h *Handler) Register(api *gin.RouterGroup, authMW gin.HandlerFunc) {
	ai := api.Group("/ai", authMW)
	use := auth.RequirePermission("ai.use")
	cfgWrite := auth.RequirePermission("ai.config.write")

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

func (h *Handler) getRuntime(c *gin.Context) {
	id, _ := auth.IdentityFromContext(c.Request.Context())
	policyCfg, err := h.store.GetPolicyConfig(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}
	_, modelErr := h.store.GetActiveModelConfig(c.Request.Context(), "")
	activeRuns, _ := h.store.ListActiveRuns(c.Request.Context(), id.User.ID)
	pendingApprovals, _ := h.store.ListPendingApprovals(c.Request.Context(), id.User.ID)

	c.JSON(http.StatusOK, gin.H{
		"model_ready":       modelErr == nil,
		"policy":            policyCfg,
		"active_runs":       activeRuns,
		"pending_approvals": pendingApprovals,
		"can_configure":     id.HasPermission("ai.config.write"),
	})
}

func (h *Handler) listSessions(c *gin.Context) {
	id, _ := auth.IdentityFromContext(c.Request.Context())
	items, err := h.store.ListSessions(c.Request.Context(), id.User.ID, 50)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) createSession(c *gin.Context) {
	id, _ := auth.IdentityFromContext(c.Request.Context())
	var in struct {
		Title            string `json:"title"`
		ExecutionMode    string `json:"execution_mode"`
		ContextClusterID string `json:"context_cluster_id"`
		ContextNamespace string `json:"context_namespace"`
	}
	_ = c.ShouldBindJSON(&in)
	policyCfg, _ := h.store.GetPolicyConfig(c.Request.Context())
	mode := strings.TrimSpace(in.ExecutionMode)
	if mode != "" && !policy.IsValidMode(mode) {
		c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST", "message": "execution_mode 必须为 read_only、approval 或 full"})
		return
	}
	if mode == "" {
		mode = policyCfg.DefaultMode
	}
	mode = policy.EffectiveMode(mode, policyCfg, "")
	sess, err := h.store.CreateSession(c.Request.Context(), store.Session{
		UserID:           id.User.ID,
		Username:         id.User.Username,
		Title:            strings.TrimSpace(in.Title),
		ExecutionMode:    mode,
		ContextClusterID: strings.TrimSpace(in.ContextClusterID),
		ContextNamespace: strings.TrimSpace(in.ContextNamespace),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, sess)
}

func (h *Handler) getSession(c *gin.Context) {
	id, _ := auth.IdentityFromContext(c.Request.Context())
	sessionID := c.Param("sessionId")
	sess, err := h.store.GetSession(c.Request.Context(), sessionID, id.User.ID)
	if errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"code": "NOT_FOUND", "message": "会话不存在"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}
	messages, _ := h.store.ListMessages(c.Request.Context(), sess.ID)
	approvals, _ := h.store.ListApprovalsBySession(c.Request.Context(), sess.ID, id.User.ID)
	c.JSON(http.StatusOK, gin.H{
		"session":   sess,
		"messages":  messages,
		"approvals": approvals,
	})
}

func (h *Handler) updateSession(c *gin.Context) {
	id, _ := auth.IdentityFromContext(c.Request.Context())
	var in struct {
		Title            *string `json:"title"`
		ExecutionMode    *string `json:"execution_mode"`
		ContextClusterID *string `json:"context_cluster_id"`
		ContextNamespace *string `json:"context_namespace"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST", "message": "请求参数非法"})
		return
	}
	if in.ExecutionMode != nil {
		rawMode := strings.TrimSpace(*in.ExecutionMode)
		if !policy.IsValidMode(rawMode) {
			c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST", "message": "execution_mode 必须为 read_only、approval 或 full"})
			return
		}
		policyCfg, err := h.store.GetPolicyConfig(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
			return
		}
		clamped := policy.EffectiveMode(rawMode, policyCfg, "")
		in.ExecutionMode = &clamped
	}
	updated, err := h.store.UpdateSession(c.Request.Context(), c.Param("sessionId"), id.User.ID, in.Title, in.ExecutionMode, in.ContextClusterID, in.ContextNamespace)
	if errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"code": "NOT_FOUND", "message": "会话不存在"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, updated)
}

func (h *Handler) deleteSession(c *gin.Context) {
	id, _ := auth.IdentityFromContext(c.Request.Context())
	if err := h.store.DeleteSession(c.Request.Context(), c.Param("sessionId"), id.User.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"code": "NOT_FOUND", "message": "会话不存在"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func (h *Handler) startRun(c *gin.Context) {
	id, _ := auth.IdentityFromContext(c.Request.Context())
	var in struct {
		Message          string `json:"message" binding:"required"`
		ExecutionMode    string `json:"execution_mode"`
		ContextClusterID string `json:"context_cluster_id"`
		ContextNamespace string `json:"context_namespace"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST", "message": "请输入要发送的消息内容"})
		return
	}
	run, err := h.manager.StartRun(c.Request.Context(), id, c.Param("sessionId"), in.Message, in.ExecutionMode, in.ContextClusterID, in.ContextNamespace)
	if err != nil {
		writeStartRunError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, run)
}

func writeStartRunError(c *gin.Context, err error) {
	if errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"code": "NOT_FOUND", "message": "会话不存在"})
		return
	}
	if errors.Is(err, store.ErrConflict) {
		c.JSON(http.StatusConflict, gin.H{"code": "CONFLICT", "message": "当前会话仍有正在执行的任务，请等待完成或先停止后再发送"})
		return
	}
	c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST", "message": err.Error()})
}

func (h *Handler) streamRunEvents(c *gin.Context) {
	id, _ := auth.IdentityFromContext(c.Request.Context())
	runID := strings.ToLower(strings.TrimSpace(c.Param("runId")))

	// 先订阅再查库，避免在 GetRun 与 Subscribe 之间错过终态事件导致 SSE 永久挂起。
	ch, unsub := h.manager.Subscribe(runID)
	defer unsub()

	run, err := h.store.GetRun(c.Request.Context(), runID, id.User.ID)
	if errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"code": "NOT_FOUND", "message": "任务不存在"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}

	afterSeq, _ := strconv.Atoi(c.Query("after_seq"))
	history, _ := h.store.ListRunEventsAfter(c.Request.Context(), run.ID, afterSeq)
	streamSSE(c, run.Status, afterSeq, history, ch)
}

func streamSSE(c *gin.Context, runStatus string, afterSeq int, history []store.RunEvent, ch <-chan store.RunEvent) {
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": "不支持 SSE 流式输出"})
		return
	}

	writeEvent := func(ev store.RunEvent) bool {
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
		if isTerminalEvent(ev.EventType) {
			return
		}
	}

	if isTerminalRunStatus(runStatus) {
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
			if isTerminalEvent(ev.EventType) {
				return
			}
		}
	}
}

func isTerminalRunStatus(status string) bool {
	return status == store.RunStatusCompleted ||
		status == store.RunStatusFailed ||
		status == store.RunStatusCancelled ||
		status == store.RunStatusWaitingApproval
}

func isTerminalEvent(t string) bool {
	return t == "run_completed" || t == "run_failed" || t == "run_cancelled" || t == "approval_required"
}

func (h *Handler) cancelRun(c *gin.Context) {
	id, _ := auth.IdentityFromContext(c.Request.Context())
	if err := h.manager.Cancel(c.Request.Context(), c.Param("runId"), id.User.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"code": "NOT_FOUND", "message": "任务不存在"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"cancelled": true})
}

func (h *Handler) decideApproval(c *gin.Context) {
	id, _ := auth.IdentityFromContext(c.Request.Context())
	var in struct {
		Decision string `json:"decision" binding:"required,oneof=approve reject"`
		Reason   string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST", "message": "decision 必须为 approve 或 reject"})
		return
	}
	approval, resumeRun, err := h.manager.DecideApproval(c.Request.Context(), id, c.Param("approvalId"), in.Decision, strings.TrimSpace(in.Reason))
	if errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"code": "NOT_FOUND", "message": "审批单不存在"})
		return
	}
	if errors.Is(err, store.ErrConflict) {
		c.JSON(http.StatusConflict, gin.H{"code": "CONFLICT", "message": "该审批单已处理或已过期"})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"approval":   approval,
		"resume_run": resumeRun,
	})
}

func (h *Handler) getPolicy(c *gin.Context) {
	p, err := h.store.GetPolicyConfig(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, p)
}

func (h *Handler) updatePolicy(c *gin.Context) {
	id, _ := auth.IdentityFromContext(c.Request.Context())
	var in struct {
		DefaultMode                   string `json:"default_mode" binding:"required,oneof=read_only approval full"`
		MaxAllowedMode                string `json:"max_allowed_mode" binding:"required,oneof=read_only approval full"`
		ProdMaxMode                   string `json:"prod_max_mode" binding:"required,oneof=read_only approval full"`
		RequireApprovalForDestructive bool   `json:"require_approval_for_destructive"`
		MaxStepsPerRun                int    `json:"max_steps_per_run" binding:"min=0,max=200"`
		MaxWritesPerRun               int    `json:"max_writes_per_run" binding:"min=0,max=100"`
		ApprovalTTLSeconds            int    `json:"approval_ttl_seconds" binding:"min=0,max=86400"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST", "message": "策略参数非法: " + err.Error()})
		return
	}
	out, err := h.store.UpdatePolicyConfig(c.Request.Context(), store.PolicyConfig{
		ID:                            "default",
		DefaultMode:                   in.DefaultMode,
		MaxAllowedMode:                in.MaxAllowedMode,
		ProdMaxMode:                   in.ProdMaxMode,
		RequireApprovalForDestructive: in.RequireApprovalForDestructive,
		MaxStepsPerRun:                in.MaxStepsPerRun,
		MaxWritesPerRun:               in.MaxWritesPerRun,
		ApprovalTTLSeconds:            in.ApprovalTTLSeconds,
		UpdatedBy:                     id.User.ID,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) listModels(c *gin.Context) {
	items, err := h.store.ListModelConfigs(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) createModel(c *gin.Context) {
	id, _ := auth.IdentityFromContext(c.Request.Context())
	var in struct {
		Name            string  `json:"name" binding:"required"`
		BaseURL         string  `json:"base_url" binding:"required"`
		ModelName       string  `json:"model_name" binding:"required"`
		APIKey          string  `json:"api_key" binding:"required"`
		Temperature     float32 `json:"temperature"`
		ContextWindow   int     `json:"context_window"`
		MaxOutputTokens int     `json:"max_output_tokens"`
		IsDefault       bool    `json:"is_default"`
		Enabled         *bool   `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST", "message": "模型配置参数非法: " + err.Error()})
		return
	}
	if err := llm.ValidateBaseURL(in.BaseURL); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST", "message": err.Error()})
		return
	}
	encKey, err := h.cipher.Encrypt(strings.TrimSpace(in.APIKey))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": "加密 API Key 失败"})
		return
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	contextWindow := in.ContextWindow
	if contextWindow <= 0 {
		contextWindow = 131072 // 默认 128K 上下文
	}
	maxOutputTokens := in.MaxOutputTokens
	if maxOutputTokens < 0 {
		maxOutputTokens = 0
	}
	created, err := h.store.CreateModelConfig(c.Request.Context(), store.ModelConfig{
		Name:            strings.TrimSpace(in.Name),
		Protocol:        "openai",
		BaseURL:         strings.TrimRight(strings.TrimSpace(in.BaseURL), "/"),
		ModelName:       strings.TrimSpace(in.ModelName),
		APIKeyEncrypted: encKey,
		Temperature:     in.Temperature,
		ContextWindow:   contextWindow,
		MaxOutputTokens: maxOutputTokens,
		IsDefault:       in.IsDefault,
		Enabled:         enabled,
		UpdatedBy:       id.User.ID,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, created)
}

func (h *Handler) updateModel(c *gin.Context) {
	id, _ := auth.IdentityFromContext(c.Request.Context())
	modelID := c.Param("modelId")
	existing, err := h.store.GetModelConfig(c.Request.Context(), modelID)
	if errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"code": "NOT_FOUND", "message": "模型配置不存在"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}

	var in struct {
		Name            *string  `json:"name"`
		BaseURL         *string  `json:"base_url"`
		ModelName       *string  `json:"model_name"`
		APIKey          *string  `json:"api_key"`
		Temperature     *float32 `json:"temperature"`
		ContextWindow   *int     `json:"context_window"`
		MaxOutputTokens *int     `json:"max_output_tokens"`
		IsDefault       *bool    `json:"is_default"`
		Enabled         *bool    `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST", "message": "参数非法"})
		return
	}
	if in.Name != nil {
		existing.Name = strings.TrimSpace(*in.Name)
	}
	if in.BaseURL != nil {
		if err := llm.ValidateBaseURL(*in.BaseURL); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST", "message": err.Error()})
			return
		}
		existing.BaseURL = strings.TrimRight(strings.TrimSpace(*in.BaseURL), "/")
	}
	if in.ModelName != nil {
		existing.ModelName = strings.TrimSpace(*in.ModelName)
	}
	if in.Temperature != nil {
		existing.Temperature = *in.Temperature
	}
	if in.ContextWindow != nil {
		if *in.ContextWindow <= 0 {
			existing.ContextWindow = 131072
		} else {
			existing.ContextWindow = *in.ContextWindow
		}
	}
	if in.MaxOutputTokens != nil {
		if *in.MaxOutputTokens < 0 {
			existing.MaxOutputTokens = 0
		} else {
			existing.MaxOutputTokens = *in.MaxOutputTokens
		}
	}
	if in.IsDefault != nil {
		existing.IsDefault = *in.IsDefault
	}
	if in.Enabled != nil {
		existing.Enabled = *in.Enabled
	}
	existing.UpdatedBy = id.User.ID

	replaceKey := false
	if in.APIKey != nil && strings.TrimSpace(*in.APIKey) != "" {
		enc, err := h.cipher.Encrypt(strings.TrimSpace(*in.APIKey))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": "加密 API Key 失败"})
			return
		}
		existing.APIKeyEncrypted = enc
		replaceKey = true
	}

	updated, err := h.store.UpdateModelConfig(c.Request.Context(), existing, replaceKey)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, updated)
}

func (h *Handler) deleteModel(c *gin.Context) {
	if err := h.store.DeleteModelConfig(c.Request.Context(), c.Param("modelId")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"code": "NOT_FOUND", "message": "模型配置不存在"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func (h *Handler) testModel(c *gin.Context) {
	m, err := h.store.GetModelConfig(c.Request.Context(), c.Param("modelId"))
	if errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"code": "NOT_FOUND", "message": "模型配置不存在"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": err.Error()})
		return
	}
	if err := llm.ValidateBaseURL(m.BaseURL); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"ok":         false,
			"latency_ms": 0,
			"message":    err.Error(),
		})
		return
	}
	apiKey, err := h.cipher.Decrypt(m.APIKeyEncrypted)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "message": "解密 API Key 失败"})
		return
	}
	client := llm.NewOpenAIModel(llm.OpenAIConfig{
		BaseURL:   m.BaseURL,
		APIKey:    apiKey,
		ModelName: m.ModelName,
		Timeout:   20 * time.Second,
	})
	latency, err := client.TestConnection(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"ok":         false,
			"latency_ms": latency.Milliseconds(),
			"message":    sanitizeErrorMessage(err.Error(), 200),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":         true,
		"latency_ms": latency.Milliseconds(),
		"message":    "连接成功",
	})
}

func sanitizeErrorMessage(msg string, maxRunes int) string {
	clean := strings.Join(strings.Fields(strings.TrimSpace(msg)), " ")
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	return string(runes[:maxRunes]) + "..."
}
