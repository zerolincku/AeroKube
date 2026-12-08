package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/response"
	"aero-kube/pkg/crypto"
	"aero-kube/pkg/llm"

	"github.com/google/uuid"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	adkmodel "google.golang.org/adk/v2/model"
	adkrunner "google.golang.org/adk/v2/runner"
	adksession "google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/toolutils"
	"google.golang.org/genai"
)

const (
	devFallbackAIEncryptionKey = "aero-kube-ai-agent-dev-only-key-32b!"

	aiSystemInstruction = `你是 AeroKube 云原生多集群 Kubernetes 自主运维助手。
你通过平台统一 MCP 工具执行所有查询与受控运维操作，权限与当前登录用户完全一致。

工作准则：
1. 排障时遵循严谨顺序：先定位集群/命名空间 -> 查看工作负载/Pod 状态与拓扑 -> 查看 Events 与 Pod Logs/Metrics -> 综合定位根因。
2. 严禁编造不存在的集群、命名空间或 Pod 名称；不确定时必须先调用只读工具核实。
3. 涉及修改集群状态（扩缩容、重启、回滚、删除、Apply YAML、节点封锁/驱逐）前，先清晰说明影响范围与原因；若处于审核模式，工具会自动暂停等待用户在对话中批准。
4. 应用 YAML 前建议先调用 dry_run_apply_yaml 预检。
5. 回答使用清晰简洁的中文（或跟随用户语言）Markdown 输出，善用表格与代码块。`
)

var errAIWaitingApproval = errors.New("ai: waiting for human approval")

// AIStore 抽象 AI 模块持久化仓储接口。
type AIStore interface {
	ListModelConfigs(ctx context.Context) ([]model.AIModelConfig, error)
	GetModelConfig(ctx context.Context, id string) (model.AIModelConfig, error)
	GetActiveModelConfig(ctx context.Context, preferredID string) (model.AIModelConfig, error)
	CreateModelConfig(ctx context.Context, m model.AIModelConfig) (model.AIModelConfig, error)
	UpdateModelConfig(ctx context.Context, m model.AIModelConfig, replaceAPIKey bool) (model.AIModelConfig, error)
	DeleteModelConfig(ctx context.Context, id string) error

	GetPolicyConfig(ctx context.Context) (model.AIPolicyConfig, error)
	UpdatePolicyConfig(ctx context.Context, p model.AIPolicyConfig) (model.AIPolicyConfig, error)

	ListSessions(ctx context.Context, userID string, limit int) ([]model.AISession, error)
	CreateSession(ctx context.Context, in model.AISession) (model.AISession, error)
	GetSession(ctx context.Context, sessionID, userID string) (model.AISession, error)
	UpdateSession(ctx context.Context, sessionID, userID string, title, mode, clusterID, namespace *string) (model.AISession, error)
	DeleteSession(ctx context.Context, sessionID, userID string) error

	AppendMessage(ctx context.Context, msg model.AIMessage) (model.AIMessage, error)
	ListMessages(ctx context.Context, sessionID string) ([]model.AIMessage, error)

	CreateRun(ctx context.Context, sessionID, userID, mode string) (model.AIRun, error)
	GetRun(ctx context.Context, runID, userID string) (model.AIRun, error)
	UpdateRunStatus(ctx context.Context, runID, sessionID, status, errMsg string, steps, writes int) error
	FailOrphanedRunningRuns(ctx context.Context) (int64, error)
	ListActiveRuns(ctx context.Context, userID string) ([]model.AIRun, error)

	AppendRunEvent(ctx context.Context, runID string, seq int, eventType string, payload any) (model.AIRunEvent, error)
	ListRunEventsAfter(ctx context.Context, runID string, afterSeq int) ([]model.AIRunEvent, error)

	CreateApproval(ctx context.Context, a model.AIApproval) (model.AIApproval, error)
	GetApproval(ctx context.Context, approvalID, userID string) (model.AIApproval, error)
	ListApprovalsBySession(ctx context.Context, sessionID, userID string) ([]model.AIApproval, error)
	ListPendingApprovals(ctx context.Context, userID string) ([]model.AIApproval, error)
	DecideApproval(ctx context.Context, approvalID, userID, status, reason string) (model.AIApproval, error)
	MarkApprovalStatus(ctx context.Context, approvalID, status, reason string) error
}

// AIToolExecutor 抽象进程内平台 MCP 工具发现与执行能力（由 mcpserver.Server 实现）。
type AIToolExecutor interface {
	ListTools(ctx context.Context) ([]model.MCPToolDescriptor, error)
	CallTool(ctx context.Context, name string, args map[string]any) (string, bool, error)
}

// AIOptions 配置 AI 服务的加密密钥与运行时参数。
type AIOptions struct {
	EncryptionKey        string
	RequireEncryptionKey bool
	Authorizer           PermissionAuthorizer
}

// AIService 提供一体化 AI 自主运维助手的全部模型配置、安全策略、对话会话、后台 ADK Run 与内联审批能力。
type AIService struct {
	store      AIStore
	cipher     *crypto.Cipher
	tools      AIToolExecutor
	authorizer PermissionAuthorizer

	mu             sync.RWMutex
	cancels        map[string]context.CancelFunc
	seqs           map[string]*atomic.Int64
	subs           map[string]map[chan model.AIRunEvent]struct{}
	activeSessions map[string]struct{}
}

// NewAIService 创建 AI 业务服务实例。
func NewAIService(store AIStore, tools AIToolExecutor, opts AIOptions) (*AIService, error) {
	rawKey := strings.TrimSpace(opts.EncryptionKey)
	if rawKey == "" {
		if opts.RequireEncryptionKey {
			return nil, errors.New("ai encryption key must be configured in release mode")
		}
		rawKey = devFallbackAIEncryptionKey
	}
	ciph, err := crypto.NewCipher(rawKey)
	if err != nil {
		return nil, fmt.Errorf("init ai cipher: %w", err)
	}
	return &AIService{
		store:          store,
		cipher:         ciph,
		tools:          tools,
		authorizer:     opts.Authorizer,
		cancels:        make(map[string]context.CancelFunc),
		seqs:           make(map[string]*atomic.Int64),
		subs:           make(map[string]map[chan model.AIRunEvent]struct{}),
		activeSessions: make(map[string]struct{}),
	}, nil
}

// RecoverOrphanedRuns 在服务启动时清理残留的孤立 running 任务。
func (s *AIService) RecoverOrphanedRuns(ctx context.Context) {
	if s == nil || s.store == nil {
		return
	}
	recovered, err := s.store.FailOrphanedRunningRuns(ctx)
	if err != nil {
		slog.Warn("recover orphaned ai runs failed", "err", err)
		return
	}
	if recovered > 0 {
		slog.Info("recovered orphaned ai runs on startup", "count", recovered)
	}
}

// Close 停止所有仍在后台运行的 AI 任务。
func (s *AIService) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.cancels))
	for _, cancel := range s.cancels {
		if cancel != nil {
			cancels = append(cancels, cancel)
		}
	}
	s.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

func requireAIUser(ctx context.Context) (model.UserContext, error) {
	user, ok := model.UserFromContext(ctx)
	if !ok || strings.TrimSpace(user.UserID) == "" {
		return model.UserContext{}, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "需要有效登录会话", nil)
	}
	return user, nil
}

// ======================== Runtime & Sessions ========================

// GetRuntime 返回当前用户的 AI 运行态摘要。
func (s *AIService) GetRuntime(ctx context.Context) (model.AIRuntimeInfo, error) {
	user, err := requireAIUser(ctx)
	if err != nil {
		return model.AIRuntimeInfo{}, err
	}
	policyCfg, err := s.store.GetPolicyConfig(ctx)
	if err != nil {
		return model.AIRuntimeInfo{}, err
	}
	_, modelErr := s.store.GetActiveModelConfig(ctx, "")
	activeRuns, _ := s.store.ListActiveRuns(ctx, user.UserID)
	if activeRuns == nil {
		activeRuns = []model.AIRun{}
	}
	pendingApprovals, _ := s.store.ListPendingApprovals(ctx, user.UserID)
	if pendingApprovals == nil {
		pendingApprovals = []model.AIApproval{}
	}
	canConfigure := false
	if s.authorizer != nil {
		canConfigure = s.authorizer.Authorize(ctx, "ai.config.write") == nil
	}
	return model.AIRuntimeInfo{
		ModelReady:       modelErr == nil,
		Policy:           policyCfg,
		ActiveRuns:       activeRuns,
		PendingApprovals: pendingApprovals,
		CanConfigure:     canConfigure,
	}, nil
}

// ListSessions 列出当前用户最近的 AI 会话。
func (s *AIService) ListSessions(ctx context.Context) ([]model.AISession, error) {
	user, err := requireAIUser(ctx)
	if err != nil {
		return nil, err
	}
	return s.store.ListSessions(ctx, user.UserID, 50)
}

// CreateSession 创建一条新的 AI 对话会话。
func (s *AIService) CreateSession(ctx context.Context, in model.AICreateSessionInput) (model.AISession, error) {
	user, err := requireAIUser(ctx)
	if err != nil {
		return model.AISession{}, err
	}
	policyCfg, _ := s.store.GetPolicyConfig(ctx)
	mode := strings.TrimSpace(in.ExecutionMode)
	if mode != "" && !AIIsValidMode(mode) {
		return model.AISession{}, response.BadRequest("execution_mode 必须为 read_only、approval 或 full", nil)
	}
	if mode == "" {
		mode = policyCfg.DefaultMode
	}
	mode = AIEffectiveMode(mode, policyCfg, "")
	return s.store.CreateSession(ctx, model.AISession{
		UserID:           user.UserID,
		Username:         user.Username,
		Title:            strings.TrimSpace(in.Title),
		ExecutionMode:    mode,
		ContextClusterID: strings.TrimSpace(in.ContextClusterID),
		ContextNamespace: strings.TrimSpace(in.ContextNamespace),
	})
}

// GetSession 获取会话详情、消息历史及关联审批单。
func (s *AIService) GetSession(ctx context.Context, sessionID string) (model.AISessionDetail, error) {
	user, err := requireAIUser(ctx)
	if err != nil {
		return model.AISessionDetail{}, err
	}
	sess, err := s.store.GetSession(ctx, sessionID, user.UserID)
	if errors.Is(err, repository.ErrAINotFound) {
		return model.AISessionDetail{}, response.NotFound("会话不存在")
	}
	if err != nil {
		return model.AISessionDetail{}, err
	}
	messages, _ := s.store.ListMessages(ctx, sess.ID)
	if messages == nil {
		messages = []model.AIMessage{}
	}
	approvals, _ := s.store.ListApprovalsBySession(ctx, sess.ID, user.UserID)
	if approvals == nil {
		approvals = []model.AIApproval{}
	}
	return model.AISessionDetail{
		Session:   sess,
		Messages:  messages,
		Approvals: approvals,
	}, nil
}

// UpdateSession 更新会话标题、模式或上下文。
func (s *AIService) UpdateSession(ctx context.Context, sessionID string, in model.AIUpdateSessionInput) (model.AISession, error) {
	user, err := requireAIUser(ctx)
	if err != nil {
		return model.AISession{}, err
	}
	if in.ExecutionMode != nil {
		rawMode := strings.TrimSpace(*in.ExecutionMode)
		if !AIIsValidMode(rawMode) {
			return model.AISession{}, response.BadRequest("execution_mode 必须为 read_only、approval 或 full", nil)
		}
		policyCfg, err := s.store.GetPolicyConfig(ctx)
		if err != nil {
			return model.AISession{}, err
		}
		clamped := AIEffectiveMode(rawMode, policyCfg, "")
		in.ExecutionMode = &clamped
	}
	updated, err := s.store.UpdateSession(ctx, sessionID, user.UserID, in.Title, in.ExecutionMode, in.ContextClusterID, in.ContextNamespace)
	if errors.Is(err, repository.ErrAINotFound) {
		return model.AISession{}, response.NotFound("会话不存在")
	}
	return updated, err
}

// DeleteSession 软删除指定会话。
func (s *AIService) DeleteSession(ctx context.Context, sessionID string) error {
	user, err := requireAIUser(ctx)
	if err != nil {
		return err
	}
	err = s.store.DeleteSession(ctx, sessionID, user.UserID)
	if errors.Is(err, repository.ErrAINotFound) {
		return response.NotFound("会话不存在")
	}
	return err
}

// ======================== Policy & Model Configs ========================

// GetPolicy 读取平台 AI 安全策略。
func (s *AIService) GetPolicy(ctx context.Context) (model.AIPolicyConfig, error) {
	return s.store.GetPolicyConfig(ctx)
}

// UpdatePolicy 更新平台 AI 安全策略。
func (s *AIService) UpdatePolicy(ctx context.Context, in model.AIUpdatePolicyInput) (model.AIPolicyConfig, error) {
	user, err := requireAIUser(ctx)
	if err != nil {
		return model.AIPolicyConfig{}, err
	}
	return s.store.UpdatePolicyConfig(ctx, model.AIPolicyConfig{
		ID:                            "default",
		DefaultMode:                   in.DefaultMode,
		MaxAllowedMode:                in.MaxAllowedMode,
		ProdMaxMode:                   in.ProdMaxMode,
		RequireApprovalForDestructive: in.RequireApprovalForDestructive,
		MaxStepsPerRun:                in.MaxStepsPerRun,
		MaxWritesPerRun:               in.MaxWritesPerRun,
		ApprovalTTLSeconds:            in.ApprovalTTLSeconds,
		UpdatedBy:                     user.UserID,
	})
}

// ListModels 列出全部已配置的模型。
func (s *AIService) ListModels(ctx context.Context) ([]model.AIModelConfig, error) {
	return s.store.ListModelConfigs(ctx)
}

// CreateModel 新增 OpenAI 兼容模型配置。
func (s *AIService) CreateModel(ctx context.Context, in model.AICreateModelInput) (model.AIModelConfig, error) {
	user, err := requireAIUser(ctx)
	if err != nil {
		return model.AIModelConfig{}, err
	}
	if err := llm.ValidateBaseURL(in.BaseURL); err != nil {
		return model.AIModelConfig{}, response.BadRequest(err.Error(), nil)
	}
	encKey, err := s.cipher.Encrypt([]byte(strings.TrimSpace(in.APIKey)))
	if err != nil {
		return model.AIModelConfig{}, response.Internal("加密 API Key 失败", err)
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	contextWindow := in.ContextWindow
	if contextWindow <= 0 {
		contextWindow = 131072
	}
	maxOutputTokens := in.MaxOutputTokens
	if maxOutputTokens < 0 {
		maxOutputTokens = 0
	}
	return s.store.CreateModelConfig(ctx, model.AIModelConfig{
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
		UpdatedBy:       user.UserID,
	})
}

// UpdateModel 更新指定模型配置。
func (s *AIService) UpdateModel(ctx context.Context, modelID string, in model.AIUpdateModelInput) (model.AIModelConfig, error) {
	user, err := requireAIUser(ctx)
	if err != nil {
		return model.AIModelConfig{}, err
	}
	existing, err := s.store.GetModelConfig(ctx, modelID)
	if errors.Is(err, repository.ErrAINotFound) {
		return model.AIModelConfig{}, response.NotFound("模型配置不存在")
	}
	if err != nil {
		return model.AIModelConfig{}, err
	}
	if in.Name != nil {
		existing.Name = strings.TrimSpace(*in.Name)
	}
	if in.BaseURL != nil {
		if err := llm.ValidateBaseURL(*in.BaseURL); err != nil {
			return model.AIModelConfig{}, response.BadRequest(err.Error(), nil)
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
	existing.UpdatedBy = user.UserID

	replaceKey := false
	if in.APIKey != nil && strings.TrimSpace(*in.APIKey) != "" {
		enc, err := s.cipher.Encrypt([]byte(strings.TrimSpace(*in.APIKey)))
		if err != nil {
			return model.AIModelConfig{}, response.Internal("加密 API Key 失败", err)
		}
		existing.APIKeyEncrypted = enc
		replaceKey = true
	}

	updated, err := s.store.UpdateModelConfig(ctx, existing, replaceKey)
	if errors.Is(err, repository.ErrAINotFound) {
		return model.AIModelConfig{}, response.NotFound("模型配置不存在")
	}
	return updated, err
}

// DeleteModel 删除指定模型配置。
func (s *AIService) DeleteModel(ctx context.Context, modelID string) error {
	err := s.store.DeleteModelConfig(ctx, modelID)
	if errors.Is(err, repository.ErrAINotFound) {
		return response.NotFound("模型配置不存在")
	}
	return err
}

// TestModel 测试指定模型的连通性。
func (s *AIService) TestModel(ctx context.Context, modelID string) (model.AIModelTestResult, error) {
	m, err := s.store.GetModelConfig(ctx, modelID)
	if errors.Is(err, repository.ErrAINotFound) {
		return model.AIModelTestResult{}, response.NotFound("模型配置不存在")
	}
	if err != nil {
		return model.AIModelTestResult{}, err
	}
	if err := llm.ValidateBaseURL(m.BaseURL); err != nil {
		return model.AIModelTestResult{
			OK:        false,
			LatencyMS: 0,
			Message:   err.Error(),
		}, nil
	}
	apiKeyBytes, err := s.cipher.Decrypt(m.APIKeyEncrypted)
	if err != nil {
		return model.AIModelTestResult{}, response.Internal("解密 API Key 失败", err)
	}
	client := llm.NewOpenAIModel(llm.OpenAIConfig{
		BaseURL:   m.BaseURL,
		APIKey:    string(apiKeyBytes),
		ModelName: m.ModelName,
		Timeout:   20 * time.Second,
	})
	latency, err := client.TestConnection(ctx)
	if err != nil {
		return model.AIModelTestResult{
			OK:        false,
			LatencyMS: latency.Milliseconds(),
			Message:   sanitizeAIErrorMessage(err.Error(), 200),
		}, nil
	}
	return model.AIModelTestResult{
		OK:        true,
		LatencyMS: latency.Milliseconds(),
		Message:   "连接成功",
	}, nil
}

// ======================== Runs, SSE & Approvals ========================

func (s *AIService) reserveSession(sessionID string) bool {
	if sessionID == "" {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeSessions == nil {
		s.activeSessions = make(map[string]struct{})
	}
	if _, exists := s.activeSessions[sessionID]; exists {
		return false
	}
	s.activeSessions[sessionID] = struct{}{}
	return true
}

func (s *AIService) releaseSession(sessionID string) {
	if sessionID == "" {
		return
	}
	s.mu.Lock()
	delete(s.activeSessions, sessionID)
	s.mu.Unlock()
}

// SubscribeRunEvents 订阅指定 Run 的实时事件通道。
func (s *AIService) SubscribeRunEvents(runID string) (<-chan model.AIRunEvent, func()) {
	ch := make(chan model.AIRunEvent, 64)
	s.mu.Lock()
	if s.subs[runID] == nil {
		s.subs[runID] = make(map[chan model.AIRunEvent]struct{})
	}
	s.subs[runID][ch] = struct{}{}
	s.mu.Unlock()

	unsub := func() {
		s.mu.Lock()
		if set, ok := s.subs[runID]; ok {
			delete(set, ch)
			if len(set) == 0 {
				delete(s.subs, runID)
			}
		}
		s.mu.Unlock()
	}
	return ch, unsub
}

func (s *AIService) broadcast(runID string, ev model.AIRunEvent) {
	s.mu.RLock()
	set := s.subs[runID]
	for ch := range set {
		select {
		case ch <- ev:
		default:
		}
	}
	s.mu.RUnlock()
}

// GetRun 查询当前用户归属的单条 Run。
func (s *AIService) GetRun(ctx context.Context, runID string) (model.AIRun, error) {
	user, err := requireAIUser(ctx)
	if err != nil {
		return model.AIRun{}, err
	}
	run, err := s.store.GetRun(ctx, runID, user.UserID)
	if errors.Is(err, repository.ErrAINotFound) {
		return model.AIRun{}, response.NotFound("任务不存在")
	}
	return run, err
}

// ListRunEventsAfter 查询指定 Run 在 afterSeq 之后的历史事件。
func (s *AIService) ListRunEventsAfter(ctx context.Context, runID string, afterSeq int) ([]model.AIRunEvent, error) {
	return s.store.ListRunEventsAfter(ctx, runID, afterSeq)
}

// CancelRun 显式中止正在后台执行的 Run。
func (s *AIService) CancelRun(ctx context.Context, runID string) error {
	user, err := requireAIUser(ctx)
	if err != nil {
		return err
	}
	run, err := s.store.GetRun(ctx, runID, user.UserID)
	if errors.Is(err, repository.ErrAINotFound) {
		return response.NotFound("任务不存在")
	}
	if err != nil {
		return err
	}
	s.mu.RLock()
	cancel := s.cancels[runID]
	seq := s.seqs[runID]
	s.mu.RUnlock()
	if cancel != nil {
		cancel()
	}
	if run.Status == model.AIRunStatusRunning || run.Status == model.AIRunStatusWaitingApproval {
		_ = s.store.UpdateRunStatus(ctx, run.ID, run.SessionID, model.AIRunStatusCancelled, "已由用户手动停止", run.StepCount, run.WriteCount)
		nextSeq := s.nextEventSeq(ctx, run.ID, seq)
		ev, err := s.store.AppendRunEvent(ctx, run.ID, nextSeq, "run_cancelled", map[string]any{"run_id": run.ID})
		if err == nil {
			s.broadcast(run.ID, ev)
		}
	}
	return nil
}

func (s *AIService) nextEventSeq(ctx context.Context, runID string, seq *atomic.Int64) int {
	if seq != nil {
		return int(seq.Add(1))
	}
	if s.store != nil {
		if events, err := s.store.ListRunEventsAfter(ctx, runID, 0); err == nil && len(events) > 0 {
			return events[len(events)-1].Seq + 1
		}
	}
	return 1
}

// StartRun 写入用户消息并以独立后台 Context 启动 ADK-Go 异步执行。
func (s *AIService) StartRun(ctx context.Context, sessionID string, in model.AIStartRunInput) (model.AIRun, error) {
	user, err := requireAIUser(ctx)
	if err != nil {
		return model.AIRun{}, err
	}
	if !s.reserveSession(sessionID) {
		return model.AIRun{}, response.New(http.StatusConflict, "CONFLICT", "当前会话仍有正在执行的任务，请等待完成或先停止后再发送", repository.ErrAIConflict)
	}
	launched := false
	defer func() {
		if !launched {
			s.releaseSession(sessionID)
		}
	}()

	sess, err := s.store.GetSession(ctx, sessionID, user.UserID)
	if errors.Is(err, repository.ErrAINotFound) {
		return model.AIRun{}, response.NotFound("会话不存在")
	}
	if err != nil {
		return model.AIRun{}, err
	}
	policyCfg, err := s.store.GetPolicyConfig(ctx)
	if err != nil {
		return model.AIRun{}, err
	}
	modelCfg, err := s.store.GetActiveModelConfig(ctx, sess.ModelConfigID)
	if err != nil {
		return model.AIRun{}, response.BadRequest("尚未配置可用的大模型，请联系管理员在「系统配置 -> 模型配置」中添加并启用模型", err)
	}

	mode := sess.ExecutionMode
	if strings.TrimSpace(in.ExecutionMode) != "" {
		mode = strings.TrimSpace(in.ExecutionMode)
	}
	mode = AIEffectiveMode(mode, policyCfg, "")

	if strings.TrimSpace(sess.Title) == "" && strings.TrimSpace(in.Message) != "" {
		title := truncateAITitle(in.Message, 48)
		_, _ = s.store.UpdateSession(ctx, sess.ID, user.UserID, &title, &mode, nil, nil)
	} else if mode != sess.ExecutionMode || in.ContextClusterID != "" || in.ContextNamespace != "" {
		var cPtr, nsPtr *string
		if in.ContextClusterID != "" {
			cPtr = &in.ContextClusterID
		}
		if in.ContextNamespace != "" {
			nsPtr = &in.ContextNamespace
		}
		_, _ = s.store.UpdateSession(ctx, sess.ID, user.UserID, nil, &mode, cPtr, nsPtr)
	}

	run, err := s.store.CreateRun(ctx, sess.ID, user.UserID, mode)
	if errors.Is(err, repository.ErrAINotFound) {
		return model.AIRun{}, response.NotFound("会话不存在")
	}
	if errors.Is(err, repository.ErrAIConflict) {
		return model.AIRun{}, response.New(http.StatusConflict, "CONFLICT", "当前会话仍有正在执行的任务，请等待完成或先停止后再发送", err)
	}
	if err != nil {
		return model.AIRun{}, err
	}

	if strings.TrimSpace(in.Message) != "" {
		_, _ = s.store.AppendMessage(ctx, model.AIMessage{
			SessionID: sess.ID,
			RunID:     run.ID,
			Role:      "user",
			Content:   in.Message,
		})
	}

	s.launchBackgroundRun(user, sess, run, modelCfg, policyCfg, in.Message, in.ContextClusterID, in.ContextNamespace, nil, 0, 0)
	launched = true
	return run, nil
}

// DecideApproval 处理用户在对话内联审批卡片上的「批准 / 驳回」决策，并自动恢复后台执行。
func (s *AIService) DecideApproval(ctx context.Context, approvalID string, in model.AIDecideApprovalInput) (model.AIDecideApprovalResult, error) {
	user, err := requireAIUser(ctx)
	if err != nil {
		return model.AIDecideApprovalResult{}, err
	}
	reason := strings.TrimSpace(in.Reason)
	approval, err := s.store.GetApproval(ctx, approvalID, user.UserID)
	if errors.Is(err, repository.ErrAINotFound) {
		return model.AIDecideApprovalResult{}, response.NotFound("审批单不存在")
	}
	if err != nil {
		return model.AIDecideApprovalResult{}, err
	}
	if approval.Status != model.AIApprovalPending {
		return model.AIDecideApprovalResult{}, response.New(http.StatusConflict, "CONFLICT", "该审批单已处理或已过期", repository.ErrAIConflict)
	}
	if approval.ExpiresAt != nil && time.Now().After(*approval.ExpiresAt) {
		_ = s.store.MarkApprovalStatus(ctx, approval.ID, model.AIApprovalExpired, "审批已超时")
		return model.AIDecideApprovalResult{}, response.New(http.StatusConflict, "CONFLICT", "该审批单已处理或已过期", repository.ErrAIConflict)
	}

	sess, err := s.store.GetSession(ctx, approval.SessionID, user.UserID)
	if errors.Is(err, repository.ErrAINotFound) {
		return model.AIDecideApprovalResult{}, response.NotFound("会话不存在")
	}
	if err != nil {
		return model.AIDecideApprovalResult{}, err
	}
	policyCfg, err := s.store.GetPolicyConfig(ctx)
	if err != nil {
		return model.AIDecideApprovalResult{}, err
	}
	modelCfg, err := s.store.GetActiveModelConfig(ctx, sess.ModelConfigID)
	if err != nil {
		return model.AIDecideApprovalResult{}, response.BadRequest("尚未配置可用的大模型", err)
	}

	if in.Decision == "reject" {
		updated, err := s.store.DecideApproval(ctx, approval.ID, user.UserID, model.AIApprovalRejected, reason)
		if errors.Is(err, repository.ErrAIConflict) {
			return model.AIDecideApprovalResult{}, response.New(http.StatusConflict, "CONFLICT", "该审批单已处理或已过期", err)
		}
		if err != nil {
			return model.AIDecideApprovalResult{}, err
		}
		resultJSON, _ := json.Marshal(map[string]any{
			"tool":   approval.ToolName,
			"status": "rejected",
			"reason": reason,
		})
		_, _ = s.store.AppendMessage(ctx, model.AIMessage{
			SessionID:  sess.ID,
			RunID:      approval.RunID,
			Role:       "tool",
			Content:    fmt.Sprintf("用户已驳回操作 %s（原因：%s）", approval.ToolName, reason),
			ToolResult: resultJSON,
		})
		_ = s.store.UpdateRunStatus(ctx, approval.RunID, sess.ID, model.AIRunStatusCompleted, "", 0, 0)
		return model.AIDecideApprovalResult{Approval: updated, ResumeRun: nil}, nil
	}

	effectiveMode := AIEffectiveMode(sess.ExecutionMode, policyCfg, "")
	if effectiveMode == model.AIModeReadOnly {
		return model.AIDecideApprovalResult{}, response.BadRequest("当前策略为只读模式（read_only），禁止执行已审批的写操作", nil)
	}

	// approve: 先立即标记为已批准并创建后台续跑 Run，避免长耗时 SSH/K8s 工具阻塞 HTTP 请求触发前端超时
	updated, err := s.store.DecideApproval(ctx, approval.ID, user.UserID, model.AIApprovalApproved, reason)
	if errors.Is(err, repository.ErrAIConflict) {
		return model.AIDecideApprovalResult{}, response.New(http.StatusConflict, "CONFLICT", "该审批单已处理或已过期", err)
	}
	if err != nil {
		return model.AIDecideApprovalResult{}, err
	}

	prevRun, _ := s.store.GetRun(ctx, approval.RunID, user.UserID)

	if !s.reserveSession(sess.ID) {
		return model.AIDecideApprovalResult{}, response.New(http.StatusConflict, "CONFLICT", "当前会话仍有正在执行的任务，请等待完成或先停止后再发送", repository.ErrAIConflict)
	}
	launched := false
	defer func() {
		if !launched {
			s.releaseSession(sess.ID)
		}
	}()

	resumeRun, err := s.store.CreateRun(ctx, sess.ID, user.UserID, effectiveMode)
	if errors.Is(err, repository.ErrAIConflict) {
		return model.AIDecideApprovalResult{}, response.New(http.StatusConflict, "CONFLICT", "当前会话仍有正在执行的任务，请等待完成或先停止后再发送", err)
	}
	if err != nil {
		return model.AIDecideApprovalResult{}, err
	}
	s.launchBackgroundRun(user, sess, resumeRun, modelCfg, policyCfg, "", sess.ContextClusterID, sess.ContextNamespace, &updated, prevRun.StepCount, prevRun.WriteCount)
	launched = true
	return model.AIDecideApprovalResult{Approval: updated, ResumeRun: &resumeRun}, nil
}

func (s *AIService) launchBackgroundRun(
	user model.UserContext,
	sess model.AISession,
	run model.AIRun,
	modelCfg model.AIModelConfig,
	policyCfg model.AIPolicyConfig,
	prompt string,
	ctxClusterID, ctxNamespace string,
	approvedAction *model.AIApproval,
	initialSteps, initialWrites int,
) {
	bgCtx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	seq := &atomic.Int64{}
	s.mu.Lock()
	s.cancels[run.ID] = cancel
	s.seqs[run.ID] = seq
	s.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			s.mu.Lock()
			delete(s.cancels, run.ID)
			delete(s.seqs, run.ID)
			delete(s.activeSessions, sess.ID)
			s.mu.Unlock()
		}()
		s.executeRun(bgCtx, seq, user, sess, run, modelCfg, policyCfg, prompt, ctxClusterID, ctxNamespace, approvedAction, initialSteps, initialWrites)
	}()
}

func withAIToolContext(ctx context.Context, user model.UserContext, baseMeta model.AIContext, toolName string) context.Context {
	callMeta := baseMeta
	callMeta.Source = model.ExecutionSourceAI
	callMeta.Tool = toolName
	out := model.WithUser(ctx, user)
	return model.WithAIContext(out, callMeta)
}

func (s *AIService) executeRun(
	ctx context.Context,
	seq *atomic.Int64,
	user model.UserContext,
	sess model.AISession,
	run model.AIRun,
	modelCfg model.AIModelConfig,
	policyCfg model.AIPolicyConfig,
	prompt string,
	ctxClusterID, ctxNamespace string,
	approvedAction *model.AIApproval,
	initialSteps, initialWrites int,
) {
	if seq == nil {
		seq = &atomic.Int64{}
	}
	emit := func(eventType string, payload any) {
		n := int(seq.Add(1))
		ev, err := s.store.AppendRunEvent(context.Background(), run.ID, n, eventType, payload)
		if err != nil {
			slog.Warn("append ai run event failed", "run_id", run.ID, "err", err)
			return
		}
		s.broadcast(run.ID, ev)
	}

	emit("run_started", map[string]any{
		"run_id":     run.ID,
		"session_id": sess.ID,
		"mode":       run.ExecutionMode,
	})

	if s.tools == nil {
		s.failRun(run, emit, "平台 MCP 工具执行器尚未初始化", 0, 0)
		return
	}

	// 若本次 Run 由人工审批触发，先在后台异步执行已批准的平台工具，再把结果交给 AI 继续总结/验证
	if approvedAction != nil {
		var args map[string]any
		if err := json.Unmarshal(approvedAction.Args, &args); err != nil {
			_ = s.store.MarkApprovalStatus(context.Background(), approvedAction.ID, model.AIApprovalFailed, "审批参数解析失败")
			s.failRun(run, emit, "审批参数解析失败: "+err.Error(), 0, 0)
			return
		}

		approvedMeta := model.AIContext{
			Source:     model.ExecutionSourceAI,
			SessionID:  sess.ID,
			RunID:      approvedAction.RunID,
			ApprovalID: approvedAction.ID,
			Mode:       run.ExecutionMode,
		}
		if err := validateAIApprovedAction(ctx, s.tools, user, approvedMeta, approvedAction, args, run.ExecutionMode, policyCfg); err != nil {
			_ = s.store.MarkApprovalStatus(context.Background(), approvedAction.ID, model.AIApprovalFailed, err.Error())
			s.failRun(run, emit, err.Error(), 0, 0)
			return
		}

		emit("tool_call", map[string]any{
			"tool_call_id": approvedAction.ToolCallID,
			"tool":         approvedAction.ToolName,
			"title":        approvedAction.Summary,
			"risk":         approvedAction.RiskLevel,
			"args":         args,
		})

		callCtx := withAIToolContext(ctx, user, approvedMeta, approvedAction.ToolName)
		text, isErr, execErr := s.tools.CallTool(callCtx, approvedAction.ToolName, args)
		finalStatus := model.AIApprovalExecuted
		execMsg := text
		if execErr != nil {
			finalStatus = model.AIApprovalFailed
			execMsg = execErr.Error()
		} else if isErr {
			finalStatus = model.AIApprovalFailed
		}
		_ = s.store.MarkApprovalStatus(context.Background(), approvedAction.ID, finalStatus, execMsg)

		resPayload, _ := json.Marshal(map[string]any{
			"tool":        approvedAction.ToolName,
			"approval_id": approvedAction.ID,
			"ok":          finalStatus == model.AIApprovalExecuted,
			"output":      execMsg,
		})
		_, _ = s.store.AppendMessage(context.Background(), model.AIMessage{
			SessionID:  sess.ID,
			RunID:      approvedAction.RunID,
			Role:       "tool",
			Content:    fmt.Sprintf("已批准并执行 %s：%s", approvedAction.ToolName, execMsg),
			ToolResult: resPayload,
		})

		emit("tool_result", map[string]any{
			"tool_call_id": approvedAction.ToolCallID,
			"tool":         approvedAction.ToolName,
			"ok":           finalStatus == model.AIApprovalExecuted,
			"summary":      truncateAITitle(execMsg, 180),
		})

		if ctx.Err() != nil {
			_ = s.store.UpdateRunStatus(context.Background(), run.ID, sess.ID, model.AIRunStatusCancelled, "", 0, 0)
			emit("run_cancelled", map[string]any{"run_id": run.ID})
			return
		}
		prompt = fmt.Sprintf("操作 %s（审批单 %s）已由用户批准并执行完成，执行结果：%s。请基于该结果向用户汇报，必要时进行只读验证。", approvedAction.ToolName, approvedAction.ID, execMsg)
	}

	apiKeyBytes, err := s.cipher.Decrypt(modelCfg.APIKeyEncrypted)
	if err != nil {
		s.failRun(run, emit, "解密模型 API Key 失败: "+err.Error(), 0, 0)
		return
	}

	baseMeta := model.AIContext{
		Source:    model.ExecutionSourceAI,
		SessionID: sess.ID,
		RunID:     run.ID,
		Mode:      run.ExecutionMode,
	}

	listCtx := withAIToolContext(ctx, user, baseMeta, "")
	descriptors, err := s.tools.ListTools(listCtx)
	if err != nil {
		s.failRun(run, emit, "获取平台 MCP 工具失败: "+err.Error(), 0, 0)
		return
	}
	descByName := make(map[string]model.MCPToolDescriptor, len(descriptors))
	for _, d := range descriptors {
		descByName[d.Name] = d
	}

	adkTools := newInProcessADKTools(s.tools, user, baseMeta, descriptors)

	var stateMu sync.Mutex
	stepCount := initialSteps
	writeCount := initialWrites
	if approvedAction != nil {
		writeCount++
	}
	var pendingApproval *model.AIApproval
	snapshotState := func() (int, int, *model.AIApproval) {
		stateMu.Lock()
		defer stateMu.Unlock()
		return stepCount, writeCount, pendingApproval
	}

	beforeTool := func(_ agent.Context, t tool.Tool, args map[string]any) (map[string]any, error) {
		stateMu.Lock()
		stepCount++
		curStep := stepCount
		curWrites := writeCount
		stateMu.Unlock()

		if policyCfg.MaxStepsPerRun > 0 && curStep > policyCfg.MaxStepsPerRun {
			return map[string]any{"error": fmt.Sprintf("已达到策略配置的最大步骤数（%d 步）", policyCfg.MaxStepsPerRun)}, nil
		}

		desc := descByName[t.Name()]
		risk := desc.RiskLevel()
		if risk == "" {
			risk = model.AIRiskWrite
		}

		clusterID, _ := args["cluster_id"].(string)
		namespace, _ := args["namespace"].(string)

		// 若目标集群属于 prod，查询集群环境以触发 prod_max_mode 保护；查询失败时 fail-closed 视为 prod
		clusterEnv := ""
		if risk != model.AIRiskRead && clusterID != "" {
			clusterEnv = resolveAIClusterEnv(ctx, s.tools, user, baseMeta, clusterID)
		}

		decision, reason := AIEvaluatePolicy(AIPolicyEvalInput{
			SessionMode:      run.ExecutionMode,
			ClusterEnv:       clusterEnv,
			Policy:           policyCfg,
			RiskLevel:        risk,
			CurrentWriteUsed: curWrites,
		})

		toolCallID := uuid.NewString()
		emit("tool_call", map[string]any{
			"tool_call_id": toolCallID,
			"tool":         t.Name(),
			"title":        desc.Annotations.Title,
			"risk":         risk,
			"args":         args,
		})

		switch decision {
		case AIPolicyDenyReadOnly, AIPolicyDenyLimit:
			emit("tool_result", map[string]any{
				"tool_call_id": toolCallID,
				"tool":         t.Name(),
				"ok":           false,
				"summary":      reason,
			})
			return map[string]any{"blocked": true, "reason": reason}, nil

		case AIPolicyRequireApproval:
			dryRunPreview := ""
			if t.Name() == "apply_cluster_yaml" {
				dryCtx := withAIToolContext(ctx, user, baseMeta, "dry_run_apply_yaml")
				if preview, isErr, dErr := s.tools.CallTool(dryCtx, "dry_run_apply_yaml", args); dErr == nil && !isErr {
					dryRunPreview = preview
				}
			}
			argsRaw, _ := json.Marshal(args)
			var expiresAt *time.Time
			if policyCfg.ApprovalTTLSeconds > 0 {
				exp := time.Now().Add(time.Duration(policyCfg.ApprovalTTLSeconds) * time.Second)
				expiresAt = &exp
			}
			appr, aErr := s.store.CreateApproval(context.Background(), model.AIApproval{
				SessionID:     sess.ID,
				RunID:         run.ID,
				UserID:        user.UserID,
				ToolCallID:    toolCallID,
				ToolName:      t.Name(),
				RiskLevel:     risk,
				ClusterID:     clusterID,
				Namespace:     namespace,
				Summary:       buildAIApprovalSummary(desc.Annotations.Title, t.Name(), args),
				Args:          argsRaw,
				ArgsHash:      AIHashArgs(args),
				DryRunPreview: dryRunPreview,
				ExpiresAt:     expiresAt,
			})
			if aErr != nil {
				return nil, aErr
			}
			stateMu.Lock()
			pendingApproval = &appr
			stateMu.Unlock()
			emit("approval_required", appr)
			return nil, errAIWaitingApproval

		default:
			if risk != model.AIRiskRead {
				stateMu.Lock()
				if policyCfg.MaxWritesPerRun > 0 && writeCount >= policyCfg.MaxWritesPerRun {
					stateMu.Unlock()
					limitReason := fmt.Sprintf("已达到单次任务最大写操作熔断上限（%d 次）", policyCfg.MaxWritesPerRun)
					emit("tool_result", map[string]any{
						"tool_call_id": toolCallID,
						"tool":         t.Name(),
						"ok":           false,
						"summary":      limitReason,
					})
					return map[string]any{"blocked": true, "reason": limitReason}, nil
				}
				writeCount++
				stateMu.Unlock()
			}
			return nil, nil
		}
	}

	afterTool := func(_ agent.Context, t tool.Tool, _, result map[string]any, toolErr error) (map[string]any, error) {
		if errors.Is(toolErr, errAIWaitingApproval) {
			return nil, toolErr
		}
		ok := toolErr == nil
		summary := "执行完成"
		if toolErr != nil {
			summary = toolErr.Error()
		} else if errMsg, hasErr := result["error"].(string); hasErr && errMsg != "" {
			ok = false
			summary = errMsg
		} else if blocked, _ := result["blocked"].(bool); blocked {
			ok = false
			summary, _ = result["reason"].(string)
		}
		emit("tool_result", map[string]any{
			"tool":    t.Name(),
			"ok":      ok,
			"summary": truncateAITitle(summary, 180),
		})
		return result, toolErr
	}

	openaiLLM := llm.NewOpenAIModel(llm.OpenAIConfig{
		BaseURL:         modelCfg.BaseURL,
		APIKey:          string(apiKeyBytes),
		ModelName:       modelCfg.ModelName,
		Temperature:     modelCfg.Temperature,
		ContextWindow:   modelCfg.ContextWindow,
		MaxOutputTokens: modelCfg.MaxOutputTokens,
	})

	instruction := aiSystemInstruction
	if ctxClusterID != "" || ctxNamespace != "" {
		instruction += fmt.Sprintf("\n\n当前用户界面上下文：cluster_id=%s, namespace=%s（如用户未另行指定，优先基于此上下文查询）。", ctxClusterID, ctxNamespace)
	}
	instruction += fmt.Sprintf("\n当前执行模式：%s。", run.ExecutionMode)

	rootAgent, err := llmagent.New(llmagent.Config{
		Name:                "aerokube_ops_agent",
		Description:         "AeroKube Kubernetes autonomous operations agent",
		Model:               openaiLLM,
		Instruction:         instruction,
		Tools:               adkTools,
		BeforeToolCallbacks: []llmagent.BeforeToolCallback{beforeTool},
		AfterToolCallbacks:  []llmagent.AfterToolCallback{afterTool},
	})
	if err != nil {
		steps, writes, _ := snapshotState()
		s.failRun(run, emit, "初始化 ADK Agent 失败: "+err.Error(), steps, writes)
		return
	}

	memSession := adksession.InMemoryService()
	r, err := adkrunner.New(adkrunner.Config{
		AppName:           "aero-kube-ai",
		Agent:             rootAgent,
		SessionService:    memSession,
		AutoCreateSession: true,
	})
	if err != nil {
		steps, writes, _ := snapshotState()
		s.failRun(run, emit, "初始化 ADK Runner 失败: "+err.Error(), steps, writes)
		return
	}

	historyPrompt := s.buildPromptWithHistory(ctx, sess.ID, prompt, approvedAction == nil)
	userContent := &genai.Content{
		Role:  "user",
		Parts: []*genai.Part{{Text: historyPrompt}},
	}

	var assistantBuf strings.Builder
	for ev, runErr := range r.Run(ctx, user.UserID, run.ID, userContent, agent.RunConfig{
		StreamingMode: agent.StreamingModeSSE,
	}) {
		if runErr != nil {
			steps, writes, pending := snapshotState()
			if errors.Is(runErr, errAIWaitingApproval) || pending != nil {
				break
			}
			if errors.Is(ctx.Err(), context.Canceled) {
				_ = s.store.UpdateRunStatus(context.Background(), run.ID, sess.ID, model.AIRunStatusCancelled, "已停止", steps, writes)
				emit("run_cancelled", map[string]any{"run_id": run.ID})
				return
			}
			s.failRun(run, emit, runErr.Error(), steps, writes)
			return
		}
		if ev == nil || ev.Content == nil {
			continue
		}
		for _, part := range ev.Content.Parts {
			if part == nil || part.Text == "" {
				continue
			}
			if ev.Partial {
				assistantBuf.WriteString(part.Text)
				emit("text_delta", map[string]any{"delta": part.Text})
			} else if assistantBuf.Len() == 0 {
				assistantBuf.WriteString(part.Text)
				emit("text_delta", map[string]any{"delta": part.Text})
			}
		}
	}

	if assistantBuf.Len() > 0 {
		_, _ = s.store.AppendMessage(context.Background(), model.AIMessage{
			SessionID: sess.ID,
			RunID:     run.ID,
			Role:      "assistant",
			Content:   assistantBuf.String(),
		})
	}

	steps, writes, pending := snapshotState()
	if pending != nil {
		_ = s.store.UpdateRunStatus(context.Background(), run.ID, sess.ID, model.AIRunStatusWaitingApproval, "", steps, writes)
		return
	}

	_ = s.store.UpdateRunStatus(context.Background(), run.ID, sess.ID, model.AIRunStatusCompleted, "", steps, writes)
	emit("run_completed", map[string]any{
		"run_id":      run.ID,
		"step_count":  steps,
		"write_count": writes,
	})
}

// inProcessMCPTool 将进程内平台 MCP Tool 包装为 ADK-Go tool.Tool。
type inProcessMCPTool struct {
	descriptor model.MCPToolDescriptor
	executor   AIToolExecutor
	user       model.UserContext
	meta       model.AIContext
}

func newInProcessADKTools(executor AIToolExecutor, user model.UserContext, meta model.AIContext, descriptors []model.MCPToolDescriptor) []tool.Tool {
	out := make([]tool.Tool, 0, len(descriptors))
	for _, d := range descriptors {
		out = append(out, &inProcessMCPTool{
			descriptor: d,
			executor:   executor,
			user:       user,
			meta:       meta,
		})
	}
	return out
}

func (t *inProcessMCPTool) Name() string        { return t.descriptor.Name }
func (t *inProcessMCPTool) Description() string { return t.descriptor.Description }
func (t *inProcessMCPTool) IsLongRunning() bool { return false }

func (t *inProcessMCPTool) Declaration() *genai.FunctionDeclaration {
	schema := t.descriptor.InputSchema
	if schema == nil {
		schema = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	return &genai.FunctionDeclaration{
		Name:                 t.descriptor.Name,
		Description:          t.descriptor.Description,
		ParametersJsonSchema: schema,
	}
}

func (t *inProcessMCPTool) ProcessRequest(_ agent.Context, req *adkmodel.LLMRequest) error {
	return toolutils.PackTool(req, t)
}

func (t *inProcessMCPTool) Run(ctx agent.Context, args any) (map[string]any, error) {
	argMap, ok := args.(map[string]any)
	if !ok {
		argMap = map[string]any{}
	}
	callCtx := withAIToolContext(ctx, t.user, t.meta, t.descriptor.Name)
	text, isErr, err := t.executor.CallTool(callCtx, t.descriptor.Name, argMap)
	if err != nil {
		return map[string]any{"error": err.Error()}, nil
	}
	if isErr {
		return map[string]any{"error": text}, nil
	}
	var decoded any
	if json.Unmarshal([]byte(text), &decoded) == nil {
		return map[string]any{"result": decoded}, nil
	}
	return map[string]any{"result": text}, nil
}

type aiToolCaller interface {
	CallTool(ctx context.Context, name string, args map[string]any) (string, bool, error)
}

func resolveAIClusterEnv(ctx context.Context, caller aiToolCaller, user model.UserContext, meta model.AIContext, clusterID string) string {
	if strings.TrimSpace(clusterID) == "" {
		return ""
	}
	if caller == nil {
		return "prod"
	}
	callCtx := withAIToolContext(ctx, user, meta, "get_cluster")
	rawCluster, isErr, err := caller.CallTool(callCtx, "get_cluster", map[string]any{"cluster_id": clusterID})
	if err != nil || isErr {
		return "prod"
	}
	var cInfo struct {
		Environment string `json:"environment"`
	}
	if err := json.Unmarshal([]byte(rawCluster), &cInfo); err != nil || strings.TrimSpace(cInfo.Environment) == "" {
		return "prod"
	}
	return strings.TrimSpace(cInfo.Environment)
}

func validateAIApprovedAction(
	ctx context.Context,
	caller aiToolCaller,
	user model.UserContext,
	meta model.AIContext,
	approved *model.AIApproval,
	args map[string]any,
	sessionMode string,
	policyCfg model.AIPolicyConfig,
) error {
	if approved == nil {
		return errors.New("审批单为空")
	}
	if strings.TrimSpace(approved.ArgsHash) == "" || AIHashArgs(args) != approved.ArgsHash {
		return errors.New("审批参数校验失败：参数哈希不匹配")
	}
	clusterEnv := ""
	if strings.TrimSpace(approved.ClusterID) != "" {
		clusterEnv = resolveAIClusterEnv(ctx, caller, user, meta, approved.ClusterID)
	}
	if AIEffectiveMode(sessionMode, policyCfg, clusterEnv) == model.AIModeReadOnly {
		return errors.New("当前策略为只读模式（read_only），禁止执行已审批的写操作")
	}
	return nil
}

func (s *AIService) failRun(run model.AIRun, emit func(string, any), errMsg string, steps, writes int) {
	_ = s.store.UpdateRunStatus(context.Background(), run.ID, run.SessionID, model.AIRunStatusFailed, errMsg, steps, writes)
	emit("run_failed", map[string]any{"run_id": run.ID, "error": errMsg})
}

func (s *AIService) buildPromptWithHistory(ctx context.Context, sessionID, latestPrompt string, excludeTrailingUserPrompt bool) string {
	msgs, err := s.store.ListMessages(ctx, sessionID)
	if err != nil || len(msgs) == 0 {
		return latestPrompt
	}
	return formatAIPromptWithHistory(msgs, latestPrompt, excludeTrailingUserPrompt)
}

func formatAIPromptWithHistory(msgs []model.AIMessage, latestPrompt string, excludeTrailingUserPrompt bool) string {
	history := msgs
	if excludeTrailingUserPrompt && len(history) > 0 {
		last := history[len(history)-1]
		if last.Role == "user" && last.Content == latestPrompt {
			history = history[:len(history)-1]
		}
	}
	if len(history) == 0 {
		return latestPrompt
	}
	const maxHistoryMessages = 16
	if len(history) > maxHistoryMessages {
		history = history[len(history)-maxHistoryMessages:]
	}
	var sb strings.Builder
	sb.WriteString("【历史对话上下文】\n")
	for _, msg := range history {
		if strings.TrimSpace(msg.Content) == "" {
			continue
		}
		fmt.Fprintf(&sb, "- %s: %s\n", msg.Role, truncateAITitle(msg.Content, 1200))
	}
	sb.WriteString("\n【当前用户指令】\n")
	sb.WriteString(latestPrompt)
	return sb.String()
}

func buildAIApprovalSummary(title, toolName string, args map[string]any) string {
	if title == "" {
		title = toolName
	}
	parts := []string{title}
	if ns, ok := args["namespace"].(string); ok && ns != "" {
		parts = append(parts, "ns="+ns)
	}
	if name, ok := args["name"].(string); ok && name != "" {
		parts = append(parts, "name="+name)
	} else if pod, ok := args["pod_name"].(string); ok && pod != "" {
		parts = append(parts, "pod="+pod)
	} else if node, ok := args["node_name"].(string); ok && node != "" {
		parts = append(parts, "node="+node)
	}
	if replicas, ok := args["replicas"]; ok {
		parts = append(parts, fmt.Sprintf("replicas=%v", replicas))
	}
	if cmd, ok := args["command"].(string); ok && strings.TrimSpace(cmd) != "" {
		parts = append(parts, "cmd="+truncateAITitle(cmd, 80))
	}
	return strings.Join(parts, " · ")
}

func truncateAITitle(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}

func sanitizeAIErrorMessage(msg string, maxRunes int) string {
	clean := strings.Join(strings.Fields(strings.TrimSpace(msg)), " ")
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	return string(runes[:maxRunes]) + "..."
}
