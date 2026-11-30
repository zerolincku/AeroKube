package queue

import (
	"context"
	"testing"
	"time"

	"aero-kube/internal/config"
)

func TestNewRuntimeRejectsUnsupportedProvider(t *testing.T) {
	_, err := NewRuntime(config.QueueConfig{Provider: "unknown"}, nil)
	if err == nil {
		t.Fatal("expected unsupported provider error")
	}
}

func TestRuntimeCloseAllowsNilReceiverAndNilCloseFunc(_ *testing.T) {
	var runtime *Runtime
	runtime.Close()

	runtime = &Runtime{}
	runtime.Close()
}

func TestPostgresQueueValidation(t *testing.T) {
	ctx := context.Background()
	q := NewPostgresQueue(nil)

	if _, err := q.Enqueue(ctx, "", map[string]string{}); err == nil {
		t.Fatal("expected empty queue name error")
	}
	if _, err := q.Enqueue(ctx, "q", map[string]string{}); err == nil {
		t.Fatal("expected nil pool error on Enqueue")
	}
	if _, err := q.Publish(ctx, "", map[string]string{}); err == nil {
		t.Fatal("expected empty topic error")
	}
	if _, err := q.Publish(ctx, "t", map[string]string{}); err == nil {
		t.Fatal("expected nil pool error on Publish")
	}
	if _, err := q.Receive(ctx, "", time.Second, 1); err == nil {
		t.Fatal("expected empty receive queue name error")
	}
	if _, err := q.Receive(ctx, "q", time.Second, 1); err == nil {
		t.Fatal("expected nil pool error on Receive")
	}
	if _, err := q.Receive(ctx, "q", 0, 1); err == nil {
		t.Fatal("expected zero visibility timeout error")
	}
	if _, err := q.Receive(ctx, "q", -time.Second, 1); err == nil {
		t.Fatal("expected negative visibility timeout error")
	}
	if err := q.Subscribe(ctx, "", "subscriber"); err == nil {
		t.Fatal("expected empty subscribe topic error")
	}
	if err := q.Subscribe(ctx, "topic", ""); err == nil {
		t.Fatal("expected empty subscriber error")
	}
	if err := q.Subscribe(ctx, "topic", "subscriber"); err == nil {
		t.Fatal("expected nil pool error on Subscribe")
	}
	if err := q.Ack(ctx, "", "1"); err == nil {
		t.Fatal("expected empty ack queue name error")
	}
	if err := q.Ack(ctx, "queue", "bad-id"); err == nil {
		t.Fatal("expected invalid message id error")
	}
	if err := q.Ack(ctx, "queue", "123"); err == nil {
		t.Fatal("expected nil pool error on Ack")
	}
	if _, err := q.ReceiveTopic(ctx, "", "subscriber", time.Second, 1); err == nil {
		t.Fatal("expected empty receive topic error")
	}
	if _, err := q.ReceiveTopic(ctx, "topic", "", time.Second, 1); err == nil {
		t.Fatal("expected empty receive subscriber error")
	}
	if _, err := q.ReceiveTopic(ctx, "topic", "subscriber", time.Second, 1); err == nil {
		t.Fatal("expected nil pool error on ReceiveTopic")
	}
	if err := q.AckTopic(ctx, "", "subscriber", "1"); err == nil {
		t.Fatal("expected empty ack topic error")
	}
	if err := q.AckTopic(ctx, "topic", "", "1"); err == nil {
		t.Fatal("expected empty ack subscriber error")
	}
	if err := q.AckTopic(ctx, "topic", "subscriber", "bad-id"); err == nil {
		t.Fatal("expected invalid message id error on AckTopic")
	}
	if err := q.AckTopic(ctx, "topic", "subscriber", "123"); err == nil {
		t.Fatal("expected nil pool error on AckTopic")
	}
}

func TestRabbitMQQueueValidation(t *testing.T) {
	ctx := context.Background()
	q := NewRabbitMQQueue(nil, "events")

	if _, err := q.Enqueue(ctx, "", map[string]string{}); err == nil {
		t.Fatal("expected empty queue name error")
	}
	if _, err := q.Enqueue(ctx, "q", map[string]string{}); err == nil {
		t.Fatal("expected nil connection error on Enqueue")
	}
	if _, err := q.Publish(ctx, "", map[string]string{}); err == nil {
		t.Fatal("expected empty topic error")
	}
	if _, err := q.Publish(ctx, "topic", map[string]string{}); err == nil {
		t.Fatal("expected nil connection error on Publish")
	}
	if _, err := q.Receive(ctx, "", time.Second, 1); err == nil {
		t.Fatal("expected empty receive queue name error")
	}
	if _, err := q.Receive(ctx, "q", time.Second, 1); err == nil {
		t.Fatal("expected nil connection error on Receive")
	}
	if err := q.Ack(ctx, "", "1"); err == nil {
		t.Fatal("expected empty ack queue name error")
	}
	if err := q.Ack(ctx, "q", "123"); err == nil {
		t.Fatal("expected nil connection error on Ack")
	}
	if err := q.Subscribe(ctx, "", "subscriber"); err == nil {
		t.Fatal("expected empty subscribe topic error")
	}
	if err := q.Subscribe(ctx, "topic", ""); err == nil {
		t.Fatal("expected empty subscriber error")
	}
	if err := q.Subscribe(ctx, "topic", "subscriber"); err == nil {
		t.Fatal("expected nil connection error on Subscribe")
	}
	if _, err := q.ReceiveTopic(ctx, "", "subscriber", time.Second, 1); err == nil {
		t.Fatal("expected empty receive topic error")
	}
	if _, err := q.ReceiveTopic(ctx, "topic", "", time.Second, 1); err == nil {
		t.Fatal("expected empty receive subscriber error")
	}
	if _, err := q.ReceiveTopic(ctx, "topic", "subscriber", time.Second, 1); err == nil {
		t.Fatal("expected nil connection error on ReceiveTopic")
	}
	if err := q.AckTopic(ctx, "", "subscriber", "1"); err == nil {
		t.Fatal("expected empty ack topic error")
	}
	if err := q.AckTopic(ctx, "topic", "", "1"); err == nil {
		t.Fatal("expected empty ack subscriber error")
	}
	if err := q.AckTopic(ctx, "topic", "subscriber", "bad-id"); err == nil {
		t.Fatal("expected invalid message id error on AckTopic")
	}
	if err := q.AckTopic(ctx, "topic", "subscriber", "123"); err == nil {
		t.Fatal("expected nil connection error on AckTopic")
	}
}
