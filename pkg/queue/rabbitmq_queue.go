package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// RabbitMQQueue 使用 RabbitMQ 实现任务队列和 topic 广播。
type RabbitMQQueue struct {
	conn          *amqp.Connection
	exchange      string
	pending       sync.Map
	nextID        atomic.Uint64
	operationsMu  sync.Mutex
	operations    sync.WaitGroup
	closed        bool
	pendingTimers sync.WaitGroup
	closeOnce     sync.Once
	closeErr      error
}

var errRabbitMQQueueClosed = errors.New("rabbitmq queue is closed")

// NewRabbitMQQueue 创建 RabbitMQ 队列实现。
func NewRabbitMQQueue(conn *amqp.Connection, exchange string) *RabbitMQQueue {
	return &RabbitMQQueue{
		conn:     conn,
		exchange: exchange,
	}
}

// Enqueue 发送任务消息到指定 RabbitMQ queue。
func (q *RabbitMQQueue) Enqueue(ctx context.Context, queueName string, payload any, opts ...EnqueueOption) (string, error) {
	if strings.TrimSpace(queueName) == "" {
		return "", fmt.Errorf("queue name is required")
	}
	if q == nil || q.conn == nil {
		return "", fmt.Errorf("rabbitmq queue connection is required")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := q.beginOperation(); err != nil {
		return "", err
	}
	defer q.endOperation()
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	ch, err := q.conn.Channel()
	if err != nil {
		return "", err
	}
	defer func() {
		_ = ch.Close()
	}()

	if _, err := ch.QueueDeclare(queueName, true, false, false, false, nil); err != nil {
		return "", err
	}
	messageID := q.newMessageID()
	options := applyEnqueueOptions(opts)
	if options.delay > 0 {
		delayMS := delayMillisecondsInt64(options.delay)
		delayQueue := fmt.Sprintf("%s.delay.%d", queueName, delayMS)
		if _, err := ch.QueueDeclare(delayQueue, true, false, false, false, amqp.Table{
			"x-dead-letter-exchange":    "",
			"x-dead-letter-routing-key": queueName,
			"x-message-ttl":             delayMS,
		}); err != nil {
			return "", err
		}
		return messageID, ch.PublishWithContext(ctx, "", delayQueue, false, false, amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent,
			MessageId:    messageID,
			Timestamp:    time.Now().UTC(),
			Body:         data,
		})
	}
	return messageID, ch.PublishWithContext(ctx, "", queueName, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    messageID,
		Timestamp:    time.Now().UTC(),
		Body:         data,
	})
}

// Publish 按 topic 发布业务事件。
func (q *RabbitMQQueue) Publish(ctx context.Context, topic string, payload any) (string, error) {
	if strings.TrimSpace(topic) == "" {
		return "", fmt.Errorf("topic is required")
	}
	if q == nil || q.conn == nil {
		return "", fmt.Errorf("rabbitmq queue connection is required")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := q.beginOperation(); err != nil {
		return "", err
	}
	defer q.endOperation()
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	ch, err := q.conn.Channel()
	if err != nil {
		return "", err
	}
	defer func() {
		_ = ch.Close()
	}()

	if err := ch.ExchangeDeclare(q.exchange, "topic", true, false, false, false, nil); err != nil {
		return "", err
	}
	messageID := q.newMessageID()
	return messageID, ch.PublishWithContext(ctx, q.exchange, topic, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    messageID,
		Timestamp:    time.Now().UTC(),
		Body:         data,
	})
}

// Receive 从指定 RabbitMQ queue 拉取任务消息。
func (q *RabbitMQQueue) Receive(ctx context.Context, queueName string, visibilityTimeout time.Duration, limit int32) ([]Message, error) {
	if strings.TrimSpace(queueName) == "" {
		return nil, fmt.Errorf("queue name is required")
	}
	if visibilityTimeout <= 0 {
		return nil, fmt.Errorf("visibility timeout must be greater than 0")
	}
	if q == nil || q.conn == nil {
		return nil, fmt.Errorf("rabbitmq queue connection is required")
	}
	messages, err := q.receiveQueue(ctx, queueName, visibilityTimeout, limit)
	if err != nil {
		return nil, err
	}
	for i := range messages {
		messages[i].Queue = queueName
	}
	return messages, nil
}

// Ack 确认任务消息。
func (q *RabbitMQQueue) Ack(ctx context.Context, queueName string, messageID string) error {
	if strings.TrimSpace(queueName) == "" {
		return fmt.Errorf("queue name is required")
	}
	if q == nil || q.conn == nil {
		return fmt.Errorf("rabbitmq queue connection is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return q.ackQueue(ctx, queueName, messageID)
}

// Subscribe 显式创建 topic 订阅队列并完成绑定。
func (q *RabbitMQQueue) Subscribe(ctx context.Context, topic string, subscriber string) error {
	if strings.TrimSpace(topic) == "" {
		return fmt.Errorf("topic is required")
	}
	if strings.TrimSpace(subscriber) == "" {
		return fmt.Errorf("subscriber is required")
	}
	if q == nil || q.conn == nil {
		return fmt.Errorf("rabbitmq queue connection is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return q.ensureTopicBinding(ctx, topicSubscriberQueueName(topic, subscriber), topic)
}

// ReceiveTopic 从指定 topic 订阅中拉取消息。
func (q *RabbitMQQueue) ReceiveTopic(ctx context.Context, topic string, subscriber string, visibilityTimeout time.Duration, limit int32) ([]Message, error) {
	if strings.TrimSpace(topic) == "" {
		return nil, fmt.Errorf("topic is required")
	}
	if strings.TrimSpace(subscriber) == "" {
		return nil, fmt.Errorf("subscriber is required")
	}
	if visibilityTimeout <= 0 {
		return nil, fmt.Errorf("visibility timeout must be greater than 0")
	}
	if q == nil || q.conn == nil {
		return nil, fmt.Errorf("rabbitmq queue connection is required")
	}
	queueName := topicSubscriberQueueName(topic, subscriber)
	if err := q.Subscribe(ctx, topic, subscriber); err != nil {
		return nil, err
	}
	messages, err := q.receiveQueue(ctx, queueName, visibilityTimeout, limit)
	if err != nil {
		return nil, err
	}
	for i := range messages {
		messages[i].Topic = topic
		messages[i].Subscriber = subscriber
	}
	return messages, nil
}

// AckTopic 确认 topic 订阅消息。
func (q *RabbitMQQueue) AckTopic(ctx context.Context, topic string, subscriber string, messageID string) error {
	if strings.TrimSpace(topic) == "" {
		return fmt.Errorf("topic is required")
	}
	if strings.TrimSpace(subscriber) == "" {
		return fmt.Errorf("subscriber is required")
	}
	if q == nil || q.conn == nil {
		return fmt.Errorf("rabbitmq queue connection is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return q.ackQueue(ctx, topicSubscriberQueueName(topic, subscriber), messageID)
}

// Extend 延长在途 RabbitMQ 消息的可见性超时时间（防止处理超时被提前 Nack 重投）。
func (q *RabbitMQQueue) Extend(ctx context.Context, queueName string, messageID string, visibilityTimeout time.Duration) error {
	if strings.TrimSpace(queueName) == "" {
		return fmt.Errorf("queue name is required")
	}
	if visibilityTimeout <= 0 {
		return fmt.Errorf("visibility timeout must be greater than 0")
	}
	if q == nil || q.conn == nil {
		return fmt.Errorf("rabbitmq queue connection is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return q.extendPending(queueName, messageID, visibilityTimeout)
}

// ExtendTopic 延长 Topic 订阅消息的可见性超时时间。
func (q *RabbitMQQueue) ExtendTopic(ctx context.Context, topic string, subscriber string, messageID string, visibilityTimeout time.Duration) error {
	if strings.TrimSpace(topic) == "" {
		return fmt.Errorf("topic is required")
	}
	if strings.TrimSpace(subscriber) == "" {
		return fmt.Errorf("subscriber is required")
	}
	return q.Extend(ctx, topicSubscriberQueueName(topic, subscriber), messageID, visibilityTimeout)
}

func (q *RabbitMQQueue) receiveQueue(ctx context.Context, queueName string, visibilityTimeout time.Duration, limit int32) ([]Message, error) {
	if visibilityTimeout <= 0 {
		return nil, fmt.Errorf("visibility timeout must be greater than 0")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := q.beginOperation(); err != nil {
		return nil, err
	}
	defer q.endOperation()
	if limit <= 0 {
		limit = 1
	}
	messages := make([]Message, 0, limit)
	for len(messages) < int(limit) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ch, err := q.conn.Channel()
		if err != nil {
			return nil, err
		}
		if _, err := ch.QueueDeclare(queueName, true, false, false, false, nil); err != nil {
			_ = ch.Close()
			return nil, err
		}
		delivery, ok, err := ch.Get(queueName, false)
		if err != nil {
			_ = ch.Close()
			return nil, err
		}
		if !ok {
			_ = ch.Close()
			break
		}
		id := q.newMessageID()
		key := q.pendingKey(queueName, id)
		pending := &pendingRabbitMessage{
			ch:       ch,
			delivery: delivery,
		}
		ready := make(chan struct{})
		q.pendingTimers.Add(1)
		pending.timer = time.AfterFunc(visibilityTimeout, func() {
			defer q.pendingTimers.Done()
			<-ready
			q.expirePending(key)
		})
		q.pending.Store(key, pending)
		close(ready)
		messages = append(messages, Message{
			ID:      id,
			Payload: delivery.Body,
		})
	}
	return messages, nil
}

func (q *RabbitMQQueue) ackQueue(ctx context.Context, queueName string, messageID string) error {
	if err := q.beginOperation(); err != nil {
		return err
	}
	defer q.endOperation()
	if err := ctx.Err(); err != nil {
		return err
	}
	key := q.pendingKey(queueName, messageID)
	value, ok := q.pending.LoadAndDelete(key)
	if !ok {
		return fmt.Errorf("rabbitmq message is not pending: %s", messageID)
	}
	pending, ok := value.(*pendingRabbitMessage)
	if !ok {
		return fmt.Errorf("rabbitmq pending message has unexpected type")
	}
	q.stopPendingTimer(pending)
	var ackErr error
	pending.once.Do(func() {
		ackErr = pending.delivery.Ack(false)
		_ = pending.ch.Close()
	})
	return ackErr
}

func (q *RabbitMQQueue) ensureTopicBinding(ctx context.Context, queueName string, topic string) error {
	if err := q.beginOperation(); err != nil {
		return err
	}
	defer q.endOperation()
	if err := ctx.Err(); err != nil {
		return err
	}
	ch, err := q.conn.Channel()
	if err != nil {
		return err
	}
	defer func() {
		_ = ch.Close()
	}()
	if err := ch.ExchangeDeclare(q.exchange, "topic", true, false, false, false, nil); err != nil {
		return err
	}
	if _, err := ch.QueueDeclare(queueName, true, false, false, false, nil); err != nil {
		return err
	}
	return ch.QueueBind(queueName, topic, q.exchange, false, nil)
}

// Close 停止新操作、处理未确认消息并关闭 RabbitMQ 连接。
func (q *RabbitMQQueue) Close() error {
	if q == nil {
		return nil
	}
	q.closeOnce.Do(func() {
		q.closeErr = q.close()
	})
	return q.closeErr
}

func (q *RabbitMQQueue) close() error {
	q.operationsMu.Lock()
	q.closed = true
	q.operationsMu.Unlock()
	q.operations.Wait()

	var errs []error
	q.pending.Range(func(key, _ any) bool {
		value, ok := q.pending.LoadAndDelete(key)
		if !ok {
			return true
		}
		pending, ok := value.(*pendingRabbitMessage)
		if !ok {
			errs = append(errs, fmt.Errorf("rabbitmq pending message has unexpected type"))
			return true
		}
		q.stopPendingTimer(pending)
		pending.once.Do(func() {
			if err := pending.delivery.Nack(false, true); err != nil {
				errs = append(errs, err)
			}
			if err := pending.ch.Close(); err != nil {
				errs = append(errs, err)
			}
		})
		return true
	})
	q.pendingTimers.Wait()
	if q.conn != nil {
		if err := q.conn.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (q *RabbitMQQueue) beginOperation() error {
	q.operationsMu.Lock()
	defer q.operationsMu.Unlock()
	if q.closed {
		return errRabbitMQQueueClosed
	}
	q.operations.Add(1)
	return nil
}

func (q *RabbitMQQueue) endOperation() {
	q.operations.Done()
}

func (q *RabbitMQQueue) expirePending(key string) {
	value, ok := q.pending.LoadAndDelete(key)
	if !ok {
		return
	}
	pending, ok := value.(*pendingRabbitMessage)
	if !ok {
		return
	}
	pending.mu.Lock()
	pending.closed = true
	pending.mu.Unlock()
	pending.once.Do(func() {
		_ = pending.delivery.Nack(false, true)
		_ = pending.ch.Close()
	})
}

func (q *RabbitMQQueue) extendPending(queueName string, messageID string, visibilityTimeout time.Duration) error {
	if err := q.beginOperation(); err != nil {
		return err
	}
	defer q.endOperation()

	key := q.pendingKey(queueName, messageID)
	value, ok := q.pending.Load(key)
	if !ok {
		return fmt.Errorf("rabbitmq message is not pending: %s", messageID)
	}
	pending, ok := value.(*pendingRabbitMessage)
	if !ok {
		return fmt.Errorf("rabbitmq pending message has unexpected type")
	}
	pending.mu.Lock()
	defer pending.mu.Unlock()
	if pending.closed || pending.timer == nil || !pending.timer.Stop() {
		return fmt.Errorf("rabbitmq message is not pending: %s", messageID)
	}
	pending.timer.Reset(visibilityTimeout)
	return nil
}

func (q *RabbitMQQueue) stopPendingTimer(pending *pendingRabbitMessage) {
	pending.mu.Lock()
	pending.closed = true
	stopped := pending.timer != nil && pending.timer.Stop()
	pending.mu.Unlock()
	if stopped {
		q.pendingTimers.Done()
	}
}

func (q *RabbitMQQueue) pendingKey(queueName string, messageID string) string {
	return queueName + ":" + messageID
}

func (q *RabbitMQQueue) newMessageID() string {
	return fmt.Sprintf("%d", q.nextID.Add(1))
}

type pendingRabbitMessage struct {
	mu       sync.Mutex
	closed   bool
	ch       *amqp.Channel
	delivery amqp.Delivery
	timer    *time.Timer
	once     sync.Once
}
