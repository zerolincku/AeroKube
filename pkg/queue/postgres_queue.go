package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type queueTx interface {
	Exec(ctx context.Context, sql string, arguments ...any) (commandTag pgconn.CommandTag, err error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Commit(ctx context.Context) error
	Rollback(ctx context.Context) error
}

// PostgresQueue 使用 PGMQ 实现任务队列和 topic 广播。
type PostgresQueue struct {
	pool        *pgxpool.Pool
	txBeginner  func(ctx context.Context) (queueTx, error)
	knownQueues sync.Map
}

func (q *PostgresQueue) beginTx(ctx context.Context) (queueTx, error) {
	if q.txBeginner != nil {
		return q.txBeginner(ctx)
	}
	if q.pool == nil {
		return nil, errors.New("postgres queue pool is nil")
	}
	return q.pool.Begin(ctx)
}

// NewPostgresQueue 创建 PGMQ 队列实现。
func NewPostgresQueue(pool *pgxpool.Pool) *PostgresQueue {
	return &PostgresQueue{pool: pool}
}

// Enqueue 发送任务消息到指定 PGMQ queue。
func (q *PostgresQueue) Enqueue(ctx context.Context, queueName string, payload any, opts ...EnqueueOption) (string, error) {
	if strings.TrimSpace(queueName) == "" {
		return "", fmt.Errorf("queue name is required")
	}
	if q == nil || q.pool == nil {
		return "", fmt.Errorf("postgres queue pool is required")
	}
	if err := q.ensureQueue(ctx, queueName); err != nil {
		return "", err
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	var id int64
	options := applyEnqueueOptions(opts)
	if options.delay > 0 {
		if err := q.pool.QueryRow(ctx, "SELECT pgmq.send($1::text, $2::jsonb, $3::integer)", queueName, string(data), delaySeconds(options.delay)).Scan(&id); err != nil {
			return "", err
		}
		return strconv.FormatInt(id, 10), nil
	}
	if err := q.pool.QueryRow(ctx, "SELECT pgmq.send($1::text, $2::jsonb)", queueName, string(data)).Scan(&id); err != nil {
		return "", err
	}
	return strconv.FormatInt(id, 10), nil
}

// Publish 按 topic 发布业务事件。
func (q *PostgresQueue) Publish(ctx context.Context, topic string, payload any) (string, error) {
	if strings.TrimSpace(topic) == "" {
		return "", fmt.Errorf("topic is required")
	}
	if q == nil || q.pool == nil {
		return "", fmt.Errorf("postgres queue pool is required")
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	_, err = q.pool.Exec(ctx, "SELECT pgmq.send_topic($1::text, $2::jsonb)", topic, string(data))
	return "", err
}

// Receive 从指定 PGMQ queue 拉取任务消息。
func (q *PostgresQueue) Receive(ctx context.Context, queueName string, visibilityTimeout time.Duration, limit int32) ([]Message, error) {
	if strings.TrimSpace(queueName) == "" {
		return nil, fmt.Errorf("queue name is required")
	}
	if visibilityTimeout <= 0 {
		return nil, fmt.Errorf("visibility timeout must be greater than 0")
	}
	if q == nil || q.pool == nil {
		return nil, fmt.Errorf("postgres queue pool is required")
	}
	if err := q.ensureQueue(ctx, queueName); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 1
	}
	rows, err := q.pool.Query(ctx, "SELECT msg_id, message FROM pgmq.read($1::text, $2::integer, $3::integer)", queueName, durationSecondsCeil(visibilityTimeout), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	messages := make([]Message, 0)
	for rows.Next() {
		var id int64
		var payload []byte
		if err := rows.Scan(&id, &payload); err != nil {
			return nil, err
		}
		messages = append(messages, Message{
			ID:      strconv.FormatInt(id, 10),
			Queue:   queueName,
			Payload: payload,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return messages, nil
}

// Subscribe 显式创建 topic 订阅队列并完成绑定。
func (q *PostgresQueue) Subscribe(ctx context.Context, topic string, subscriber string) error {
	if strings.TrimSpace(topic) == "" {
		return fmt.Errorf("topic is required")
	}
	if strings.TrimSpace(subscriber) == "" {
		return fmt.Errorf("subscriber is required")
	}
	if q == nil || q.pool == nil {
		return fmt.Errorf("postgres queue pool is required")
	}
	return q.ensureTopicSubscription(ctx, topic, topicSubscriberQueueName(topic, subscriber))
}

// Ack 确认并删除任务消息。
func (q *PostgresQueue) Ack(ctx context.Context, queueName string, messageID string) error {
	if strings.TrimSpace(queueName) == "" {
		return fmt.Errorf("queue name is required")
	}
	id, err := strconv.ParseInt(messageID, 10, 64)
	if err != nil {
		return fmt.Errorf("message id is invalid: %w", err)
	}
	if q == nil || q.pool == nil {
		return fmt.Errorf("postgres queue pool is required")
	}
	var deleted bool
	if err := q.pool.QueryRow(ctx, "SELECT pgmq.delete($1::text, $2::bigint)", queueName, id).Scan(&deleted); err != nil {
		return err
	}
	if !deleted {
		return fmt.Errorf("pgmq message is not pending: %s", messageID)
	}
	return nil
}

// ReceiveTopic 从指定 topic 订阅中拉取消息。
func (q *PostgresQueue) ReceiveTopic(ctx context.Context, topic string, subscriber string, visibilityTimeout time.Duration, limit int32) ([]Message, error) {
	if strings.TrimSpace(topic) == "" {
		return nil, fmt.Errorf("topic is required")
	}
	if strings.TrimSpace(subscriber) == "" {
		return nil, fmt.Errorf("subscriber is required")
	}
	if visibilityTimeout <= 0 {
		return nil, fmt.Errorf("visibility timeout must be greater than 0")
	}
	if q == nil || q.pool == nil {
		return nil, fmt.Errorf("postgres queue pool is required")
	}
	queueName := topicSubscriberQueueName(topic, subscriber)
	if err := q.Subscribe(ctx, topic, subscriber); err != nil {
		return nil, err
	}
	messages, err := q.Receive(ctx, queueName, visibilityTimeout, limit)
	if err != nil {
		return nil, err
	}
	for i := range messages {
		messages[i].Topic = topic
		messages[i].Subscriber = subscriber
	}
	return messages, nil
}

// AckTopic 确认并删除 topic 订阅消息。
func (q *PostgresQueue) AckTopic(ctx context.Context, topic string, subscriber string, messageID string) error {
	if strings.TrimSpace(topic) == "" {
		return fmt.Errorf("topic is required")
	}
	if strings.TrimSpace(subscriber) == "" {
		return fmt.Errorf("subscriber is required")
	}
	return q.Ack(ctx, topicSubscriberQueueName(topic, subscriber), messageID)
}

// Extend 延长队列消息的可见性超时时间，防止长任务执行期间超时重投。
func (q *PostgresQueue) Extend(ctx context.Context, queueName string, messageID string, visibilityTimeout time.Duration) error {
	if strings.TrimSpace(queueName) == "" {
		return fmt.Errorf("queue name is required")
	}
	if visibilityTimeout <= 0 {
		return fmt.Errorf("visibility timeout must be greater than 0")
	}
	id, err := strconv.ParseInt(messageID, 10, 64)
	if err != nil {
		return fmt.Errorf("message id is invalid: %w", err)
	}
	if q == nil || q.pool == nil {
		return fmt.Errorf("postgres queue pool is required")
	}
	tag, err := q.pool.Exec(ctx, "SELECT 1 FROM pgmq.set_vt($1::text, $2::bigint, $3::integer)", queueName, id, durationSecondsCeil(visibilityTimeout))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("pgmq message is not pending: %s", messageID)
	}
	return nil
}

// ExtendTopic 延长 Topic 订阅消息的可见性超时时间。
func (q *PostgresQueue) ExtendTopic(ctx context.Context, topic string, subscriber string, messageID string, visibilityTimeout time.Duration) error {
	if strings.TrimSpace(topic) == "" {
		return fmt.Errorf("topic is required")
	}
	if strings.TrimSpace(subscriber) == "" {
		return fmt.Errorf("subscriber is required")
	}
	return q.Extend(ctx, topicSubscriberQueueName(topic, subscriber), messageID, visibilityTimeout)
}

func (q *PostgresQueue) ensureTopicSubscription(ctx context.Context, topic string, queueName string) error {
	if err := q.ensureQueue(ctx, queueName); err != nil {
		return err
	}
	_, err := q.pool.Exec(ctx, "SELECT pgmq.bind_topic($1::text, $2::text)", topic, queueName)
	return err
}

func (q *PostgresQueue) ensureQueue(ctx context.Context, queueName string) error {
	if _, ok := q.knownQueues.Load(queueName); ok {
		return nil
	}
	tx, err := q.beginTx(ctx)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	lockKey := "go-template:pgmq:queue:" + queueName
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))", lockKey); err != nil {
		return err
	}

	var exists bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pgmq.list_queues() WHERE queue_name = $1::text)", queueName).Scan(&exists); err != nil {
		return err
	}
	if exists {
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		q.knownQueues.Store(queueName, struct{}{})
		return nil
	}
	if _, err := tx.Exec(ctx, "SELECT pgmq.create($1::text)", queueName); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	q.knownQueues.Store(queueName, struct{}{})
	return nil
}
