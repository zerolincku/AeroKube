package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aero-kube/internal/config"
	"aero-kube/internal/database"
	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/service"
)

func TestSQLiteFullAppE2E(t *testing.T) {
	ctx := t.Context()
	cfg := &config.Config{
		Server: config.ServerConfig{
			Addr: ":0", Mode: "test", ReadHeaderTimeout: 5 * time.Second, ShutdownTimeout: 5 * time.Second,
		},
		Database: config.DatabaseConfig{
			Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "e2e.db"),
			MaxOpenConns: 10, MinOpenConns: 1, BackgroundMaxOpenConns: 2, BackgroundMinOpenConns: 1,
			MaxConnLifetime: time.Hour, MaxConnIdleTime: 30 * time.Minute,
		},
		Cache:   config.CacheConfig{Provider: "memory", CleanupInterval: time.Minute},
		Lock:    config.LockConfig{DefaultTTL: 30 * time.Second},
		Log:     config.LogConfig{Level: "info"},
		Auth:    config.AuthConfig{SessionTTL: time.Hour, MaxSessions: 5},
		Cluster: config.ClusterConfig{SyncInterval: 0, RequestTimeout: 5 * time.Second},
	}

	db, err := database.Open(ctx, cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.RunMigrationsOnDB(db, ""); err != nil {
		t.Fatal(err)
	}
	rbacSvc := service.NewRBACService(repository.NewRBACRepository(db), service.RBACOptions{SessionTTL: time.Hour, MaxSessions: 5})
	if _, err := rbacSvc.Bootstrap(ctx, model.RBACUserInput{Username: "admin", DisplayName: "Admin", Password: "Strong-password-2026!"}); err != nil {
		t.Fatal(err)
	}

	application, err := New(ctx, cfg, db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(application.Close)
	router := application.Router()

	req := func(method, path, token string, body any, want int) []byte {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequestWithContext(ctx, method, path, &buf)
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s status=%d want=%d body=%s", method, path, w.Code, want, w.Body.String())
		}
		return w.Body.Bytes()
	}

	req(http.MethodGet, "/healthz", "", nil, http.StatusOK)
	req(http.MethodGet, "/readyz", "", nil, http.StatusOK)
	metricsBody := string(req(http.MethodGet, "/metrics", "", nil, http.StatusOK))
	if !strings.Contains(metricsBody, `app_db_pool_max_conns{pool="main"}`) {
		t.Fatalf("missing main pool metric in /metrics")
	}

	loginRaw := req(http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": "admin", "password": "Strong-password-2026!",
	}, http.StatusOK)
	var loginResp struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(loginRaw, &loginResp); err != nil || loginResp.AccessToken == "" {
		t.Fatalf("unexpected login response: %s", loginRaw)
	}

	meRaw := req(http.MethodGet, "/api/v1/auth/me", loginResp.AccessToken, nil, http.StatusOK)
	if !strings.Contains(string(meRaw), `"superadmin"`) {
		t.Fatalf("unexpected /auth/me response: %s", meRaw)
	}

	req(http.MethodGet, "/api/v1/clusters", loginResp.AccessToken, nil, http.StatusOK)
	req(http.MethodGet, "/api/v1/rbac/audit-logs?search=admin", loginResp.AccessToken, nil, http.StatusOK)
	resRaw := req(http.MethodGet, "/api/v1/resource-catalog", loginResp.AccessToken, nil, http.StatusOK)
	if !strings.Contains(string(resRaw), "nvidia.com/gpu") {
		t.Fatalf("expected seeded nvidia.com/gpu in /resource-catalog: %s", resRaw)
	}
	req(http.MethodGet, "/api/v1/ai/runtime", loginResp.AccessToken, nil, http.StatusOK)
}
