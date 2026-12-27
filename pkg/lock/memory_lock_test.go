package lock

import (
	"errors"
	"testing"
	"time"
)

func TestMemoryLeaseLockerLifecycle(t *testing.T) {
	ctx := t.Context()
	locker := NewMemoryLeaseLocker("node-a")
	lease, ok, err := locker.TryLock(ctx, "reconcile", 50*time.Millisecond)
	if err != nil || !ok || lease == nil {
		t.Fatalf("TryLock failed: lease=%+v ok=%v err=%v", lease, ok, err)
	}
	if _, ok2, err := locker.TryLock(ctx, "reconcile", 50*time.Millisecond); err != nil || ok2 {
		t.Fatalf("expected held lock to fail: ok=%v err=%v", ok2, err)
	}
	if renewed, err := locker.Renew(ctx, *lease, 100*time.Millisecond); err != nil || !renewed {
		t.Fatalf("Renew failed: renewed=%v err=%v", renewed, err)
	}
	stale := *lease
	stale.FencingToken++
	if err := locker.Unlock(ctx, stale); !errors.Is(err, ErrLockNotHeld) {
		t.Fatalf("expected ErrLockNotHeld for stale token, got %v", err)
	}
	if err := locker.Unlock(ctx, *lease); err != nil {
		t.Fatalf("Unlock failed: %v", err)
	}
	lease2, ok, err := locker.TryLock(ctx, "reconcile", 20*time.Millisecond)
	if err != nil || !ok || lease2.FencingToken <= lease.FencingToken {
		t.Fatalf("reacquire failed: lease2=%+v ok=%v err=%v", lease2, ok, err)
	}
	time.Sleep(30 * time.Millisecond)
	lease3, ok, err := locker.TryLock(ctx, "reconcile", 50*time.Millisecond)
	if err != nil || !ok || lease3.FencingToken <= lease2.FencingToken {
		t.Fatalf("expired reacquire failed: lease3=%+v ok=%v err=%v", lease3, ok, err)
	}
}
