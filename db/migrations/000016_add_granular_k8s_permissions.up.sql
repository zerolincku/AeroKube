INSERT INTO rbac_permissions (code, name, description, builtin) VALUES
  ('resources.write', '管理网络、配置、存储与 CRD 资源', '允许创建、编辑或删除 Service、Ingress、ConfigMap、PVC、StorageClass 与自定义资源', true),
  ('resources.secrets.write', '管理 Secret 敏感配置', '允许修改或删除 Secret 配置数据与 YAML', true),
  ('pods.exec', '进入容器终端与管理容器文件', '允许打开 Pod Web Terminal 及浏览/上传/下载容器内文件', true),
  ('nodes.ssh', '节点 WebSSH 与宿主机文件管理', '允许建立节点 WebSSH 会话、保存 SSH 凭证及管理宿主机文件', true)
ON CONFLICT (code) DO NOTHING;

-- 授予内置 superadmin 全部新增高危权限
INSERT INTO rbac_role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM rbac_roles r
CROSS JOIN rbac_permissions p
WHERE r.code = 'superadmin'
  AND p.code IN ('resources.write', 'resources.secrets.write', 'pods.exec', 'nodes.ssh')
ON CONFLICT DO NOTHING;

-- 平滑兼容迁移：已拥有 workloads.write 的现有角色自动补授 resources.write / resources.secrets.write / pods.exec
INSERT INTO rbac_role_permissions (role_id, permission_id)
SELECT rp.role_id, p_new.id
FROM rbac_role_permissions rp
JOIN rbac_permissions p_old ON p_old.id = rp.permission_id AND p_old.code = 'workloads.write'
CROSS JOIN rbac_permissions p_new
WHERE p_new.code IN ('resources.write', 'resources.secrets.write', 'pods.exec')
ON CONFLICT DO NOTHING;

-- 平滑兼容迁移：已拥有 clusters.write 的现有角色自动补授 nodes.ssh
INSERT INTO rbac_role_permissions (role_id, permission_id)
SELECT rp.role_id, p_new.id
FROM rbac_role_permissions rp
JOIN rbac_permissions p_old ON p_old.id = rp.permission_id AND p_old.code = 'clusters.write'
CROSS JOIN rbac_permissions p_new
WHERE p_new.code = 'nodes.ssh'
ON CONFLICT DO NOTHING;
