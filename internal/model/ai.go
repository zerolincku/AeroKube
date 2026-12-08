package model

import (
	"encoding/json"
	"time"
)

// AI 执行模式、风险等级、运行状态与审批状态常量。
const (
	AIModeReadOnly = "read_only"
	AIModeApproval = "approval"
	AIModeFull     = "full"

	AIRiskRead        = "read"
	AIRiskWrite       = "write"
	AIRiskDestructive = "destructive"

	AIRunStatusRunning         = "running"
	AIRunStatusWaitingApproval = "waiting_approval"
	AIRunStatusCompleted       = "completed"
	AIRunStatusFailed          = "failed"
	AIRunStatusCancelled       = "cancelled"

	AIApprovalPending  = "pending"
	AIApprovalApproved = "approved"
	AIApprovalRejected = "rejected"
	AIApprovalExpired  = "expired"
	AIApprovalExecuted = "executed"
	AIApprovalFailed   = "failed"
)

// MCPToolAnnotations 遵循 MCP 规范的工具风险提示注解。
type MCPToolAnnotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    bool   `json:"readOnlyHint"`
	DestructiveHint bool   `json:"destructiveHint"`
	IdempotentHint  bool   `json:"idempotentHint"`
	OpenWorldHint   bool   `json:"openWorldHint"`
}

// MCPToolDescriptor 表示 MCP tools/list 返回的工具定义。
type MCPToolDescriptor struct {
	Name        string             `json:"name"`
	Description string             `json:"description"`
	InputSchema map[string]any     `json:"inputSchema"`
	Annotations MCPToolAnnotations `json:"annotations"`
}

// RiskLevel 返回 MCP Tool 对应的统一风险等级（read / write / destructive）。
func (d MCPToolDescriptor) RiskLevel() string {
	if d.Annotations.ReadOnlyHint {
		return AIRiskRead
	}
	if d.Annotations.DestructiveHint {
		return AIRiskDestructive
	}
	return AIRiskWrite
}

// AIModelConfig 表示一条 OpenAI 兼容协议模型配置。
type AIModelConfig struct {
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

// AIPolicyConfig 表示平台级 AI 执行安全策略配置。
type AIPolicyConfig struct {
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

// AISession 表示一条用户 AI 对话会话。
type AISession struct {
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

// AIMessage 表示会话中的单条对话/工具消息。
type AIMessage struct {
	ID         int64           `json:"id"`
	SessionID  string          `json:"session_id"`
	RunID      string          `json:"run_id,omitempty"`
	Role       string          `json:"role"`
	Content    string          `json:"content"`
	ToolCalls  json.RawMessage `json:"tool_calls,omitempty"`
	ToolResult json.RawMessage `json:"tool_result,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
}

// AIRun 表示一次后台异步执行的 Agent 轮次。
type AIRun struct {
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

// AIRunEvent 表示 Run 过程中的增量 SSE 事件。
type AIRunEvent struct {
	ID        int64           `json:"id"`
	RunID     string          `json:"run_id"`
	Seq       int             `json:"seq"`
	EventType string          `json:"event_type"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"created_at"`
}

// AIApproval 表示一条在 AI 对话窗口中展示的内联人工审批单。
type AIApproval struct {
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

// AIRuntimeInfo 返回前端启动时所需的 AI 运行态摘要。
type AIRuntimeInfo struct {
	ModelReady       bool           `json:"model_ready"`
	Policy           AIPolicyConfig `json:"policy"`
	ActiveRuns       []AIRun        `json:"active_runs"`
	PendingApprovals []AIApproval   `json:"pending_approvals"`
	CanConfigure     bool           `json:"can_configure"`
}

// AISessionDetail 返回单个会话及其历史消息和审批单。
type AISessionDetail struct {
	Session   AISession    `json:"session"`
	Messages  []AIMessage  `json:"messages"`
	Approvals []AIApproval `json:"approvals"`
}

// AIModelTestResult 返回模型连通性测试结果。
type AIModelTestResult struct {
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms"`
	Message   string `json:"message"`
}

// AIDecideApprovalResult 返回审批决策及其触发的续跑任务。
type AIDecideApprovalResult struct {
	Approval  AIApproval `json:"approval"`
	ResumeRun *AIRun     `json:"resume_run"`
}

// AICreateSessionInput 创建 AI 会话请求体。
type AICreateSessionInput struct {
	Title            string `json:"title"`
	ExecutionMode    string `json:"execution_mode"`
	ContextClusterID string `json:"context_cluster_id"`
	ContextNamespace string `json:"context_namespace"`
}

// AIUpdateSessionInput 更新 AI 会话请求体。
type AIUpdateSessionInput struct {
	Title            *string `json:"title"`
	ExecutionMode    *string `json:"execution_mode"`
	ContextClusterID *string `json:"context_cluster_id"`
	ContextNamespace *string `json:"context_namespace"`
}

// AIStartRunInput 发起异步 AI Run 请求体。
type AIStartRunInput struct {
	Message          string `json:"message" binding:"required"`
	ExecutionMode    string `json:"execution_mode"`
	ContextClusterID string `json:"context_cluster_id"`
	ContextNamespace string `json:"context_namespace"`
}

// AIDecideApprovalInput 审批决策请求体。
type AIDecideApprovalInput struct {
	Decision string `json:"decision" binding:"required,oneof=approve reject"`
	Reason   string `json:"reason"`
}

// AIUpdatePolicyInput 更新平台 AI 安全策略请求体。
type AIUpdatePolicyInput struct {
	DefaultMode                   string `json:"default_mode" binding:"required,oneof=read_only approval full"`
	MaxAllowedMode                string `json:"max_allowed_mode" binding:"required,oneof=read_only approval full"`
	ProdMaxMode                   string `json:"prod_max_mode" binding:"required,oneof=read_only approval full"`
	RequireApprovalForDestructive bool   `json:"require_approval_for_destructive"`
	MaxStepsPerRun                int    `json:"max_steps_per_run" binding:"min=0,max=200"`
	MaxWritesPerRun               int    `json:"max_writes_per_run" binding:"min=0,max=100"`
	ApprovalTTLSeconds            int    `json:"approval_ttl_seconds" binding:"min=0,max=86400"`
}

// AICreateModelInput 创建模型配置请求体。
type AICreateModelInput struct {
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

// AIUpdateModelInput 更新模型配置请求体。
type AIUpdateModelInput struct {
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
