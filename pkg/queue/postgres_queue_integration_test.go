//go:build integration

package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func getPostgresQueueTestDSN() string {
	return os.Getenv("AERO_KUBE_PGMQ_TEST_DSN")
}

func TestPostgresQueueIntegration(t *testing.T) {
	dsn := getPostgresQueueTestDSN()
	if dsn == "" {
		t.Skip("set AERO_KUBE_PGMQ_TEST_DSN to run PGMQ integration test")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("open postgres pool: %v", err)
	}
	t.Cleanup(pool.Close)

	if _, err := pool.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS pgmq"); err != nil {
		t.Fatalf("ensure pgmq extension: %v", err)
	}

	queueName := fmt.Sprintf("test_queue_%d", time.Now().UnixNano())
	delayedQueueName := queueName + "_delayed"
	topic := fmt.Sprintf("t%d", time.Now().UnixNano())
	auditSubscriber := "event_audit"
	notificationSubscriber := "event_notification"
	cleanupPostgresQueues(ctx, t, pool,
		queueName,
		delayedQueueName,
		topicSubscriberQueueName(topic, auditSubscriber),
		topicSubscriberQueueName(topic, notificationSubscriber),
	)

	q := NewPostgresQueue(pool)
	id, err := q.Enqueue(ctx, queueName, map[string]string{"hello": "pgmq"})
	if err != nil {
		t.Fatalf("send pgmq message: %v", err)
	}
	if id == "" {
		t.Fatal("expected pgmq message id")
	}

	messages, err := q.Receive(ctx, queueName, 30*time.Second, 1)
	if err != nil {
		t.Fatalf("receive pgmq message: %v", err)
	}
	if len(messages) != 1 {
		t.Fatalf("received pgmq message count: got %d want 1", len(messages))
	}
	var payload map[string]string
	if err := json.Unmarshal(messages[0].Payload, &payload); err != nil {
		t.Fatalf("unmarshal pgmq payload: %v", err)
	}
	if payload["hello"] != "pgmq" {
		t.Fatalf("pgmq payload mismatch: %+v", payload)
	}
	if err := q.Ack(ctx, queueName, messages[0].ID); err != nil {
		t.Fatalf("ack pgmq message: %v", err)
	}
	if err := q.Ack(ctx, queueName, messages[0].ID); err == nil {
		t.Fatal("expected acking already deleted pgmq message to fail")
	}

	if _, err := q.Enqueue(ctx, delayedQueueName, map[string]string{"hello": "later"}, WithDelay(time.Second)); err != nil {
		t.Fatalf("send delayed pgmq message: %v", err)
	}
	delayedMessages, err := q.Receive(ctx, delayedQueueName, 30*time.Second, 1)
	if err != nil {
		t.Fatalf("receive delayed pgmq message before delay: %v", err)
	}
	if len(delayedMessages) != 0 {
		t.Fatalf("expected no delayed message before delay, got %d", len(delayedMessages))
	}
	time.Sleep(1200 * time.Millisecond)
	delayedMessages, err = q.Receive(ctx, delayedQueueName, 30*time.Second, 1)
	if err != nil {
		t.Fatalf("receive delayed pgmq message after delay: %v", err)
	}
	if len(delayedMessages) != 1 {
		t.Fatalf("delayed pgmq message count: got %d want 1", len(delayedMessages))
	}
	if err := q.Ack(ctx, delayedQueueName, delayedMessages[0].ID); err != nil {
		t.Fatalf("ack delayed pgmq message: %v", err)
	}

	if err := q.Subscribe(ctx, topic, auditSubscriber); err != nil {
		t.Fatalf("subscribe pgmq topic as audit: %v", err)
	}
	if err := q.Subscribe(ctx, topic, notificationSubscriber); err != nil {
		t.Fatalf("subscribe pgmq topic as notification: %v", err)
	}
	if _, err := q.Publish(ctx, topic, map[string]string{"id": "event-1"}); err != nil {
		t.Fatalf("publish pgmq topic: %v", err)
	}
	auditMessages, err := q.ReceiveTopic(ctx, topic, auditSubscriber, 30*time.Second, 1)
	if err != nil {
		t.Fatalf("receive pgmq topic as audit: %v", err)
	}
	if len(auditMessages) != 1 {
		t.Fatalf("received pgmq audit message count: got %d want 1", len(auditMessages))
	}
	if err := q.AckTopic(ctx, topic, auditSubscriber, auditMessages[0].ID); err != nil {
		t.Fatalf("ack pgmq topic as audit: %v", err)
	}
	notificationMessages, err := q.ReceiveTopic(ctx, topic, notificationSubscriber, 30*time.Second, 1)
	if err != nil {
		t.Fatalf("receive pgmq topic as notification: %v", err)
	}
	if len(notificationMessages) != 1 {
		t.Fatalf("received pgmq notification message count: got %d want 1", len(notificationMessages))
	}
	if err := q.AckTopic(ctx, topic, notificationSubscriber, notificationMessages[0].ID); err != nil {
		t.Fatalf("ack pgmq topic as notification: %v", err)
	}

	if _, err := q.Enqueue(ctx, "invalid\x00name", map[string]string{"k": "v"}); err == nil {
		t.Fatal("expected error with invalid queue name containing null byte")
	}
}

func cleanupPostgresQueues(ctx context.Context, t *testing.T, pool *pgxpool.Pool, queueNames ...string) {
	t.Helper()

	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		for _, queueName := range queueNames {
			if _, err := pool.Exec(cleanupCtx, "SELECT pgmq.drop_queue($1::text)", queueName); err != nil {
				t.Errorf("drop pgmq queue %s: %v", queueName, err)
			}
		}
	})
}

func TestPostgresQueueCancelledContext(t *testing.T) {
	dsn := getPostgresQueueTestDSN()
	if dsn == "" {
		t.Skip("set AERO_KUBE_PGMQ_TEST_DSN to run Postgres queue integration test")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close)

	q := NewPostgresQueue(pool)
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := q.Enqueue(cancelledCtx, "test_queue", "msg"); err == nil {
		t.Fatal("expected error with cancelled context on Enqueue")
	}
	if _, err := q.Receive(cancelledCtx, "test_queue", time.Second, 0); err == nil {
		t.Fatal("expected error with cancelled context on Receive")
	}
	if err := q.Ack(cancelledCtx, "test_queue", "1"); err == nil {
		t.Fatal("expected error with cancelled context on Ack")
	}
	if _, err := q.Publish(cancelledCtx, "test_topic", "msg"); err == nil {
		t.Fatal("expected error with cancelled context on Publish")
	}
	if err := q.Subscribe(cancelledCtx, "test_topic", "test_sub"); err == nil {
		t.Fatal("expected error with cancelled context on Subscribe")
	}
	if _, err := q.ReceiveTopic(cancelledCtx, "test_topic", "test_sub", time.Second, 0); err == nil {
		t.Fatal("expected error with cancelled context on ReceiveTopic")
	}
	if err := q.AckTopic(cancelledCtx, "test_topic", "test_sub", "1"); err == nil {
		t.Fatal("expected error with cancelled context on AckTopic")
	}
}

func TestPostgresQueueJSONMarshalErrorAndLimit(t *testing.T) {
	dsn := getPostgresQueueTestDSN()
	if dsn == "" {
		t.Skip("set AERO_KUBE_PGMQ_TEST_DSN to run Postgres queue integration test")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close)

	q := NewPostgresQueue(pool)
	queueName := fmt.Sprintf("test_pg_marshal_err_%d", time.Now().UnixNano())
	longTopic := strings.Repeat("a", 100)
	cleanupPostgresQueues(ctx, t, pool, queueName, topicSubscriberQueueName(longTopic, "sub"))

	if _, err := q.Enqueue(ctx, queueName, make(chan int)); err == nil {
		t.Fatal("expected json marshal error on Enqueue")
	}
	if _, err := q.Publish(ctx, "topic", make(chan int)); err == nil {
		t.Fatal("expected json marshal error on Publish")
	}

	if _, err := q.Enqueue(ctx, queueName, map[string]string{"k": "v"}); err != nil {
		t.Fatalf("enqueue msg: %v", err)
	}
	msgs, err := q.Receive(ctx, queueName, time.Second, 0)
	if err != nil {
		t.Fatalf("receive msg: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("expected 1 message, got %d", len(msgs))
	}
	_ = q.Ack(ctx, queueName, msgs[0].ID)

	if err := q.Subscribe(ctx, longTopic, "sub"); err == nil {
		t.Fatal("expected error with very long topic name")
	}
}

func TestPostgresQueueAdditionalCoverage(t *testing.T) {
	dsn := getPostgresQueueTestDSN()
	if dsn == "" {
		t.Skip("set AERO_KUBE_PGMQ_TEST_DSN to run Postgres queue integration test")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close)

	q := NewPostgresQueue(pool)

	// 1. Enqueue with delay and cancelled context (covers postgres_queue.go:42-44 error path)
	cancelledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := q.Enqueue(cancelledCtx, "q", map[string]string{"k": "v"}, WithDelay(time.Second)); err == nil {
		t.Fatal("expected error with cancelled context on Enqueue with delay")
	}

	// 2. Parameter validations with non-nil/valid pool
	if _, err := q.Receive(ctx, "q", 0, 1); err == nil {
		t.Fatal("expected error with zero visibility timeout")
	}
	if err := q.Subscribe(ctx, "topic", ""); err == nil {
		t.Fatal("expected error with empty subscriber on Subscribe")
	}
	if err := q.Ack(ctx, "queue", "bad-id"); err == nil {
		t.Fatal("expected error with invalid message ID on Ack")
	}
	if _, err := q.ReceiveTopic(ctx, "topic", "", time.Second, 1); err == nil {
		t.Fatal("expected error with empty subscriber on ReceiveTopic")
	}
	if err := q.AckTopic(ctx, "topic", "", "123"); err == nil {
		t.Fatal("expected error with empty subscriber on AckTopic")
	}
}

func TestPostgresQueueTestDSN(t *testing.T) {
	t.Setenv("APP_DATABASE_DSN", "application-connection-must-not-be-used")
	for _, tc := range []struct {
		name  string
		value string
	}{
		{name: "missing test connection"},
		{name: "explicit test connection", value: "postgres://test-only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AERO_KUBE_PGMQ_TEST_DSN", tc.value)
			if got := getPostgresQueueTestDSN(); got != tc.value {
				t.Fatalf("test connection = %q, want %q", got, tc.value)
			}
		})
	}
}
