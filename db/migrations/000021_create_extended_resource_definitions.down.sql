DROP TABLE IF EXISTS extended_resource_definitions;

DELETE FROM rbac_role_permissions
WHERE permission_id IN (SELECT id FROM rbac_permissions WHERE code = 'settings.resources.write');

DELETE FROM rbac_permissions WHERE code = 'settings.resources.write';
