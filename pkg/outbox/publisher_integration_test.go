//go:build integration

package outbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aero-kube/internal/database"
	"aero-kube/pkg/queue"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPublisherIntegration(t *testing.T) {
	ctx, tx := setupOutboxIntegration(t)
	if _, err := tx.Exec(ctx, "DELETE FROM outbox_events"); err != nil {
		t.Fatalf("clean outbox events: %v", err)
	}

	bus := &fakeTopicBus{publishErrByTopic: map[string]error{
		"topic-fail": errors.New("fail"),
	}}
	publisher := NewPublisher(tx, bus)
	publisher.batchSize = 2
	publisher.retryDelay = 10 * time.Millisecond

	var event1ID string
	err := tx.QueryRow(ctx, `INSERT INTO outbox_events (topic, payload) VALUES ($1, $2) RETURNING id`, "topic-ok", []byte(`{"id":"event-1"}`)).Scan(&event1ID)
	if err != nil {
		t.Fatalf("create outbox event 1: %v", err)
	}
	var event2ID string
	err = tx.QueryRow(ctx, `INSERT INTO outbox_events (topic, payload) VALUES ($1, $2) RETURNING id`, "topic-fail", []byte(`{"id":"event-2"}`)).Scan(&event2ID)
	if err != nil {
		t.Fatalf("create outbox event 2: %v", err)
	}

	err = publisher.PublishOnce(ctx)
	if err == nil {
		t.Fatal("expected publish failure to be returned")
	}

	status1, _, err := readOutboxStatus(ctx, tx, event1ID)
	if err != nil {
		t.Fatalf("read ok outbox event: %v", err)
	}
	if status1 != "published" {
		t.Fatalf("expected ok event to be published, got %s", status1)
	}

	status2, _, err := readOutboxStatus(ctx, tx, event2ID)
	if err != nil {
		t.Fatalf("read fail outbox event: %v", err)
	}
	if status2 != "pending" {
		t.Fatalf("expected fail event to be pending, got %s", status2)
	}

	time.Sleep(20 * time.Millisecond)
	bus.publishErr = nil
	bus.publishErrByTopic = nil
	if err := publisher.PublishOnce(ctx); err != nil {
		t.Fatalf("publish outbox event after retry: %v", err)
	}
	status, attempts, err := readOutboxStatus(ctx, tx, event2ID)
	if err != nil {
		t.Fatalf("read published outbox event: %v", err)
	}
	if status != "published" || attempts != 2 {
		t.Fatalf("published event state mismatch: status=%s attempts=%d", status, attempts)
	}

	if _, err := tx.Exec(ctx, "DELETE FROM outbox_events"); err != nil {
		t.Fatalf("clean outbox events before batch test: %v", err)
	}
	bus = &fakeTopicBus{publishErrByTopic: map[string]error{
		"event.failed": errors.New("topic broker unavailable"),
	}}
	publisher = NewPublisher(tx, bus)
	publisher.retryDelay = 10 * time.Millisecond
	publisher.inFlightTimeout = 10 * time.Millisecond

	var failingEventID string
	err = tx.QueryRow(ctx, `INSERT INTO outbox_events (topic, payload) VALUES ($1, $2) RETURNING id`, "event.failed", []byte(`{"id":"event-failed"}`)).Scan(&failingEventID)
	if err != nil {
		t.Fatalf("create failing outbox event: %v", err)
	}
	var successEventID string
	err = tx.QueryRow(ctx, `INSERT INTO outbox_events (topic, payload) VALUES ($1, $2) RETURNING id`, "event.succeeded", []byte(`{"id":"event-succeeded"}`)).Scan(&successEventID)
	if err != nil {
		t.Fatalf("create successful outbox event: %v", err)
	}

	if err := publisher.PublishOnce(ctx); err == nil {
		t.Fatal("expected batch publish failure to be returned")
	}
	status, attempts, err = readOutboxStatus(ctx, tx, failingEventID)
	if err != nil {
		t.Fatalf("read failing batch event: %v", err)
	}
	if status != "pending" || attempts != 1 {
		t.Fatalf("failing batch event state mismatch: status=%s attempts=%d", status, attempts)
	}
	status, attempts, err = readOutboxStatus(ctx, tx, successEventID)
	if err != nil {
		t.Fatalf("read successful batch event: %v", err)
	}
	if status != "published" || attempts != 1 {
		t.Fatalf("successful batch event state mismatch: status=%s attempts=%d", status, attempts)
	}
}

func readOutboxStatus(ctx context.Context, db rowQuerier, id string) (string, int32, error) {
	var status string
	var attempts int32
	err := db.QueryRow(ctx, "SELECT status, attempts FROM outbox_events WHERE id = $1::uuid", id).Scan(&status, &attempts)
	return status, attempts, err
}

type fakeTopicBus struct {
	published         []publishedMessage
	publishErr        error
	publishErrByTopic map[string]error
}

type publishedMessage struct {
	topic   string
	payload any
}

func (b *fakeTopicBus) Publish(_ context.Context, topic string, payload any) (string, error) {
	b.published = append(b.published, publishedMessage{topic: topic, payload: payload})
	if err := b.publishErrByTopic[topic]; err != nil {
		return "message-id", err
	}
	return "message-id", b.publishErr
}

func (b *fakeTopicBus) Subscribe(_ context.Context, _ string, _ string) error {
	return nil
}

func (b *fakeTopicBus) ReceiveTopic(_ context.Context, _ string, _ string, _ time.Duration, _ int32) ([]queue.Message, error) {
	return nil, nil
}

func (b *fakeTopicBus) AckTopic(_ context.Context, _ string, _ string, _ string) error {
	return nil
}

func TestPublisherStartStop(t *testing.T) {
	ctx, tx := setupOutboxIntegration(t)
	if _, err := tx.Exec(ctx, "DELETE FROM outbox_events"); err != nil {
		t.Fatalf("clean outbox events: %v", err)
	}
	workerCtx, cancel := context.WithCancel(ctx)

	bus := &fakeTopicBus{}
	publisher := NewPublisher(tx, bus)
	publisher.interval = 5 * time.Millisecond

	var nilPublisher *Publisher
	nilPublisher.Start(workerCtx)

	badPublisher := &Publisher{}
	badPublisher.Start(workerCtx)

	publisher.Start(workerCtx)
	publisher.Start(workerCtx)
	time.Sleep(15 * time.Millisecond)
	cancel()
	publisher.Close()
}

func TestPublisherInvalidJSONPayload(t *testing.T) {
	ctx, tx := setupOutboxIntegration(t)
	if _, err := tx.Exec(ctx, "DELETE FROM outbox_events"); err != nil {
		t.Fatalf("clean outbox events: %v", err)
	}

	bus := &fakeTopicBus{}
	publisher := NewPublisher(tx, bus)

	var eventID string
	err := tx.QueryRow(ctx, `INSERT INTO outbox_events (topic, payload) VALUES ($1, $2) RETURNING id`, "topic-ok", []byte(`{"hello":"world"}`)).Scan(&eventID)
	if err != nil {
		t.Fatalf("create event: %v", err)
	}

	err = publisher.publishEvent(ctx, Event{
		ID:      eventID,
		Topic:   "topic-ok",
		Payload: []byte("invalid-json"),
	})
	if err != nil {
		t.Fatalf("unexpected error from publishEvent: %v", err)
	}

	status, _, lastErr, err := readOutboxStatusAndError(ctx, tx, eventID)
	if err != nil {
		t.Fatalf("read outbox event: %v", err)
	}
	if status != "pending" {
		t.Fatalf("expected status to be pending, got %s", status)
	}
	if lastErr != "outbox payload is not valid json" {
		t.Fatalf("expected last error to be 'outbox payload is not valid json', got %q", lastErr)
	}
}

func readOutboxStatusAndError(ctx context.Context, db rowQuerier, id string) (string, int32, string, error) {
	var status string
	var attempts int32
	var lastErr *string
	err := db.QueryRow(ctx, "SELECT status, attempts, last_error FROM outbox_events WHERE id = $1::uuid", id).Scan(&status, &attempts, &lastErr)
	var errStr string
	if lastErr != nil {
		errStr = *lastErr
	}
	return status, attempts, errStr, err
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func setupOutboxIntegration(t *testing.T) (context.Context, pgx.Tx) {
	t.Helper()
	dsn := os.Getenv("AERO_KUBE_PGMQ_TEST_DSN")
	if dsn == "" {
		t.Skip("set AERO_KUBE_PGMQ_TEST_DSN to run outbox integration test")
	}
	ctx := t.Context()
	migrationsDir := filepath.Join("..", "..", "db", "migrations")
	if err := database.RunMigrations(migrationsDir, dsn); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("open postgres pool: %v", err)
	}
	t.Cleanup(pool.Close)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin transaction: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := tx.Rollback(cleanupCtx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			t.Errorf("rollback outbox integration transaction: %v", err)
		}
	})
	return ctx, tx
}
