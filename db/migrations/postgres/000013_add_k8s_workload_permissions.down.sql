DELETE FROM rbac_role_permissions
WHERE permission_id IN (
  SELECT id FROM rbac_permissions
  WHERE code IN ('workloads.read', 'workloads.write', 'resources.read', 'resources.secrets.read')
);

DELETE FROM rbac_permissions
WHERE code IN ('workloads.read', 'workloads.write', 'resources.read', 'resources.secrets.read');
