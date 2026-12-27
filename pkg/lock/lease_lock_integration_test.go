//go:build integration

package lock

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestLeaseLockerIntegration(t *testing.T) {
	dsn := os.Getenv("AERO_KUBE_LOCK_TEST_DSN")
	if dsn == "" {
		t.Skip("set AERO_KUBE_LOCK_TEST_DSN to run lease lock integration test")
	}

	ctx := context.Background()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open postgres db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ensureLeaseLockSchema(ctx, t, db)

	name := fmt.Sprintf("test_lease_lock_%d", time.Now().UnixNano())
	expiredName := name + "_expired"
	t.Cleanup(func() {
		_, _ = db.ExecContext(ctx, "DELETE FROM app_runtime.lock_leases WHERE name IN ($1, $2)", name, expiredName)
	})

	ownerA := NewLeaseLocker(db, "owner-a")
	leaseA, locked, err := ownerA.TryLock(ctx, name, time.Second)
	if err != nil {
		t.Fatalf("owner-a acquire lease lock: %v", err)
	}
	if !locked || leaseA == nil {
		t.Fatalf("owner-a failed to acquire lease lock")
	}

	ownerB := NewLeaseLocker(db, "owner-b")
	_, locked, err = ownerB.TryLock(ctx, name, time.Second)
	if err != nil {
		t.Fatalf("owner-b acquire held lease lock: %v", err)
	}
	if locked {
		t.Fatal("expected owner-b not to acquire held lease lock")
	}

	sameOwner := NewLeaseLocker(db, "owner-a")
	_, locked, err = sameOwner.TryLock(ctx, name, time.Second)
	if err != nil {
		t.Fatalf("same owner acquire held lease lock: %v", err)
	}
	if locked {
		t.Fatal("expected same owner not to reacquire held lease lock with a new fencing token")
	}

	renewed, err := ownerA.Renew(ctx, *leaseA, 100*time.Millisecond)
	if err != nil {
		t.Fatalf("renew lease lock: %v", err)
	}
	if !renewed {
		t.Fatal("expected lease lock to renew")
	}

	staleLease := *leaseA
	staleLease.FencingToken++
	if err := ownerA.Unlock(ctx, staleLease); !errors.Is(err, ErrLockNotHeld) {
		t.Fatalf("stale unlock error = %v, want ErrLockNotHeld", err)
	}
	if err := ownerA.Unlock(ctx, *leaseA); err != nil {
		t.Fatalf("unlock lease lock: %v", err)
	}

	_, locked, err = ownerB.TryLock(ctx, name, time.Second)
	if err != nil {
		t.Fatalf("owner-b acquire released lease lock: %v", err)
	}
	if !locked {
		t.Fatal("expected owner-b to acquire released lease lock")
	}

	_, locked, err = ownerA.TryLock(ctx, expiredName, time.Millisecond)
	if err != nil {
		t.Fatalf("owner-a acquire short lease lock: %v", err)
	}
	if !locked {
		t.Fatal("expected owner-a to acquire short lease lock")
	}
	time.Sleep(30 * time.Millisecond)
	_, locked, err = ownerB.TryLock(ctx, expiredName, time.Second)
	if err != nil {
		t.Fatalf("owner-b acquire expired lease lock: %v", err)
	}
	if !locked {
		t.Fatal("expected owner-b to acquire expired lease lock")
	}
}

func ensureLeaseLockSchema(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()

	if _, err := db.ExecContext(ctx, `
CREATE SCHEMA IF NOT EXISTS app_runtime;
CREATE SEQUENCE IF NOT EXISTS app_runtime.lock_fencing_token_seq;
CREATE TABLE IF NOT EXISTS app_runtime.lock_leases (
  name text PRIMARY KEY,
  owner text NOT NULL,
  fencing_token bigint NOT NULL,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_lock_leases_expires_at
  ON app_runtime.lock_leases (expires_at);
`); err != nil {
		t.Fatalf("ensure lease lock schema: %v", err)
	}
}

func TestLeaseLockerCancelledContext(t *testing.T) {
	dsn := os.Getenv("AERO_KUBE_LOCK_TEST_DSN")
	if dsn == "" {
		t.Skip("set AERO_KUBE_LOCK_TEST_DSN to run lease lock integration test")
	}

	ctx := context.Background()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()

	locker := NewLeaseLocker(db, "owner")
	cancelledCtx, cancel := context.WithCancel(ctx)
	cancel()

	if _, _, err := locker.TryLock(cancelledCtx, "lock", time.Second); err == nil {
		t.Fatal("expected error with cancelled context on TryLock")
	}

	lease := Lease{Name: "lock", Owner: "owner", FencingToken: 1}
	if _, err := locker.Renew(cancelledCtx, lease, time.Second); err == nil {
		t.Fatal("expected error with cancelled context on Renew")
	}
	if err := locker.Unlock(cancelledCtx, lease); err == nil {
		t.Fatal("expected error with cancelled context on Unlock")
	}
}
