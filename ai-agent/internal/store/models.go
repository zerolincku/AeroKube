package store

import (
	"encoding/json"
	"time"
)

const (
	ModeReadOnly = "read_only"
	ModeApproval = "approval"
	ModeFull     = "full"

	RiskRead        = "read"
	RiskWrite       = "write"
	RiskDestructive = "destructive"

	RunStatusRunning         = "running"
	RunStatusWaitingApproval = "waiting_approval"
	RunStatusCompleted       = "completed"
	RunStatusFailed          = "failed"
	RunStatusCancelled       = "cancelled"

	ApprovalPending  = "pending"
	ApprovalApproved = "approved"
	ApprovalRejected = "rejected"
	ApprovalExpired  = "expired"
	ApprovalExecuted = "executed"
	ApprovalFailed   = "failed"
)

// ModelConfig 表示一条 OpenAI 兼容协议模型配置。
type ModelConfig struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Protocol        string    `json:"protocol"`
	BaseURL         string    `json:"base_url"`
	ModelName       string    `json:"model_name"`
	APIKeyEncrypted []byte    `json:"-"`
	APIKeyMasked    string    `json:"api_key_masked,omitempty"`
	HasAPIKey       bool      `json:"has_api_key"`
	Temperature     float32   `json:"temperature"`
	ContextWindow   int       `json:"context_window"`
	MaxOutputTokens int       `json:"max_output_tokens"`
	IsDefault       bool      `json:"is_default"`
	Enabled         bool      `json:"enabled"`
	UpdatedBy       string    `json:"updated_by,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// PolicyConfig 表示平台级 AI 执行安全策略配置。
type PolicyConfig struct {
	ID                            string    `json:"id"`
	DefaultMode                   string    `json:"default_mode"`
	MaxAllowedMode                string    `json:"max_allowed_mode"`
	ProdMaxMode                   string    `json:"prod_max_mode"`
	RequireApprovalForDestructive bool      `json:"require_approval_for_destructive"`
	MaxStepsPerRun                int       `json:"max_steps_per_run"`
	MaxWritesPerRun               int       `json:"max_writes_per_run"`
	ApprovalTTLSeconds            int       `json:"approval_ttl_seconds"`
	UpdatedBy                     string    `json:"updated_by,omitempty"`
	UpdatedAt                     time.Time `json:"updated_at"`
}

// Session 表示一条用户 AI 对话会话。
type Session struct {
	ID               string    `json:"id"`
	UserID           string    `json:"user_id"`
	Username         string    `json:"username"`
	Title            string    `json:"title"`
	ExecutionMode    string    `json:"execution_mode"`
	ModelConfigID    string    `json:"model_config_id,omitempty"`
	ContextClusterID string    `json:"context_cluster_id,omitempty"`
	ContextNamespace string    `json:"context_namespace,omitempty"`
	LastRunStatus    string    `json:"last_run_status"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// Message 表示会话中的单条对话/工具消息。
type Message struct {
	ID         int64           `json:"id"`
	SessionID  string          `json:"session_id"`
	RunID      string          `json:"run_id,omitempty"`
	Role       string          `json:"role"`
	Content    string          `json:"content"`
	ToolCalls  json.RawMessage `json:"tool_calls,omitempty"`
	ToolResult json.RawMessage `json:"tool_result,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
}

// Run 表示一次后台异步执行的 Agent 轮次。
type Run struct {
	ID            string     `json:"id"`
	SessionID     string     `json:"session_id"`
	UserID        string     `json:"user_id"`
	ExecutionMode string     `json:"execution_mode"`
	Status        string     `json:"status"`
	ErrorMessage  string     `json:"error_message,omitempty"`
	StepCount     int        `json:"step_count"`
	WriteCount    int        `json:"write_count"`
	StartedAt     time.Time  `json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
}

// RunEvent 表示 Run 过程中的增量 SSE 事件。
type RunEvent struct {
	ID        int64           `json:"id"`
	RunID     string          `json:"run_id"`
	Seq       int             `json:"seq"`
	EventType string          `json:"event_type"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"created_at"`
}

// Approval 表示一条在 AI 对话窗口中展示的内联人工审批单。
type Approval struct {
	ID             string          `json:"id"`
	SessionID      string          `json:"session_id"`
	RunID          string          `json:"run_id"`
	UserID         string          `json:"user_id"`
	ToolCallID     string          `json:"tool_call_id"`
	ToolName       string          `json:"tool_name"`
	RiskLevel      string          `json:"risk_level"`
	ClusterID      string          `json:"cluster_id,omitempty"`
	Namespace      string          `json:"namespace,omitempty"`
	Summary        string          `json:"summary"`
	Args           json.RawMessage `json:"args"`
	ArgsHash       string          `json:"args_hash"`
	DryRunPreview  string          `json:"dry_run_preview,omitempty"`
	Status         string          `json:"status"`
	DecisionReason string          `json:"decision_reason,omitempty"`
	DecidedAt      *time.Time      `json:"decided_at,omitempty"`
	ExpiresAt      *time.Time      `json:"expires_at,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}
