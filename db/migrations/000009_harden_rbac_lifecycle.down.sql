DROP INDEX IF EXISTS rbac_audit_target_idx, rbac_audit_actor_idx;
ALTER TABLE rbac_audit_logs DROP COLUMN details;
DROP INDEX IF EXISTS rbac_login_attempts_window_idx, rbac_sessions_user_created_idx, rbac_sessions_id_key;
ALTER TABLE rbac_sessions DROP COLUMN id;
ALTER TABLE rbac_users DROP COLUMN must_change_password;
