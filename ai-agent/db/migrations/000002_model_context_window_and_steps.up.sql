ALTER TABLE ai_model_configs
  ADD COLUMN IF NOT EXISTS context_window integer NOT NULL DEFAULT 131072;

ALTER TABLE ai_model_configs
  RENAME COLUMN max_tokens TO max_output_tokens;

ALTER TABLE ai_model_configs
  ALTER COLUMN max_output_tokens SET DEFAULT 0;

UPDATE ai_model_configs
SET max_output_tokens = 0
WHERE max_output_tokens = 4096;

ALTER TABLE ai_policy_configs
  ALTER COLUMN max_steps_per_run SET DEFAULT 0;

UPDATE ai_policy_configs
SET max_steps_per_run = 0
WHERE id = 'default' AND max_steps_per_run IN (15, 50);
