package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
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
	errMsgSessionBusy          = "当前会话仍有正在执行的任务，请等待完成或先停止后再发送"
	errMsgApprovalResolved     = "该审批单已处理或已过期"
	aiRunEventBufferSize       = 1024

	aiSystemInstruction = `你是 AeroKube 云原生多集群 Kubernetes 自主运维助手。
你通过平台统一 MCP 工具执行所有查询与受控运维操作，权限与当前登录用户完全一致。

工作准则：
1. 排障时遵循严谨顺序：先定位集群/命名空间 -> 查看工作负载/Pod 状态与拓扑 -> 查看 Events 与 Pod Logs/Metrics -> 综合定位根因。
2. 严禁编造不存在的集群、命名空间或 Pod 名称；不确定时必须先调用只读工具核实。
3. 涉及修改集群状态（扩缩容、重启、回滚、删除、Apply YAML、节点封锁/驱逐）前，先清晰说明影响范围与原因；若处于审核模式，工具会自动暂停等待用户在对话中批准。
4. 应用 YAML 前建议先调用 dry_run_apply_yaml 预检。
5. 回答使用清晰简洁的中文（或跟随用户语言）Markdown 输出，善用表格与代码块。`
)

// AIPolicyDecision 表示 AI 策略引擎对单次工具调用的判定动作。
type AIPolicyDecision string

// AI 策略引擎判定动作常量。
const (
	AIPolicyAllow           AIPolicyDecision = "allow"
	AIPolicyDenyReadOnly    AIPolicyDecision = "deny_read_only"
	AIPolicyRequireApproval AIPolicyDecision = "require_approval"
	AIPolicyDenyLimit       AIPolicyDecision = "deny_limit"
)

// AIPolicyEvalInput 封装 AI 策略评估上下文。
type AIPolicyEvalInput struct {
	SessionMode      string
	ClusterEnv       string
	Policy           model.AIPolicyConfig
	RiskLevel        string // read / write / destructive
	CurrentWriteUsed int
}

var (
	errAIWaitingApproval = errors.New("ai: waiting for human approval")
	aiModeRanks          = map[string]int{model.AIModeReadOnly: 0, model.AIModeApproval: 1, model.AIModeFull: 2}
	aiMultiBlankLineRE   = regexp.MustCompile(`\n{3,}`)
)

// AIIsValidMode 判断执行模式是否为合法取值（read_only / approval / full）。
func AIIsValidMode(m string) bool { _, ok := aiModeRanks[strings.TrimSpace(m)]; return ok }

func aiNormalizeMode(m, fallback string) string {
	if t := strings.TrimSpace(m); AIIsValidMode(t) {
		return t
	}
	return firstNonEmpty(fallback, model.AIModeApproval)
}

func aiMinMode(a, b string) string {
	ra, okA := aiModeRanks[a]
	if !okA {
		ra = 1
	}
	rb, okB := aiModeRanks[b]
	if !okB {
		rb = 1
	}
	if ra <= rb {
		return a
	}
	return b
}

// AIEffectiveMode 计算「平台上限 ∩ 环境上限 ∩ 会话选择」三者取最严格后的最终执行模式。
func AIEffectiveMode(sessionMode string, policy model.AIPolicyConfig, clusterEnv string) string {
	eff := aiMinMode(aiNormalizeMode(sessionMode, policy.DefaultMode), aiNormalizeMode(policy.MaxAllowedMode, model.AIModeFull))
	if strings.EqualFold(strings.TrimSpace(clusterEnv), "prod") {
		eff = aiMinMode(eff, aiNormalizeMode(policy.ProdMaxMode, model.AIModeApproval))
	}
	return eff
}

// AIEvaluatePolicy 根据最终生效模式、风险等级与熔断计数判定是否允许、拒绝或挂起人工审批。
func AIEvaluatePolicy(in AIPolicyEvalInput) (AIPolicyDecision, string) {
	if in.RiskLevel == model.AIRiskRead {
		return AIPolicyAllow, ""
	}
	eff := AIEffectiveMode(in.SessionMode, in.Policy, in.ClusterEnv)
	if eff == model.AIModeReadOnly {
		return AIPolicyDenyReadOnly, "当前处于只读模式（read_only），禁止执行任何写操作或高危运维动作"
	}
	if in.Policy.MaxWritesPerRun > 0 && in.CurrentWriteUsed >= in.Policy.MaxWritesPerRun {
		return AIPolicyDenyLimit, fmt.Sprintf("已达到单次任务最大写操作熔断上限（%d 次）", in.Policy.MaxWritesPerRun)
	}
	if eff == model.AIModeApproval {
		return AIPolicyRequireApproval, "当前处于审核模式（approval），该变更操作需经人工确认后方可执行"
	}
	if in.RiskLevel == model.AIRiskDestructive && in.Policy.RequireApprovalForDestructive {
		return AIPolicyRequireApproval, "平台策略要求高危/破坏性操作必须经过人工审批确认"
	}
	return AIPolicyAllow, ""
}

// AIHashArgs 计算规范化参数 JSON 的 SHA-256 摘要，防审批参数被篡改。
func AIHashArgs(args map[string]any) string {
	if args == nil {
		args = map[string]any{}
	}
	raw, _ := json.Marshal(args)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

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
	store          AIStore
	cipher         *crypto.Cipher
	tools          AIToolExecutor
	authorizer     PermissionAuthorizer
	mu             sync.RWMutex
	cancels        map[string]context.CancelFunc
	runSessions    map[string]string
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
		store: store, cipher: ciph, tools: tools, authorizer: opts.Authorizer,
		cancels: make(map[string]context.CancelFunc), runSessions: make(map[string]string),
		seqs: make(map[string]*atomic.Int64),
		subs: make(map[string]map[chan model.AIRunEvent]struct{}), activeSessions: make(map[string]struct{}),
	}, nil
}

// RecoverOrphanedRuns 在服务启动时清理残留的孤立 running 任务。
func (s *AIService) RecoverOrphanedRuns(ctx context.Context) {
	if s == nil || s.store == nil {
		return
	}
	if n, err := s.store.FailOrphanedRunningRuns(ctx); err != nil {
		slog.Warn("recover orphaned ai runs failed", "err", err)
	} else if n > 0 {
		slog.Info("recovered orphaned ai runs on startup", "count", n)
	}
}

// Close 停止所有仍在后台运行的 AI 任务。
func (s *AIService) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.cancels))
	for _, c := range s.cancels {
		if c != nil {
			cancels = append(cancels, c)
		}
	}
	s.mu.Unlock()
	for _, c := range cancels {
		c()
	}
}

func withAIUser[T any](ctx context.Context, fn func(model.UserContext) (T, error)) (T, error) {
	var zero T
	user, ok := model.UserFromContext(ctx)
	if !ok || strings.TrimSpace(user.UserID) == "" {
		return zero, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "需要有效登录会话", nil)
	}
	return fn(user)
}

func mapAIErr(err error, notFoundMsg, conflictMsg string) error {
	if errors.Is(err, repository.ErrAINotFound) && notFoundMsg != "" {
		return response.NotFound(notFoundMsg)
	}
	if errors.Is(err, repository.ErrAIConflict) && conflictMsg != "" {
		return response.New(http.StatusConflict, "CONFLICT", conflictMsg, err)
	}
	return err
}

func aiConflictErr(msg string) error {
	return response.New(http.StatusConflict, "CONFLICT", msg, repository.ErrAIConflict)
}

// GetRuntime 返回当前用户的 AI 运行态摘要。
func (s *AIService) GetRuntime(ctx context.Context) (model.AIRuntimeInfo, error) {
	return withAIUser(ctx, func(u model.UserContext) (model.AIRuntimeInfo, error) {
		policyCfg, err := s.store.GetPolicyConfig(ctx)
		if err != nil {
			return model.AIRuntimeInfo{}, err
		}
		_, modelErr := s.store.GetActiveModelConfig(ctx, "")
		runs, _ := s.store.ListActiveRuns(ctx, u.UserID)
		approvals, _ := s.store.ListPendingApprovals(ctx, u.UserID)
		return model.AIRuntimeInfo{
			ModelReady: modelErr == nil, Policy: policyCfg,
			ActiveRuns: nonNilSlice(runs), PendingApprovals: nonNilSlice(approvals),
			CanConfigure: s.authorizer != nil && s.authorizer.Authorize(ctx, "ai.config.write") == nil,
		}, nil
	})
}

// ListSessions 列出当前用户最近的 AI 会话。
func (s *AIService) ListSessions(ctx context.Context) ([]model.AISession, error) {
	return withAIUser(ctx, func(u model.UserContext) ([]model.AISession, error) { return s.store.ListSessions(ctx, u.UserID, 50) })
}

// CreateSession 创建一条新的 AI 对话会话。
func (s *AIService) CreateSession(ctx context.Context, in model.AICreateSessionInput) (model.AISession, error) {
	return withAIUser(ctx, func(u model.UserContext) (model.AISession, error) {
		policyCfg, _ := s.store.GetPolicyConfig(ctx)
		mode := strings.TrimSpace(in.ExecutionMode)
		if mode != "" && !AIIsValidMode(mode) {
			return model.AISession{}, response.BadRequest("execution_mode 必须为 read_only、approval 或 full", nil)
		}
		return s.store.CreateSession(ctx, model.AISession{
			UserID: u.UserID, Username: u.Username, Title: strings.TrimSpace(in.Title),
			ExecutionMode:    AIEffectiveMode(firstNonEmpty(mode, policyCfg.DefaultMode), policyCfg, ""),
			ContextClusterID: strings.TrimSpace(in.ContextClusterID), ContextNamespace: strings.TrimSpace(in.ContextNamespace),
		})
	})
}

// GetSession 获取会话详情、消息历史及关联审批单。
func (s *AIService) GetSession(ctx context.Context, sessionID string) (model.AISessionDetail, error) {
	return withAIUser(ctx, func(u model.UserContext) (model.AISessionDetail, error) {
		sess, err := s.store.GetSession(ctx, sessionID, u.UserID)
		if err != nil {
			return model.AISessionDetail{}, mapAIErr(err, "会话不存在", "")
		}
		msgs, _ := s.store.ListMessages(ctx, sess.ID)
		approvals, _ := s.store.ListApprovalsBySession(ctx, sess.ID, u.UserID)
		return model.AISessionDetail{Session: sess, Messages: nonNilSlice(msgs), Approvals: nonNilSlice(approvals)}, nil
	})
}

// UpdateSession 更新会话标题、模式或上下文。
func (s *AIService) UpdateSession(ctx context.Context, sessionID string, in model.AIUpdateSessionInput) (model.AISession, error) {
	return withAIUser(ctx, func(u model.UserContext) (model.AISession, error) {
		if in.ExecutionMode != nil {
			raw := strings.TrimSpace(*in.ExecutionMode)
			if !AIIsValidMode(raw) {
				return model.AISession{}, response.BadRequest("execution_mode 必须为 read_only、approval 或 full", nil)
			}
			policyCfg, err := s.store.GetPolicyConfig(ctx)
			if err != nil {
				return model.AISession{}, err
			}
			clamped := AIEffectiveMode(raw, policyCfg, "")
			in.ExecutionMode = &clamped
		}
		updated, err := s.store.UpdateSession(ctx, sessionID, u.UserID, in.Title, in.ExecutionMode, in.ContextClusterID, in.ContextNamespace)
		return updated, mapAIErr(err, "会话不存在", "")
	})
}

// DeleteSession 软删除指定会话并中止该会话关联的后台运行任务。
func (s *AIService) DeleteSession(ctx context.Context, sessionID string) error {
	_, err := withAIUser(ctx, func(u model.UserContext) (struct{}, error) {
		if err := s.store.DeleteSession(ctx, sessionID, u.UserID); err != nil {
			return struct{}{}, mapAIErr(err, "会话不存在", "")
		}
		s.cancelSessionRuns(sessionID)
		return struct{}{}, nil
	})
	return err
}

func (s *AIService) cancelSessionRuns(sessionID string) {
	key := strings.ToLower(strings.TrimSpace(sessionID))
	if key == "" {
		return
	}
	type cancelTarget struct {
		runID  string
		cancel context.CancelFunc
		seq    *atomic.Int64
	}
	var targets []cancelTarget
	s.mu.Lock()
	delete(s.activeSessions, key)
	for runID, sid := range s.runSessions {
		if sid == key {
			targets = append(targets, cancelTarget{runID: runID, cancel: s.cancels[runID], seq: s.seqs[runID]})
		}
	}
	s.mu.Unlock()
	for _, t := range targets {
		if t.cancel != nil {
			t.cancel()
		}
		if s.store != nil {
			if ev, err := s.store.AppendRunEvent(context.Background(), t.runID, s.nextEventSeq(context.Background(), t.runID, t.seq), "run_cancelled", map[string]any{"run_id": t.runID, "reason": "session_deleted"}); err == nil {
				s.broadcast(t.runID, ev)
			}
		}
	}
}

// GetPolicy 读取平台 AI 安全策略。
func (s *AIService) GetPolicy(ctx context.Context) (model.AIPolicyConfig, error) {
	return s.store.GetPolicyConfig(ctx)
}

// UpdatePolicy 更新平台 AI 安全策略。
func (s *AIService) UpdatePolicy(ctx context.Context, in model.AIUpdatePolicyInput) (model.AIPolicyConfig, error) {
	return withAIUser(ctx, func(u model.UserContext) (model.AIPolicyConfig, error) {
		return s.store.UpdatePolicyConfig(ctx, model.AIPolicyConfig{
			ID: "default", DefaultMode: in.DefaultMode, MaxAllowedMode: in.MaxAllowedMode, ProdMaxMode: in.ProdMaxMode,
			RequireApprovalForDestructive: in.RequireApprovalForDestructive, MaxStepsPerRun: in.MaxStepsPerRun,
			MaxWritesPerRun: in.MaxWritesPerRun, ApprovalTTLSeconds: in.ApprovalTTLSeconds, UpdatedBy: u.UserID,
		})
	})
}

// ListModels 列出全部已配置的模型。
func (s *AIService) ListModels(ctx context.Context) ([]model.AIModelConfig, error) {
	return s.store.ListModelConfigs(ctx)
}

func normCtxWindow(v int) int {
	if v <= 0 {
		return 131072
	}
	return v
}

// CreateModel 新增 OpenAI 兼容模型配置。
func (s *AIService) CreateModel(ctx context.Context, in model.AICreateModelInput) (model.AIModelConfig, error) {
	return withAIUser(ctx, func(u model.UserContext) (model.AIModelConfig, error) {
		if err := llm.ValidateBaseURL(in.BaseURL); err != nil {
			return model.AIModelConfig{}, response.BadRequest(err.Error(), nil)
		}
		encKey, err := s.cipher.Encrypt([]byte(strings.TrimSpace(in.APIKey)))
		if err != nil {
			return model.AIModelConfig{}, response.Internal("加密 API Key 失败", err)
		}
		return s.store.CreateModelConfig(ctx, model.AIModelConfig{
			Name: strings.TrimSpace(in.Name), Protocol: "openai", BaseURL: strings.TrimRight(strings.TrimSpace(in.BaseURL), "/"),
			ModelName: strings.TrimSpace(in.ModelName), APIKeyEncrypted: encKey, Temperature: in.Temperature,
			ContextWindow: normCtxWindow(in.ContextWindow), MaxOutputTokens: max(in.MaxOutputTokens, 0),
			IsDefault: in.IsDefault, Enabled: in.Enabled == nil || *in.Enabled, UpdatedBy: u.UserID,
		})
	})
}

// UpdateModel 更新指定模型配置。
func (s *AIService) UpdateModel(ctx context.Context, modelID string, in model.AIUpdateModelInput) (model.AIModelConfig, error) {
	return withAIUser(ctx, func(u model.UserContext) (model.AIModelConfig, error) {
		m, err := s.store.GetModelConfig(ctx, modelID)
		if err != nil {
			return model.AIModelConfig{}, mapAIErr(err, "模型配置不存在", "")
		}
		if in.Name != nil {
			m.Name = strings.TrimSpace(*in.Name)
		}
		if in.BaseURL != nil {
			if err := llm.ValidateBaseURL(*in.BaseURL); err != nil {
				return model.AIModelConfig{}, response.BadRequest(err.Error(), nil)
			}
			m.BaseURL = strings.TrimRight(strings.TrimSpace(*in.BaseURL), "/")
		}
		if in.ModelName != nil {
			m.ModelName = strings.TrimSpace(*in.ModelName)
		}
		if in.Temperature != nil {
			m.Temperature = *in.Temperature
		}
		if in.ContextWindow != nil {
			m.ContextWindow = normCtxWindow(*in.ContextWindow)
		}
		if in.MaxOutputTokens != nil {
			m.MaxOutputTokens = max(*in.MaxOutputTokens, 0)
		}
		if in.IsDefault != nil {
			m.IsDefault = *in.IsDefault
		}
		if in.Enabled != nil {
			m.Enabled = *in.Enabled
		}
		m.UpdatedBy = u.UserID
		replaceKey := false
		if in.APIKey != nil && strings.TrimSpace(*in.APIKey) != "" {
			enc, err := s.cipher.Encrypt([]byte(strings.TrimSpace(*in.APIKey)))
			if err != nil {
				return model.AIModelConfig{}, response.Internal("加密 API Key 失败", err)
			}
			m.APIKeyEncrypted, replaceKey = enc, true
		}
		updated, err := s.store.UpdateModelConfig(ctx, m, replaceKey)
		return updated, mapAIErr(err, "模型配置不存在", "")
	})
}

// DeleteModel 删除指定模型配置。
func (s *AIService) DeleteModel(ctx context.Context, modelID string) error {
	return mapAIErr(s.store.DeleteModelConfig(ctx, modelID), "模型配置不存在", "")
}

// TestModel 测试指定模型的连通性。
func (s *AIService) TestModel(ctx context.Context, modelID string) (model.AIModelTestResult, error) {
	m, err := s.store.GetModelConfig(ctx, modelID)
	if err != nil {
		return model.AIModelTestResult{}, mapAIErr(err, "模型配置不存在", "")
	}
	if err := llm.ValidateBaseURL(m.BaseURL); err != nil {
		return model.AIModelTestResult{Message: err.Error()}, nil
	}
	apiKey, err := s.cipher.Decrypt(m.APIKeyEncrypted)
	if err != nil {
		return model.AIModelTestResult{}, response.Internal("解密 API Key 失败", err)
	}
	latency, err := llm.NewOpenAIModel(llm.OpenAIConfig{BaseURL: m.BaseURL, APIKey: string(apiKey), ModelName: m.ModelName, Timeout: 20 * time.Second}).TestConnection(ctx)
	if err != nil {
		return model.AIModelTestResult{LatencyMS: latency.Milliseconds(), Message: sanitizeAIErrorMessage(err.Error(), 200)}, nil
	}
	return model.AIModelTestResult{OK: true, LatencyMS: latency.Milliseconds(), Message: "连接成功"}, nil
}

func (s *AIService) reserveSession(sessionID string) bool {
	key := strings.ToLower(strings.TrimSpace(sessionID))
	if key == "" {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeSessions == nil {
		s.activeSessions = make(map[string]struct{})
	}
	if _, exists := s.activeSessions[key]; exists {
		return false
	}
	s.activeSessions[key] = struct{}{}
	return true
}

func (s *AIService) releaseSession(sessionID string) {
	if key := strings.ToLower(strings.TrimSpace(sessionID)); key != "" {
		s.mu.Lock()
		delete(s.activeSessions, key)
		s.mu.Unlock()
	}
}

// SubscribeRunEvents 订阅指定 Run 的实时事件通道。
func (s *AIService) SubscribeRunEvents(runID string) (<-chan model.AIRunEvent, func()) {
	ch := make(chan model.AIRunEvent, aiRunEventBufferSize)
	s.mu.Lock()
	if s.subs[runID] == nil {
		s.subs[runID] = make(map[chan model.AIRunEvent]struct{})
	}
	s.subs[runID][ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		if set, ok := s.subs[runID]; ok {
			if _, exists := set[ch]; exists {
				delete(set, ch)
				close(ch)
			}
			if len(set) == 0 {
				delete(s.subs, runID)
			}
		}
		s.mu.Unlock()
	}
}

func (s *AIService) broadcast(runID string, ev model.AIRunEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	set := s.subs[runID]
	for ch := range set {
		select {
		case ch <- ev:
		default:
			// 慢消费者溢出时主动关闭通道，促使 SSE 端按 after_seq 重连补齐，避免静默丢帧。
			slog.Warn("ai run event subscriber lagged; closing channel for reconnect", "run_id", runID, "seq", ev.Seq)
			delete(set, ch)
			close(ch)
		}
	}
	if len(set) == 0 {
		delete(s.subs, runID)
	}
}

// GetRun 查询当前用户归属的单条 Run。
func (s *AIService) GetRun(ctx context.Context, runID string) (model.AIRun, error) {
	return withAIUser(ctx, func(u model.UserContext) (model.AIRun, error) {
		run, err := s.store.GetRun(ctx, runID, u.UserID)
		return run, mapAIErr(err, "任务不存在", "")
	})
}

// ListRunEventsAfter 查询指定 Run 在 afterSeq 之后的历史事件。
func (s *AIService) ListRunEventsAfter(ctx context.Context, runID string, afterSeq int) ([]model.AIRunEvent, error) {
	return s.store.ListRunEventsAfter(ctx, runID, afterSeq)
}

// CancelRun 显式中止正在后台执行的 Run。
func (s *AIService) CancelRun(ctx context.Context, runID string) error {
	_, err := withAIUser(ctx, func(u model.UserContext) (struct{}, error) {
		run, err := s.store.GetRun(ctx, runID, u.UserID)
		if err != nil {
			return struct{}{}, mapAIErr(err, "任务不存在", "")
		}
		s.mu.RLock()
		cancel, seq := s.cancels[runID], s.seqs[runID]
		s.mu.RUnlock()
		if cancel != nil {
			cancel()
		}
		if run.Status == model.AIRunStatusRunning || run.Status == model.AIRunStatusWaitingApproval {
			_ = s.store.UpdateRunStatus(ctx, run.ID, run.SessionID, model.AIRunStatusCancelled, "已由用户手动停止", run.StepCount, run.WriteCount)
			if ev, err := s.store.AppendRunEvent(ctx, run.ID, s.nextEventSeq(ctx, run.ID, seq), "run_cancelled", map[string]any{"run_id": run.ID}); err == nil {
				s.broadcast(run.ID, ev)
			}
		}
		return struct{}{}, nil
	})
	return err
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

type aiRunLaunch struct {
	user          model.UserContext
	sess          model.AISession
	run           model.AIRun
	modelCfg      model.AIModelConfig
	policyCfg     model.AIPolicyConfig
	prompt        string
	ctxClusterID  string
	ctxNamespace  string
	approved      *model.AIApproval
	initialSteps  int
	initialWrites int
}

func (s *AIService) loadRunContext(ctx context.Context, sessionID, userID, noModelMsg string) (model.AISession, model.AIPolicyConfig, model.AIModelConfig, error) {
	sess, err := s.store.GetSession(ctx, sessionID, userID)
	if err != nil {
		return model.AISession{}, model.AIPolicyConfig{}, model.AIModelConfig{}, mapAIErr(err, "会话不存在", "")
	}
	policyCfg, err := s.store.GetPolicyConfig(ctx)
	if err != nil {
		return model.AISession{}, model.AIPolicyConfig{}, model.AIModelConfig{}, err
	}
	modelCfg, err := s.store.GetActiveModelConfig(ctx, sess.ModelConfigID)
	if err != nil {
		return model.AISession{}, model.AIPolicyConfig{}, model.AIModelConfig{}, response.BadRequest(noModelMsg, err)
	}
	return sess, policyCfg, modelCfg, nil
}

func (s *AIService) launchReservedRun(ctx context.Context, mode string, launch aiRunLaunch, beforeLaunch func(model.AIRun)) (model.AIRun, error) {
	run, err := s.store.CreateRun(ctx, launch.sess.ID, launch.user.UserID, mode)
	if err != nil {
		return model.AIRun{}, mapAIErr(err, "会话不存在", errMsgSessionBusy)
	}
	if beforeLaunch != nil {
		beforeLaunch(run)
	}
	launch.run = run
	bgCtx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	seq := &atomic.Int64{}
	sessionKey := strings.ToLower(strings.TrimSpace(launch.sess.ID))
	s.mu.Lock()
	if s.runSessions == nil {
		s.runSessions = make(map[string]string)
	}
	s.cancels[run.ID], s.seqs[run.ID], s.runSessions[run.ID] = cancel, seq, sessionKey
	s.mu.Unlock()
	go func() {
		defer func() {
			cancel()
			s.mu.Lock()
			delete(s.cancels, run.ID)
			delete(s.seqs, run.ID)
			delete(s.runSessions, run.ID)
			delete(s.activeSessions, sessionKey)
			s.mu.Unlock()
		}()
		s.executeRun(bgCtx, seq, launch)
	}()
	return run, nil
}

func (s *AIService) withReservedSession(sessionID string, fn func() (model.AIRun, error)) (model.AIRun, error) {
	if !s.reserveSession(sessionID) {
		return model.AIRun{}, aiConflictErr(errMsgSessionBusy)
	}
	run, err := fn()
	if err != nil {
		s.releaseSession(sessionID)
		return model.AIRun{}, err
	}
	return run, nil
}

// StartRun 写入用户消息并以独立后台 Context 启动 ADK-Go 异步执行。
func (s *AIService) StartRun(ctx context.Context, sessionID string, in model.AIStartRunInput) (model.AIRun, error) {
	return withAIUser(ctx, func(u model.UserContext) (model.AIRun, error) {
		return s.withReservedSession(sessionID, func() (model.AIRun, error) {
			sess, policyCfg, modelCfg, err := s.loadRunContext(ctx, sessionID, u.UserID, "尚未配置可用的大模型，请联系管理员在「系统配置 -> 模型配置」中添加并启用模型")
			if err != nil {
				return model.AIRun{}, err
			}
			mode := AIEffectiveMode(firstNonEmpty(in.ExecutionMode, sess.ExecutionMode), policyCfg, "")
			if strings.TrimSpace(sess.Title) == "" && strings.TrimSpace(in.Message) != "" {
				title := truncateAITitle(in.Message, 48)
				_, _ = s.store.UpdateSession(ctx, sess.ID, u.UserID, &title, &mode, nil, nil)
			} else if mode != sess.ExecutionMode || in.ContextClusterID != "" || in.ContextNamespace != "" {
				var cPtr, nsPtr *string
				if in.ContextClusterID != "" {
					cPtr = &in.ContextClusterID
				}
				if in.ContextNamespace != "" {
					nsPtr = &in.ContextNamespace
				}
				_, _ = s.store.UpdateSession(ctx, sess.ID, u.UserID, nil, &mode, cPtr, nsPtr)
			}
			return s.launchReservedRun(ctx, mode, aiRunLaunch{
				user: u, sess: sess, modelCfg: modelCfg, policyCfg: policyCfg,
				prompt: in.Message, ctxClusterID: in.ContextClusterID, ctxNamespace: in.ContextNamespace,
			}, func(run model.AIRun) {
				if strings.TrimSpace(in.Message) != "" {
					_, _ = s.store.AppendMessage(ctx, model.AIMessage{SessionID: sess.ID, RunID: run.ID, Role: "user", Content: in.Message})
				}
			})
		})
	})
}

// DecideApproval 处理用户在对话内联审批卡片上的「批准 / 驳回」决策，并自动恢复后台执行。
func (s *AIService) DecideApproval(ctx context.Context, approvalID string, in model.AIDecideApprovalInput) (model.AIDecideApprovalResult, error) {
	return withAIUser(ctx, func(u model.UserContext) (model.AIDecideApprovalResult, error) {
		reason := strings.TrimSpace(in.Reason)
		approval, err := s.store.GetApproval(ctx, approvalID, u.UserID)
		if err != nil {
			return model.AIDecideApprovalResult{}, mapAIErr(err, "审批单不存在", "")
		}
		if approval.Status != model.AIApprovalPending {
			return model.AIDecideApprovalResult{}, aiConflictErr(errMsgApprovalResolved)
		}
		if approval.ExpiresAt != nil && time.Now().After(*approval.ExpiresAt) {
			_ = s.store.MarkApprovalStatus(ctx, approval.ID, model.AIApprovalExpired, "审批已超时")
			return model.AIDecideApprovalResult{}, aiConflictErr(errMsgApprovalResolved)
		}
		sess, policyCfg, modelCfg, err := s.loadRunContext(ctx, approval.SessionID, u.UserID, "尚未配置可用的大模型")
		if err != nil {
			return model.AIDecideApprovalResult{}, err
		}
		if in.Decision == "reject" {
			updated, err := s.store.DecideApproval(ctx, approval.ID, u.UserID, model.AIApprovalRejected, reason)
			if err != nil {
				return model.AIDecideApprovalResult{}, mapAIErr(err, "", errMsgApprovalResolved)
			}
			resJSON, _ := json.Marshal(map[string]any{"tool": approval.ToolName, "status": "rejected", "reason": reason})
			_, _ = s.store.AppendMessage(ctx, model.AIMessage{
				SessionID: sess.ID, RunID: approval.RunID, Role: "tool",
				Content: fmt.Sprintf("用户已驳回操作 %s（原因：%s）", approval.ToolName, reason), ToolResult: resJSON,
			})
			_ = s.store.UpdateRunStatus(ctx, approval.RunID, sess.ID, model.AIRunStatusCompleted, "", 0, 0)
			return model.AIDecideApprovalResult{Approval: updated}, nil
		}
		effectiveMode := AIEffectiveMode(sess.ExecutionMode, policyCfg, "")
		if effectiveMode == model.AIModeReadOnly {
			return model.AIDecideApprovalResult{}, response.BadRequest("当前策略为只读模式（read_only），禁止执行已审批的写操作", nil)
		}
		var updated model.AIApproval
		resumeRun, err := s.withReservedSession(sess.ID, func() (model.AIRun, error) {
			var decErr error
			updated, decErr = s.store.DecideApproval(ctx, approval.ID, u.UserID, model.AIApprovalApproved, reason)
			if decErr != nil {
				return model.AIRun{}, mapAIErr(decErr, "", errMsgApprovalResolved)
			}
			prevRun, _ := s.store.GetRun(ctx, approval.RunID, u.UserID)
			return s.launchReservedRun(ctx, effectiveMode, aiRunLaunch{
				user: u, sess: sess, modelCfg: modelCfg, policyCfg: policyCfg,
				ctxClusterID: sess.ContextClusterID, ctxNamespace: sess.ContextNamespace,
				approved: &updated, initialSteps: prevRun.StepCount, initialWrites: prevRun.WriteCount,
			}, nil)
		})
		if err != nil {
			return model.AIDecideApprovalResult{}, err
		}
		return model.AIDecideApprovalResult{Approval: updated, ResumeRun: &resumeRun}, nil
	})
}

func withAIToolContext(ctx context.Context, user model.UserContext, baseMeta model.AIContext, toolName string) context.Context {
	baseMeta.Source, baseMeta.Tool = model.ExecutionSourceAI, toolName
	return model.WithAIContext(model.WithUser(ctx, user), baseMeta)
}

func (s *AIService) executeApprovedAction(ctx context.Context, p aiRunLaunch, emit func(string, any)) (string, bool) {
	a := p.approved
	var args map[string]any
	if err := json.Unmarshal(a.Args, &args); err != nil {
		_ = s.store.MarkApprovalStatus(context.Background(), a.ID, model.AIApprovalFailed, "审批参数解析失败")
		s.failRun(p.run, emit, "审批参数解析失败: "+err.Error(), 0, 0)
		return "", false
	}
	meta := model.AIContext{Source: model.ExecutionSourceAI, SessionID: p.sess.ID, RunID: a.RunID, ApprovalID: a.ID, Mode: p.run.ExecutionMode}
	if err := validateAIApprovedAction(ctx, s.tools, p.user, meta, a, args, p.run.ExecutionMode, p.policyCfg); err != nil {
		_ = s.store.MarkApprovalStatus(context.Background(), a.ID, model.AIApprovalFailed, err.Error())
		s.failRun(p.run, emit, err.Error(), 0, 0)
		return "", false
	}
	emit("tool_call", map[string]any{"tool_call_id": a.ToolCallID, "tool": a.ToolName, "title": a.Summary, "risk": a.RiskLevel, "args": args})
	text, isErr, execErr := s.tools.CallTool(withAIToolContext(ctx, p.user, meta, a.ToolName), a.ToolName, args)
	finalStatus, execMsg := model.AIApprovalExecuted, text
	if execErr != nil {
		finalStatus, execMsg = model.AIApprovalFailed, execErr.Error()
	} else if isErr {
		finalStatus = model.AIApprovalFailed
	}
	_ = s.store.MarkApprovalStatus(context.Background(), a.ID, finalStatus, execMsg)
	resPayload, _ := json.Marshal(map[string]any{"tool": a.ToolName, "approval_id": a.ID, "ok": finalStatus == model.AIApprovalExecuted, "output": execMsg})
	_, _ = s.store.AppendMessage(context.Background(), model.AIMessage{
		SessionID: p.sess.ID, RunID: a.RunID, Role: "tool", Content: fmt.Sprintf("已批准并执行 %s：%s", a.ToolName, execMsg), ToolResult: resPayload,
	})
	emit("tool_result", map[string]any{"tool_call_id": a.ToolCallID, "tool": a.ToolName, "ok": finalStatus == model.AIApprovalExecuted, "summary": truncateAITitle(execMsg, 180)})
	if ctx.Err() != nil {
		_ = s.store.UpdateRunStatus(context.Background(), p.run.ID, p.sess.ID, model.AIRunStatusCancelled, "", 0, 0)
		emit("run_cancelled", map[string]any{"run_id": p.run.ID})
		return "", false
	}
	return fmt.Sprintf("操作 %s（审批单 %s）已由用户批准并执行完成，执行结果：%s。请基于该结果向用户汇报，必要时进行只读验证。", a.ToolName, a.ID, execMsg), true
}

func (s *AIService) executeRun(ctx context.Context, seq *atomic.Int64, p aiRunLaunch) {
	if seq == nil {
		seq = &atomic.Int64{}
	}
	emit := func(eventType string, payload any) {
		if ev, err := s.store.AppendRunEvent(context.Background(), p.run.ID, int(seq.Add(1)), eventType, payload); err != nil {
			slog.Warn("append ai run event failed", "run_id", p.run.ID, "err", err)
		} else {
			s.broadcast(p.run.ID, ev)
		}
	}
	emit("run_started", map[string]any{"run_id": p.run.ID, "session_id": p.sess.ID, "mode": p.run.ExecutionMode})
	if s.tools == nil {
		s.failRun(p.run, emit, "平台 MCP 工具执行器尚未初始化", 0, 0)
		return
	}
	if p.approved != nil {
		nextPrompt, ok := s.executeApprovedAction(ctx, p, emit)
		if !ok {
			return
		}
		p.prompt = nextPrompt
	}
	apiKeyBytes, err := s.cipher.Decrypt(p.modelCfg.APIKeyEncrypted)
	if err != nil {
		s.failRun(p.run, emit, "解密模型 API Key 失败: "+err.Error(), 0, 0)
		return
	}
	baseMeta := model.AIContext{Source: model.ExecutionSourceAI, SessionID: p.sess.ID, RunID: p.run.ID, Mode: p.run.ExecutionMode}
	descriptors, err := s.tools.ListTools(withAIToolContext(ctx, p.user, baseMeta, ""))
	if err != nil {
		s.failRun(p.run, emit, "获取平台 MCP 工具失败: "+err.Error(), 0, 0)
		return
	}
	descByName := make(map[string]model.MCPToolDescriptor, len(descriptors))
	for _, d := range descriptors {
		descByName[d.Name] = d
	}

	type aiToolTrace struct {
		ID         string `json:"id"`
		Tool       string `json:"tool"`
		Title      string `json:"title,omitempty"`
		Risk       string `json:"risk,omitempty"`
		Status     string `json:"status"`
		Summary    string `json:"summary,omitempty"`
		TextBefore string `json:"text_before,omitempty"`
	}
	var (
		stateMu           sync.Mutex
		stepCount         = p.initialSteps
		writeCount        = p.initialWrites
		pendingApproval   *model.AIApproval
		traces            []aiToolTrace
		turnTextBuf       strings.Builder
		pendingBatchNotes []string
		attachedAnyNote   bool
	)
	queueTurnNote := func() {
		stateMu.Lock()
		if note := strings.TrimSpace(collapseAIBlankLines(turnTextBuf.String())); note != "" {
			pendingBatchNotes = append(pendingBatchNotes, note)
		}
		turnTextBuf.Reset()
		stateMu.Unlock()
	}
	recordTrace := func(id, toolName, title, risk, summary string, ok bool) {
		status := "done"
		if !ok {
			status = "error"
		}
		stateMu.Lock()
		var textBefore string
		if len(pendingBatchNotes) > 0 {
			textBefore = strings.Join(pendingBatchNotes, "\n\n")
			pendingBatchNotes = nil
			attachedAnyNote = true
		}
		traces = append(traces, aiToolTrace{
			ID: id, Tool: toolName, Title: title, Risk: risk, Status: status,
			Summary: truncateAITitle(summary, 180), TextBefore: textBefore,
		})
		stateMu.Unlock()
	}
	if p.approved != nil {
		writeCount++
	}
	snapshotState := func() (int, int, *model.AIApproval) {
		stateMu.Lock()
		defer stateMu.Unlock()
		return stepCount, writeCount, pendingApproval
	}

	beforeTool := func(_ agent.Context, t tool.Tool, args map[string]any) (map[string]any, error) {
		stateMu.Lock()
		stepCount++
		curStep, curWrites := stepCount, writeCount
		stateMu.Unlock()
		if p.policyCfg.MaxStepsPerRun > 0 && curStep > p.policyCfg.MaxStepsPerRun {
			return map[string]any{"error": fmt.Sprintf("已达到策略配置的最大步骤数（%d 步）", p.policyCfg.MaxStepsPerRun)}, nil
		}
		desc := descByName[t.Name()]
		risk := firstNonEmpty(desc.RiskLevel(), model.AIRiskWrite)
		clusterID, _ := args["cluster_id"].(string)
		namespace, _ := args["namespace"].(string)
		clusterEnv := ""
		if risk != model.AIRiskRead && clusterID != "" {
			clusterEnv = resolveAIClusterEnv(ctx, s.tools, p.user, baseMeta, clusterID)
		}
		decision, reason := AIEvaluatePolicy(AIPolicyEvalInput{
			SessionMode: p.run.ExecutionMode, ClusterEnv: clusterEnv, Policy: p.policyCfg, RiskLevel: risk, CurrentWriteUsed: curWrites,
		})
		toolCallID := uuid.NewString()
		emit("tool_call", map[string]any{"tool_call_id": toolCallID, "tool": t.Name(), "title": desc.Annotations.Title, "risk": risk, "args": args})

		switch decision {
		case AIPolicyDenyReadOnly, AIPolicyDenyLimit:
			queueTurnNote()
			recordTrace(toolCallID, t.Name(), desc.Annotations.Title, risk, reason, false)
			emit("tool_result", map[string]any{"tool_call_id": toolCallID, "tool": t.Name(), "ok": false, "summary": reason})
			return map[string]any{"blocked": true, "reason": reason}, nil
		case AIPolicyRequireApproval:
			dryRunPreview := ""
			if t.Name() == "apply_cluster_yaml" {
				if preview, isErr, dErr := s.tools.CallTool(withAIToolContext(ctx, p.user, baseMeta, "dry_run_apply_yaml"), "dry_run_apply_yaml", args); dErr == nil && !isErr {
					dryRunPreview = preview
				}
			}
			argsRaw, _ := json.Marshal(args)
			var expiresAt *time.Time
			if p.policyCfg.ApprovalTTLSeconds > 0 {
				exp := time.Now().Add(time.Duration(p.policyCfg.ApprovalTTLSeconds) * time.Second)
				expiresAt = &exp
			}
			appr, aErr := s.store.CreateApproval(context.Background(), model.AIApproval{
				SessionID: p.sess.ID, RunID: p.run.ID, UserID: p.user.UserID, ToolCallID: toolCallID, ToolName: t.Name(),
				RiskLevel: risk, ClusterID: clusterID, Namespace: namespace, Summary: buildAIApprovalSummary(desc.Annotations.Title, t.Name(), args),
				Args: argsRaw, ArgsHash: AIHashArgs(args), DryRunPreview: dryRunPreview, ExpiresAt: expiresAt,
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
				if p.policyCfg.MaxWritesPerRun > 0 && writeCount >= p.policyCfg.MaxWritesPerRun {
					stateMu.Unlock()
					limitReason := fmt.Sprintf("已达到单次任务最大写操作熔断上限（%d 次）", p.policyCfg.MaxWritesPerRun)
					queueTurnNote()
					recordTrace(toolCallID, t.Name(), desc.Annotations.Title, risk, limitReason, false)
					emit("tool_result", map[string]any{"tool_call_id": toolCallID, "tool": t.Name(), "ok": false, "summary": limitReason})
					return map[string]any{"blocked": true, "reason": limitReason}, nil
				}
				writeCount++
				stateMu.Unlock()
			}
			queueTurnNote()
			return nil, nil
		}
	}

	afterTool := func(_ agent.Context, t tool.Tool, _, result map[string]any, toolErr error) (map[string]any, error) {
		if errors.Is(toolErr, errAIWaitingApproval) {
			return nil, toolErr
		}
		ok, summary := toolErr == nil, "执行完成"
		if toolErr != nil {
			summary = toolErr.Error()
		} else if errMsg, _ := result["error"].(string); errMsg != "" {
			ok, summary = false, errMsg
		} else if blocked, _ := result["blocked"].(bool); blocked {
			ok = false
			summary, _ = result["reason"].(string)
		}
		desc := descByName[t.Name()]
		recordTrace(uuid.NewString(), t.Name(), desc.Annotations.Title, firstNonEmpty(desc.RiskLevel(), model.AIRiskWrite), summary, ok)
		emit("tool_result", map[string]any{"tool": t.Name(), "ok": ok, "summary": truncateAITitle(summary, 180)})
		return result, toolErr
	}

	instruction := aiSystemInstruction
	if p.ctxClusterID != "" || p.ctxNamespace != "" {
		instruction += fmt.Sprintf("\n\n当前用户界面上下文：cluster_id=%s, namespace=%s（如用户未另行指定，优先基于此上下文查询）。", p.ctxClusterID, p.ctxNamespace)
	}
	instruction += fmt.Sprintf("\n当前执行模式：%s。", p.run.ExecutionMode)

	rootAgent, err := llmagent.New(llmagent.Config{
		Name: "aerokube_ops_agent", Description: "AeroKube Kubernetes autonomous operations agent",
		Model: llm.NewOpenAIModel(llm.OpenAIConfig{
			BaseURL: p.modelCfg.BaseURL, APIKey: string(apiKeyBytes), ModelName: p.modelCfg.ModelName,
			Temperature: p.modelCfg.Temperature, ContextWindow: p.modelCfg.ContextWindow, MaxOutputTokens: p.modelCfg.MaxOutputTokens,
		}),
		Instruction: instruction,
		Tools: mapSlice(descriptors, func(d model.MCPToolDescriptor) tool.Tool {
			return &inProcessMCPTool{descriptor: d, executor: s.tools, user: p.user, meta: baseMeta}
		}),
		BeforeToolCallbacks: []llmagent.BeforeToolCallback{beforeTool}, AfterToolCallbacks: []llmagent.AfterToolCallback{afterTool},
	})
	if err != nil {
		steps, writes, _ := snapshotState()
		s.failRun(p.run, emit, "初始化 ADK Agent 失败: "+err.Error(), steps, writes)
		return
	}
	r, err := adkrunner.New(adkrunner.Config{AppName: "aero-kube-ai", Agent: rootAgent, SessionService: adksession.InMemoryService(), AutoCreateSession: true})
	if err != nil {
		steps, writes, _ := snapshotState()
		s.failRun(p.run, emit, "初始化 ADK Runner 失败: "+err.Error(), steps, writes)
		return
	}

	userContent := &genai.Content{Role: "user", Parts: []*genai.Part{{Text: s.buildPromptWithHistory(ctx, p.sess.ID, p.prompt, p.approved == nil)}}}
	var (
		assistantBuf strings.Builder
		sawPartial   bool
	)
	for ev, runErr := range r.Run(ctx, p.user.UserID, p.run.ID, userContent, agent.RunConfig{StreamingMode: agent.StreamingModeSSE}) {
		if runErr != nil {
			steps, writes, pending := snapshotState()
			if errors.Is(runErr, errAIWaitingApproval) || pending != nil {
				break
			}
			if errors.Is(ctx.Err(), context.Canceled) {
				_ = s.store.UpdateRunStatus(context.Background(), p.run.ID, p.sess.ID, model.AIRunStatusCancelled, "已停止", steps, writes)
				emit("run_cancelled", map[string]any{"run_id": p.run.ID})
				return
			}
			s.failRun(p.run, emit, runErr.Error(), steps, writes)
			return
		}
		if ev != nil && ev.Content != nil {
			for _, part := range ev.Content.Parts {
				if part != nil && part.Text != "" {
					if ev.Partial {
						sawPartial = true
					} else if sawPartial {
						continue
					}
					assistantBuf.WriteString(part.Text)
					stateMu.Lock()
					turnTextBuf.WriteString(part.Text)
					stateMu.Unlock()
					emit("text_delta", map[string]any{"delta": part.Text})
				}
			}
			if !ev.Partial && ev.TurnComplete {
				sawPartial = false
			}
		}
	}

	stateMu.Lock()
	var toolCallsRaw json.RawMessage
	if len(traces) > 0 {
		toolCallsRaw, _ = json.Marshal(traces)
	}
	finalContent := strings.TrimSpace(collapseAIBlankLines(assistantBuf.String()))
	if attachedAnyNote {
		// 过程旁白已附着到对应工具批次，正文中仅保留最终总结并兜底未消费的旁白避免内容丢失。
		var parts []string
		if len(pendingBatchNotes) > 0 {
			parts = append(parts, pendingBatchNotes...)
		}
		if tail := strings.TrimSpace(collapseAIBlankLines(turnTextBuf.String())); tail != "" {
			parts = append(parts, tail)
		}
		finalContent = strings.Join(parts, "\n\n")
	}
	stateMu.Unlock()
	if finalContent != "" || len(toolCallsRaw) > 0 {
		_, _ = s.store.AppendMessage(context.Background(), model.AIMessage{SessionID: p.sess.ID, RunID: p.run.ID, Role: "assistant", Content: finalContent, ToolCalls: toolCallsRaw})
	}
	steps, writes, pending := snapshotState()
	if pending != nil {
		_ = s.store.UpdateRunStatus(context.Background(), p.run.ID, p.sess.ID, model.AIRunStatusWaitingApproval, "", steps, writes)
		return
	}
	_ = s.store.UpdateRunStatus(context.Background(), p.run.ID, p.sess.ID, model.AIRunStatusCompleted, "", steps, writes)
	emit("run_completed", map[string]any{"run_id": p.run.ID, "step_count": steps, "write_count": writes})
}

type inProcessMCPTool struct {
	descriptor model.MCPToolDescriptor
	executor   AIToolExecutor
	user       model.UserContext
	meta       model.AIContext
}

func (t *inProcessMCPTool) Name() string        { return t.descriptor.Name }
func (t *inProcessMCPTool) Description() string { return t.descriptor.Description }
func (t *inProcessMCPTool) IsLongRunning() bool { return false }

func (t *inProcessMCPTool) Declaration() *genai.FunctionDeclaration {
	schema := t.descriptor.InputSchema
	if schema == nil {
		schema = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	return &genai.FunctionDeclaration{Name: t.descriptor.Name, Description: t.descriptor.Description, ParametersJsonSchema: schema}
}

func (t *inProcessMCPTool) ProcessRequest(_ agent.Context, req *adkmodel.LLMRequest) error {
	return toolutils.PackTool(req, t)
}

func (t *inProcessMCPTool) Run(ctx agent.Context, args any) (map[string]any, error) {
	argMap, _ := args.(map[string]any)
	if argMap == nil {
		argMap = map[string]any{}
	}
	text, isErr, err := t.executor.CallTool(withAIToolContext(ctx, t.user, t.meta, t.descriptor.Name), t.descriptor.Name, argMap)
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
	rawCluster, isErr, err := caller.CallTool(withAIToolContext(ctx, user, meta, "get_cluster"), "get_cluster", map[string]any{"cluster_id": clusterID})
	if err != nil || isErr {
		return "prod"
	}
	var cInfo struct {
		Environment string `json:"environment"`
	}
	if json.Unmarshal([]byte(rawCluster), &cInfo) != nil || strings.TrimSpace(cInfo.Environment) == "" {
		return "prod"
	}
	return strings.TrimSpace(cInfo.Environment)
}

func validateAIApprovedAction(ctx context.Context, caller aiToolCaller, user model.UserContext, meta model.AIContext, approved *model.AIApproval, args map[string]any, sessionMode string, policyCfg model.AIPolicyConfig) error {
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
		if last := history[len(history)-1]; last.Role == "user" && last.Content == latestPrompt {
			history = history[:len(history)-1]
		}
	}
	if len(history) == 0 {
		return latestPrompt
	}
	if len(history) > 16 {
		history = history[len(history)-16:]
	}
	var sb strings.Builder
	sb.WriteString("【历史对话上下文】\n")
	for _, msg := range history {
		if strings.TrimSpace(msg.Content) != "" {
			fmt.Fprintf(&sb, "- %s: %s\n", msg.Role, truncateAITitle(msg.Content, 1200))
		}
	}
	sb.WriteString("\n【当前用户指令】\n")
	sb.WriteString(latestPrompt)
	return sb.String()
}

func buildAIApprovalSummary(title, toolName string, args map[string]any) string {
	parts := []string{firstNonEmpty(title, toolName)}
	if ns, _ := args["namespace"].(string); ns != "" {
		parts = append(parts, "ns="+ns)
	}
	for _, kv := range [][2]string{{"name", "name"}, {"pod_name", "pod"}, {"node_name", "node"}} {
		if v, _ := args[kv[0]].(string); v != "" {
			parts = append(parts, kv[1]+"="+v)
			break
		}
	}
	if replicas, ok := args["replicas"]; ok {
		parts = append(parts, fmt.Sprintf("replicas=%v", replicas))
	}
	if cmd, _ := args["command"].(string); strings.TrimSpace(cmd) != "" {
		parts = append(parts, "cmd="+truncateAITitle(cmd, 80))
	}
	return strings.Join(parts, " · ")
}

func truncateRunes(s string, maxRunes int) string {
	if runes := []rune(s); len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "..."
	}
	return s
}

func truncateAITitle(s string, maxRunes int) string {
	return truncateRunes(strings.TrimSpace(strings.ReplaceAll(s, "\n", " ")), maxRunes)
}

func sanitizeAIErrorMessage(msg string, maxRunes int) string {
	return truncateRunes(strings.Join(strings.Fields(strings.TrimSpace(msg)), " "), maxRunes)
}

func collapseAIBlankLines(s string) string {
	return aiMultiBlankLineRE.ReplaceAllString(strings.ReplaceAll(s, "\r\n", "\n"), "\n\n")
}
