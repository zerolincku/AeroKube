//go:build integration

package app

import (
	"os"
	"testing"
)

func TestRBACLegacyExampleRemovalIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	for _, token := range []string{"", fixture.token} {
		for _, route := range []struct {
			method string
			path   string
		}{
			{"GET", "/todo-items"},
			{"POST", "/todo-items"},
			{"GET", "/todo-items/00000000-0000-0000-0000-000000000000"},
			{"PUT", "/todo-items/00000000-0000-0000-0000-000000000000"},
			{"DELETE", "/todo-items/00000000-0000-0000-0000-000000000000"},
			{"POST", "/todo-items/00000000-0000-0000-0000-000000000000/done"},
		} {
			fixture.request(t, route.method, route.path, token, nil, 404)
		}
	}
	var present bool
	if err := fixture.pool.QueryRowContext(t.Context(), "SELECT to_regclass('todo_items') IS NOT NULL").Scan(&present); err != nil || present {
		t.Fatalf("fresh schema contains legacy table: %v, %v", present, err)
	}
	_, err := fixture.pool.ExecContext(t.Context(), `
CREATE TABLE todo_items (id integer PRIMARY KEY);
INSERT INTO todo_items VALUES (1);
INSERT INTO rbac_permissions (code, name, builtin) VALUES
('todo.read', 'Legacy read', true), ('todo.write', 'Legacy write', true);
INSERT INTO rbac_role_permissions (role_id, permission_id)
SELECT roles.id, permissions.id FROM rbac_roles roles CROSS JOIN rbac_permissions permissions
WHERE roles.code='superadmin' AND permissions.code IN ('todo.read', 'todo.write');
INSERT INTO outbox_events (topic, payload) VALUES ('todo.created', '{}'), ('business.created', '{}');
`)
	if err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../db/migrations/postgres/000010_remove_legacy_example.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := fixture.pool.ExecContext(t.Context(), string(migration)); err != nil {
			t.Fatal(err)
		}
	}
	var clean bool
	err = fixture.pool.QueryRowContext(t.Context(), `SELECT
to_regclass('todo_items') IS NULL
AND NOT EXISTS (SELECT 1 FROM rbac_permissions WHERE code IN ('todo.read', 'todo.write'))
AND NOT EXISTS (SELECT 1 FROM outbox_events WHERE topic='todo.created')
AND (SELECT count(*) FROM rbac_permissions WHERE builtin)=7
AND (SELECT count(*) FROM rbac_role_permissions)=7
AND (SELECT count(*) FROM outbox_events WHERE topic='business.created')=1`).Scan(&clean)
	if err != nil || !clean {
		t.Fatalf("legacy cleanup or retained data assertion failed: %v, %v", clean, err)
	}
	fixture.request(t, "GET", "/auth/me", fixture.token, nil, 200)
	fixture.request(t, "GET", "/rbac/permissions", fixture.token, nil, 200)
}
