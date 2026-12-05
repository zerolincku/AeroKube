// Package runner 负责驱动裁剪版 Google ADK-Go 后台异步执行、SSE 事件持久化/广播以及人工审批暂停与恢复。
package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aero-kube/ai-agent/internal/auth"
	"aero-kube/ai-agent/internal/crypto"
	"aero-kube/ai-agent/internal/llm"
	"aero-kube/ai-agent/internal/mcpclient"
	"aero-kube/ai-agent/internal/policy"
	"aero-kube/ai-agent/internal/store"

	"github.com/google/uuid"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	adkrunner "google.golang.org/adk/v2/runner"
	adksession "google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/genai"
)

const systemInstruction = `你是 AeroKube 云原生多集群 Kubernetes 自主运维助手。
你通过平台统一 MCP 工具执行所有查询与受控运维操作，权限与当前登录用户完全一致。

工作准则：
1. 排障时遵循严谨顺序：先定位集群/命名空间 -> 查看工作负载/Pod 状态与拓扑 -> 查看 Events 与 Pod Logs/Metrics -> 综合定位根因。
2. 严禁编造不存在的集群、命名空间或 Pod 名称；不确定时必须先调用只读工具核实。
3. 涉及修改集群状态（扩缩容、重启、回滚、删除、Apply YAML、节点封锁/驱逐）前，先清晰说明影响范围与原因；若处于审核模式，工具会自动暂停等待用户在对话中批准。
4. 应用 YAML 前建议先调用 dry_run_apply_yaml 预检。
5. 回答使用清晰简洁的中文（或跟随用户语言）Markdown 输出，善用表格与代码块。`

var errWaitingApproval = errors.New("ai: waiting for human approval")

type mcpToolCaller interface {
	CallTool(ctx context.Context, meta mcpclient.CallMetadata, toolName string, args map[string]any) (string, bool, error)
}

// Manager 管理所有后台异步 Run 的生命周期、事件广播与审批恢复。
type Manager struct {
	store     *store.Store
	cipher    *crypto.Cipher
	mcpClient *mcpclient.Client

	mu             sync.RWMutex
	cancels        map[string]context.CancelFunc
	seqs           map[string]*atomic.Int64
	subs           map[string]map[chan store.RunEvent]struct{}
	activeSessions map[string]struct{}
}

func NewManager(st *store.Store, cipher *crypto.Cipher, mcp *mcpclient.Client) *Manager {
	return &Manager{
		store:          st,
		cipher:         cipher,
		mcpClient:      mcp,
		cancels:        make(map[string]context.CancelFunc),
		seqs:           make(map[string]*atomic.Int64),
		subs:           make(map[string]map[chan store.RunEvent]struct{}),
		activeSessions: make(map[string]struct{}),
	}
}

func (m *Manager) reserveSession(sessionID string) bool {
	if sessionID == "" {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activeSessions == nil {
		m.activeSessions = make(map[string]struct{})
	}
	if _, exists := m.activeSessions[sessionID]; exists {
		return false
	}
	m.activeSessions[sessionID] = struct{}{}
	return true
}

func (m *Manager) releaseSession(sessionID string) {
	if sessionID == "" {
		return
	}
	m.mu.Lock()
	delete(m.activeSessions, sessionID)
	m.mu.Unlock()
}

// Subscribe 订阅指定 Run 的实时事件通道。
func (m *Manager) Subscribe(runID string) (<-chan store.RunEvent, func()) {
	ch := make(chan store.RunEvent, 64)
	m.mu.Lock()
	if m.subs[runID] == nil {
		m.subs[runID] = make(map[chan store.RunEvent]struct{})
	}
	m.subs[runID][ch] = struct{}{}
	m.mu.Unlock()

	unsub := func() {
		m.mu.Lock()
		if set, ok := m.subs[runID]; ok {
			delete(set, ch)
			if len(set) == 0 {
				delete(m.subs, runID)
			}
		}
		m.mu.Unlock()
	}
	return ch, unsub
}

func (m *Manager) broadcast(runID string, ev store.RunEvent) {
	m.mu.RLock()
	set := m.subs[runID]
	for ch := range set {
		select {
		case ch <- ev:
		default:
		}
	}
	m.mu.RUnlock()
}

// Cancel 显式中止正在后台执行的 Run。
func (m *Manager) Cancel(ctx context.Context, runID, userID string) error {
	run, err := m.store.GetRun(ctx, runID, userID)
	if err != nil {
		return err
	}
	m.mu.RLock()
	cancel := m.cancels[runID]
	seq := m.seqs[runID]
	m.mu.RUnlock()
	if cancel != nil {
		cancel()
	}
	if run.Status == store.RunStatusRunning || run.Status == store.RunStatusWaitingApproval {
		_ = m.store.UpdateRunStatus(ctx, run.ID, run.SessionID, store.RunStatusCancelled, "已由用户手动停止", run.StepCount, run.WriteCount)
		nextSeq := m.nextEventSeq(ctx, run.ID, seq)
		ev, err := m.store.AppendRunEvent(ctx, run.ID, nextSeq, "run_cancelled", map[string]any{"run_id": run.ID})
		if err == nil {
			m.broadcast(run.ID, ev)
		}
	}
	return nil
}

func (m *Manager) nextEventSeq(ctx context.Context, runID string, seq *atomic.Int64) int {
	if seq != nil {
		return int(seq.Add(1))
	}
	if m.store != nil {
		if events, err := m.store.ListRunEventsAfter(ctx, runID, 0); err == nil && len(events) > 0 {
			return events[len(events)-1].Seq + 1
		}
	}
	return 1
}

// StartRun 写入用户消息并以独立后台 Context 启动 ADK-Go 异步执行。
func (m *Manager) StartRun(ctx context.Context, id auth.Identity, sessionID, userMessage, overrideMode, contextClusterID, contextNamespace string) (store.Run, error) {
	if !m.reserveSession(sessionID) {
		return store.Run{}, store.ErrConflict
	}
	launched := false
	defer func() {
		if !launched {
			m.releaseSession(sessionID)
		}
	}()

	sess, err := m.store.GetSession(ctx, sessionID, id.User.ID)
	if err != nil {
		return store.Run{}, err
	}
	policyCfg, err := m.store.GetPolicyConfig(ctx)
	if err != nil {
		return store.Run{}, err
	}
	modelCfg, err := m.store.GetActiveModelConfig(ctx, sess.ModelConfigID)
	if err != nil {
		return store.Run{}, errors.New("尚未配置可用的大模型，请联系管理员在「系统配置 -> 模型配置」中添加并启用模型")
	}

	mode := sess.ExecutionMode
	if strings.TrimSpace(overrideMode) != "" {
		mode = strings.TrimSpace(overrideMode)
	}
	mode = policy.EffectiveMode(mode, policyCfg, "")

	if strings.TrimSpace(sess.Title) == "" && strings.TrimSpace(userMessage) != "" {
		title := truncateTitle(userMessage, 48)
		_, _ = m.store.UpdateSession(ctx, sess.ID, id.User.ID, &title, &mode, nil, nil)
	} else if mode != sess.ExecutionMode || contextClusterID != "" || contextNamespace != "" {
		var cPtr, nsPtr *string
		if contextClusterID != "" {
			cPtr = &contextClusterID
		}
		if contextNamespace != "" {
			nsPtr = &contextNamespace
		}
		_, _ = m.store.UpdateSession(ctx, sess.ID, id.User.ID, nil, &mode, cPtr, nsPtr)
	}

	run, err := m.store.CreateRun(ctx, sess.ID, id.User.ID, mode)
	if err != nil {
		return store.Run{}, err
	}

	if strings.TrimSpace(userMessage) != "" {
		_, _ = m.store.AppendMessage(ctx, store.Message{
			SessionID: sess.ID,
			RunID:     run.ID,
			Role:      "user",
			Content:   userMessage,
		})
	}

	m.launchBackgroundRun(id, sess, run, modelCfg, policyCfg, userMessage, contextClusterID, contextNamespace, nil, 0, 0)
	launched = true
	return run, nil
}

// DecideApproval 处理用户在对话内联审批卡片上的「批准 / 驳回」决策，并自动恢复后台执行。
func (m *Manager) DecideApproval(ctx context.Context, id auth.Identity, approvalID, decision, reason string) (store.Approval, *store.Run, error) {
	approval, err := m.store.GetApproval(ctx, approvalID, id.User.ID)
	if err != nil {
		return store.Approval{}, nil, err
	}
	if approval.Status != store.ApprovalPending {
		return store.Approval{}, nil, store.ErrConflict
	}
	if approval.ExpiresAt != nil && time.Now().After(*approval.ExpiresAt) {
		_ = m.store.MarkApprovalStatus(ctx, approval.ID, store.ApprovalExpired, "审批已超时")
		return store.Approval{}, nil, store.ErrConflict
	}

	sess, err := m.store.GetSession(ctx, approval.SessionID, id.User.ID)
	if err != nil {
		return store.Approval{}, nil, err
	}
	policyCfg, err := m.store.GetPolicyConfig(ctx)
	if err != nil {
		return store.Approval{}, nil, err
	}
	modelCfg, err := m.store.GetActiveModelConfig(ctx, sess.ModelConfigID)
	if err != nil {
		return store.Approval{}, nil, errors.New("尚未配置可用的大模型")
	}

	if decision == "reject" {
		updated, err := m.store.DecideApproval(ctx, approval.ID, id.User.ID, store.ApprovalRejected, reason)
		if err != nil {
			return store.Approval{}, nil, err
		}
		resultJSON, _ := json.Marshal(map[string]any{
			"tool":   approval.ToolName,
			"status": "rejected",
			"reason": reason,
		})
		_, _ = m.store.AppendMessage(ctx, store.Message{
			SessionID:  sess.ID,
			RunID:      approval.RunID,
			Role:       "tool",
			Content:    fmt.Sprintf("用户已驳回操作 %s（原因：%s）", approval.ToolName, reason),
			ToolResult: resultJSON,
		})
		_ = m.store.UpdateRunStatus(ctx, approval.RunID, sess.ID, store.RunStatusCompleted, "", 0, 0)
		return updated, nil, nil
	}

	effectiveMode := policy.EffectiveMode(sess.ExecutionMode, policyCfg, "")
	if effectiveMode == store.ModeReadOnly {
		return store.Approval{}, nil, errors.New("当前策略为只读模式（read_only），禁止执行已审批的写操作")
	}

	// approve: 先立即标记为已批准并创建后台续跑 Run，避免长耗时 SSH/K8s 工具阻塞 HTTP 请求触发前端超时
	updated, err := m.store.DecideApproval(ctx, approval.ID, id.User.ID, store.ApprovalApproved, reason)
	if err != nil {
		return store.Approval{}, nil, err
	}

	prevRun, _ := m.store.GetRun(ctx, approval.RunID, id.User.ID)

	if !m.reserveSession(sess.ID) {
		return updated, nil, store.ErrConflict
	}
	launched := false
	defer func() {
		if !launched {
			m.releaseSession(sess.ID)
		}
	}()

	resumeRun, err := m.store.CreateRun(ctx, sess.ID, id.User.ID, effectiveMode)
	if err != nil {
		return updated, nil, err
	}
	m.launchBackgroundRun(id, sess, resumeRun, modelCfg, policyCfg, "", sess.ContextClusterID, sess.ContextNamespace, &updated, prevRun.StepCount, prevRun.WriteCount)
	launched = true
	return updated, &resumeRun, nil
}

func (m *Manager) launchBackgroundRun(
	id auth.Identity,
	sess store.Session,
	run store.Run,
	modelCfg store.ModelConfig,
	policyCfg store.PolicyConfig,
	prompt string,
	ctxClusterID, ctxNamespace string,
	approvedAction *store.Approval,
	initialSteps, initialWrites int,
) {
	bgCtx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	seq := &atomic.Int64{}
	m.mu.Lock()
	m.cancels[run.ID] = cancel
	m.seqs[run.ID] = seq
	m.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			m.mu.Lock()
			delete(m.cancels, run.ID)
			delete(m.seqs, run.ID)
			delete(m.activeSessions, sess.ID)
			m.mu.Unlock()
		}()
		m.executeRun(bgCtx, seq, id, sess, run, modelCfg, policyCfg, prompt, ctxClusterID, ctxNamespace, approvedAction, initialSteps, initialWrites)
	}()
}

func (m *Manager) executeRun(
	ctx context.Context,
	seq *atomic.Int64,
	id auth.Identity,
	sess store.Session,
	run store.Run,
	modelCfg store.ModelConfig,
	policyCfg store.PolicyConfig,
	prompt string,
	ctxClusterID, ctxNamespace string,
	approvedAction *store.Approval,
	initialSteps, initialWrites int,
) {
	if seq == nil {
		seq = &atomic.Int64{}
	}
	emit := func(eventType string, payload any) {
		n := int(seq.Add(1))
		ev, err := m.store.AppendRunEvent(context.Background(), run.ID, n, eventType, payload)
		if err != nil {
			slog.Warn("append ai run event failed", "run_id", run.ID, "err", err)
			return
		}
		m.broadcast(run.ID, ev)
	}

	emit("run_started", map[string]any{
		"run_id":     run.ID,
		"session_id": sess.ID,
		"mode":       run.ExecutionMode,
	})

	// 若本次 Run 由人工审批触发，先在后台异步执行已批准的平台工具，再把结果交给 AI 继续总结/验证
	if approvedAction != nil {
		var args map[string]any
		if err := json.Unmarshal(approvedAction.Args, &args); err != nil {
			_ = m.store.MarkApprovalStatus(context.Background(), approvedAction.ID, store.ApprovalFailed, "审批参数解析失败")
			m.failRun(run, emit, "审批参数解析失败: "+err.Error(), 0, 0)
			return
		}

		meta := mcpclient.CallMetadata{
			BearerToken: id.BearerToken,
			SessionID:   sess.ID,
			RunID:       approvedAction.RunID,
			ApprovalID:  approvedAction.ID,
			Mode:        run.ExecutionMode,
		}
		if err := validateApprovedAction(ctx, m.mcpClient, meta, approvedAction, args, run.ExecutionMode, policyCfg); err != nil {
			_ = m.store.MarkApprovalStatus(context.Background(), approvedAction.ID, store.ApprovalFailed, err.Error())
			m.failRun(run, emit, err.Error(), 0, 0)
			return
		}

		emit("tool_call", map[string]any{
			"tool_call_id": approvedAction.ToolCallID,
			"tool":         approvedAction.ToolName,
			"title":        approvedAction.Summary,
			"risk":         approvedAction.RiskLevel,
			"args":         args,
		})

		text, isErr, execErr := m.mcpClient.CallTool(ctx, meta, approvedAction.ToolName, args)
		finalStatus := store.ApprovalExecuted
		execMsg := text
		if execErr != nil {
			finalStatus = store.ApprovalFailed
			execMsg = execErr.Error()
		} else if isErr {
			finalStatus = store.ApprovalFailed
		}
		_ = m.store.MarkApprovalStatus(context.Background(), approvedAction.ID, finalStatus, execMsg)

		resPayload, _ := json.Marshal(map[string]any{
			"tool":        approvedAction.ToolName,
			"approval_id": approvedAction.ID,
			"ok":          finalStatus == store.ApprovalExecuted,
			"output":      execMsg,
		})
		_, _ = m.store.AppendMessage(context.Background(), store.Message{
			SessionID:  sess.ID,
			RunID:      approvedAction.RunID,
			Role:       "tool",
			Content:    fmt.Sprintf("已批准并执行 %s：%s", approvedAction.ToolName, execMsg),
			ToolResult: resPayload,
		})

		emit("tool_result", map[string]any{
			"tool_call_id": approvedAction.ToolCallID,
			"tool":         approvedAction.ToolName,
			"ok":           finalStatus == store.ApprovalExecuted,
			"summary":      truncateTitle(execMsg, 180),
		})

		if ctx.Err() != nil {
			_ = m.store.UpdateRunStatus(context.Background(), run.ID, sess.ID, store.RunStatusCancelled, "", 0, 0)
			emit("run_cancelled", map[string]any{"run_id": run.ID})
			return
		}
		prompt = fmt.Sprintf("操作 %s（审批单 %s）已由用户批准并执行完成，执行结果：%s。请基于该结果向用户汇报，必要时进行只读验证。", approvedAction.ToolName, approvedAction.ID, execMsg)
	}

	apiKey, err := m.cipher.Decrypt(modelCfg.APIKeyEncrypted)
	if err != nil {
		m.failRun(run, emit, "解密模型 API Key 失败: "+err.Error(), 0, 0)
		return
	}

	mcpMeta := mcpclient.CallMetadata{
		BearerToken: id.BearerToken,
		SessionID:   sess.ID,
		RunID:       run.ID,
		Mode:        run.ExecutionMode,
	}

	descriptors, err := m.mcpClient.ListTools(ctx, mcpMeta)
	if err != nil {
		m.failRun(run, emit, "连接平台 MCP 获取工具失败: "+err.Error(), 0, 0)
		return
	}
	descByName := make(map[string]mcpclient.ToolDescriptor, len(descriptors))
	for _, d := range descriptors {
		descByName[d.Name] = d
	}

	adkTools := mcpclient.NewADKTools(m.mcpClient, mcpMeta, descriptors)

	var stateMu sync.Mutex
	stepCount := initialSteps
	writeCount := initialWrites
	if approvedAction != nil {
		// 审批触发执行的那一次写操作同样计入本次/继承任务的写操作熔断配额
		writeCount++
	}
	var pendingApproval *store.Approval
	snapshotState := func() (int, int, *store.Approval) {
		stateMu.Lock()
		defer stateMu.Unlock()
		return stepCount, writeCount, pendingApproval
	}

	beforeTool := func(tctx agent.Context, t tool.Tool, args map[string]any) (map[string]any, error) {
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
			risk = store.RiskWrite
		}

		clusterID, _ := args["cluster_id"].(string)
		namespace, _ := args["namespace"].(string)

		// 若目标集群属于 prod，查询集群环境以触发 prod_max_mode 保护；查询失败时 fail-closed 视为 prod
		clusterEnv := ""
		if risk != store.RiskRead && clusterID != "" {
			clusterEnv = resolveClusterEnv(ctx, m.mcpClient, mcpMeta, clusterID)
		}

		decision, reason := policy.Evaluate(policy.EvalInput{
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
		case policy.DecisionDenyReadOnly, policy.DecisionDenyLimit:
			emit("tool_result", map[string]any{
				"tool_call_id": toolCallID,
				"tool":         t.Name(),
				"ok":           false,
				"summary":      reason,
			})
			return map[string]any{"blocked": true, "reason": reason}, nil

		case policy.DecisionRequireApproval:
			dryRunPreview := ""
			if t.Name() == "apply_cluster_yaml" {
				if preview, isErr, dErr := m.mcpClient.CallTool(ctx, mcpMeta, "dry_run_apply_yaml", args); dErr == nil && !isErr {
					dryRunPreview = preview
				}
			}
			argsRaw, _ := json.Marshal(args)
			var expiresAt *time.Time
			if policyCfg.ApprovalTTLSeconds > 0 {
				t := time.Now().Add(time.Duration(policyCfg.ApprovalTTLSeconds) * time.Second)
				expiresAt = &t
			}
			appr, aErr := m.store.CreateApproval(context.Background(), store.Approval{
				SessionID:     sess.ID,
				RunID:         run.ID,
				UserID:        id.User.ID,
				ToolCallID:    toolCallID,
				ToolName:      t.Name(),
				RiskLevel:     risk,
				ClusterID:     clusterID,
				Namespace:     namespace,
				Summary:       buildApprovalSummary(desc.Annotations.Title, t.Name(), args),
				Args:          argsRaw,
				ArgsHash:      policy.HashArgs(args),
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
			return nil, errWaitingApproval

		default:
			if risk != store.RiskRead {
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

	afterTool := func(tctx agent.Context, t tool.Tool, args, result map[string]any, toolErr error) (map[string]any, error) {
		if errors.Is(toolErr, errWaitingApproval) {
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
			"summary": truncateTitle(summary, 180),
		})
		return result, toolErr
	}

	openaiLLM := llm.NewOpenAIModel(llm.OpenAIConfig{
		BaseURL:         modelCfg.BaseURL,
		APIKey:          apiKey,
		ModelName:       modelCfg.ModelName,
		Temperature:     modelCfg.Temperature,
		ContextWindow:   modelCfg.ContextWindow,
		MaxOutputTokens: modelCfg.MaxOutputTokens,
	})

	instruction := systemInstruction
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
		m.failRun(run, emit, "初始化 ADK Agent 失败: "+err.Error(), steps, writes)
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
		m.failRun(run, emit, "初始化 ADK Runner 失败: "+err.Error(), steps, writes)
		return
	}

	// 将最近历史消息拼装进当前对话上下文（保留最近 16 条）
	historyPrompt := m.buildPromptWithHistory(ctx, sess.ID, prompt, approvedAction == nil)
	userContent := &genai.Content{
		Role:  "user",
		Parts: []*genai.Part{{Text: historyPrompt}},
	}

	var assistantBuf strings.Builder
	for ev, runErr := range r.Run(ctx, id.User.ID, run.ID, userContent, agent.RunConfig{
		StreamingMode: agent.StreamingModeSSE,
	}) {
		if runErr != nil {
			steps, writes, pending := snapshotState()
			if errors.Is(runErr, errWaitingApproval) || pending != nil {
				break
			}
			if errors.Is(ctx.Err(), context.Canceled) {
				_ = m.store.UpdateRunStatus(context.Background(), run.ID, sess.ID, store.RunStatusCancelled, "已停止", steps, writes)
				emit("run_cancelled", map[string]any{"run_id": run.ID})
				return
			}
			m.failRun(run, emit, runErr.Error(), steps, writes)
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
		_, _ = m.store.AppendMessage(context.Background(), store.Message{
			SessionID: sess.ID,
			RunID:     run.ID,
			Role:      "assistant",
			Content:   assistantBuf.String(),
		})
	}

	steps, writes, pending := snapshotState()
	if pending != nil {
		_ = m.store.UpdateRunStatus(context.Background(), run.ID, sess.ID, store.RunStatusWaitingApproval, "", steps, writes)
		return
	}

	_ = m.store.UpdateRunStatus(context.Background(), run.ID, sess.ID, store.RunStatusCompleted, "", steps, writes)
	emit("run_completed", map[string]any{
		"run_id":      run.ID,
		"step_count":  steps,
		"write_count": writes,
	})
}

func resolveClusterEnv(ctx context.Context, caller mcpToolCaller, meta mcpclient.CallMetadata, clusterID string) string {
	if strings.TrimSpace(clusterID) == "" {
		return ""
	}
	if caller == nil {
		return "prod"
	}
	rawCluster, isErr, err := caller.CallTool(ctx, meta, "get_cluster", map[string]any{"cluster_id": clusterID})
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

func validateApprovedAction(
	ctx context.Context,
	caller mcpToolCaller,
	meta mcpclient.CallMetadata,
	approved *store.Approval,
	args map[string]any,
	sessionMode string,
	policyCfg store.PolicyConfig,
) error {
	if approved == nil {
		return errors.New("审批单为空")
	}
	if strings.TrimSpace(approved.ArgsHash) == "" || policy.HashArgs(args) != approved.ArgsHash {
		return errors.New("审批参数校验失败：参数哈希不匹配")
	}
	clusterEnv := ""
	if strings.TrimSpace(approved.ClusterID) != "" {
		clusterEnv = resolveClusterEnv(ctx, caller, meta, approved.ClusterID)
	}
	if policy.EffectiveMode(sessionMode, policyCfg, clusterEnv) == store.ModeReadOnly {
		return errors.New("当前策略为只读模式（read_only），禁止执行已审批的写操作")
	}
	return nil
}

func (m *Manager) failRun(run store.Run, emit func(string, any), errMsg string, steps, writes int) {
	_ = m.store.UpdateRunStatus(context.Background(), run.ID, run.SessionID, store.RunStatusFailed, errMsg, steps, writes)
	emit("run_failed", map[string]any{"run_id": run.ID, "error": errMsg})
}

func (m *Manager) buildPromptWithHistory(ctx context.Context, sessionID, latestPrompt string, excludeTrailingUserPrompt bool) string {
	msgs, err := m.store.ListMessages(ctx, sessionID)
	if err != nil || len(msgs) == 0 {
		return latestPrompt
	}
	return formatPromptWithHistory(msgs, latestPrompt, excludeTrailingUserPrompt)
}

func formatPromptWithHistory(msgs []store.Message, latestPrompt string, excludeTrailingUserPrompt bool) string {
	history := msgs
	// 仅在普通新消息流程下剥离末尾刚刚写入的同一条用户消息；审批恢复场景末尾是刚写入的 tool 结果，应保留全部上下文。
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
		fmt.Fprintf(&sb, "- %s: %s\n", msg.Role, truncateTitle(msg.Content, 1200))
	}
	sb.WriteString("\n【当前用户指令】\n")
	sb.WriteString(latestPrompt)
	return sb.String()
}

func buildApprovalSummary(title, toolName string, args map[string]any) string {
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
		parts = append(parts, "cmd="+truncateTitle(cmd, 80))
	}
	return strings.Join(parts, " · ")
}

func truncateTitle(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}
