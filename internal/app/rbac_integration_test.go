//go:build integration

package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"aero-kube/internal/config"
	"aero-kube/internal/database"
	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/service"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const rbacTestPassword = "Integration-password-2026!"

type rbacFixture struct {
	server  *httptest.Server
	pool    *database.DB
	service *service.RBACService
	admin   model.RBACUser
	token   string
}

func appendPGSearchPath(dsn, searchPath string) string {
	trimmed := strings.TrimSpace(dsn)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") {
		sep := "?"
		if strings.Contains(trimmed, "?") {
			sep = "&"
		}
		return trimmed + sep + "search_path=" + searchPath
	}
	return trimmed + " search_path=" + searchPath
}

func newRBACFixture(t *testing.T, options ...service.RBACOptions) *rbacFixture {
	t.Helper()
	dsn := os.Getenv("AERO_KUBE_RBAC_TEST_DSN")
	if dsn == "" {
		t.Skip("AERO_KUBE_RBAC_TEST_DSN is required for real PostgreSQL RBAC tests")
	}
	ctx := t.Context()
	root, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(root.Close)
	secret := make([]byte, 8)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal(err)
	}
	schema := "rbac_test_" + hex.EncodeToString(secret)
	if _, err := root.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := root.Exec(cleanupCtx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pgPool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pgPool.Close()
	for _, file := range []string{"000001_initialize_extensions", "000005_create_outbox_events", "000008_create_rbac", "000009_harden_rbac_lifecycle", "000010_remove_legacy_example"} {
		migration, err := os.ReadFile("../../db/migrations/postgres/" + file + ".up.sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pgPool.Exec(ctx, string(migration)); err != nil {
			t.Fatalf("migration %s: %v", file, err)
		}
	}
	schemaDSN := appendPGSearchPath(dsn, schema+",public")
	db, err := database.Open(ctx, config.DatabaseConfig{Driver: "postgres", DSN: schemaDSN, MaxOpenConns: 10, MinOpenConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	rbac := service.NewRBACService(repository.NewRBACRepository(db), options...)
	admin, err := rbac.Bootstrap(ctx, model.RBACUserInput{Username: "admin", Password: rbacTestPassword})
	if err != nil {
		t.Fatal(err)
	}
	appConfig := newTestConfig()
	if len(options) > 0 {
		appConfig.Auth.SessionTTL = options[0].SessionTTL
		appConfig.Auth.MaxSessions = options[0].MaxSessions
	}
	application := &App{cfg: appConfig, db: db}
	server := httptest.NewServer(application.Router())
	t.Cleanup(server.Close)
	fixture := &rbacFixture{server: server, pool: db, service: rbac, admin: admin}
	fixture.token = fixture.login(t, "admin", rbacTestPassword)
	return fixture
}

func (fixture *rbacFixture) request(t *testing.T, method, path, token string, body any, want int) []byte {
	t.Helper()
	var payload []byte
	var err error
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	request, err := http.NewRequestWithContext(t.Context(), method, fixture.server.URL+"/api/v1"+path, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Request-ID", "rbac-integration")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	result, err := fixture.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Body.Close() }()
	data, err := io.ReadAll(result.Body)
	if err != nil {
		t.Fatal(err)
	}
	if result.StatusCode != want {
		t.Fatalf("%s %s: status %d want %d body %s", method, path, result.StatusCode, want, data)
	}
	if bytes.Contains(data, []byte("password_hash")) || bytes.Contains(data, []byte(rbacTestPassword)) {
		t.Fatal("credentials leaked in response")
	}
	return data
}

func rbacDecode[T any](t *testing.T, data []byte) T {
	t.Helper()
	var result T
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
	return result
}

func (fixture *rbacFixture) login(t *testing.T, username, password string) string {
	t.Helper()
	data := fixture.request(t, "POST", "/auth/login", "", model.RBACLogin{Username: username, Password: password}, 200)
	return rbacDecode[model.RBACSession](t, data).AccessToken
}

func (fixture *rbacFixture) user(t *testing.T, username string) model.RBACUser {
	t.Helper()
	required := false
	data := fixture.request(t, "POST", "/rbac/users", fixture.token, model.RBACUserInput{Username: username, Password: rbacTestPassword, MustChangePassword: &required}, 200)
	return rbacDecode[model.RBACUser](t, data)
}

func (fixture *rbacFixture) entry(t *testing.T, kind, code string) model.RBACEntry {
	t.Helper()
	data := fixture.request(t, "POST", "/rbac/"+kind, fixture.token, model.RBACEntryInput{Code: code, Name: code}, 200)
	return rbacDecode[model.RBACEntry](t, data)
}

func (fixture *rbacFixture) bind(t *testing.T, kind, id string, version int64, ids ...string) {
	t.Helper()
	target := "permissions"
	if kind == "users" {
		target = "roles"
	}
	if ids == nil {
		ids = []string{}
	}
	fixture.request(t, "PUT", "/rbac/"+kind+"/"+id+"/"+target, fixture.token, model.RBACBindingInput{Version: version, IDs: ids}, 200)
}

func (fixture *rbacFixture) permissions(t *testing.T) map[string]string {
	t.Helper()
	data := fixture.request(t, "GET", "/rbac/permissions?page_size=100", fixture.token, nil, 200)
	page := rbacDecode[model.RBACPage[model.RBACEntry]](t, data)
	result := make(map[string]string)
	for _, entry := range page.Items {
		result[entry.Code] = entry.ID
	}
	return result
}

func TestRBACLifecycleIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	permissions := fixture.permissions(t)
	reader := fixture.user(t, "reader")
	role := fixture.entry(t, "roles", "reader")
	fixture.bind(t, "roles", role.ID, 1, permissions["rbac.permissions.read"])
	fixture.bind(t, "users", reader.ID, 1, role.ID)
	token := fixture.login(t, "reader", rbacTestPassword)
	fixture.request(t, "GET", "/rbac/permissions", "", nil, 401)
	fixture.request(t, "GET", "/rbac/permissions", "bad-token", nil, 401)
	fixture.request(t, "GET", "/rbac/permissions", token, nil, 200)
	fixture.request(t, "POST", "/rbac/permissions", token, model.RBACEntryInput{Code: "forbidden.read", Name: "Forbidden"}, 403)
	fixture.request(t, "GET", "/rbac/users", token, nil, 403)
	me := rbacDecode[model.RBACIdentity](t, fixture.request(t, "GET", "/auth/me", token, nil, 200))
	if len(me.Permissions) != 1 || me.Permissions[0] != "rbac.permissions.read" || len(me.Roles) != 1 {
		t.Fatalf("identity=%+v", me)
	}
	effective := rbacDecode[[]string](t, fixture.request(t, "GET", "/rbac/users/"+reader.ID+"/permissions", fixture.token, nil, 200))
	if len(effective) != 1 || effective[0] != "rbac.permissions.read" {
		t.Fatalf("effective permissions=%v", effective)
	}
	fixture.bind(t, "roles", role.ID, 2, permissions["rbac.permissions.read"], permissions["rbac.permissions.write"])
	created := fixture.request(t, "POST", "/rbac/permissions", token, model.RBACEntryInput{Code: "integration.resource.read", Name: "Integration resource"}, 200)
	permission := rbacDecode[model.RBACEntry](t, created)
	var author string
	if err := fixture.pool.QueryRowContext(t.Context(), "SELECT actor_id::text FROM rbac_audit_logs WHERE target_id=$1 AND action='permissions.create'", permission.Code).Scan(&author); err != nil {
		t.Fatal(err)
	}
	if author != reader.ID {
		t.Fatalf("audit actor=%s want %s", author, reader.ID)
	}
	fixture.bind(t, "roles", role.ID, 3)
	fixture.request(t, "GET", "/rbac/permissions", token, nil, 403)
	fixture.bind(t, "roles", role.ID, 4, permissions["rbac.permissions.read"])
	fixture.request(t, "GET", "/rbac/permissions", token, nil, 200)
	fixture.request(t, "PUT", "/rbac/roles/"+role.ID, fixture.token, map[string]any{"name": "reader", "enabled": false, "version": 5}, 200)
	fixture.request(t, "GET", "/rbac/permissions", token, nil, 403)
	fixture.request(t, "PUT", "/rbac/roles/"+role.ID, fixture.token, map[string]any{"name": "reader", "enabled": true, "version": 6}, 200)
	fixture.request(t, "GET", "/rbac/permissions", token, nil, 200)
	fixture.request(t, "PUT", "/rbac/users/"+reader.ID, fixture.token, map[string]any{"display_name": "Reader", "enabled": false, "version": 2}, 200)
	fixture.request(t, "GET", "/auth/me", token, nil, 401)
	fixture.request(t, "POST", "/auth/login", "", model.RBACLogin{Username: "reader", Password: rbacTestPassword}, 401)
	fixture.request(t, "PUT", "/rbac/users/"+reader.ID, fixture.token, map[string]any{"display_name": "Reader", "enabled": true, "version": 3}, 200)
	fixture.request(t, "GET", "/auth/me", token, nil, 401)
	token = fixture.login(t, "reader", rbacTestPassword)
	fixture.request(t, "DELETE", "/rbac/users/"+reader.ID+"/sessions", fixture.token, map[string]any{"version": 4}, 200)
	fixture.request(t, "GET", "/auth/me", token, nil, 401)
	token = fixture.login(t, "reader", rbacTestPassword)
	fixture.request(t, "POST", "/auth/logout", token, nil, 200)
	fixture.request(t, "GET", "/auth/me", token, nil, 401)
	token = fixture.login(t, "reader", rbacTestPassword)
	required := false
	fixture.request(t, "PUT", "/rbac/users/"+reader.ID+"/password", fixture.token, model.RBACPasswordInput{NewPassword: "New-integration-password!", Version: 4, MustChangePassword: &required}, 200)
	fixture.request(t, "GET", "/auth/me", token, nil, 401)
	fixture.request(t, "POST", "/auth/login", "", model.RBACLogin{Username: "reader", Password: rbacTestPassword}, 401)
	token = fixture.login(t, "reader", "New-integration-password!")
	fixture.request(t, "PUT", "/auth/password", token, model.RBACPasswordInput{CurrentPassword: "wrong", NewPassword: rbacTestPassword, Version: 5}, 401)
	fixture.request(t, "PUT", "/auth/password", token, model.RBACPasswordInput{CurrentPassword: "New-integration-password!", NewPassword: rbacTestPassword, Version: 5}, 200)
	fixture.request(t, "GET", "/auth/me", token, nil, 401)
	token = fixture.login(t, "reader", rbacTestPassword)
	fixture.request(t, "DELETE", "/rbac/users/"+reader.ID, fixture.token, map[string]any{"version": 6}, 200)
	fixture.request(t, "GET", "/auth/me", token, nil, 401)
	fixture.request(t, "GET", "/rbac/users/"+reader.ID, fixture.token, nil, 404)
	fixture.request(t, "DELETE", "/rbac/roles/"+role.ID, fixture.token, map[string]any{"version": 7}, 200)
	audits := rbacDecode[model.RBACPage[model.RBACAudit]](t, fixture.request(t, "GET", "/rbac/audit-logs?page_size=100", fixture.token, nil, 200))
	if audits.Total < 15 || audits.Items[0].RequestID != "rbac-integration" {
		t.Fatalf("audits=%+v", audits)
	}
	t.Logf("real HTTP + PostgreSQL lifecycle completed; persisted audit records=%d", audits.Total)
}

func TestRBACSafetyIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	ctx := t.Context()
	if _, err := fixture.service.Bootstrap(ctx, model.RBACUserInput{Username: "another", Password: rbacTestPassword}); err == nil {
		t.Fatal("second bootstrap succeeded")
	}
	fixture.request(t, "PUT", "/rbac/users/"+fixture.admin.ID, fixture.token, map[string]any{"display_name": "Admin", "enabled": false, "version": 1}, 409)
	fixture.request(t, "DELETE", "/rbac/users/"+fixture.admin.ID, fixture.token, map[string]any{"version": 1}, 409)
	fixture.request(t, "PUT", "/rbac/users/"+fixture.admin.ID+"/roles", fixture.token, model.RBACBindingInput{Version: 1, IDs: []string{}}, 409)
	fixture.request(t, "GET", "/auth/me", fixture.token, nil, 200)
	me := rbacDecode[model.RBACIdentity](t, fixture.request(t, "GET", "/auth/me", fixture.token, nil, 200))
	adminRole := me.Roles[0]
	fixture.request(t, "DELETE", "/rbac/roles/"+adminRole.ID, fixture.token, map[string]any{"version": 1}, 409)
	fixture.request(t, "PUT", "/rbac/roles/"+adminRole.ID+"/permissions", fixture.token, model.RBACBindingInput{Version: 1, IDs: []string{}}, 409)
	permissions := fixture.permissions(t)
	fixture.request(t, "DELETE", "/rbac/permissions/"+permissions["rbac.permissions.read"], fixture.token, map[string]any{"version": 1}, 409)
	user := fixture.user(t, "operator")
	fixture.request(t, "POST", "/rbac/users", fixture.token, model.RBACUserInput{Username: "OPERATOR", Password: rbacTestPassword}, 409)
	fixture.request(t, "GET", "/rbac/users/not-a-uuid", fixture.token, nil, 400)
	fixture.request(t, "GET", "/rbac/users/00000000-0000-0000-0000-000000000000", fixture.token, nil, 404)
	fixture.request(t, "GET", "/rbac/users?page_size=101", fixture.token, nil, 400)
	fixture.request(t, "GET", "/rbac/users?page=-1", fixture.token, nil, 400)
	fixture.request(t, "POST", "/rbac/users", fixture.token, map[string]any{"username": "invalid", "password": rbacTestPassword, "is_admin": true}, 400)
	fixture.request(t, "PUT", "/rbac/users/"+user.ID, fixture.token, map[string]any{"enabled": true, "version": 99}, 409)
	role := fixture.entry(t, "roles", "operator")
	fixture.bind(t, "roles", role.ID, 1, permissions["rbac.users.write"], permissions["rbac.roles.write"], permissions["rbac.permissions.read"])
	fixture.bind(t, "users", user.ID, 1, role.ID)
	token := fixture.login(t, "operator", rbacTestPassword)
	fixture.request(t, "PUT", "/rbac/users/"+user.ID+"/roles", token, model.RBACBindingInput{Version: 2, IDs: []string{adminRole.ID}}, 403)
	fixture.request(t, "PUT", "/rbac/users/"+fixture.admin.ID+"/password", token, model.RBACPasswordInput{Version: 1, NewPassword: "Cannot-reset-admin!"}, 403)
	fixture.request(t, "PUT", "/rbac/roles/"+role.ID+"/permissions", token, model.RBACBindingInput{Version: 2, IDs: []string{permissions["rbac.permissions.write"]}}, 403)
	fixture.request(t, "PUT", "/rbac/roles/"+role.ID+"/permissions", fixture.token, model.RBACBindingInput{Version: 2, IDs: []string{permissions["rbac.permissions.read"], permissions["rbac.permissions.read"]}}, 400)
	fixture.request(t, "PUT", "/rbac/roles/"+role.ID+"/permissions", fixture.token, model.RBACBindingInput{Version: 2, IDs: []string{permissions["rbac.permissions.write"], "00000000-0000-0000-0000-000000000000"}}, 404)
	fixture.request(t, "GET", "/rbac/permissions", token, nil, 200)
	fixture.request(t, "POST", "/rbac/permissions", token, model.RBACEntryInput{Code: "forbidden.read", Name: "Forbidden"}, 403)
	fixture.request(t, "DELETE", "/rbac/roles/"+role.ID, fixture.token, map[string]any{"version": 2}, 409)
	custom := fixture.entry(t, "permissions", "custom.read")
	fixture.bind(t, "roles", role.ID, 2, custom.ID)
	fixture.request(t, "DELETE", "/rbac/permissions/"+custom.ID, fixture.token, map[string]any{"version": 1}, 409)
	fixture.request(t, "PUT", "/rbac/permissions/"+custom.ID, fixture.token, map[string]any{"name": "Custom", "enabled": false, "version": 1}, 200)
	identity := rbacDecode[model.RBACIdentity](t, fixture.request(t, "GET", "/auth/me", token, nil, 200))
	if len(identity.Permissions) != 0 {
		t.Fatalf("disabled permission present: %+v", identity)
	}
	fixture.bind(t, "roles", role.ID, 3)
	fixture.request(t, "DELETE", "/rbac/permissions/"+custom.ID, fixture.token, map[string]any{"version": 2}, 200)
	for attempt := range 5 {
		fixture.request(t, "POST", "/auth/login", "", model.RBACLogin{Username: "missing", Password: fmt.Sprintf("incorrect-%d", attempt)}, 401)
	}
	fixture.request(t, "POST", "/auth/login", "", model.RBACLogin{Username: "missing", Password: rbacTestPassword}, 429)
	if _, err := fixture.pool.ExecContext(ctx, "UPDATE rbac_login_attempts SET window_start=now()-interval '16 minutes' WHERE username='missing'"); err != nil {
		t.Fatal(err)
	}
	fixture.request(t, "POST", "/auth/login", "", model.RBACLogin{Username: "missing", Password: rbacTestPassword}, 401)
	if _, err := fixture.pool.ExecContext(ctx, "UPDATE rbac_sessions SET expires_at=now()-interval '1 second' WHERE user_id=$1", user.ID); err != nil {
		t.Fatal(err)
	}
	fixture.request(t, "GET", "/auth/me", token, nil, 401)
	var hash string
	if err := fixture.pool.QueryRowContext(ctx, "SELECT token_hash FROM rbac_sessions WHERE user_id=$1", fixture.admin.ID).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if hash == fixture.token || len(hash) != 64 {
		t.Fatal("session storage is not hashed")
	}
	t.Log("last-admin, built-in protection, delegation bounds, version conflicts, binding rollback, throttling and expiry verified")
}

func TestRBACConcurrentAdminProtectionIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	other := fixture.user(t, "otheradmin")
	me := rbacDecode[model.RBACIdentity](t, fixture.request(t, "GET", "/auth/me", fixture.token, nil, 200))
	fixture.bind(t, "users", other.ID, 1, me.Roles[0].ID)
	disabled := false
	var wait sync.WaitGroup
	results := make(chan error, 2)
	otherToken := fixture.login(t, "otheradmin", rbacTestPassword)
	identities := map[string]model.UserContext{}
	for id, token := range map[string]string{fixture.admin.ID: fixture.token, other.ID: otherToken} {
		identity, err := fixture.service.Authenticate(t.Context(), token)
		if err != nil {
			t.Fatal(err)
		}
		identities[id] = identity
	}
	for _, user := range []model.RBACUser{fixture.admin, {ID: other.ID, Username: other.Username, Version: 2}} {
		wait.Go(func() {
			ctx := model.WithUser(t.Context(), identities[user.ID])
			_, err := fixture.service.UpdateUser(ctx, user.ID, model.RBACUserInput{Enabled: &disabled, Version: user.Version})
			results <- err
		})
	}
	wait.Wait()
	close(results)
	succeeded, failed := 0, 0
	for err := range results {
		if err == nil {
			succeeded++
		} else {
			failed++
		}
	}
	if succeeded != 1 || failed != 1 {
		t.Fatalf("success=%d failure=%d", succeeded, failed)
	}
	count, err := repository.NewRBACRepository(fixture.pool).AdminCount(t.Context())
	if err != nil || count != 1 {
		t.Fatalf("active admins=%d err=%v", count, err)
	}
	t.Log("two concurrent self-demotions leave exactly one active superadmin")
}

func TestRBACGatewayHeaderCannotAuthenticateIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	request, err := http.NewRequestWithContext(t.Context(), "GET", fixture.server.URL+"/api/v1/rbac/users", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-User-ID", fixture.admin.ID)
	request.Header.Set("X-User-Role", "superadmin")
	result, err := fixture.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Body.Close() }()
	if result.StatusCode != 401 {
		t.Fatalf("forged headers accepted: %d", result.StatusCode)
	}
}

func TestRBACMultiRoleAndMigrationIntegration(t *testing.T) {
	fixture := newRBACFixture(t)
	permissions := fixture.permissions(t)
	user := fixture.user(t, "multiuser")
	first := fixture.entry(t, "roles", "first")
	second := fixture.entry(t, "roles", "second")
	fixture.bind(t, "roles", first.ID, 1, permissions["rbac.permissions.read"])
	fixture.bind(t, "roles", second.ID, 1, permissions["rbac.permissions.read"], permissions["rbac.permissions.write"])
	fixture.bind(t, "users", user.ID, 1, first.ID, second.ID)
	token := fixture.login(t, "multiuser", rbacTestPassword)
	identity := rbacDecode[model.RBACIdentity](t, fixture.request(t, "GET", "/auth/me", token, nil, 200))
	if len(identity.Roles) != 2 || len(identity.Permissions) != 2 {
		t.Fatalf("multi-role union=%+v", identity)
	}
	fixture.bind(t, "users", user.ID, 2, first.ID)
	fixture.request(t, "GET", "/rbac/permissions", token, nil, 200)
	fixture.request(t, "POST", "/rbac/permissions", token, model.RBACEntryInput{Code: "forbidden.read", Name: "Forbidden"}, 403)
	page := rbacDecode[model.RBACPage[model.RBACUser]](t, fixture.request(t, "GET", "/rbac/users?search=multi&page_size=1&enabled=true", fixture.token, nil, 200))
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != user.ID {
		t.Fatalf("filtered users=%+v", page)
	}
	for _, migrationFile := range []string{"000009_harden_rbac_lifecycle.down", "000008_create_rbac.down", "000008_create_rbac.up", "000009_harden_rbac_lifecycle.up"} {
		migration, err := os.ReadFile("../../db/migrations/postgres/" + migrationFile + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.pool.ExecContext(t.Context(), string(migration)); err != nil {
			t.Fatalf("migration %s: %v", migrationFile, err)
		}
	}
	var count int
	if err := fixture.pool.QueryRowContext(t.Context(), "SELECT count(*) FROM rbac_permissions WHERE builtin").Scan(&count); err != nil || count != 7 {
		t.Fatalf("reapplied migration permissions=%d err=%v", count, err)
	}
}
