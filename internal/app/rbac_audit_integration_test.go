//go:build integration

package app

import (
	"bytes"
	"encoding/json"
	"net/url"
	"testing"

	"aero-kube/internal/model"
)

func TestRBACAuditSnapshotsIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	role := fixture.entry(t, "roles", "historic.role")
	user := fixture.user(t, "historic.user")
	input := model.RBACMemberInput{Version: role.Version, UserIDs: []string{user.ID}, UserVersions: map[string]int64{user.ID: user.Version}}
	path := "/rbac/roles/" + role.ID + "/users"
	fixture.request(t, "POST", path, fixture.token, input, 200)
	input.Version++
	input.UserVersions[user.ID]++
	fixture.request(t, "DELETE", path, fixture.token, input, 200)
	role.Version += 2
	fixture.request(t, "PATCH", "/rbac/roles/"+role.ID, fixture.token, map[string]any{"version": role.Version, "name": "Renamed role"}, 200)
	fixture.request(t, "DELETE", "/rbac/roles/"+role.ID, fixture.token, map[string]any{"version": role.Version + 1}, 200)
	fixture.request(t, "PATCH", "/auth/profile", fixture.token, map[string]any{"version": fixture.admin.Version, "display_name": "Renamed administrator"}, 200)

	reader := fixture.user(t, "audit.only")
	auditRole := fixture.entry(t, "roles", "audit.only")
	fixture.bind(t, "roles", auditRole.ID, auditRole.Version, fixture.permissions(t)["rbac.audit.read"])
	fixture.bind(t, "users", reader.ID, reader.Version, auditRole.ID)
	readerToken := fixture.login(t, reader.Username, rbacTestPassword)
	fixture.request(t, "GET", "/rbac/users", readerToken, nil, 403)
	data := fixture.request(t, "GET", "/rbac/audit-logs?search=HISTORIC.ROLE&page_size=100", readerToken, nil, 200)
	page := rbacDecode[model.RBACPage[model.RBACAudit]](t, data)
	if page.Total != 7 {
		t.Fatalf("expected create, members x2, user bindings x2, rename and delete snapshots, got %d: %s", page.Total, data)
	}
	for _, audit := range page.Items {
		var details struct {
			Actor     model.RBACUser  `json:"actor_snapshot"`
			Target    model.RBACEntry `json:"target_snapshot"`
			Operation struct {
				Members []model.RBACUser `json:"members"`
			} `json:"operation"`
		}
		if err := json.Unmarshal(audit.Details, &details); err != nil {
			t.Fatal(err)
		}
		if details.Actor.Username != "admin" || details.Actor.DisplayName == "Renamed administrator" {
			t.Fatalf("historical operator changed: %s", audit.Details)
		}
		if audit.Action == "roles.create" && (details.Target.ID != role.ID || details.Target.Name != "historic.role") {
			t.Fatalf("create snapshot lost immutable identity: %s", audit.Details)
		}
		if audit.Action == "roles.delete" && details.Target.Name != "Renamed role" {
			t.Fatalf("deleted object lost name: %s", audit.Details)
		}
		if audit.Action == "roles.members.add" || audit.Action == "roles.members.remove" {
			if len(details.Operation.Members) != 1 || details.Operation.Members[0].Username != user.Username {
				t.Fatalf("missing affected member: %s", audit.Details)
			}
		}
	}
	for _, forbidden := range []string{"password_hash", "token_hash", rbacTestPassword} {
		if bytes.Contains(data, []byte(forbidden)) {
			t.Fatalf("audit leaked %s", forbidden)
		}
	}
	data = fixture.request(t, "GET", "/rbac/audit-logs?search=Renamed%20administrator", readerToken, nil, 200)
	if rbacDecode[model.RBACPage[model.RBACAudit]](t, data).Total == 0 {
		t.Fatal("name search did not find new operator snapshots")
	}
	for _, search := range []string{"display_name", "actor_snapshot", "sessions_revoked", "%", "_"} {
		data = fixture.request(t, "GET", "/rbac/audit-logs?search="+url.QueryEscape(search), readerToken, nil, 200)
		if rbacDecode[model.RBACPage[model.RBACAudit]](t, data).Total != 0 {
			t.Fatalf("search matched JSON keys or treated literal as wildcard: %s", search)
		}
	}
	_, err := fixture.pool.ExecContext(t.Context(), `INSERT INTO rbac_audit_logs(action,target_id,details) VALUES
		('roles.update','legacy','{"before":{"resource":{"name":"Historic legacy name","code":"legacy.code"},"permissions":[{"name":"Legacy nested permission"}]}}'),
		('roles.update','legacy','{"after":{"name":"After-only legacy name"},"description":"Unsearchable text"}')`)
	if err != nil {
		t.Fatal(err)
	}
	for _, search := range []string{"Historic legacy", "Legacy nested", "After-only legacy"} {
		data = fixture.request(t, "GET", "/rbac/audit-logs?search="+url.QueryEscape(search), readerToken, nil, 200)
		if rbacDecode[model.RBACPage[model.RBACAudit]](t, data).Total != 1 {
			t.Fatalf("legacy business name not searchable: %s", search)
		}
	}
	data = fixture.request(t, "GET", "/rbac/audit-logs?search=Unsearchable", readerToken, nil, 200)
	if rbacDecode[model.RBACPage[model.RBACAudit]](t, data).Total != 0 {
		t.Fatal("search matched non-business description")
	}
}
