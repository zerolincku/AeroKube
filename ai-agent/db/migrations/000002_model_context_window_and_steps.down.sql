ALTER TABLE ai_model_configs
  RENAME COLUMN max_output_tokens TO max_tokens;

ALTER TABLE ai_model_configs
  ALTER COLUMN max_tokens SET DEFAULT 4096;

ALTER TABLE ai_model_configs
  DROP COLUMN IF EXISTS context_window;

ALTER TABLE ai_policy_configs
  ALTER COLUMN max_steps_per_run SET DEFAULT 15;
