//go:build integration

package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/response"
	"aero-kube/internal/service"

	"github.com/gin-gonic/gin"
)

func TestRBACReviewAccountLifecycleIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	user := rbacDecode[model.RBACUser](t, fixture.request(t, "POST", "/rbac/users", fixture.token, model.RBACUserInput{Username: "new_employee", DisplayName: "Initial name", Password: rbacTestPassword}, 200))
	if !user.MustChangePassword {
		t.Fatal("new user should require password change")
	}
	role := fixture.entry(t, "roles", "employee")
	fixture.bind(t, "roles", role.ID, 1, fixture.permissions(t)["rbac.permissions.read"])
	fixture.bind(t, "users", user.ID, 1, role.ID)
	session := rbacDecode[model.RBACSession](t, fixture.request(t, "POST", "/auth/login", "", model.RBACLogin{Username: user.Username, Password: rbacTestPassword}, 200))
	if !session.MustChangePassword {
		t.Fatal("login omitted password change requirement")
	}
	token := session.AccessToken
	fixture.request(t, "GET", "/auth/me", token, nil, 200)
	fixture.request(t, "GET", "/rbac/permissions", token, nil, 403)
	fixture.request(t, "PATCH", "/auth/profile", token, map[string]any{"display_name": "bypass", "version": 2}, 403)
	fixture.request(t, "PUT", "/auth/password", token, model.RBACPasswordInput{CurrentPassword: rbacTestPassword, NewPassword: rbacTestPassword, Version: 2}, 400)
	newPassword := "Employee-permanent-password!"
	fixture.request(t, "PUT", "/auth/password", token, model.RBACPasswordInput{CurrentPassword: rbacTestPassword, NewPassword: newPassword, Version: 2}, 200)
	fixture.request(t, "GET", "/auth/me", token, nil, 401)
	token = fixture.login(t, user.Username, newPassword)
	fixture.request(t, "GET", "/rbac/permissions", token, nil, 200)
	fixture.request(t, "PATCH", "/auth/profile", token, map[string]any{"version": 3}, 400)
	updated := rbacDecode[model.RBACUser](t, fixture.request(t, "PATCH", "/auth/profile", token, map[string]any{"display_name": "New Name", "version": 3}, 200))
	if updated.DisplayName != "New Name" || updated.Version != 4 || updated.MustChangePassword {
		t.Fatalf("profile=%+v", updated)
	}
	fixture.request(t, "PATCH", "/auth/profile", token, map[string]any{"display_name": "bad", "enabled": true, "version": 4}, 400)
	updated = rbacDecode[model.RBACUser](t, fixture.request(t, "PATCH", "/rbac/users/"+user.ID, fixture.token, map[string]any{"enabled": false, "version": 4}, 200))
	if updated.DisplayName != "New Name" || updated.Enabled {
		t.Fatalf("PATCH cleared fields: %+v", updated)
	}
	fixture.request(t, "PATCH", "/rbac/users/"+user.ID, fixture.token, map[string]any{"enabled": true, "version": 5}, 200)
	fixture.request(t, "GET", "/auth/me", token, nil, 401)
	if _, err := fixture.pool.ExecContext(t.Context(), "INSERT INTO rbac_login_attempts(username,failures) VALUES($1,5) ON CONFLICT(username) DO UPDATE SET failures=5,window_start=now()", user.Username); err != nil {
		t.Fatal(err)
	}
	fixture.request(t, "POST", "/auth/login", "", model.RBACLogin{Username: user.Username, Password: newPassword}, 429)
	state := rbacDecode[model.RBACLoginState](t, fixture.request(t, "GET", "/rbac/users/"+user.ID+"/login-state", fixture.token, nil, 200))
	if state.Failures != 5 || state.LockedUntil == nil {
		t.Fatalf("login state=%+v", state)
	}
	fixture.request(t, "POST", "/rbac/users/"+user.ID+"/unlock", fixture.token, map[string]any{"version": 6}, 200)
	token = fixture.login(t, user.Username, newPassword)
	fixture.request(t, "PUT", "/rbac/users/"+user.ID+"/password", fixture.token, model.RBACPasswordInput{NewPassword: "Admin-reset-temporary!", Version: 6}, 200)
	fixture.request(t, "GET", "/auth/me", token, nil, 401)
	token = fixture.login(t, user.Username, "Admin-reset-temporary!")
	fixture.request(t, "GET", "/rbac/permissions", token, nil, 403)
	fixture.request(t, "PUT", "/auth/password", token, model.RBACPasswordInput{CurrentPassword: "Admin-reset-temporary!", NewPassword: newPassword, Version: 7}, 200)
	token = fixture.login(t, user.Username, newPassword)
	fixture.request(t, "GET", "/rbac/permissions", token, nil, 200)
	t.Log("initial password and admin reset both require change; profile, PATCH, unlock and session revocation verified")
}

func TestRBACReviewSessionsIntegration(t *testing.T) {
	fixture := newRBACFixture(t, service.RBACOptions{MaxSessions: 2, SessionTTL: 5 * time.Minute})
	user := fixture.user(t, "sessionuser")
	first := fixture.login(t, user.Username, rbacTestPassword)
	second := fixture.login(t, user.Username, rbacTestPassword)
	third := fixture.login(t, user.Username, rbacTestPassword)
	fixture.request(t, "GET", "/auth/me", first, nil, 401)
	fixture.request(t, "GET", "/auth/me", second, nil, 200)
	sessions := rbacDecode[[]model.RBACSessionInfo](t, fixture.request(t, "GET", "/auth/sessions", third, nil, 200))
	if len(sessions) != 2 {
		t.Fatalf("sessions=%+v", sessions)
	}
	currentCount := 0
	var otherID string
	for _, session := range sessions {
		if session.Current {
			currentCount++
		} else {
			otherID = session.ID
		}
		if session.ExpiresAt.Sub(session.CreatedAt) != 5*time.Minute {
			t.Fatalf("TTL=%v", session.ExpiresAt.Sub(session.CreatedAt))
		}
	}
	if currentCount != 1 {
		t.Fatal("incorrect current session marker")
	}
	adminSessions := rbacDecode[[]model.RBACSessionInfo](t, fixture.request(t, "GET", "/auth/sessions", fixture.token, nil, 200))
	fixture.request(t, "DELETE", "/auth/sessions/"+adminSessions[0].ID, third, nil, 404)
	fixture.request(t, "GET", "/rbac/users/"+fixture.admin.ID+"/sessions", third, nil, 403)
	fixture.request(t, "DELETE", "/auth/sessions/"+otherID, third, nil, 200)
	fixture.request(t, "GET", "/auth/me", second, nil, 401)
	fixture.request(t, "DELETE", "/auth/sessions", third, nil, 200)
	fixture.request(t, "GET", "/auth/me", third, nil, 401)
	t.Log("session cap, configured expiry, current marker and cross-user IDOR protection verified")
}

func TestRBACReviewManagementAndAuditIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	user := fixture.user(t, "audituser")
	role := fixture.entry(t, "roles", "auditor")
	permissions := fixture.permissions(t)
	fixture.bind(t, "roles", role.ID, 1, permissions["rbac.permissions.read"])
	fixture.bind(t, "users", user.ID, 1, role.ID)
	fixture.request(t, "PATCH", "/rbac/roles/"+role.ID, fixture.token, map[string]any{"description": "keep this description", "version": 2}, 200)
	entry := rbacDecode[model.RBACEntry](t, fixture.request(t, "PATCH", "/rbac/roles/"+role.ID, fixture.token, map[string]any{"enabled": false, "version": 3}, 200))
	if entry.Name != "auditor" || entry.Description != "keep this description" || entry.Enabled {
		t.Fatalf("partial role update=%+v", entry)
	}
	page := rbacDecode[model.RBACPage[model.RBACUser]](t, fixture.request(t, "GET", "/rbac/roles/"+role.ID+"/users?search=AUDIT", fixture.token, nil, 200))
	if page.Total != 1 || page.Items[0].ID != user.ID {
		t.Fatalf("role members=%+v", page)
	}
	page = rbacDecode[model.RBACPage[model.RBACUser]](t, fixture.request(t, "GET", "/rbac/users?role_id="+role.ID, fixture.token, nil, 200))
	if page.Total != 1 {
		t.Fatal("role filter failed")
	}
	audits := rbacDecode[model.RBACPage[model.RBACAudit]](t, fixture.request(t, "GET", "/rbac/audit-logs?actor_id="+fixture.admin.ID+"&action=users.bindings.replace&target_id="+user.ID, fixture.token, nil, 200))
	if audits.Total != 1 {
		t.Fatalf("filtered audits=%+v", audits)
	}
	var details struct {
		Before struct {
			Roles []model.RBACEntry `json:"roles"`
		} `json:"before"`
		After struct {
			Roles []model.RBACEntry `json:"roles"`
		} `json:"after"`
	}
	if err := json.Unmarshal(audits.Items[0].Details, &details); err != nil {
		t.Fatal(err)
	}
	if len(details.Before.Roles) != 0 || len(details.After.Roles) != 1 || details.After.Roles[0].ID != role.ID {
		t.Fatalf("audit details=%s", audits.Items[0].Details)
	}
	all := fixture.request(t, "GET", "/rbac/audit-logs?page_size=100", fixture.token, nil, 200)
	for _, secret := range []string{"password_hash", "token_hash", "$2a$", "$2b$", fixture.token} {
		if strings.Contains(string(all), secret) {
			t.Fatalf("audit leaked %q", secret)
		}
	}
	fixture.request(t, "GET", "/rbac/audit-logs?from=2026-09-26T00:00:00Z&to=2026-09-25T00:00:00Z", fixture.token, nil, 400)
	fixture.request(t, "POST", "/rbac/roles", fixture.token, map[string]any{"code": "nul.test", "name": "bad\x00name"}, 400)
	fixture.request(t, "PATCH", "/rbac/users/"+user.ID, fixture.token, map[string]any{"display_name": "bad\x00name", "version": 2}, 400)
	fixture.request(t, "GET", "/rbac/users?search=bad%00name", fixture.token, nil, 400)
	manager := fixture.user(t, "catalogmanager")
	managerRole := fixture.entry(t, "roles", "catalogmanager")
	fixture.bind(t, "roles", managerRole.ID, 1, permissions["rbac.permissions.write"])
	fixture.bind(t, "users", manager.ID, 1, managerRole.ID)
	managerToken := fixture.login(t, manager.Username, rbacTestPassword)
	custom := rbacDecode[model.RBACEntry](t, fixture.request(t, "POST", "/rbac/permissions", managerToken, model.RBACEntryInput{Code: "custom.review", Name: "Review"}, 200))
	fixture.request(t, "PATCH", "/rbac/permissions/"+custom.ID, managerToken, map[string]any{"name": "Renamed", "version": 1}, 200)
	fixture.request(t, "PATCH", "/rbac/permissions/"+custom.ID, managerToken, map[string]any{"enabled": false, "version": 2}, 403)
	fixture.request(t, "DELETE", "/rbac/permissions/"+custom.ID, managerToken, map[string]any{"version": 2}, 200)
	t.Log("role members, non-destructive PATCH, case-insensitive search, audit diffs and invalid input boundaries verified")
}

func TestRBACReviewRevokedContextIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	identity, err := fixture.service.Authenticate(t.Context(), fixture.token)
	if err != nil {
		t.Fatal(err)
	}
	stale := model.WithUser(t.Context(), identity)
	fixture.request(t, "POST", "/auth/logout", fixture.token, nil, 200)
	enabled := true
	_, err = fixture.service.UpdateUser(stale, fixture.admin.ID, model.RBACUserInput{Enabled: &enabled, Version: 1})
	var appErr *response.AppError
	if !errors.As(err, &appErr) || appErr.HTTPStatus != 401 {
		t.Fatalf("revoked request context accepted: %v", err)
	}
	fixture.token = fixture.login(t, "admin", rbacTestPassword)
	identity, err = fixture.service.Authenticate(t.Context(), fixture.token)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := fixture.pool.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(t.Context(), "SELECT pg_advisory_xact_lock(781924036)"); err != nil {
		t.Fatal(err)
	}
	completed := make(chan error, 1)
	go func() {
		_, err := fixture.service.UpdateUser(model.WithUser(t.Context(), identity), fixture.admin.ID, model.RBACUserInput{Enabled: &enabled, Version: 1})
		completed <- err
	}()
	waitRBACLock(t, fixture, "SELECT count(*) FROM pg_locks WHERE NOT granted AND locktype='advisory' AND objid=781924036")
	if _, err := tx.ExecContext(t.Context(), "UPDATE rbac_sessions SET expires_at=statement_timestamp() WHERE user_id=$1", fixture.admin.ID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-completed:
		if !errors.As(err, &appErr) || appErr.HTTPStatus != 401 {
			t.Fatalf("session expired while waiting for write lock was accepted: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("write did not finish")
	}
	t.Log("revoked and lock-wait-expired sessions cannot authorize mutations")
}

func waitRBACLock(t *testing.T, fixture *rbacFixture, query string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var count int
		if err := fixture.pool.QueryRowContext(t.Context(), query).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("expected deterministic lock wait was not observed")
}

func TestRBACReviewLoginRevokeConcurrencyIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	user := fixture.user(t, "concurrentlogin")
	repo := repository.NewRBACRepository(fixture.pool)
	ready := make(chan struct{})
	release := make(chan struct{})
	loginDone := make(chan error, 1)
	revokeDone := make(chan error, 1)
	token := strings.Repeat("a", 64)
	digest := sha256.Sum256([]byte(token))
	go func() {
		_, err := repo.Login(t.Context(), user.Username, hex.EncodeToString(digest[:]), time.Hour, 10, func(string) bool {
			close(ready)
			select {
			case <-release:
				return true
			case <-t.Context().Done():
				return false
			}
		})
		loginDone <- err
	}()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("login did not acquire user row lock")
	}
	go func() { revokeDone <- repo.RevokeSessions(t.Context(), user.ID) }()
	waitRBACLock(t, fixture, "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type='Lock' AND query LIKE 'SELECT id FROM rbac_users WHERE id=%FOR UPDATE'")
	close(release)
	for _, done := range []chan error{loginDone, revokeDone} {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("concurrent operation timed out")
		}
	}
	fixture.request(t, "GET", "/auth/me", token, nil, 401)
	t.Log("revoke waits for in-flight login commit, then removes its new session")
}

func TestRBACReviewCleanupPlanIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	if _, err := fixture.pool.ExecContext(t.Context(), "INSERT INTO rbac_login_attempts(username) SELECT 'pending_'||sequence FROM generate_series(1,20000) sequence; ANALYZE rbac_login_attempts"); err != nil {
		t.Fatal(err)
	}
	rows, err := fixture.pool.QueryContext(t.Context(), "EXPLAIN (ANALYZE,BUFFERS) SELECT username FROM rbac_login_attempts WHERE window_start<statement_timestamp()-interval '1 hour' ORDER BY window_start,username LIMIT 100 FOR UPDATE SKIP LOCKED")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		_, _ = fmt.Fprintln(&plan, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.String(), "rbac_login_attempts_window_idx") {
		t.Fatalf("cleanup did not use expiration index:\n%s", plan.String())
	}
	t.Logf("20k unexpired entries: cleanup uses indexed expiration lookup\n%s", plan.String())
}

func TestRBACReviewLargePermissionSetIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	role := fixture.entry(t, "roles", "large_catalog")
	rows, err := fixture.pool.QueryContext(t.Context(), "INSERT INTO rbac_permissions(code,name) SELECT 'large.'||sequence,'Permission '||sequence FROM generate_series(1,1001) sequence RETURNING id::text")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	fixture.bind(t, "roles", role.ID, 1, ids[:1000]...)
	bound := rbacDecode[[]model.RBACEntry](t, fixture.request(t, "GET", "/rbac/roles/"+role.ID+"/permissions", fixture.token, nil, 200))
	if len(bound) != 1000 {
		t.Fatalf("bound permissions=%d", len(bound))
	}
	fixture.request(t, "PUT", "/rbac/roles/"+role.ID+"/permissions", fixture.token, model.RBACBindingInput{IDs: ids, Version: 2}, 400)
	fixture.bind(t, "roles", role.ID, 2)
	t.Log("1000 permissions assigned atomically; limit enforcement and clearing verified")
}

func TestRBACReviewEveryRouteRequiresAuthenticationIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	router := fixture.server.Config.Handler.(*gin.Engine)
	checked := 0
	for _, route := range router.Routes() {
		if !strings.HasPrefix(route.Path, "/api/v1/") || route.Path == "/api/v1/auth/login" {
			continue
		}
		path := strings.TrimPrefix(route.Path, "/api/v1")
		path = strings.ReplaceAll(path, ":id", "00000000-0000-0000-0000-000000000000")
		path = strings.ReplaceAll(path, ":session_id", "00000000-0000-0000-0000-000000000000")
		path = strings.ReplaceAll(path, ":clusterId", "00000000-0000-0000-0000-000000000000")
		path = strings.ReplaceAll(path, ":name", "default")
		fixture.request(t, route.Method, path, "", map[string]any{}, 401)
		checked++
	}
	if checked != 54 {
		t.Fatalf("unexpected route inventory: %d", checked)
	}
	t.Logf("all %d protected API routes reject anonymous requests", checked)
}
