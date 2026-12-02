DELETE FROM rbac_permissions
WHERE code IN ('resources.write', 'resources.secrets.write', 'pods.exec', 'nodes.ssh')
  AND builtin = true;
