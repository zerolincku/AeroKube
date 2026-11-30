package lock

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestTxAdvisoryLockerRequiresKey(t *testing.T) {
	locker := NewTxAdvisoryLocker(nil)

	locked, err := locker.TryLock(context.Background(), " ")
	if err == nil {
		t.Fatal("expected empty advisory lock key to fail")
	}
	if locked {
		t.Fatal("expected empty advisory lock key not to lock")
	}
}

func TestTxAdvisoryLockerRequiresTx(t *testing.T) {
	locker := NewTxAdvisoryLocker(nil)
	_, err := locker.TryLock(context.Background(), "my-key")
	if err == nil {
		t.Fatal("expected nil tx to fail")
	}
}

type mockTx struct {
	pgx.Tx
	queryRowFunc func(ctx context.Context, sql string, args ...any) pgx.Row
}

func (m *mockTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return m.queryRowFunc(ctx, sql, args...)
}

type mockRow struct {
	scanErr error
}

func (r *mockRow) Scan(_ ...any) error {
	return r.scanErr
}

func TestTxAdvisoryLockerQueryError(t *testing.T) {
	mockErr := errors.New("db query error")
	tx := &mockTx{
		queryRowFunc: func(_ context.Context, _ string, _ ...any) pgx.Row {
			return &mockRow{scanErr: mockErr}
		},
	}
	locker := NewTxAdvisoryLocker(tx)
	_, err := locker.TryLock(context.Background(), "my-key")
	if !errors.Is(err, mockErr) {
		t.Fatalf("expected error %v, got %v", mockErr, err)
	}
}
