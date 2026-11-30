DELETE FROM rbac_role_permissions
WHERE permission_id IN (
  SELECT id FROM rbac_permissions
  WHERE code IN ('clusters.read', 'clusters.write', 'namespaces.read', 'namespaces.write')
);

DELETE FROM rbac_permissions
WHERE code IN ('clusters.read', 'clusters.write', 'namespaces.read', 'namespaces.write');

DROP TABLE IF EXISTS clusters;
