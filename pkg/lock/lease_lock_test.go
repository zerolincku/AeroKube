package lock

import (
	"strings"
	"testing"
	"time"
)

func TestNewLeaseLockerUsesUniqueDefaultOwner(t *testing.T) {
	first := NewLeaseLocker(nil, "")
	second := NewLeaseLocker(nil, "")

	if strings.TrimSpace(first.owner) == "" {
		t.Fatal("expected default owner")
	}
	if first.owner == second.owner {
		t.Fatalf("expected unique default owner, got %q", first.owner)
	}
}

func TestNewLeaseLockerTrimsExplicitOwner(t *testing.T) {
	locker := NewLeaseLocker(nil, " worker-1 ")

	if locker.owner != "worker-1" {
		t.Fatalf("owner = %q, want worker-1", locker.owner)
	}
}

func TestTTLMillisecondsCeil(t *testing.T) {
	tests := []struct {
		name string
		ttl  time.Duration
		want int64
	}{
		{name: "sub millisecond", ttl: time.Nanosecond, want: 1},
		{name: "exact millisecond", ttl: time.Millisecond, want: 1},
		{name: "round up", ttl: 1500 * time.Microsecond, want: 2},
		{name: "seconds", ttl: 2 * time.Second, want: 2000},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ttlMillisecondsCeil(tc.ttl); got != tc.want {
				t.Fatalf("ttlMillisecondsCeil(%s) = %d, want %d", tc.ttl, got, tc.want)
			}
		})
	}
}

func TestLeaseLockerTryLockValidation(t *testing.T) {
	ctx := t.Context()
	locker := NewLeaseLocker(nil, "owner")

	if _, _, err := locker.TryLock(ctx, "", time.Second); err == nil {
		t.Fatal("expected error with empty name")
	}
	if _, _, err := locker.TryLock(ctx, "lock", 0); err == nil {
		t.Fatal("expected error with zero ttl")
	}
	if _, _, err := locker.TryLock(ctx, "lock", -time.Second); err == nil {
		t.Fatal("expected error with negative ttl")
	}

	badLocker := &LeaseLocker{owner: ""}
	if _, _, err := badLocker.TryLock(ctx, "lock", time.Second); err == nil || err.Error() != "lock owner is required" {
		t.Fatalf("error = %v, want lock owner is required", err)
	}
}

func TestLeaseLockerRenewValidation(t *testing.T) {
	ctx := t.Context()
	locker := NewLeaseLocker(nil, "owner")

	tests := []struct {
		name  string
		lease Lease
		ttl   time.Duration
		want  string
	}{
		{name: "empty name", lease: Lease{Owner: "owner", FencingToken: 1}, ttl: time.Second, want: "lock name is required"},
		{name: "empty owner", lease: Lease{Name: "lock", FencingToken: 1}, ttl: time.Second, want: "lock owner is required"},
		{name: "zero fencing token", lease: Lease{Name: "lock", Owner: "owner"}, ttl: time.Second, want: "lock fencing token must be greater than 0"},
		{name: "zero ttl", lease: Lease{Name: "lock", Owner: "owner", FencingToken: 1}, want: "lock ttl must be greater than 0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := locker.Renew(ctx, tt.lease, tt.ttl)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestLeaseLockerUnlockValidation(t *testing.T) {
	ctx := t.Context()
	locker := NewLeaseLocker(nil, "owner")

	tests := []struct {
		name  string
		lease Lease
		want  string
	}{
		{name: "empty name", lease: Lease{Owner: "owner", FencingToken: 1}, want: "lock name is required"},
		{name: "empty owner", lease: Lease{Name: "lock", FencingToken: 1}, want: "lock owner is required"},
		{name: "zero fencing token", lease: Lease{Name: "lock", Owner: "owner"}, want: "lock fencing token must be greater than 0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := locker.Unlock(ctx, tt.lease); err == nil || err.Error() != tt.want {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
}
