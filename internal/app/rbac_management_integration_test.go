//go:build integration

package app

import (
	"testing"

	"aero-kube/internal/model"
)

func TestRBACManagementAtomicFormsIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	permission := fixture.permissions(t)["rbac.users.read"]
	role := rbacDecode[model.RBACEntry](t, fixture.request(t, "POST", "/rbac/roles", fixture.token,
		map[string]any{"code": "form.reader", "name": "Reader", "permission_ids": []string{permission}}, 200))
	bindings := rbacDecode[[]model.RBACEntry](t, fixture.request(t, "GET", "/rbac/roles/"+role.ID+"/permissions", fixture.token, nil, 200))
	if len(bindings) != 1 || bindings[0].ID != permission {
		t.Fatal("role form did not persist permissions")
	}
	user := rbacDecode[model.RBACUser](t, fixture.request(t, "POST", "/rbac/users", fixture.token,
		map[string]any{"username": "form.reader", "password": rbacTestPassword, "role_ids": []string{role.ID}, "must_change_password": false}, 200))
	token := fixture.login(t, user.Username, rbacTestPassword)
	fixture.request(t, "GET", "/rbac/users", token, nil, 200)
	missing := "00000000-0000-4000-8000-000000000001"
	fixture.request(t, "PATCH", "/rbac/users/"+user.ID, fixture.token,
		map[string]any{"version": user.Version, "display_name": "must roll back", "role_ids": []string{missing}}, 404)
	current := rbacDecode[model.RBACUser](t, fixture.request(t, "GET", "/rbac/users/"+user.ID, fixture.token, nil, 200))
	if current.Version != user.Version || current.DisplayName != user.DisplayName {
		t.Fatal("failed binding changed user profile")
	}
	fixture.request(t, "PATCH", "/rbac/roles/"+role.ID, fixture.token,
		map[string]any{"version": role.Version, "name": "must roll back", "permission_ids": []string{missing}}, 404)
	currentRole := rbacDecode[model.RBACEntry](t, fixture.request(t, "GET", "/rbac/roles/"+role.ID, fixture.token, nil, 200))
	if currentRole.Name != role.Name || currentRole.Version != role.Version {
		t.Fatal("failed binding changed role metadata")
	}
	fixture.request(t, "POST", "/rbac/users", fixture.token,
		map[string]any{"username": "rollback.new", "password": rbacTestPassword, "role_ids": []string{missing}}, 404)
	users := rbacDecode[model.RBACPage[model.RBACUser]](t, fixture.request(t, "GET", "/rbac/users?search=rollback.new", fixture.token, nil, 200))
	if users.Total != 0 {
		t.Fatal("failed aggregate create left an account")
	}
	updated := rbacDecode[model.RBACUser](t, fixture.request(t, "PATCH", "/rbac/users/"+user.ID, fixture.token,
		map[string]any{"version": user.Version, "display_name": "Updated", "role_ids": []string{}}, 200))
	if updated.DisplayName != "Updated" || updated.Version <= user.Version {
		t.Fatal("aggregate edit failed")
	}
	fixture.request(t, "GET", "/rbac/users", token, nil, 403)
	fixture.request(t, "PATCH", "/rbac/users/"+user.ID, fixture.token,
		map[string]any{"version": user.Version, "role_ids": []string{role.ID}}, 409)
	fixture.request(t, "POST", "/rbac/permissions", fixture.token,
		map[string]any{"code": "invalid.parent", "name": "Invalid", "permission_ids": []string{}}, 400)
}

func TestRBACManagementRoleMembersIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	role := fixture.entry(t, "roles", "member.target")
	other := fixture.entry(t, "roles", "member.other")
	first := fixture.user(t, "member.first")
	second := fixture.user(t, "member.second")
	fixture.bind(t, "users", first.ID, first.Version, other.ID)
	first.Version++
	input := model.RBACMemberInput{
		Version: role.Version, UserIDs: []string{first.ID, second.ID},
		UserVersions: map[string]int64{first.ID: first.Version, second.ID: second.Version + 1},
	}
	path := "/rbac/roles/" + role.ID + "/users"
	fixture.request(t, "POST", path, fixture.token, input, 409)
	page := rbacDecode[model.RBACPage[model.RBACUser]](t, fixture.request(t, "GET", path, fixture.token, nil, 200))
	if page.Total != 0 {
		t.Fatal("failed batch partially assigned members")
	}
	input.UserVersions[second.ID] = second.Version
	fixture.request(t, "POST", path, fixture.token, input, 200)
	page = rbacDecode[model.RBACPage[model.RBACUser]](t, fixture.request(t, "GET", path, fixture.token, nil, 200))
	if page.Total != 2 {
		t.Fatal("batch addition failed")
	}
	unallocated := rbacDecode[model.RBACPage[model.RBACUser]](t, fixture.request(t, "GET", path+"?assigned=false&search=member.", fixture.token, nil, 200))
	if unallocated.Total != 0 {
		t.Fatal("allocated users leaked into candidate list")
	}
	input.Version++
	input.UserVersions[first.ID]++
	input.UserVersions[second.ID]++
	fixture.request(t, "DELETE", path, fixture.token, input, 200)
	bindings := rbacDecode[[]model.RBACEntry](t, fixture.request(t, "GET", "/rbac/users/"+first.ID+"/roles", fixture.token, nil, 200))
	if len(bindings) != 1 || bindings[0].ID != other.ID {
		t.Fatal("removing membership destroyed unrelated roles")
	}
	fixture.request(t, "POST", path, "", input, 401)
	fixture.request(t, "DELETE", path, "", input, 401)
}

func TestRBACManagementDelegationIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	permissions := fixture.permissions(t)
	role := fixture.entry(t, "roles", "limited.manager")
	fixture.bind(t, "roles", role.ID, role.Version, permissions["rbac.users.write"], permissions["rbac.roles.read"], permissions["rbac.roles.write"])
	manager := fixture.user(t, "limited.manager")
	fixture.bind(t, "users", manager.ID, manager.Version, role.ID)
	token := fixture.login(t, manager.Username, rbacTestPassword)
	fixture.request(t, "POST", "/rbac/roles", token,
		map[string]any{"code": "escalation", "name": "Escalation", "permission_ids": []string{permissions["rbac.permissions.write"]}}, 403)
	adminRole := rbacDecode[model.RBACPage[model.RBACEntry]](t, fixture.request(t, "GET", "/rbac/roles?search=superadmin", fixture.token, nil, 200)).Items[0]
	fixture.request(t, "POST", "/rbac/users", token,
		map[string]any{"username": "escalation", "password": rbacTestPassword, "role_ids": []string{adminRole.ID}}, 403)
	admin := rbacDecode[model.RBACIdentity](t, fixture.request(t, "GET", "/auth/me", fixture.token, nil, 200)).User
	input := model.RBACMemberInput{Version: adminRole.Version, UserIDs: []string{admin.ID}, UserVersions: map[string]int64{admin.ID: admin.Version}}
	fixture.request(t, "DELETE", "/rbac/roles/"+adminRole.ID+"/users", fixture.token, input, 409)
	fixture.request(t, "POST", "/rbac/roles/"+adminRole.ID+"/users", token,
		model.RBACMemberInput{Version: adminRole.Version, UserIDs: []string{manager.ID}, UserVersions: map[string]int64{manager.ID: manager.Version + 1}}, 403)
	fixture.request(t, "GET", "/rbac/users", fixture.token, nil, 200)
}
