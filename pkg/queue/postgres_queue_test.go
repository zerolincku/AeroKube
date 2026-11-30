package queue

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestPostgresQueueKnownQueuesCache(t *testing.T) {
	t.Parallel()

	// When a queue is already marked as known in memory, ensureQueue should succeed immediately
	// without attempting to query or acquire locks on the database pool.
	q := &PostgresQueue{}
	q.knownQueues.Store("cached_queue", struct{}{})

	err := q.ensureQueue(context.Background(), "cached_queue")
	if err != nil {
		t.Fatalf("expected nil error for cached queue, got: %v", err)
	}
}

func TestPostgresQueueEnsureQueueFailureDoesNotCache(t *testing.T) {
	t.Parallel()

	q := &PostgresQueue{}
	err := q.ensureQueue(context.Background(), "uncached_failed_queue")
	if err == nil {
		t.Fatal("expected error with nil pool")
	}

	if _, ok := q.knownQueues.Load("uncached_failed_queue"); ok {
		t.Fatal("expected failed ensureQueue to NOT store queue in knownQueues cache")
	}
}

type mockRow struct {
	exists bool
}

func (m mockRow) Scan(dest ...any) error {
	if len(dest) > 0 {
		if ptr, ok := dest[0].(*bool); ok {
			*ptr = m.exists
		}
	}
	return nil
}

type mockTx struct {
	commitErr      error
	rollbackCalled bool
}

func (m *mockTx) Exec(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (m *mockTx) QueryRow(_ context.Context, _ string, _ ...any) pgx.Row {
	return mockRow{exists: false}
}

func (m *mockTx) Commit(_ context.Context) error {
	return m.commitErr
}

func (m *mockTx) Rollback(_ context.Context) error {
	m.rollbackCalled = true
	return nil
}

func TestPostgresQueueEnsureQueueCommitFailure(t *testing.T) {
	t.Parallel()

	commitErr := errors.New("simulated transaction commit failure")
	tx := &mockTx{commitErr: commitErr}

	q := &PostgresQueue{
		txBeginner: func(_ context.Context) (queueTx, error) {
			return tx, nil
		},
	}

	queueName := "fail_commit_queue"
	err := q.ensureQueue(context.Background(), queueName)
	if !errors.Is(err, commitErr) {
		t.Fatalf("expected commit error %v, got %v", commitErr, err)
	}

	// Verify that failure to commit prevents the queue from being stored in memory cache
	if _, ok := q.knownQueues.Load(queueName); ok {
		t.Fatal("expected queue NOT to be cached when commit fails")
	}

	// Now simulate successful commit
	successTx := &mockTx{commitErr: nil}
	q.txBeginner = func(_ context.Context) (queueTx, error) {
		return successTx, nil
	}

	successQueueName := "success_commit_queue"
	if err := q.ensureQueue(context.Background(), successQueueName); err != nil {
		t.Fatalf("expected success, got %v", err)
	}

	if _, ok := q.knownQueues.Load(successQueueName); !ok {
		t.Fatal("expected queue to be cached when commit succeeds")
	}
}
