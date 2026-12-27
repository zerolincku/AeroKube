package cache

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"aero-kube/internal/config"

	"github.com/alicebob/miniredis/v2"
)

func TestNewRuntimeMemory(t *testing.T) {
	rt, err := NewRuntime(t.Context(), config.CacheConfig{Provider: "memory"}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rt == nil || rt.Store == nil {
		t.Fatal("expected non-nil runtime and memory store")
	}
	if err := rt.Ping(t.Context()); err != nil {
		t.Fatalf("unexpected ping error: %v", err)
	}
	rt.Close()
}

func TestNewRuntimePG(t *testing.T) {
	ctx := t.Context()
	cfg := config.CacheConfig{
		Provider: "pg",
	}
	rt, err := NewRuntime(ctx, cfg, &sql.DB{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rt == nil || rt.Store == nil {
		t.Fatal("expected non-nil runtime and store")
	}
	rt.Close()
}

func TestNewRuntimePGRequiresPool(t *testing.T) {
	t.Parallel()

	_, err := NewRuntime(t.Context(), config.CacheConfig{Provider: "pg"}, nil)
	if err == nil || err.Error() != "postgres cache pool is required" {
		t.Fatalf("NewRuntime() error = %v, want postgres cache pool is required", err)
	}
}

func TestNewRuntimeRedis(t *testing.T) {
	ctx := t.Context()
	server := miniredis.RunT(t)

	cfg := config.CacheConfig{
		Provider: "redis",
		Redis: config.RedisConfig{
			Addr: server.Addr(),
		},
	}
	rt, err := NewRuntime(ctx, cfg, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rt == nil || rt.Store == nil {
		t.Fatal("expected non-nil runtime and store")
	}
	rt.Close()
}

func TestNewRuntimeRedisError(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	cfg := config.CacheConfig{
		Provider: "redis",
		Redis: config.RedisConfig{
			Addr: "127.0.0.1:6379",
		},
	}
	_, err := NewRuntime(ctx, cfg, nil)
	if err == nil {
		t.Fatal("expected connection error")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestNewRuntimeUnsupported(t *testing.T) {
	ctx := t.Context()
	cfg := config.CacheConfig{
		Provider: "invalid",
	}
	_, err := NewRuntime(ctx, cfg, nil)
	if err == nil {
		t.Fatal("expected error with unsupported provider")
	}
}

func TestRuntimeCloseNil(_ *testing.T) {
	var rt *Runtime
	// should not panic
	rt.Close()

	rt = &Runtime{}
	rt.Close()
}
