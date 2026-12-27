CREATE SCHEMA IF NOT EXISTS app_runtime;

CREATE UNLOGGED TABLE app_runtime.cache_entries (
  key text PRIMARY KEY,
  value jsonb NOT NULL,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_cache_entries_expires_at
  ON app_runtime.cache_entries (expires_at);

