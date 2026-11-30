CREATE SCHEMA IF NOT EXISTS app_runtime;

CREATE SEQUENCE IF NOT EXISTS app_runtime.lock_fencing_token_seq;

CREATE TABLE app_runtime.lock_leases (
  name text PRIMARY KEY,
  owner text NOT NULL,
  fencing_token bigint NOT NULL,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_lock_leases_expires_at
  ON app_runtime.lock_leases (expires_at);

