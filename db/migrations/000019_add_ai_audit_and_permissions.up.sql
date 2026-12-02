ALTER TABLE rbac_audit_logs
  ADD COLUMN IF NOT EXISTS execution_source varchar(16) NOT NULL DEFAULT 'human'
    CHECK (execution_source IN ('human', 'ai', 'mcp'));

CREATE INDEX IF NOT EXISTS idx_rbac_audit_logs_execution_source
  ON rbac_audit_logs (execution_source, id DESC);

INSERT INTO rbac_permissions (code, name, description, builtin) VALUES
  ('ai.use', '使用 AI 运维助手', '允许使用平台 AI 运维助手进行多集群排障与受控运维操作', true),
  ('ai.config.write', '管理系统 AI 模型与安全策略', '允许在系统配置中管理 OpenAI 兼容模型与 AI 执行策略上限', true)
ON CONFLICT (code) DO NOTHING;

INSERT INTO rbac_role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM rbac_roles r
CROSS JOIN rbac_permissions p
WHERE r.code = 'superadmin'
  AND p.code IN ('ai.use', 'ai.config.write')
ON CONFLICT DO NOTHING;
