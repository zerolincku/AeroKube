//go:build integration

package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

func getRabbitMQTestURL() string {
	return os.Getenv("AERO_KUBE_RABBITMQ_TEST_URL")
}

func TestRabbitMQQueueIntegration(t *testing.T) {
	url := getRabbitMQTestURL()
	if url == "" {
		t.Skip("set AERO_KUBE_RABBITMQ_TEST_URL to run RabbitMQ integration test")
	}

	ctx := context.Background()
	conn, err := amqp.Dial(url)
	if err != nil {
		t.Fatalf("connect rabbitmq: %v", err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
	})

	exchange := fmt.Sprintf("test.events.%d", time.Now().UnixNano())
	q := NewRabbitMQQueue(conn, exchange)
	queueName := fmt.Sprintf("test_queue_%d", time.Now().UnixNano())
	duplicateIDQueueName := queueName + "_duplicate_id"
	visibilityQueueName := queueName + "_visibility"
	delayedQueueName := queueName + "_delayed"
	delayedQueueDelayName := fmt.Sprintf("%s.delay.%d", delayedQueueName, delayMillisecondsInt64(500*time.Millisecond))
	topic := fmt.Sprintf("event.created.%d", time.Now().UnixNano())
	auditSubscriber := "event_audit"
	notificationSubscriber := "event_notification"
	cleanupRabbitMQResources(t, url, exchange,
		queueName,
		duplicateIDQueueName,
		visibilityQueueName,
		delayedQueueName,
		delayedQueueDelayName,
		topicSubscriberQueueName(topic, auditSubscriber),
		topicSubscriberQueueName(topic, notificationSubscriber),
	)

	enqueueID, err := q.Enqueue(ctx, queueName, map[string]string{"hello": "rabbitmq"})
	if err != nil {
		t.Fatalf("send rabbitmq message: %v", err)
	}
	if enqueueID == "" {
		t.Fatal("expected rabbitmq message id")
	}
	messages, err := q.Receive(ctx, queueName, 30*time.Second, 1)
	if err != nil {
		t.Fatalf("receive rabbitmq message: %v", err)
	}
	if len(messages) != 1 {
		t.Fatalf("received rabbitmq message count: got %d want 1", len(messages))
	}
	var payload map[string]string
	if err := json.Unmarshal(messages[0].Payload, &payload); err != nil {
		t.Fatalf("unmarshal rabbitmq payload: %v", err)
	}
	if payload["hello"] != "rabbitmq" {
		t.Fatalf("rabbitmq payload mismatch: %+v", payload)
	}
	if err := q.Ack(ctx, queueName, messages[0].ID); err != nil {
		t.Fatalf("ack rabbitmq message: %v", err)
	}

	ch, err := conn.Channel()
	if err != nil {
		t.Fatalf("open rabbitmq channel for duplicate message id test: %v", err)
	}
	if _, err := ch.QueueDeclare(duplicateIDQueueName, true, false, false, false, nil); err != nil {
		_ = ch.Close()
		t.Fatalf("declare duplicate message id queue: %v", err)
	}
	for i := range 2 {
		if err := ch.PublishWithContext(ctx, "", duplicateIDQueueName, false, false, amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent,
			MessageId:    "same-message-id",
			Body:         []byte(fmt.Sprintf(`{"n":%d}`, i)),
		}); err != nil {
			_ = ch.Close()
			t.Fatalf("publish duplicate message id message %d: %v", i, err)
		}
	}
	_ = ch.Close()
	duplicateIDMessages, err := q.Receive(ctx, duplicateIDQueueName, 30*time.Second, 2)
	if err != nil {
		t.Fatalf("receive duplicate message id messages: %v", err)
	}
	if len(duplicateIDMessages) != 2 {
		t.Fatalf("duplicate message id count: got %d want 2", len(duplicateIDMessages))
	}
	if duplicateIDMessages[0].ID == duplicateIDMessages[1].ID {
		t.Fatalf("receive ack ids must be local unique tokens, got duplicate %q", duplicateIDMessages[0].ID)
	}
	for _, message := range duplicateIDMessages {
		if err := q.Ack(ctx, duplicateIDQueueName, message.ID); err != nil {
			t.Fatalf("ack duplicate message id message %s: %v", message.ID, err)
		}
	}

	if _, err := q.Enqueue(ctx, visibilityQueueName, map[string]string{"visibility": "retry"}); err != nil {
		t.Fatalf("send rabbitmq visibility message: %v", err)
	}
	visibilityMessages, err := q.Receive(ctx, visibilityQueueName, 500*time.Millisecond, 1)
	if err != nil {
		t.Fatalf("receive rabbitmq visibility message: %v", err)
	}
	if len(visibilityMessages) != 1 {
		t.Fatalf("rabbitmq visibility message count: got %d want 1", len(visibilityMessages))
	}
	time.Sleep(time.Second)
	redeliveredMessages, err := q.Receive(ctx, visibilityQueueName, 30*time.Second, 1)
	if err != nil {
		t.Fatalf("receive redelivered rabbitmq message: %v", err)
	}
	if len(redeliveredMessages) != 1 {
		t.Fatalf("redelivered rabbitmq message count: got %d want 1", len(redeliveredMessages))
	}
	if err := q.Ack(ctx, visibilityQueueName, redeliveredMessages[0].ID); err != nil {
		t.Fatalf("ack redelivered rabbitmq message: %v", err)
	}

	if _, err := q.Enqueue(ctx, queueName, map[string]string{"batch": "one"}); err != nil {
		t.Fatalf("send first rabbitmq batch message: %v", err)
	}
	if _, err := q.Enqueue(ctx, queueName, map[string]string{"batch": "two"}); err != nil {
		t.Fatalf("send second rabbitmq batch message: %v", err)
	}
	batchMessages, err := q.Receive(ctx, queueName, 30*time.Second, 2)
	if err != nil {
		t.Fatalf("receive rabbitmq batch messages: %v", err)
	}
	if len(batchMessages) != 2 {
		t.Fatalf("rabbitmq batch message count: got %d want 2", len(batchMessages))
	}
	if batchMessages[0].ID == batchMessages[1].ID {
		t.Fatalf("rabbitmq pending message ids should be unique, got %q", batchMessages[0].ID)
	}
	for _, message := range batchMessages {
		if err := q.Ack(ctx, queueName, message.ID); err != nil {
			t.Fatalf("ack rabbitmq batch message %s: %v", message.ID, err)
		}
	}

	if _, err := q.Enqueue(ctx, delayedQueueName, map[string]string{"hello": "later"}, WithDelay(500*time.Millisecond)); err != nil {
		t.Fatalf("send delayed rabbitmq message: %v", err)
	}
	delayedMessages, err := q.Receive(ctx, delayedQueueName, 30*time.Second, 1)
	if err != nil {
		t.Fatalf("receive delayed rabbitmq message before delay: %v", err)
	}
	if len(delayedMessages) != 0 {
		t.Fatalf("expected no delayed rabbitmq message before delay, got %d", len(delayedMessages))
	}
	time.Sleep(time.Second)
	delayedMessages, err = q.Receive(ctx, delayedQueueName, 30*time.Second, 1)
	if err != nil {
		t.Fatalf("receive delayed rabbitmq message after delay: %v", err)
	}
	if len(delayedMessages) != 1 {
		t.Fatalf("delayed rabbitmq message count: got %d want 1", len(delayedMessages))
	}
	if err := q.Ack(ctx, delayedQueueName, delayedMessages[0].ID); err != nil {
		t.Fatalf("ack delayed rabbitmq message: %v", err)
	}

	if err := q.Subscribe(ctx, topic, auditSubscriber); err != nil {
		t.Fatalf("subscribe rabbitmq topic as audit: %v", err)
	}
	if err := q.Subscribe(ctx, topic, notificationSubscriber); err != nil {
		t.Fatalf("subscribe rabbitmq topic as notification: %v", err)
	}

	publishID, err := q.Publish(ctx, topic, map[string]string{"id": "event-1"})
	if err != nil {
		t.Fatalf("publish rabbitmq topic: %v", err)
	}
	if publishID == "" {
		t.Fatal("expected rabbitmq topic message id")
	}
	auditMessages, err := q.ReceiveTopic(ctx, topic, auditSubscriber, 30*time.Second, 1)
	if err != nil {
		t.Fatalf("receive rabbitmq topic as audit: %v", err)
	}
	if len(auditMessages) != 1 {
		t.Fatalf("received rabbitmq audit message count: got %d want 1", len(auditMessages))
	}
	if err := q.AckTopic(ctx, topic, auditSubscriber, auditMessages[0].ID); err != nil {
		t.Fatalf("ack rabbitmq topic as audit: %v", err)
	}
	notificationMessages, err := q.ReceiveTopic(ctx, topic, notificationSubscriber, 30*time.Second, 1)
	if err != nil {
		t.Fatalf("receive rabbitmq topic as notification: %v", err)
	}
	if len(notificationMessages) != 1 {
		t.Fatalf("received rabbitmq notification message count: got %d want 1", len(notificationMessages))
	}
	if err := q.AckTopic(ctx, topic, notificationSubscriber, notificationMessages[0].ID); err != nil {
		t.Fatalf("ack rabbitmq topic as notification: %v", err)
	}
}

func cleanupRabbitMQResources(t *testing.T, url string, exchange string, queueNames ...string) {
	t.Helper()

	t.Cleanup(func() {
		conn, err := amqp.Dial(url)
		if err != nil {
			t.Errorf("connect rabbitmq for cleanup: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		ch, err := conn.Channel()
		if err != nil {
			t.Errorf("open rabbitmq cleanup channel: %v", err)
			return
		}
		defer func() {
			_ = ch.Close()
		}()
		for _, queueName := range queueNames {
			if _, err := ch.QueueDelete(queueName, false, false, false); err != nil {
				t.Errorf("delete rabbitmq queue %s: %v", queueName, err)
			}
		}
		if exchange != "" {
			if err := ch.ExchangeDelete(exchange, false, false); err != nil {
				t.Errorf("delete rabbitmq exchange %s: %v", exchange, err)
			}
		}
	})
}

func TestRabbitMQQueueCancelledContext(t *testing.T) {
	url := getRabbitMQTestURL()
	if url == "" {
		t.Skip("set AERO_KUBE_RABBITMQ_TEST_URL to run RabbitMQ integration test")
	}

	ctx := context.Background()
	conn, err := amqp.Dial(url)
	if err != nil {
		t.Fatalf("connect rabbitmq: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	q := NewRabbitMQQueue(conn, "exchange")
	cancelledCtx, cancel := context.WithCancel(ctx)
	cancel()

	if _, err := q.Enqueue(cancelledCtx, "q", []byte("msg")); err == nil {
		t.Fatal("expected error with cancelled context on Enqueue")
	}
	if _, err := q.Publish(cancelledCtx, "t", []byte("msg")); err == nil {
		t.Fatal("expected error with cancelled context on Publish")
	}
	if _, err := q.Receive(cancelledCtx, "q", time.Second, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("Receive() error = %v, want context.Canceled", err)
	}
	if err := q.Ack(cancelledCtx, "q", "1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Ack() error = %v, want context.Canceled", err)
	}
	if err := q.Subscribe(cancelledCtx, "t", "sub"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Subscribe() error = %v, want context.Canceled", err)
	}
	if _, err := q.ReceiveTopic(cancelledCtx, "t", "sub", time.Second, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("ReceiveTopic() error = %v, want context.Canceled", err)
	}
	if err := q.AckTopic(cancelledCtx, "t", "sub", "1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("AckTopic() error = %v, want context.Canceled", err)
	}
}

func TestRabbitMQQueueJSONMarshalErrorAndLimit(t *testing.T) {
	url := getRabbitMQTestURL()
	if url == "" {
		t.Skip("set AERO_KUBE_RABBITMQ_TEST_URL to run RabbitMQ integration test")
	}

	ctx := context.Background()
	conn, err := amqp.Dial(url)
	if err != nil {
		t.Fatalf("connect rabbitmq: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	suffix := time.Now().UnixNano()
	exchange := fmt.Sprintf("test.marshal.err.%d", suffix)
	q := NewRabbitMQQueue(conn, exchange)
	queueName := fmt.Sprintf("test_rmq_marshal_err_%d", suffix)
	topic := fmt.Sprintf("topic.marshal.err.%d", suffix)
	cleanupRabbitMQResources(t, url, exchange, queueName, topicSubscriberQueueName(topic, "sub"))

	if _, err := q.Enqueue(ctx, queueName, make(chan int)); err == nil {
		t.Fatal("expected json marshal error on Enqueue")
	}
	if _, err := q.Publish(ctx, topic, make(chan int)); err == nil {
		t.Fatal("expected json marshal error on Publish")
	}

	if _, err := q.Receive(ctx, queueName, 0, 1); err == nil {
		t.Fatal("expected error with zero visibility timeout on Receive")
	}
	if _, err := q.ReceiveTopic(ctx, topic, "sub", 0, 1); err == nil {
		t.Fatal("expected error with zero visibility timeout on ReceiveTopic")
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
}

func TestRabbitMQQueueExchangeError(t *testing.T) {
	url := getRabbitMQTestURL()
	if url == "" {
		t.Skip("set AERO_KUBE_RABBITMQ_TEST_URL to run RabbitMQ integration test")
	}

	ctx := context.Background()
	conn, err := amqp.Dial(url)
	if err != nil {
		t.Fatalf("connect rabbitmq: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	q := NewRabbitMQQueue(conn, "")
	if _, err := q.Publish(ctx, "topic", map[string]string{}); err == nil {
		t.Fatal("expected exchange declare error on Publish with empty exchange name")
	}
	if err := q.Subscribe(ctx, "topic", "sub"); err == nil {
		t.Fatal("expected exchange declare error on Subscribe with empty exchange name")
	}

	qValid := NewRabbitMQQueue(conn, "exchange")
	if _, err := qValid.Enqueue(ctx, "amq.reserved-queue", map[string]string{}); err == nil {
		t.Fatal("expected queue declare error on Enqueue with reserved prefix amq.")
	}
}

func TestRabbitMQQueueAdditionalCoverage(t *testing.T) {
	url := getRabbitMQTestURL()
	if url == "" {
		t.Skip("set AERO_KUBE_RABBITMQ_TEST_URL to run RabbitMQ integration test")
	}

	ctx := context.Background()
	conn, err := amqp.Dial(url)
	if err != nil {
		t.Fatalf("connect rabbitmq: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	exchange := fmt.Sprintf("test.events.additional.%d", time.Now().UnixNano())
	q := NewRabbitMQQueue(conn, exchange)
	conflictQueue := fmt.Sprintf("conflict_q_%d", time.Now().UnixNano())
	conflictTopic := fmt.Sprintf("conflict_t_%d", time.Now().UnixNano())
	conflictSub := "sub"
	conflictSubQueue := topicSubscriberQueueName(conflictTopic, conflictSub)
	delayConflictQueue := fmt.Sprintf("delay_conflict_%d", time.Now().UnixNano())
	delayQueueName := fmt.Sprintf("%s.delay.500", delayConflictQueue)
	timerQueue := fmt.Sprintf("timer_q_%d", time.Now().UnixNano())
	cleanupRabbitMQResources(t, url, exchange, conflictQueue, conflictSubQueue, delayConflictQueue, delayQueueName, timerQueue)

	// 1. Parameter validations with non-nil/valid connection
	if err := q.Subscribe(ctx, "topic", ""); err == nil {
		t.Fatal("expected error with empty subscriber on Subscribe")
	}
	if _, err := q.ReceiveTopic(ctx, "topic", "", time.Second, 1); err == nil {
		t.Fatal("expected error with empty subscriber on ReceiveTopic")
	}
	if err := q.AckTopic(ctx, "topic", "", "123"); err == nil {
		t.Fatal("expected error with empty subscriber on AckTopic")
	}
	if err := q.Ack(ctx, "queue", "invalid-pending-id"); err == nil {
		t.Fatal("expected error acking non-pending message")
	}

	// 2. Closed connection tests (triggers connection/channel errors)
	tempConn, err := amqp.Dial(url)
	if err != nil {
		t.Fatalf("connect rabbitmq temp: %v", err)
	}
	_ = tempConn.Close()
	tempQ := NewRabbitMQQueue(tempConn, exchange)
	if _, err := tempQ.Enqueue(ctx, "q", map[string]string{}); err == nil {
		t.Fatal("expected error with closed connection on Enqueue")
	}
	if _, err := tempQ.Publish(ctx, "t", map[string]string{}); err == nil {
		t.Fatal("expected error with closed connection on Publish")
	}
	if _, err := tempQ.Receive(ctx, "q", time.Second, 1); err == nil {
		t.Fatal("expected error with closed connection on Receive")
	}
	if err := tempQ.Subscribe(ctx, "t", "sub"); err == nil {
		t.Fatal("expected error with closed connection on Subscribe")
	}

	// 3. Precondition / QueueDeclare failures by pre-declaring with conflicting parameters (durable = false)
	ch, err := conn.Channel()
	if err == nil {
		_, _ = ch.QueueDeclare(conflictQueue, false, false, false, false, nil)
		_ = ch.Close()
	}
	// Try to Receive on it (which declares it as durable=true)
	if _, err := q.Receive(ctx, conflictQueue, time.Second, 1); err == nil {
		t.Fatal("expected error due to conflicting queue properties on Receive")
	}

	// 4. Conflict in ensureTopicBinding (Subscribe)
	ch, err = conn.Channel()
	if err == nil {
		_, _ = ch.QueueDeclare(conflictSubQueue, false, false, false, false, nil)
		_ = ch.Close()
	}
	if err := q.Subscribe(ctx, conflictTopic, conflictSub); err == nil {
		t.Fatal("expected error due to conflicting queue properties on Subscribe")
	}

	// 5. Conflict in delayed queue declaration
	ch, err = conn.Channel()
	if err == nil {
		_, _ = ch.QueueDeclare(delayQueueName, false, false, false, false, nil)
		_ = ch.Close()
	}
	if _, err := q.Enqueue(ctx, delayConflictQueue, map[string]string{}, WithDelay(500*time.Millisecond)); err == nil {
		t.Fatal("expected error due to conflicting queue properties on Enqueue with delay")
	}

	// 6. Timer expiration (already deleted from pending)
	_, _ = q.Enqueue(ctx, timerQueue, map[string]string{"k": "v"})
	msgs, err := q.Receive(ctx, timerQueue, 50*time.Millisecond, 1)
	if err == nil && len(msgs) == 1 {
		_ = q.Ack(ctx, timerQueue, msgs[0].ID)
		time.Sleep(100 * time.Millisecond) // Wait for timer to fire
	}
}

func TestRabbitMQQueueCloseRequeuesPending(t *testing.T) {
	url := getRabbitMQTestURL()
	if url == "" {
		t.Skip("set AERO_KUBE_RABBITMQ_TEST_URL to run RabbitMQ integration test")
	}
	ctx := t.Context()
	queueName := fmt.Sprintf("test_close_%d", time.Now().UnixNano())
	cleanupRabbitMQResources(t, url, "", queueName)

	conn, err := amqp.Dial(url)
	if err != nil {
		t.Fatalf("connect rabbitmq: %v", err)
	}
	q := NewRabbitMQQueue(conn, "events")
	if _, err := q.Enqueue(ctx, queueName, map[string]string{"value": "pending"}); err != nil {
		t.Fatalf("enqueue pending message: %v", err)
	}
	messages, err := q.Receive(ctx, queueName, time.Hour, 1)
	if err != nil || len(messages) != 1 {
		t.Fatalf("receive pending message: len=%d err=%v", len(messages), err)
	}
	if err := q.Close(); err != nil {
		t.Fatalf("close queue: %v", err)
	}
	if _, err := q.Receive(ctx, queueName, time.Second, 1); !errors.Is(err, errRabbitMQQueueClosed) {
		t.Fatalf("Receive() after Close error = %v, want %v", err, errRabbitMQQueueClosed)
	}
	hasPending := false
	q.pending.Range(func(_, _ any) bool {
		hasPending = true
		return false
	})
	if hasPending {
		t.Fatal("pending messages remain after Close")
	}

	redeliveryConn, err := amqp.Dial(url)
	if err != nil {
		t.Fatalf("reconnect rabbitmq: %v", err)
	}
	redeliveryQueue := NewRabbitMQQueue(redeliveryConn, "events")
	redelivered, err := redeliveryQueue.Receive(ctx, queueName, time.Second, 1)
	if err != nil || len(redelivered) != 1 {
		t.Fatalf("receive requeued message: len=%d err=%v", len(redelivered), err)
	}
	if err := redeliveryQueue.Ack(ctx, queueName, redelivered[0].ID); err != nil {
		t.Fatalf("ack requeued message: %v", err)
	}
	if err := redeliveryQueue.Close(); err != nil {
		t.Fatalf("close redelivery queue: %v", err)
	}
}

func TestRabbitMQTestURL(t *testing.T) {
	t.Setenv("APP_QUEUE_RABBITMQ_URL", "application-connection-must-not-be-used")
	for _, tc := range []struct {
		name  string
		value string
	}{
		{name: "missing test connection"},
		{name: "explicit test connection", value: "amqp://test-only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AERO_KUBE_RABBITMQ_TEST_URL", tc.value)
			if got := getRabbitMQTestURL(); got != tc.value {
				t.Fatalf("test connection = %q, want %q", got, tc.value)
			}
		})
	}
}
