//go:build integration

package lock

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestTxAdvisoryLockerIntegration(t *testing.T) {
	dsn := os.Getenv("AERO_KUBE_LOCK_TEST_DSN")
	if dsn == "" {
		t.Skip("set AERO_KUBE_LOCK_TEST_DSN to run advisory lock integration test")
	}

	ctx := context.Background()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open postgres db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	key := fmt.Sprintf("test_tx_advisory_lock_%d", time.Now().UnixNano())

	tx1, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin first tx: %v", err)
	}
	t.Cleanup(func() {
		_ = tx1.Rollback()
	})

	locker1 := NewTxAdvisoryLocker(SQLTxRowQuerier(tx1))
	locked, err := locker1.TryLock(ctx, key)
	if err != nil {
		t.Fatalf("lock in first tx: %v", err)
	}
	if !locked {
		t.Fatal("expected first tx to acquire advisory lock")
	}

	tx2, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin second tx: %v", err)
	}
	defer func() {
		_ = tx2.Rollback()
	}()

	locker2 := NewTxAdvisoryLocker(SQLTxRowQuerier(tx2))
	locked, err = locker2.TryLock(ctx, key)
	if err != nil {
		t.Fatalf("lock in second tx: %v", err)
	}
	if locked {
		t.Fatal("expected second tx not to acquire advisory lock before first tx ends")
	}

	if err := tx1.Commit(); err != nil {
		t.Fatalf("commit first tx: %v", err)
	}

	tx3, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin third tx: %v", err)
	}
	defer func() {
		_ = tx3.Rollback()
	}()

	locker3 := NewTxAdvisoryLocker(SQLTxRowQuerier(tx3))
	locked, err = locker3.TryLock(ctx, key)
	if err != nil {
		t.Fatalf("lock in third tx after first tx committed: %v", err)
	}
	if !locked {
		t.Fatal("expected third tx to acquire advisory lock after commit")
	}
}
