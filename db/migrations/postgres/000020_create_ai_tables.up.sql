-- 1. 模型配置（统一 OpenAI 兼容协议，由具备 ai.config.write 权限的管理员在系统配置页维护）
CREATE TABLE IF NOT EXISTS ai_model_configs (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name varchar(128) NOT NULL,
  protocol varchar(32) NOT NULL DEFAULT 'openai' CHECK (protocol IN ('openai')),
  base_url text NOT NULL,
  model_name varchar(128) NOT NULL,
  api_key_encrypted bytea NOT NULL,
  temperature real NOT NULL DEFAULT 0.2,
  context_window integer NOT NULL DEFAULT 131072,
  max_output_tokens integer NOT NULL DEFAULT 0,
  is_default boolean NOT NULL DEFAULT false,
  enabled boolean NOT NULL DEFAULT true,
  updated_by uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS ai_model_configs_single_default_uidx
  ON ai_model_configs (is_default) WHERE is_default = true;

-- 2. 平台级执行安全策略（单行全局配置，id 固定为 'default'）
CREATE TABLE IF NOT EXISTS ai_policy_configs (
  id varchar(32) PRIMARY KEY DEFAULT 'default',
  default_mode varchar(16) NOT NULL DEFAULT 'approval'
    CHECK (default_mode IN ('read_only', 'approval', 'full')),
  max_allowed_mode varchar(16) NOT NULL DEFAULT 'full'
    CHECK (max_allowed_mode IN ('read_only', 'approval', 'full')),
  prod_max_mode varchar(16) NOT NULL DEFAULT 'approval'
    CHECK (prod_max_mode IN ('read_only', 'approval', 'full')),
  require_approval_for_destructive boolean NOT NULL DEFAULT true,
  max_steps_per_run integer NOT NULL DEFAULT 0,
  max_writes_per_run integer NOT NULL DEFAULT 5,
  approval_ttl_seconds integer NOT NULL DEFAULT 0,
  updated_by uuid,
  updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO ai_policy_configs (id) VALUES ('default') ON CONFLICT (id) DO NOTHING;

-- 3. AI 对话会话
CREATE TABLE IF NOT EXISTS ai_sessions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id uuid NOT NULL,
  username varchar(128) NOT NULL,
  title varchar(256) NOT NULL DEFAULT '',
  execution_mode varchar(16) NOT NULL DEFAULT 'approval'
    CHECK (execution_mode IN ('read_only', 'approval', 'full')),
  model_config_id uuid REFERENCES ai_model_configs(id) ON DELETE SET NULL,
  context_cluster_id varchar(64) NOT NULL DEFAULT '',
  context_namespace varchar(64) NOT NULL DEFAULT '',
  last_run_status varchar(24) NOT NULL DEFAULT 'idle',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz
);

CREATE INDEX IF NOT EXISTS idx_ai_sessions_user_updated
  ON ai_sessions (user_id, updated_at DESC) WHERE deleted_at IS NULL;

-- 4. 会话消息历史
CREATE TABLE IF NOT EXISTS ai_messages (
  id bigserial PRIMARY KEY,
  session_id uuid NOT NULL REFERENCES ai_sessions(id) ON DELETE CASCADE,
  run_id uuid,
  role varchar(16) NOT NULL CHECK (role IN ('user', 'assistant', 'tool')),
  content text NOT NULL DEFAULT '',
  tool_calls jsonb,
  tool_result jsonb,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_ai_messages_session_id ON ai_messages (session_id, id ASC);

-- 5. 后台异步执行 Run
CREATE TABLE IF NOT EXISTS ai_runs (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  session_id uuid NOT NULL REFERENCES ai_sessions(id) ON DELETE CASCADE,
  user_id uuid NOT NULL,
  execution_mode varchar(16) NOT NULL,
  status varchar(24) NOT NULL DEFAULT 'running'
    CHECK (status IN ('running', 'waiting_approval', 'completed', 'failed', 'cancelled')),
  error_message text NOT NULL DEFAULT '',
  step_count integer NOT NULL DEFAULT 0,
  write_count integer NOT NULL DEFAULT 0,
  started_at timestamptz NOT NULL DEFAULT now(),
  finished_at timestamptz
);

CREATE INDEX IF NOT EXISTS idx_ai_runs_session_started ON ai_runs (session_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_ai_runs_user_active
  ON ai_runs (user_id, status) WHERE status IN ('running', 'waiting_approval');

-- 6. Run 增量事件流（支撑 SSE 断线续传与过程回放）
CREATE TABLE IF NOT EXISTS ai_run_events (
  id bigserial PRIMARY KEY,
  run_id uuid NOT NULL REFERENCES ai_runs(id) ON DELETE CASCADE,
  seq integer NOT NULL,
  event_type varchar(32) NOT NULL,
  payload jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (run_id, seq)
);

-- 7. 人工审批单（AI 对话窗口内联审批，expires_at 为 NULL 表示不过期）
CREATE TABLE IF NOT EXISTS ai_approvals (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  session_id uuid NOT NULL REFERENCES ai_sessions(id) ON DELETE CASCADE,
  run_id uuid NOT NULL REFERENCES ai_runs(id) ON DELETE CASCADE,
  user_id uuid NOT NULL,
  tool_call_id varchar(128) NOT NULL,
  tool_name varchar(128) NOT NULL,
  risk_level varchar(16) NOT NULL CHECK (risk_level IN ('write', 'destructive')),
  cluster_id varchar(64) NOT NULL DEFAULT '',
  namespace varchar(64) NOT NULL DEFAULT '',
  summary text NOT NULL DEFAULT '',
  args jsonb NOT NULL DEFAULT '{}'::jsonb,
  args_hash varchar(64) NOT NULL,
  dry_run_preview text NOT NULL DEFAULT '',
  status varchar(16) NOT NULL DEFAULT 'pending'
    CHECK (status IN ('pending', 'approved', 'rejected', 'expired', 'executed', 'failed')),
  decision_reason text NOT NULL DEFAULT '',
  decided_at timestamptz,
  expires_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_ai_approvals_user_pending
  ON ai_approvals (user_id, created_at DESC) WHERE status = 'pending';
