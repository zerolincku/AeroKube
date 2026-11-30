package cache

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestPostgresCacheSetUsesDatabaseClock(t *testing.T) {
	db := &recordingCacheDB{}
	store := NewPostgresCache(db)

	if err := store.Set(t.Context(), "key", map[string]string{"value": "test"}, 1500*time.Microsecond); err != nil {
		t.Fatalf("Set() error = %v", err)
	}
	if !strings.Contains(db.query, "now()") {
		t.Fatalf("query does not use database clock: %s", db.query)
	}
	if len(db.args) != 3 {
		t.Fatalf("argument count = %d, want 3", len(db.args))
	}
	if got, ok := db.args[2].(int64); !ok || got != 2 {
		t.Fatalf("ttl argument = %#v, want int64(2)", db.args[2])
	}
}

func TestPostgresCacheStartCleanupLifecycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := &recordingCacheDB{}
		store := NewPostgresCache(db)
		ctx, cancel := context.WithCancel(t.Context())

		inactive := store.StartCleanup(ctx, 0)
		select {
		case <-inactive:
		default:
			t.Fatal("zero interval completion signal is not closed")
		}

		done := store.StartCleanup(ctx, time.Hour)
		if duplicate := store.StartCleanup(ctx, time.Minute); done != duplicate {
			t.Fatal("duplicate StartCleanup returned a different worker")
		}

		synctest.Sleep(time.Hour)
		if got := db.execCalls.Load(); got != 1 {
			t.Fatalf("cleanup calls = %d, want 1", got)
		}

		cancel()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("cleanup completion signal is not closed")
		}
	})
}

func TestDurationMillisecondsCeil(t *testing.T) {
	tests := []struct {
		name     string
		duration time.Duration
		want     int64
	}{
		{name: "sub millisecond", duration: time.Nanosecond, want: 1},
		{name: "exact millisecond", duration: time.Millisecond, want: 1},
		{name: "round up", duration: 1500 * time.Microsecond, want: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := durationMillisecondsCeil(tt.duration); got != tt.want {
				t.Fatalf("durationMillisecondsCeil(%s) = %d, want %d", tt.duration, got, tt.want)
			}
		})
	}
}

func TestPostgresCacheIncr(t *testing.T) {
	db := &recordingCacheDB{row: mockIncrRow{count: 5, ttlMs: 45000}}
	store := NewPostgresCache(db)

	n, remTTL, err := store.Incr(t.Context(), "rate:ip", time.Minute)
	if err != nil {
		t.Fatalf("Incr() error = %v", err)
	}
	if n != 5 {
		t.Fatalf("Incr() = %d, want 5", n)
	}
	if remTTL != 45*time.Second {
		t.Fatalf("Incr() remTTL = %v, want 45s", remTTL)
	}
	if !strings.Contains(db.query, "app_runtime.cache_entries") {
		t.Fatalf("unexpected query: %s", db.query)
	}
	if len(db.args) != 2 || db.args[0] != "rate:ip" {
		t.Fatalf("unexpected args: %#v", db.args)
	}

	// 校验空 key 与非法 TTL
	if _, _, err := store.Incr(t.Context(), "", time.Minute); err == nil {
		t.Fatal("expected error for empty key")
	}
	if _, _, err := store.Incr(t.Context(), "rate:ip", 0); err == nil {
		t.Fatal("expected error for non-positive ttl")
	}
}

type recordingCacheDB struct {
	query     string
	args      []any
	execCalls atomic.Int32
	row       pgx.Row
}

func (db *recordingCacheDB) Exec(_ context.Context, query string, arguments ...any) (pgconn.CommandTag, error) {
	db.query = query
	db.args = arguments
	db.execCalls.Add(1)
	return pgconn.NewCommandTag("DELETE 0"), nil
}

func (*recordingCacheDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, nil
}

func (db *recordingCacheDB) QueryRow(_ context.Context, query string, args ...any) pgx.Row {
	db.query = query
	db.args = args
	if db.row != nil {
		return db.row
	}
	return emptyRow{}
}

type mockIncrRow struct {
	count int64
	ttlMs int64
	err   error
}

func (r mockIncrRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	if len(dest) > 0 {
		if p, ok := dest[0].(*int64); ok {
			*p = r.count
		}
	}
	if len(dest) > 1 {
		if p, ok := dest[1].(*int64); ok {
			*p = r.ttlMs
		}
	}
	return nil
}

type emptyRow struct{}

func (emptyRow) Scan(...any) error {
	return pgx.ErrNoRows
}
