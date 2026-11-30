package outbox

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"aero-kube/pkg/queue"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestPublisherStartCloseLifecycle(t *testing.T) {
	db := &blockingDB{
		started: make(chan struct{}),
		stopped: make(chan struct{}),
	}
	publisher := NewPublisher(db, noopTopicBus{})
	publisher.interval = time.Hour

	publisher.Start(t.Context())
	publisher.Start(t.Context())

	select {
	case <-db.started:
	case <-time.After(time.Second):
		t.Fatal("publisher did not start")
	}

	publisher.Close()
	publisher.Close()

	select {
	case <-db.stopped:
	case <-time.After(time.Second):
		t.Fatal("publisher did not stop")
	}
	if got := db.queryCalls.Load(); got != 1 {
		t.Fatalf("query calls = %d, want 1", got)
	}
}

func TestPublisherCloseBeforeStartPreventsStart(t *testing.T) {
	db := &blockingDB{
		started: make(chan struct{}),
		stopped: make(chan struct{}),
	}
	publisher := NewPublisher(db, noopTopicBus{})

	publisher.Close()
	publisher.Start(t.Context())

	if got := db.queryCalls.Load(); got != 0 {
		t.Fatalf("query calls = %d, want 0", got)
	}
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

type blockingDB struct {
	queryCalls atomic.Int32
	started    chan struct{}
	stopped    chan struct{}
}

func (db *blockingDB) Query(ctx context.Context, _ string, _ ...any) (pgx.Rows, error) {
	if db.queryCalls.Add(1) == 1 {
		close(db.started)
	}
	<-ctx.Done()
	close(db.stopped)
	return nil, ctx.Err()
}

func (*blockingDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errors.New("unexpected exec")
}

type noopTopicBus struct{}

func (noopTopicBus) Publish(context.Context, string, any) (string, error) {
	return "", nil
}

func (noopTopicBus) Subscribe(context.Context, string, string) error {
	return nil
}

func (noopTopicBus) ReceiveTopic(context.Context, string, string, time.Duration, int32) ([]queue.Message, error) {
	return nil, nil
}

func (noopTopicBus) AckTopic(context.Context, string, string, string) error {
	return nil
}

type dummyExecDB struct {
	execCount atomic.Int64
}

func (d *dummyExecDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	d.execCount.Add(1)
	return pgconn.NewCommandTag("DELETE 3"), nil
}

func (d *dummyExecDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("not implemented")
}

func TestPublisherCleanupOnce(t *testing.T) {
	t.Parallel()
	db := &dummyExecDB{}
	p := NewPublisher(db, noopTopicBus{}, WithRetention(24*time.Hour), WithCleanupInterval(30*time.Minute))
	rows, err := p.CleanupOnce(context.Background())
	if err != nil {
		t.Fatalf("CleanupOnce failed: %v", err)
	}
	if rows != 3 {
		t.Fatalf("rows affected = %d, want 3", rows)
	}
	if db.execCount.Load() != 1 {
		t.Fatalf("exec count = %d, want 1", db.execCount.Load())
	}
}
