//go:build integration

package cache

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aero-kube/internal/config"
	"aero-kube/internal/database"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostgresCacheIntegration(t *testing.T) {
	ctx, store, pool := setupPostgresCacheIntegration(t)

	prefix := "test:" + time.Now().Format("20060102150405.000000000") + ":"
	cleanupCachePrefix(t, ctx, pool, prefix)
	want := cachePayload{Name: "postgres", Age: 42}

	if err := store.Set(ctx, prefix+"get", want, time.Minute); err != nil {
		t.Fatalf("set cache: %v", err)
	}
	var got cachePayload
	found, err := store.Get(ctx, prefix+"get", &got)
	if err != nil {
		t.Fatalf("get cache: %v", err)
	}
	if !found || got != want {
		t.Fatalf("get cache mismatch: found=%v got=%+v want=%+v", found, got, want)
	}

	if err := store.Set(ctx, prefix+"take", want, time.Minute); err != nil {
		t.Fatalf("set take cache: %v", err)
	}
	found, err = store.Take(ctx, prefix+"take", &got)
	if err != nil {
		t.Fatalf("take cache: %v", err)
	}
	if !found || got != want {
		t.Fatalf("take cache mismatch: found=%v got=%+v want=%+v", found, got, want)
	}
	found, err = store.Get(ctx, prefix+"take", &got)
	if err != nil {
		t.Fatalf("get taken cache: %v", err)
	}
	if found {
		t.Fatal("expected cache miss after take")
	}

	if err := store.Set(ctx, prefix+"delete", want, time.Minute); err != nil {
		t.Fatalf("set delete cache: %v", err)
	}
	if err := store.Delete(ctx, prefix+"delete"); err != nil {
		t.Fatalf("delete cache: %v", err)
	}
	found, err = store.Get(ctx, prefix+"delete", &got)
	if err != nil {
		t.Fatalf("get deleted cache: %v", err)
	}
	if found {
		t.Fatal("expected cache miss after delete")
	}

	if err := store.Set(ctx, prefix+"expired", want, time.Millisecond); err != nil {
		t.Fatalf("set expiring cache: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	found, err = store.Get(ctx, prefix+"expired", &got)
	if err != nil {
		t.Fatalf("get expired cache: %v", err)
	}
	if found {
		t.Fatal("expected cache miss after ttl")
	}
	res, err := pool.Exec(ctx, "DELETE FROM app_runtime.cache_entries WHERE key = $1 AND expires_at <= now()", prefix+"expired")
	if err != nil {
		t.Fatalf("cleanup expired cache: %v", err)
	}
	deleted := res.RowsAffected()
	if deleted == 0 {
		t.Fatal("expected cleanup to delete expired cache entry")
	}

	if got := countCacheEntries(ctx, t, pool, prefix+"expired"); got != 0 {
		t.Fatalf("expected expired cache entry to be deleted, got %d", got)
	}
}

func TestPostgresCacheValidationIntegration(t *testing.T) {
	ctx, store, _ := setupPostgresCacheIntegration(t)

	if err := store.Set(ctx, "", cachePayload{}, time.Minute); err == nil {
		t.Fatal("expected empty key error")
	}
	if err := store.Set(ctx, "key", cachePayload{}, 0); err == nil {
		t.Fatal("expected zero ttl error")
	}
	if err := store.Set(ctx, "key", cachePayload{}, -time.Second); err == nil {
		t.Fatal("expected negative ttl error")
	}
	if _, err := store.Get(ctx, "", &cachePayload{}); err == nil {
		t.Fatal("expected empty get key error")
	}
	if _, err := store.Take(ctx, "", &cachePayload{}); err == nil {
		t.Fatal("expected empty take key error")
	}
	if err := store.Delete(ctx, ""); err == nil {
		t.Fatal("expected empty delete key error")
	}
}

func TestPostgresCacheStartCleanupIntegration(t *testing.T) {
	ctx, store, pool := setupPostgresCacheIntegration(t)

	prefix := "cleanup:" + time.Now().Format("20060102150405.000000000") + ":"
	cleanupCachePrefix(t, ctx, pool, prefix)
	key := prefix + "expired"
	if err := store.Set(ctx, key, cachePayload{Name: "cleanup"}, time.Millisecond); err != nil {
		t.Fatalf("set expiring cache: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	if got := countCacheEntries(ctx, t, pool, key); got != 1 {
		t.Fatalf("expected expired row to remain before cleanup, got %d", got)
	}

	noopCtx, noopCancel := context.WithCancel(ctx)
	store.StartCleanup(noopCtx, 0)
	time.Sleep(20 * time.Millisecond)
	noopCancel()
	if got := countCacheEntries(ctx, t, pool, key); got != 1 {
		t.Fatalf("zero interval cleanup should not delete rows, got %d", got)
	}

	cleanupCtx, cleanupCancel := context.WithCancel(ctx)
	defer cleanupCancel()
	store.StartCleanup(cleanupCtx, 5*time.Millisecond)
	waitForCacheEntryCount(ctx, t, pool, key, 0)
}

func setupPostgresCacheIntegration(t *testing.T) (context.Context, *PostgresCache, *pgxpool.Pool) {
	t.Helper()

	dsn := os.Getenv("AERO_KUBE_POSTGRES_CACHE_TEST_DSN")
	if dsn == "" {
		t.Skip("set AERO_KUBE_POSTGRES_CACHE_TEST_DSN to run Postgres cache integration test")
	}

	migrationsDir := filepath.Join("..", "..", "db", "migrations", "postgres")
	if err := database.RunMigrations(config.DatabaseConfig{Driver: "postgres", DSN: dsn, MigrationsDir: migrationsDir}); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	ctx := t.Context()
	db, err := database.Open(ctx, config.DatabaseConfig{Driver: "postgres", DSN: dsn})
	if err != nil {
		t.Fatalf("open postgres db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("open postgres pool: %v", err)
	}
	t.Cleanup(pool.Close)

	return ctx, NewPostgresCache(SQLDBTX(db.SQLDB())), pool
}

func countCacheEntries(ctx context.Context, t *testing.T, pool *pgxpool.Pool, key string) int64 {
	t.Helper()

	var count int64
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM app_runtime.cache_entries WHERE key = $1", key).Scan(&count); err != nil {
		t.Fatalf("count cache entries: %v", err)
	}
	return count
}

func cleanupCachePrefix(t *testing.T, ctx context.Context, pool *pgxpool.Pool, prefix string) {
	t.Helper()
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM app_runtime.cache_entries WHERE key LIKE $1", prefix+"%"); err != nil {
			t.Errorf("cleanup cache prefix %q: %v", prefix, err)
		}
	})
}

func waitForCacheEntryCount(ctx context.Context, t *testing.T, pool *pgxpool.Pool, key string, want int64) {
	t.Helper()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if got := countCacheEntries(ctx, t, pool, key); got == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("cache entry count for %q did not become %d", key, want)
}

func TestPostgresCacheUnmarshalError(t *testing.T) {
	ctx, store, pool := setupPostgresCacheIntegration(t)
	prefix := "corrupt:" + time.Now().Format("20060102150405.000000000") + ":"
	cleanupCachePrefix(t, ctx, pool, prefix)

	_, err := pool.Exec(ctx, "INSERT INTO app_runtime.cache_entries (key, value, expires_at) VALUES ($1, $2, now() + interval '1 minute')", prefix+"bad", []byte("123"))
	if err != nil {
		t.Fatalf("insert corrupt: %v", err)
	}

	var got cachePayload
	if _, err := store.Get(ctx, prefix+"bad", &got); err == nil {
		t.Fatal("expected unmarshal error on Get")
	}
	if _, err := store.Take(ctx, prefix+"bad", &got); err == nil {
		t.Fatal("expected unmarshal error on Take")
	}
}

func TestPostgresCacheCancelledContext(t *testing.T) {
	ctx, store, pool := setupPostgresCacheIntegration(t)
	prefix := "cancelled:" + time.Now().Format("20060102150405.000000000") + ":"
	cleanupCachePrefix(t, ctx, pool, prefix)

	cancelledCtx, cancel := context.WithCancel(ctx)
	cancel()

	var got cachePayload
	if _, err := store.Get(cancelledCtx, prefix+"any", &got); err == nil {
		t.Fatal("expected error with cancelled context on Get")
	}
	if _, err := store.Take(cancelledCtx, prefix+"any", &got); err == nil {
		t.Fatal("expected error with cancelled context on Take")
	}
	if err := store.Delete(cancelledCtx, prefix+"any"); err == nil {
		t.Fatal("expected error with cancelled context on Delete")
	}
	if err := store.Set(cancelledCtx, prefix+"any", cachePayload{Name: "test"}, time.Minute); err == nil {
		t.Fatal("expected error with cancelled context on Set")
	}
}
