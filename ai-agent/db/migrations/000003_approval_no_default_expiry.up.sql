-- 审批单默认不过期（approval_ttl_seconds = 0 表示不限制，expires_at 允许为 NULL）
ALTER TABLE ai_approvals
  ALTER COLUMN expires_at DROP NOT NULL;

ALTER TABLE ai_policy_configs
  ALTER COLUMN approval_ttl_seconds SET DEFAULT 0;

UPDATE ai_policy_configs
SET approval_ttl_seconds = 0
WHERE id = 'default' AND approval_ttl_seconds = 900;
