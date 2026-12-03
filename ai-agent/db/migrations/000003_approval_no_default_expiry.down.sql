UPDATE ai_policy_configs
SET approval_ttl_seconds = 900
WHERE id = 'default' AND approval_ttl_seconds = 0;

ALTER TABLE ai_policy_configs
  ALTER COLUMN approval_ttl_seconds SET DEFAULT 900;

UPDATE ai_approvals
SET expires_at = created_at + interval '15 minutes'
WHERE expires_at IS NULL;

ALTER TABLE ai_approvals
  ALTER COLUMN expires_at SET NOT NULL;
