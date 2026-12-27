ALTER TABLE rbac_users ADD COLUMN must_change_password boolean NOT NULL DEFAULT false;
ALTER TABLE rbac_sessions ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid();
CREATE UNIQUE INDEX rbac_sessions_id_key ON rbac_sessions(id);
CREATE INDEX rbac_sessions_user_created_idx ON rbac_sessions(user_id, created_at DESC, id DESC);
CREATE INDEX rbac_login_attempts_window_idx ON rbac_login_attempts(window_start, username);
ALTER TABLE rbac_audit_logs ADD COLUMN details jsonb NOT NULL DEFAULT '{}'::jsonb;
CREATE INDEX rbac_audit_actor_idx ON rbac_audit_logs(actor_id, id DESC);
CREATE INDEX rbac_audit_target_idx ON rbac_audit_logs(target_id, id DESC);
