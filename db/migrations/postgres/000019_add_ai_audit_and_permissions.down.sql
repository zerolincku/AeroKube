DELETE FROM rbac_role_permissions
WHERE permission_id IN (
  SELECT id FROM rbac_permissions WHERE code IN ('ai.use', 'ai.config.write')
);

DELETE FROM rbac_permissions
WHERE code IN ('ai.use', 'ai.config.write');

DROP INDEX IF EXISTS idx_rbac_audit_logs_execution_source;

ALTER TABLE rbac_audit_logs
  DROP COLUMN IF EXISTS execution_source;
