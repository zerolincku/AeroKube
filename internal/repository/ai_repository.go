package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"aero-kube/internal/model"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AI 仓储错误哨兵。
var (
	ErrAINotFound = errors.New("ai record not found")
	ErrAIConflict = errors.New("ai conflict")
)

const (
	aiModelCols    = `id::text, name, protocol, base_url, model_name, api_key_encrypted, temperature, context_window, max_output_tokens, is_default, enabled, COALESCE(updated_by::text, ''), created_at, updated_at`
	aiPolicyCols   = `id, default_mode, max_allowed_mode, prod_max_mode, require_approval_for_destructive, max_steps_per_run, max_writes_per_run, approval_ttl_seconds, COALESCE(updated_by::text, ''), updated_at`
	aiSessionCols  = `id::text, user_id::text, username, title, execution_mode, COALESCE(model_config_id::text, ''), context_cluster_id, context_namespace, last_run_status, created_at, updated_at`
	aiMsgCols      = `id, session_id::text, COALESCE(run_id::text, ''), role, content, tool_calls, tool_result, created_at`
	aiRunCols      = `id::text, session_id::text, user_id::text, execution_mode, status, error_message, step_count, write_count, started_at, finished_at`
	aiRunEventCols = `id, run_id::text, seq, event_type, payload, created_at`
	aiApprovalCols = `id::text, session_id::text, run_id::text, user_id::text, tool_call_id, tool_name, risk_level, cluster_id, namespace, summary, args, args_hash, dry_run_preview, status, decision_reason, decided_at, expires_at, created_at`
)

// AIRepository 封装 AI 模型配置、策略、会话、异步任务与审批单的持久化读写。
type AIRepository struct{ pool *pgxpool.Pool }

// NewAIRepository 创建 AI 仓储实例。
func NewAIRepository(pool *pgxpool.Pool) *AIRepository { return &AIRepository{pool: pool} }

func scanAIModel(row pgx.Row) (model.AIModelConfig, error) {
	var m model.AIModelConfig
	err := row.Scan(&m.ID, &m.Name, &m.Protocol, &m.BaseURL, &m.ModelName, &m.APIKeyEncrypted, &m.Temperature, &m.ContextWindow, &m.MaxOutputTokens, &m.IsDefault, &m.Enabled, &m.UpdatedBy, &m.CreatedAt, &m.UpdatedAt)
	if err == nil && len(m.APIKeyEncrypted) > 0 {
		m.HasAPIKey, m.APIKeyMasked = true, "sk-••••••••"
	}
	return m, err
}

func scanAIPolicy(row pgx.Row) (model.AIPolicyConfig, error) {
	var p model.AIPolicyConfig
	return p, row.Scan(&p.ID, &p.DefaultMode, &p.MaxAllowedMode, &p.ProdMaxMode, &p.RequireApprovalForDestructive, &p.MaxStepsPerRun, &p.MaxWritesPerRun, &p.ApprovalTTLSeconds, &p.UpdatedBy, &p.UpdatedAt)
}

func scanAISession(row pgx.Row) (model.AISession, error) {
	var s model.AISession
	return s, row.Scan(&s.ID, &s.UserID, &s.Username, &s.Title, &s.ExecutionMode, &s.ModelConfigID, &s.ContextClusterID, &s.ContextNamespace, &s.LastRunStatus, &s.CreatedAt, &s.UpdatedAt)
}

func scanAIMessage(row pgx.Row) (model.AIMessage, error) {
	var m model.AIMessage
	return m, row.Scan(&m.ID, &m.SessionID, &m.RunID, &m.Role, &m.Content, &m.ToolCalls, &m.ToolResult, &m.CreatedAt)
}

func scanAIRun(row pgx.Row) (model.AIRun, error) {
	var r model.AIRun
	return r, row.Scan(&r.ID, &r.SessionID, &r.UserID, &r.ExecutionMode, &r.Status, &r.ErrorMessage, &r.StepCount, &r.WriteCount, &r.StartedAt, &r.FinishedAt)
}

func scanAIRunEvent(row pgx.Row) (model.AIRunEvent, error) {
	var ev model.AIRunEvent
	return ev, row.Scan(&ev.ID, &ev.RunID, &ev.Seq, &ev.EventType, &ev.Payload, &ev.CreatedAt)
}

func scanAIApproval(row pgx.Row) (model.AIApproval, error) {
	var a model.AIApproval
	return a, row.Scan(&a.ID, &a.SessionID, &a.RunID, &a.UserID, &a.ToolCallID, &a.ToolName, &a.RiskLevel, &a.ClusterID, &a.Namespace, &a.Summary, &a.Args, &a.ArgsHash, &a.DryRunPreview, &a.Status, &a.DecisionReason, &a.DecidedAt, &a.ExpiresAt, &a.CreatedAt)
}

// ListModelConfigs 列出全部模型配置。
func (r *AIRepository) ListModelConfigs(ctx context.Context) ([]model.AIModelConfig, error) {
	return queryRows(ctx, r.pool, "SELECT "+aiModelCols+" FROM ai_model_configs ORDER BY is_default DESC, created_at ASC", scanAIModel)
}

// GetModelConfig 根据 ID 获取模型配置。
func (r *AIRepository) GetModelConfig(ctx context.Context, id string) (model.AIModelConfig, error) {
	return queryOne(ctx, r.pool, "SELECT "+aiModelCols+" FROM ai_model_configs WHERE id = $1::uuid", scanAIModel, ErrAINotFound, id)
}

// GetActiveModelConfig 返回优先或默认启用的模型配置。
func (r *AIRepository) GetActiveModelConfig(ctx context.Context, preferredID string) (model.AIModelConfig, error) {
	if strings.TrimSpace(preferredID) != "" {
		if m, err := r.GetModelConfig(ctx, preferredID); err == nil && m.Enabled {
			return m, nil
		}
	}
	return queryOne(ctx, r.pool, "SELECT "+aiModelCols+" FROM ai_model_configs WHERE enabled = true ORDER BY is_default DESC, created_at ASC LIMIT 1", scanAIModel, ErrAINotFound)
}

// CreateModelConfig 创建一条新的模型配置。
func (r *AIRepository) CreateModelConfig(ctx context.Context, m model.AIModelConfig) (model.AIModelConfig, error) {
	return withTx(ctx, r.pool, func(tx pgx.Tx) (model.AIModelConfig, error) {
		if m.IsDefault {
			if _, err := tx.Exec(ctx, `UPDATE ai_model_configs SET is_default = false WHERE is_default = true`); err != nil {
				return model.AIModelConfig{}, err
			}
		}
		return scanAIModel(tx.QueryRow(ctx, `INSERT INTO ai_model_configs (name, protocol, base_url, model_name, api_key_encrypted, temperature, context_window, max_output_tokens, is_default, enabled, updated_by)
			VALUES ($1, 'openai', $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($10, '')::uuid) RETURNING `+aiModelCols,
			m.Name, m.BaseURL, m.ModelName, m.APIKeyEncrypted, m.Temperature, m.ContextWindow, m.MaxOutputTokens, m.IsDefault, m.Enabled, m.UpdatedBy))
	})
}

// UpdateModelConfig 更新已有模型配置。
func (r *AIRepository) UpdateModelConfig(ctx context.Context, m model.AIModelConfig, replaceAPIKey bool) (model.AIModelConfig, error) {
	return withTx(ctx, r.pool, func(tx pgx.Tx) (model.AIModelConfig, error) {
		if m.IsDefault {
			if _, err := tx.Exec(ctx, `UPDATE ai_model_configs SET is_default = false WHERE is_default = true AND id <> $1::uuid`, m.ID); err != nil {
				return model.AIModelConfig{}, err
			}
		}
		return queryOne(ctx, tx, `UPDATE ai_model_configs SET name=$2, base_url=$3, model_name=$4,
			api_key_encrypted=CASE WHEN $5 THEN $6 ELSE api_key_encrypted END, temperature=$7, context_window=$8, max_output_tokens=$9,
			is_default=$10, enabled=$11, updated_by=NULLIF($12,'')::uuid, updated_at=now() WHERE id=$1::uuid RETURNING `+aiModelCols,
			scanAIModel, ErrAINotFound, m.ID, m.Name, m.BaseURL, m.ModelName, replaceAPIKey, m.APIKeyEncrypted, m.Temperature, m.ContextWindow, m.MaxOutputTokens, m.IsDefault, m.Enabled, m.UpdatedBy)
	})
}

// DeleteModelConfig 删除指定模型配置。
func (r *AIRepository) DeleteModelConfig(ctx context.Context, id string) error {
	return execAffected(ctx, r.pool, `DELETE FROM ai_model_configs WHERE id = $1::uuid`, ErrAINotFound, id)
}

// GetPolicyConfig 读取平台级 AI 安全策略配置。
func (r *AIRepository) GetPolicyConfig(ctx context.Context) (model.AIPolicyConfig, error) {
	p, err := scanAIPolicy(r.pool.QueryRow(ctx, "SELECT "+aiPolicyCols+" FROM ai_policy_configs WHERE id = 'default'"))
	if errors.Is(err, pgx.ErrNoRows) {
		return model.AIPolicyConfig{ID: "default", DefaultMode: model.AIModeApproval, MaxAllowedMode: model.AIModeFull, ProdMaxMode: model.AIModeApproval, RequireApprovalForDestructive: true, MaxWritesPerRun: 5}, nil
	}
	return p, err
}

// UpdatePolicyConfig 保存平台级 AI 安全策略配置。
func (r *AIRepository) UpdatePolicyConfig(ctx context.Context, p model.AIPolicyConfig) (model.AIPolicyConfig, error) {
	return scanAIPolicy(r.pool.QueryRow(ctx, `INSERT INTO ai_policy_configs (id, default_mode, max_allowed_mode, prod_max_mode, require_approval_for_destructive, max_steps_per_run, max_writes_per_run, approval_ttl_seconds, updated_by, updated_at)
		VALUES ('default', $1, $2, $3, $4, $5, $6, $7, NULLIF($8, '')::uuid, now())
		ON CONFLICT (id) DO UPDATE SET default_mode=EXCLUDED.default_mode, max_allowed_mode=EXCLUDED.max_allowed_mode, prod_max_mode=EXCLUDED.prod_max_mode,
		require_approval_for_destructive=EXCLUDED.require_approval_for_destructive, max_steps_per_run=EXCLUDED.max_steps_per_run, max_writes_per_run=EXCLUDED.max_writes_per_run,
		approval_ttl_seconds=EXCLUDED.approval_ttl_seconds, updated_by=EXCLUDED.updated_by, updated_at=now() RETURNING `+aiPolicyCols,
		p.DefaultMode, p.MaxAllowedMode, p.ProdMaxMode, p.RequireApprovalForDestructive, p.MaxStepsPerRun, p.MaxWritesPerRun, p.ApprovalTTLSeconds, p.UpdatedBy))
}

// ListSessions 列出指定用户最近的 AI 会话。
func (r *AIRepository) ListSessions(ctx context.Context, userID string, limit int) ([]model.AISession, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	return queryRows(ctx, r.pool, "SELECT "+aiSessionCols+" FROM ai_sessions WHERE user_id=$1::uuid AND deleted_at IS NULL ORDER BY updated_at DESC LIMIT $2", scanAISession, userID, limit)
}

// CreateSession 创建一条新的 AI 对话会话。
func (r *AIRepository) CreateSession(ctx context.Context, in model.AISession) (model.AISession, error) {
	return scanAISession(r.pool.QueryRow(ctx, `INSERT INTO ai_sessions (user_id, username, title, execution_mode, model_config_id, context_cluster_id, context_namespace)
		VALUES ($1::uuid, $2, $3, $4, NULLIF($5, '')::uuid, $6, $7) RETURNING `+aiSessionCols,
		in.UserID, in.Username, in.Title, in.ExecutionMode, in.ModelConfigID, in.ContextClusterID, in.ContextNamespace))
}

// GetSession 查询用户归属的单个会话。
func (r *AIRepository) GetSession(ctx context.Context, sessionID, userID string) (model.AISession, error) {
	return queryOne(ctx, r.pool, "SELECT "+aiSessionCols+" FROM ai_sessions WHERE id=$1::uuid AND user_id=$2::uuid AND deleted_at IS NULL", scanAISession, ErrAINotFound, sessionID, userID)
}

// UpdateSession 更新会话标题、模式或上下文。
func (r *AIRepository) UpdateSession(ctx context.Context, sessionID, userID string, title, mode, clusterID, namespace *string) (model.AISession, error) {
	cur, err := r.GetSession(ctx, sessionID, userID)
	if err != nil {
		return model.AISession{}, err
	}
	if title != nil {
		cur.Title = strings.TrimSpace(*title)
	}
	if mode != nil {
		cur.ExecutionMode = *mode
	}
	if clusterID != nil {
		cur.ContextClusterID = strings.TrimSpace(*clusterID)
	}
	if namespace != nil {
		cur.ContextNamespace = strings.TrimSpace(*namespace)
	}
	return scanAISession(r.pool.QueryRow(ctx, `UPDATE ai_sessions SET title=$3, execution_mode=$4, context_cluster_id=$5, context_namespace=$6, updated_at=now() WHERE id=$1::uuid AND user_id=$2::uuid AND deleted_at IS NULL RETURNING `+aiSessionCols,
		sessionID, userID, cur.Title, cur.ExecutionMode, cur.ContextClusterID, cur.ContextNamespace))
}

// SetSessionRunStatus 更新会话最近一次 Run 状态。
func (r *AIRepository) SetSessionRunStatus(ctx context.Context, sessionID, status string) error {
	_, err := r.pool.Exec(ctx, `UPDATE ai_sessions SET last_run_status=$2, updated_at=now() WHERE id=$1::uuid`, sessionID, status)
	return err
}

// DeleteSession 软删除指定会话。
func (r *AIRepository) DeleteSession(ctx context.Context, sessionID, userID string) error {
	return execAffected(ctx, r.pool, `UPDATE ai_sessions SET deleted_at=now(), updated_at=now() WHERE id=$1::uuid AND user_id=$2::uuid AND deleted_at IS NULL`, ErrAINotFound, sessionID, userID)
}

// AppendMessage 向会话追加一条对话或工具消息。
func (r *AIRepository) AppendMessage(ctx context.Context, msg model.AIMessage) (model.AIMessage, error) {
	out, err := scanAIMessage(r.pool.QueryRow(ctx, `INSERT INTO ai_messages (session_id, run_id, role, content, tool_calls, tool_result)
		VALUES ($1::uuid, NULLIF($2, '')::uuid, $3, $4, $5, $6) RETURNING `+aiMsgCols,
		msg.SessionID, msg.RunID, msg.Role, msg.Content, nullableAIJSON(msg.ToolCalls), nullableAIJSON(msg.ToolResult)))
	if err == nil {
		_, _ = r.pool.Exec(ctx, `UPDATE ai_sessions SET updated_at=now() WHERE id=$1::uuid`, msg.SessionID)
	}
	return out, err
}

// ListMessages 按顺序读取会话的全部历史消息。
func (r *AIRepository) ListMessages(ctx context.Context, sessionID string) ([]model.AIMessage, error) {
	return queryRows(ctx, r.pool, "SELECT "+aiMsgCols+" FROM ai_messages WHERE session_id=$1::uuid ORDER BY id ASC", scanAIMessage, sessionID)
}

// CreateRun 以行级锁串行创建同会话的新 Run，避免同会话并发运行多个任务。
func (r *AIRepository) CreateRun(ctx context.Context, sessionID, userID, mode string) (model.AIRun, error) {
	return withTx(ctx, r.pool, func(tx pgx.Tx) (model.AIRun, error) {
		var lockedID string
		if err := tx.QueryRow(ctx, `SELECT id::text FROM ai_sessions WHERE id=$1::uuid AND user_id=$2::uuid FOR UPDATE`, sessionID, userID).Scan(&lockedID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return model.AIRun{}, ErrAINotFound
			}
			return model.AIRun{}, err
		}
		var hasRunning bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ai_runs WHERE session_id=$1::uuid AND status=$2)`, sessionID, model.AIRunStatusRunning).Scan(&hasRunning); err != nil {
			return model.AIRun{}, err
		}
		if hasRunning {
			return model.AIRun{}, ErrAIConflict
		}
		run, err := scanAIRun(tx.QueryRow(ctx, `INSERT INTO ai_runs (session_id, user_id, execution_mode, status) VALUES ($1::uuid, $2::uuid, $3, $4) RETURNING `+aiRunCols, sessionID, userID, mode, model.AIRunStatusRunning))
		if err != nil {
			return model.AIRun{}, err
		}
		_, err = tx.Exec(ctx, `UPDATE ai_sessions SET last_run_status=$2, updated_at=now() WHERE id=$1::uuid`, sessionID, model.AIRunStatusRunning)
		return run, err
	})
}

// GetRun 查询用户归属的单条 Run 记录。
func (r *AIRepository) GetRun(ctx context.Context, runID, userID string) (model.AIRun, error) {
	return queryOne(ctx, r.pool, "SELECT "+aiRunCols+" FROM ai_runs WHERE id=$1::uuid AND user_id=$2::uuid", scanAIRun, ErrAINotFound, runID, userID)
}

// UpdateRunStatus 更新 Run 状态、错误信息与步数/写操作统计。
func (r *AIRepository) UpdateRunStatus(ctx context.Context, runID, sessionID, status, errMsg string, steps, writes int) error {
	finished := status == model.AIRunStatusCompleted || status == model.AIRunStatusFailed || status == model.AIRunStatusCancelled
	if _, err := r.pool.Exec(ctx, `UPDATE ai_runs SET status=$2, error_message=$3, step_count=$4, write_count=$5, finished_at=CASE WHEN $6 THEN now() ELSE finished_at END WHERE id=$1::uuid`, runID, status, errMsg, steps, writes, finished); err != nil {
		return err
	}
	return r.SetSessionRunStatus(ctx, sessionID, status)
}

// FailOrphanedRunningRuns 在服务启动时将上次进程异常退出残留的 running 任务统一标记为 failed。
func (r *AIRepository) FailOrphanedRunningRuns(ctx context.Context) (int64, error) {
	sids, err := queryRows(ctx, r.pool, `UPDATE ai_runs SET status=$1, error_message='服务实例已重启，上次运行被中断', finished_at=now() WHERE status=$2 RETURNING session_id::text`,
		func(row pgx.Row) (string, error) { var s string; return s, row.Scan(&s) }, model.AIRunStatusFailed, model.AIRunStatusRunning)
	if err != nil {
		return 0, err
	}
	seen := make(map[string]struct{}, len(sids))
	for _, sid := range sids {
		if _, ok := seen[sid]; !ok {
			seen[sid] = struct{}{}
			_ = r.SetSessionRunStatus(ctx, sid, model.AIRunStatusFailed)
		}
	}
	return int64(len(sids)), nil
}

// ListActiveRuns 查询用户当前处于运行中或待审批状态的任务。
func (r *AIRepository) ListActiveRuns(ctx context.Context, userID string) ([]model.AIRun, error) {
	return queryRows(ctx, r.pool, "SELECT "+aiRunCols+" FROM ai_runs WHERE user_id=$1::uuid AND status IN ('running','waiting_approval') ORDER BY started_at DESC", scanAIRun, userID)
}

// AppendRunEvent 持久化单条 Run 增量事件。
func (r *AIRepository) AppendRunEvent(ctx context.Context, runID string, seq int, eventType string, payload any) (model.AIRunEvent, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return model.AIRunEvent{}, err
	}
	return scanAIRunEvent(r.pool.QueryRow(ctx, `INSERT INTO ai_run_events (run_id, seq, event_type, payload) VALUES ($1::uuid, $2, $3, $4::jsonb) RETURNING `+aiRunEventCols, runID, seq, eventType, string(raw)))
}

// ListRunEventsAfter 按 seq 递增读取指定游标之后的 Run 事件。
func (r *AIRepository) ListRunEventsAfter(ctx context.Context, runID string, afterSeq int) ([]model.AIRunEvent, error) {
	return queryRows(ctx, r.pool, "SELECT "+aiRunEventCols+" FROM ai_run_events WHERE run_id=$1::uuid AND seq>$2 ORDER BY seq ASC", scanAIRunEvent, runID, afterSeq)
}

// CreateApproval 创建一条待人工审批的写操作记录。
func (r *AIRepository) CreateApproval(ctx context.Context, a model.AIApproval) (model.AIApproval, error) {
	return scanAIApproval(r.pool.QueryRow(ctx, `INSERT INTO ai_approvals (session_id, run_id, user_id, tool_call_id, tool_name, risk_level, cluster_id, namespace, summary, args, args_hash, dry_run_preview, status, expires_at)
		VALUES ($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,$12,'pending',$13) RETURNING `+aiApprovalCols,
		a.SessionID, a.RunID, a.UserID, a.ToolCallID, a.ToolName, a.RiskLevel, a.ClusterID, a.Namespace, a.Summary, string(a.Args), a.ArgsHash, a.DryRunPreview, a.ExpiresAt))
}

// GetApproval 查询用户归属的单条审批单。
func (r *AIRepository) GetApproval(ctx context.Context, approvalID, userID string) (model.AIApproval, error) {
	return queryOne(ctx, r.pool, "SELECT "+aiApprovalCols+" FROM ai_approvals WHERE id=$1::uuid AND user_id=$2::uuid", scanAIApproval, ErrAINotFound, approvalID, userID)
}

// ListApprovalsBySession 列出指定会话下的全部审批单。
func (r *AIRepository) ListApprovalsBySession(ctx context.Context, sessionID, userID string) ([]model.AIApproval, error) {
	return queryRows(ctx, r.pool, "SELECT "+aiApprovalCols+" FROM ai_approvals WHERE session_id=$1::uuid AND user_id=$2::uuid ORDER BY created_at ASC", scanAIApproval, sessionID, userID)
}

// ListPendingApprovals 列出用户全部待处理审批单，并清理已超时记录。
func (r *AIRepository) ListPendingApprovals(ctx context.Context, userID string) ([]model.AIApproval, error) {
	_, _ = r.pool.Exec(ctx, `UPDATE ai_approvals SET status='expired' WHERE user_id=$1::uuid AND status='pending' AND expires_at IS NOT NULL AND expires_at<now()`, userID)
	return queryRows(ctx, r.pool, "SELECT "+aiApprovalCols+" FROM ai_approvals WHERE user_id=$1::uuid AND status='pending' ORDER BY created_at DESC", scanAIApproval, userID)
}

// DecideApproval 原子记录用户对 pending 审批单的批准/驳回决策。
func (r *AIRepository) DecideApproval(ctx context.Context, approvalID, userID, status, reason string) (model.AIApproval, error) {
	return queryOne(ctx, r.pool, `UPDATE ai_approvals SET status=$3, decision_reason=$4, decided_at=now() WHERE id=$1::uuid AND user_id=$2::uuid AND status='pending' AND (expires_at IS NULL OR expires_at>=now()) RETURNING `+aiApprovalCols,
		scanAIApproval, ErrAIConflict, approvalID, userID, status, reason)
}

// MarkApprovalStatus 更新审批单执行终态。
func (r *AIRepository) MarkApprovalStatus(ctx context.Context, approvalID, status, reason string) error {
	_, err := r.pool.Exec(ctx, `UPDATE ai_approvals SET status=$2, decision_reason=CASE WHEN $3<>'' THEN $3 ELSE decision_reason END WHERE id=$1::uuid`, approvalID, status, reason)
	return err
}

func nullableAIJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}
