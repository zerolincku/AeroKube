package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"aero-kube/internal/config"
	"aero-kube/pkg/cache"
	"aero-kube/pkg/queue"

	"github.com/gin-gonic/gin"
)

func newTestConfig() *config.Config {
	return &config.Config{
		Server: config.ServerConfig{
			Addr:              ":8080",
			Mode:              gin.TestMode,
			ReadHeaderTimeout: 5 * time.Second,
			ShutdownTimeout:   5 * time.Second,
			TrustedProxies:    []string{},
		},
		Database: config.DatabaseConfig{
			DSN:                    "postgres://mock:mock@localhost:5432/mock?sslmode=disable",
			MigrationsDir:          "db/migrations",
			MaxOpenConns:           10,
			MinOpenConns:           1,
			BackgroundMaxOpenConns: 5,
			BackgroundMinOpenConns: 1,
			MaxConnLifetime:        time.Hour,
			MaxConnIdleTime:        30 * time.Minute,
		},
		Cache: config.CacheConfig{
			Provider:        "pg",
			CleanupInterval: time.Minute,
		},
		Queue: config.QueueConfig{
			Provider:          "pg",
			DefaultQueue:      "default",
			VisibilityTimeout: 30 * time.Second,
		},
		Lock: config.LockConfig{DefaultTTL: 30 * time.Second},
		Log:  config.LogConfig{Level: "info"},
	}
}

func TestRouterRealRoutes_Healthz(t *testing.T) {
	gin.SetMode(gin.TestMode)

	app := &App{
		cfg: newTestConfig(),
	}
	r := app.Router()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", w.Code)
	}

	var res struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal healthz body: %v", err)
	}
	if res.Status != "ok" {
		t.Fatalf("healthz status = %s, want ok", res.Status)
	}
}

func TestRouterRealRoutes_Readyz_AllUp(t *testing.T) {
	gin.SetMode(gin.TestMode)

	app := &App{
		cfg:      newTestConfig(),
		dbPinger: func(context.Context) error { return nil },
		cacheRuntime: cache.NewRuntimeWithPinger(nil, func(context.Context) error {
			return nil
		}),
		queueRuntime: queue.NewRuntimeWithPinger(nil, nil, func(context.Context) error {
			return nil
		}),
	}
	r := app.Router()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("readyz status = %d, want 200", w.Code)
	}

	var res struct {
		Status     string            `json:"status"`
		Components map[string]string `json:"components"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal readyz body: %v", err)
	}
	if res.Status != "ready" {
		t.Fatalf("readyz status = %s, want ready", res.Status)
	}
	if res.Components["database"] != "up" || res.Components["cache"] != "up" || res.Components["queue"] != "up" {
		t.Fatalf("expected all components up, got %#v", res.Components)
	}
}

func TestRouterRealRoutes_Readyz_ComponentDown(t *testing.T) {
	gin.SetMode(gin.TestMode)

	app := &App{
		cfg: newTestConfig(),
		dbPinger: func(context.Context) error {
			return errors.New("connection refused")
		},
		cacheRuntime: cache.NewRuntimeWithPinger(nil, func(context.Context) error {
			return nil
		}),
		queueRuntime: queue.NewRuntimeWithPinger(nil, nil, func(context.Context) error {
			return nil
		}),
	}
	r := app.Router()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz status = %d, want 503", w.Code)
	}

	var res struct {
		Status     string            `json:"status"`
		Components map[string]string `json:"components"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal readyz body: %v", err)
	}
	if res.Status != "not_ready" {
		t.Fatalf("readyz status = %s, want not_ready", res.Status)
	}
	if res.Components["database"] != "down: connection refused" {
		t.Fatalf("database component = %s, want down message", res.Components["database"])
	}
}

func TestRouterRealRoutes_Metrics(t *testing.T) {
	gin.SetMode(gin.TestMode)

	app := &App{
		cfg: newTestConfig(),
	}
	r := app.Router()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("metrics status = %d, want 200", w.Code)
	}
}

func TestCheckReadiness(t *testing.T) {
	ctx := context.Background()

	t.Run("nil app returns true with empty components", func(t *testing.T) {
		var nilApp *App
		ready, comps := nilApp.CheckReadiness(ctx)
		if !ready || len(comps) != 0 {
			t.Fatalf("ready = %v, comps = %#v", ready, comps)
		}
	})

	t.Run("all components healthy", func(t *testing.T) {
		app := &App{
			dbPinger:   func(context.Context) error { return nil },
			bgDbPinger: func(context.Context) error { return nil },
			cacheRuntime: cache.NewRuntimeWithPinger(nil, func(context.Context) error {
				return nil
			}),
			queueRuntime: queue.NewRuntimeWithPinger(nil, nil, func(context.Context) error {
				return nil
			}),
		}
		ready, comps := app.CheckReadiness(ctx)
		if !ready {
			t.Fatal("expected ready to be true")
		}
		if comps["database"] != "up" || comps["background_database"] != "up" || comps["cache"] != "up" || comps["queue"] != "up" {
			t.Fatalf("unexpected components: %#v", comps)
		}
	})

	t.Run("database failure", func(t *testing.T) {
		app := &App{
			dbPinger: func(context.Context) error { return errors.New("db down") },
		}
		ready, comps := app.CheckReadiness(ctx)
		if ready {
			t.Fatal("expected ready to be false")
		}
		if comps["database"] != "down: db down" {
			t.Fatalf("database status = %s", comps["database"])
		}
	})

	t.Run("background database failure", func(t *testing.T) {
		app := &App{
			dbPinger:   func(context.Context) error { return nil },
			bgDbPinger: func(context.Context) error { return errors.New("bg db down") },
		}
		ready, comps := app.CheckReadiness(ctx)
		if ready {
			t.Fatal("expected ready to be false")
		}
		if comps["background_database"] != "down: bg db down" {
			t.Fatalf("background_database status = %s", comps["background_database"])
		}
	})

	t.Run("cache failure", func(t *testing.T) {
		app := &App{
			dbPinger: func(context.Context) error { return nil },
			cacheRuntime: cache.NewRuntimeWithPinger(nil, func(context.Context) error {
				return errors.New("redis timeout")
			}),
		}
		ready, comps := app.CheckReadiness(ctx)
		if ready {
			t.Fatal("expected ready to be false")
		}
		if comps["cache"] != "down: redis timeout" {
			t.Fatalf("cache status = %s", comps["cache"])
		}
	})

	t.Run("queue failure", func(t *testing.T) {
		app := &App{
			dbPinger: func(context.Context) error { return nil },
			queueRuntime: queue.NewRuntimeWithPinger(nil, nil, func(context.Context) error {
				return errors.New("rabbitmq closed")
			}),
		}
		ready, comps := app.CheckReadiness(ctx)
		if ready {
			t.Fatal("expected ready to be false")
		}
		if comps["queue"] != "down: rabbitmq closed" {
			t.Fatalf("queue status = %s", comps["queue"])
		}
	})
}
