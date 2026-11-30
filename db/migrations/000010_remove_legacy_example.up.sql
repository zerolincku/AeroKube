DROP TABLE IF EXISTS todo_items;
DELETE FROM rbac_role_permissions
WHERE permission_id IN (SELECT id FROM rbac_permissions WHERE code IN ('todo.read', 'todo.write'));
DELETE FROM rbac_permissions WHERE code IN ('todo.read', 'todo.write');
DELETE FROM outbox_events WHERE topic = 'todo.created';
