//go:build integration

package lock

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestTxAdvisoryLockerIntegration(t *testing.T) {
	dsn := os.Getenv("AERO_KUBE_LOCK_TEST_DSN")
	if dsn == "" {
		t.Skip("set AERO_KUBE_LOCK_TEST_DSN to run advisory lock integration test")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("open postgres pool: %v", err)
	}
	t.Cleanup(pool.Close)

	key := fmt.Sprintf("test_tx_advisory_lock_%d", time.Now().UnixNano())

	tx1, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin first tx: %v", err)
	}
	t.Cleanup(func() {
		_ = tx1.Rollback(ctx)
	})

	locker1 := NewTxAdvisoryLocker(tx1)
	locked, err := locker1.TryLock(ctx, key)
	if err != nil {
		t.Fatalf("lock in first tx: %v", err)
	}
	if !locked {
		t.Fatal("expected first tx to acquire advisory lock")
	}

	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin second tx: %v", err)
	}
	defer func() {
		_ = tx2.Rollback(ctx)
	}()

	locker2 := NewTxAdvisoryLocker(tx2)
	locked, err = locker2.TryLock(ctx, key)
	if err != nil {
		t.Fatalf("lock in second tx: %v", err)
	}
	if locked {
		t.Fatal("expected second tx not to acquire advisory lock before first tx ends")
	}

	if err := tx1.Commit(ctx); err != nil {
		t.Fatalf("commit first tx: %v", err)
	}

	tx3, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin third tx: %v", err)
	}
	defer func() {
		_ = tx3.Rollback(ctx)
	}()

	locker3 := NewTxAdvisoryLocker(tx3)
	locked, err = locker3.TryLock(ctx, key)
	if err != nil {
		t.Fatalf("lock in third tx after first tx committed: %v", err)
	}
	if !locked {
		t.Fatal("expected third tx to acquire advisory lock after first tx committed")
	}
}
