INSERT INTO rbac_permissions (code, name, description, builtin) VALUES
  ('workloads.read', '查看工作负载与容器实例', '允许查看 Deployment、StatefulSet、DaemonSet、Pod 列表、容器日志与事件流', true),
  ('workloads.write', '管理工作负载生命周期', '允许对工作负载执行扩缩容与滚动重启操作', true),
  ('resources.read', '查看网络与配置资源', '允许查看 Service、ConfigMap 与脱敏的 Secret 列表及详情', true),
  ('resources.secrets.read', '查看 Secret 明文配置', '允许按需解码查看 Secret 中的敏感配置键值对并记录审计日志', true)
ON CONFLICT (code) DO NOTHING;

INSERT INTO rbac_role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM rbac_roles r
CROSS JOIN rbac_permissions p
WHERE r.code = 'superadmin'
  AND p.code IN ('workloads.read', 'workloads.write', 'resources.read', 'resources.secrets.read')
ON CONFLICT DO NOTHING;
