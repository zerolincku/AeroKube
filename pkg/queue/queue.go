// Package queue 定义任务队列和 topic 广播接口，并提供 PGMQ、RabbitMQ 实现与消费者 Worker。
package queue

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"aero-kube/internal/config"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	sqlPGSend      = "SELECT pgmq.send($1::text, $2::jsonb)"
	sqlPGSendDelay = "SELECT pgmq.send($1::text, $2::jsonb, $3::integer)"
	sqlPGSendTopic = "SELECT pgmq.send_topic($1::text, $2::jsonb)"
	sqlPGRead      = "SELECT msg_id, message FROM pgmq.read($1::text, $2::integer, $3::integer)"
	sqlPGBindTopic = "SELECT pgmq.bind_topic($1::text, $2::text)"
	sqlPGDelete    = "SELECT pgmq.delete($1::text, $2::bigint)"
	sqlPGSetVT     = "SELECT 1 FROM pgmq.set_vt($1::text, $2::bigint, $3::integer)"
	sqlPGLock      = "SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))"
	sqlPGExists    = "SELECT EXISTS (SELECT 1 FROM pgmq.list_queues() WHERE queue_name = $1::text)"
	sqlPGCreate    = "SELECT pgmq.create($1::text)"
)

// Message 表示从任务队列或 topic 订阅中读取到的消息。
type Message struct {
	ID, Queue, Topic, Subscriber string
	Payload                      []byte
}

// TaskQueue 定义任务队列能力。
type TaskQueue interface {
	Enqueue(ctx context.Context, queueName string, payload any, opts ...EnqueueOption) (string, error)
	Receive(ctx context.Context, queueName string, visibilityTimeout time.Duration, limit int32) ([]Message, error)
	Ack(ctx context.Context, queueName string, messageID string) error
}

// TopicBus 定义 topic 广播能力。
type TopicBus interface {
	Publish(ctx context.Context, topic string, payload any) (string, error)
	Subscribe(ctx context.Context, topic string, subscriber string) error
	ReceiveTopic(ctx context.Context, topic string, subscriber string, visibilityTimeout time.Duration, limit int32) ([]Message, error)
	AckTopic(ctx context.Context, topic string, subscriber string, messageID string) error
}

// VisibilityExtender 定义队列消息可见性超时续租能力（用于在长任务处理期间保活防重投）。
type VisibilityExtender interface {
	Extend(ctx context.Context, queueName string, messageID string, visibilityTimeout time.Duration) error
}

// TopicVisibilityExtender 定义 Topic 订阅消息可见性超时续租能力。
type TopicVisibilityExtender interface {
	ExtendTopic(ctx context.Context, topic string, subscriber string, messageID string, visibilityTimeout time.Duration) error
}

// Runtime 表示消息队列运行时及其关闭逻辑。
type Runtime struct {
	Tasks     TaskQueue
	Topics    TopicBus
	stop      func()
	ping      func(context.Context) error
	closeOnce sync.Once
}

// NewRuntime 根据配置创建消息队列运行时。
func NewRuntime(cfg config.QueueConfig, pool *pgxpool.Pool) (*Runtime, error) {
	switch cfg.Provider {
	case "pg":
		if pool == nil {
			return nil, fmt.Errorf("postgres queue pool is required")
		}
		q := NewPostgresQueue(pool)
		return &Runtime{Tasks: q, Topics: q, ping: pool.Ping}, nil
	case "rabbitmq":
		conn, err := amqp.Dial(cfg.RabbitMQ.URL)
		if err != nil {
			return nil, fmt.Errorf("connect rabbitmq failed: %w", err)
		}
		q := NewRabbitMQQueue(conn, cfg.RabbitMQ.Exchange)
		stop := func() {
			if err := q.Close(); err != nil {
				slog.Warn("close queue runtime failed", "err", err)
			}
		}
		return &Runtime{Tasks: q, Topics: q, stop: stop, ping: func(context.Context) error { return errIf(conn.IsClosed(), "rabbitmq connection is closed") }}, nil
	default:
		return nil, fmt.Errorf("unsupported queue provider: %s", cfg.Provider)
	}
}

// NewRuntimeWithPinger 创建带有自定义 Ping 探活逻辑的消息队列运行时（主要用于测试及就绪探针验证）。
func NewRuntimeWithPinger(tasks TaskQueue, topics TopicBus, ping func(context.Context) error) *Runtime {
	return &Runtime{Tasks: tasks, Topics: topics, ping: ping}
}

// Ping 检查消息队列服务的健康连通性。
func (r *Runtime) Ping(ctx context.Context) error {
	if r == nil || r.ping == nil {
		return nil
	}
	return r.ping(ctx)
}

// Close 关闭消息队列运行时持有的外部连接。
func (r *Runtime) Close() {
	if r != nil {
		r.closeOnce.Do(func() {
			if r.stop != nil {
				r.stop()
			}
		})
	}
}

// EnqueueOption 表示入队时的可选参数。
type EnqueueOption func(*enqueueOptions)
type enqueueOptions struct{ delay time.Duration }

// WithDelay 设置任务消息延迟投递时间。
func WithDelay(delay time.Duration) EnqueueOption { return func(o *enqueueOptions) { o.delay = delay } }

func applyEnqueueOptions(options []EnqueueOption) enqueueOptions {
	var opts enqueueOptions
	for _, opt := range options {
		if opt != nil {
			opt(&opts)
		}
	}
	return opts
}
func ceilUnit(d, unit time.Duration) int64 {
	if d <= 0 {
		return 0
	}
	return int64((d + unit - 1) / unit)
}
func delaySeconds(d time.Duration) int32           { return durationSecondsCeil(d) }
func durationSecondsCeil(d time.Duration) int32    { return int32(ceilUnit(d, time.Second)) }
func delayMillisecondsInt64(d time.Duration) int64 { return ceilUnit(d, time.Millisecond) }
func topicSubscriberQueueName(topic, sub string) string {
	return fmt.Sprintf("topic_%s__%s", normalizeName(topic), normalizeName(sub))
}
func normalizeName(value string) string {
	var b strings.Builder
	lastUnderscore := false
	for _, r := range strings.TrimSpace(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
			lastUnderscore = false
		} else if !lastUnderscore {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	return cmp.Or(strings.Trim(b.String(), "_"), "default")
}
func errIf(cond bool, msg string) error {
	if cond {
		return errors.New(msg)
	}
	return nil
}
func requireNonEmpty(val, label string) error {
	return errIf(strings.TrimSpace(val) == "", label+" is required")
}
func requireVT(vt time.Duration) error {
	return errIf(vt <= 0, "visibility timeout must be greater than 0")
}
func requireTopicSub(topic, sub string) (string, error) {
	if err := cmp.Or(requireNonEmpty(topic, "topic"), requireNonEmpty(sub, "subscriber")); err != nil {
		return "", err
	}
	return topicSubscriberQueueName(topic, sub), nil
}

func receiveTopic(
	ctx context.Context, topic, subscriber string, vt time.Duration, limit int32,
	sub func(context.Context, string, string) error,
	recv func(context.Context, string, time.Duration, int32) ([]Message, error),
) ([]Message, error) {
	qn, err := requireTopicSub(topic, subscriber)
	if err = cmp.Or(err, requireVT(vt)); err != nil {
		return nil, err
	}
	if err := sub(ctx, topic, subscriber); err != nil {
		return nil, err
	}
	msgs, err := recv(ctx, qn, vt, limit)
	for i := range msgs {
		msgs[i].Topic, msgs[i].Subscriber = topic, subscriber
	}
	return msgs, err
}

func ackTopic(ctx context.Context, topic, subscriber, messageID string, ack func(context.Context, string, string) error) error {
	qn, err := requireTopicSub(topic, subscriber)
	if err != nil {
		return err
	}
	return ack(ctx, qn, messageID)
}

func extendTopic(ctx context.Context, topic, subscriber, messageID string, vt time.Duration, ext func(context.Context, string, string, time.Duration) error) error {
	qn, err := requireTopicSub(topic, subscriber)
	if err != nil {
		return err
	}
	return ext(ctx, qn, messageID, vt)
}

type queueTx interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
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

// NewPostgresQueue 创建 PGMQ 队列实现。
func NewPostgresQueue(pool *pgxpool.Pool) *PostgresQueue {
	return &PostgresQueue{pool: pool}
}

// ReceiveTopic 从指定 topic 订阅中拉取消息。
func (q *PostgresQueue) ReceiveTopic(ctx context.Context, topic, subscriber string, vt time.Duration, limit int32) ([]Message, error) {
	return receiveTopic(ctx, topic, subscriber, vt, limit, q.Subscribe, q.Receive)
}

// AckTopic 确认并删除 topic 订阅消息。
func (q *PostgresQueue) AckTopic(ctx context.Context, topic, subscriber, messageID string) error {
	return ackTopic(ctx, topic, subscriber, messageID, q.Ack)
}

// ExtendTopic 延长 Topic 订阅消息的可见性超时时间。
func (q *PostgresQueue) ExtendTopic(ctx context.Context, topic, subscriber, messageID string, vt time.Duration) error {
	return extendTopic(ctx, topic, subscriber, messageID, vt, q.Extend)
}

func (q *PostgresQueue) checkPool() error {
	return errIf(q == nil || q.pool == nil, "postgres queue pool is required")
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
func parsePGMessageID(messageID string) (int64, error) {
	id, err := strconv.ParseInt(messageID, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("message id is invalid: %w", err)
	}
	return id, nil
}

// Enqueue 发送任务消息到指定 PGMQ queue。
func (q *PostgresQueue) Enqueue(ctx context.Context, queueName string, payload any, opts ...EnqueueOption) (string, error) {
	if err := cmp.Or(requireNonEmpty(queueName, "queue name"), q.checkPool()); err != nil {
		return "", err
	}
	if err := q.ensureQueue(ctx, queueName); err != nil {
		return "", err
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	var id int64
	if delay := applyEnqueueOptions(opts).delay; delay > 0 {
		err = q.pool.QueryRow(ctx, sqlPGSendDelay, queueName, string(data), delaySeconds(delay)).Scan(&id)
	} else {
		err = q.pool.QueryRow(ctx, sqlPGSend, queueName, string(data)).Scan(&id)
	}
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(id, 10), nil
}

// Publish 按 topic 发布业务事件。
func (q *PostgresQueue) Publish(ctx context.Context, topic string, payload any) (string, error) {
	if err := cmp.Or(requireNonEmpty(topic, "topic"), q.checkPool()); err != nil {
		return "", err
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	_, err = q.pool.Exec(ctx, sqlPGSendTopic, topic, string(data))
	return "", err
}

// Receive 从指定 PGMQ queue 拉取任务消息。
func (q *PostgresQueue) Receive(ctx context.Context, queueName string, vt time.Duration, limit int32) ([]Message, error) {
	if err := cmp.Or(requireNonEmpty(queueName, "queue name"), requireVT(vt), q.checkPool()); err != nil {
		return nil, err
	}
	if err := q.ensureQueue(ctx, queueName); err != nil {
		return nil, err
	}
	rows, err := q.pool.Query(ctx, sqlPGRead, queueName, durationSecondsCeil(vt), max(limit, 1))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Message, error) {
		var id int64
		var p []byte
		err := r.Scan(&id, &p)
		return Message{ID: strconv.FormatInt(id, 10), Queue: queueName, Payload: p}, err
	})
}

// Subscribe 显式创建 topic 订阅队列并完成绑定。
func (q *PostgresQueue) Subscribe(ctx context.Context, topic, subscriber string) error {
	qn, err := requireTopicSub(topic, subscriber)
	if err = cmp.Or(err, q.checkPool()); err != nil {
		return err
	}
	if err := q.ensureQueue(ctx, qn); err != nil {
		return err
	}
	_, err = q.pool.Exec(ctx, sqlPGBindTopic, topic, qn)
	return err
}

// Ack 确认并删除任务消息。
func (q *PostgresQueue) Ack(ctx context.Context, queueName, messageID string) error {
	id, idErr := parsePGMessageID(messageID)
	if err := cmp.Or(requireNonEmpty(queueName, "queue name"), idErr, q.checkPool()); err != nil {
		return err
	}
	var deleted bool
	if err := q.pool.QueryRow(ctx, sqlPGDelete, queueName, id).Scan(&deleted); err != nil {
		return err
	}
	return errIf(!deleted, "pgmq message is not pending: "+messageID)
}

// Extend 延长队列消息的可见性超时时间，防止长任务执行期间超时重投。
func (q *PostgresQueue) Extend(ctx context.Context, queueName, messageID string, vt time.Duration) error {
	id, idErr := parsePGMessageID(messageID)
	if err := cmp.Or(requireNonEmpty(queueName, "queue name"), requireVT(vt), idErr, q.checkPool()); err != nil {
		return err
	}
	tag, err := q.pool.Exec(ctx, sqlPGSetVT, queueName, id, durationSecondsCeil(vt))
	if err != nil {
		return err
	}
	return errIf(tag.RowsAffected() == 0, "pgmq message is not pending: "+messageID)
}

func (q *PostgresQueue) ensureQueue(ctx context.Context, queueName string) error {
	if _, ok := q.knownQueues.Load(queueName); ok {
		return nil
	}
	tx, err := q.beginTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, sqlPGLock, "go-template:pgmq:queue:"+queueName); err != nil {
		return err
	}
	var exists bool
	if err := tx.QueryRow(ctx, sqlPGExists, queueName).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if _, err := tx.Exec(ctx, sqlPGCreate, queueName); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	q.knownQueues.Store(queueName, struct{}{})
	return nil
}

// RabbitMQQueue 使用 RabbitMQ 实现任务队列和 topic 广播。
type RabbitMQQueue struct {
	conn                      *amqp.Connection
	exchange                  string
	pending                   sync.Map
	nextID                    atomic.Uint64
	operationsMu              sync.Mutex
	operations, pendingTimers sync.WaitGroup
	closed                    bool
	closeOnce                 sync.Once
	closeErr                  error
}
type pendingRabbitMessage struct {
	mu       sync.Mutex
	closed   bool
	ch       *amqp.Channel
	delivery amqp.Delivery
	timer    *time.Timer
	once     sync.Once
}

func (p *pendingRabbitMessage) settle(nack bool) error {
	var err error
	p.once.Do(func() {
		if nack {
			err = errors.Join(p.delivery.Nack(false, true), p.ch.Close())
		} else {
			err = p.delivery.Ack(false)
			_ = p.ch.Close()
		}
	})
	return err
}
func (p *pendingRabbitMessage) closeTimer(wg *sync.WaitGroup, stop bool) {
	p.mu.Lock()
	p.closed = true
	stopped := stop && p.timer != nil && p.timer.Stop()
	p.mu.Unlock()
	if stopped {
		wg.Done()
	}
}

var errRabbitMQQueueClosed = errors.New("rabbitmq queue is closed")

// NewRabbitMQQueue 创建 RabbitMQ 队列实现。
func NewRabbitMQQueue(conn *amqp.Connection, exchange string) *RabbitMQQueue {
	return &RabbitMQQueue{conn: conn, exchange: exchange}
}

// ReceiveTopic 从指定 topic 订阅中拉取消息。
func (q *RabbitMQQueue) ReceiveTopic(ctx context.Context, topic, subscriber string, vt time.Duration, limit int32) ([]Message, error) {
	return receiveTopic(ctx, topic, subscriber, vt, limit, q.Subscribe, q.receiveQueue)
}

// AckTopic 确认并删除 topic 订阅消息。
func (q *RabbitMQQueue) AckTopic(ctx context.Context, topic, subscriber, messageID string) error {
	return ackTopic(ctx, topic, subscriber, messageID, q.Ack)
}

// ExtendTopic 延长 Topic 订阅消息的可见性超时时间。
func (q *RabbitMQQueue) ExtendTopic(ctx context.Context, topic, subscriber, messageID string, vt time.Duration) error {
	return extendTopic(ctx, topic, subscriber, messageID, vt, q.Extend)
}

func (q *RabbitMQQueue) withOp(ctx context.Context, fn func() error) error {
	if err := cmp.Or(errIf(q == nil || q.conn == nil, "rabbitmq queue connection is required"), ctx.Err()); err != nil {
		return err
	}
	q.operationsMu.Lock()
	if q.closed {
		q.operationsMu.Unlock()
		return errRabbitMQQueueClosed
	}
	q.operations.Add(1)
	q.operationsMu.Unlock()
	defer q.operations.Done()
	return fn()
}
func (q *RabbitMQQueue) withChannel(ctx context.Context, fn func(*amqp.Channel) error) error {
	return q.withOp(ctx, func() error {
		ch, err := q.conn.Channel()
		if err != nil {
			return err
		}
		defer func() { _ = ch.Close() }()
		return fn(ch)
	})
}
func declareQueue(ch *amqp.Channel, name string, args amqp.Table) error {
	_, err := ch.QueueDeclare(name, true, false, false, false, args)
	return err
}
func (q *RabbitMQQueue) publishOp(ctx context.Context, payload any, fn func(*amqp.Channel, string, []byte) error) (string, error) {
	var id string
	err := q.withChannel(ctx, func(ch *amqp.Channel) error {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		id = strconv.FormatUint(q.nextID.Add(1), 10)
		return fn(ch, id, data)
	})
	if err != nil {
		return "", err
	}
	return id, nil
}
func publishJSON(ctx context.Context, ch *amqp.Channel, exchange, key, id string, body []byte) error {
	return ch.PublishWithContext(ctx, exchange, key, false, false, amqp.Publishing{ContentType: "application/json", DeliveryMode: amqp.Persistent, MessageId: id, Timestamp: time.Now().UTC(), Body: body})
}

// Enqueue 发送任务消息到指定 RabbitMQ queue。
func (q *RabbitMQQueue) Enqueue(ctx context.Context, queueName string, payload any, opts ...EnqueueOption) (string, error) {
	if err := requireNonEmpty(queueName, "queue name"); err != nil {
		return "", err
	}
	return q.publishOp(ctx, payload, func(ch *amqp.Channel, id string, data []byte) error {
		if err := declareQueue(ch, queueName, nil); err != nil {
			return err
		}
		target := queueName
		if delay := applyEnqueueOptions(opts).delay; delay > 0 {
			ms := delayMillisecondsInt64(delay)
			target = fmt.Sprintf("%s.delay.%d", queueName, ms)
			if err := declareQueue(ch, target, amqp.Table{"x-dead-letter-exchange": "", "x-dead-letter-routing-key": queueName, "x-message-ttl": ms}); err != nil {
				return err
			}
		}
		return publishJSON(ctx, ch, "", target, id, data)
	})
}

// Publish 按 topic 发布业务事件。
func (q *RabbitMQQueue) Publish(ctx context.Context, topic string, payload any) (string, error) {
	if err := requireNonEmpty(topic, "topic"); err != nil {
		return "", err
	}
	return q.publishOp(ctx, payload, func(ch *amqp.Channel, id string, data []byte) error {
		if err := ch.ExchangeDeclare(q.exchange, "topic", true, false, false, false, nil); err != nil {
			return err
		}
		return publishJSON(ctx, ch, q.exchange, topic, id, data)
	})
}

// Receive 从指定 RabbitMQ queue 拉取任务消息。
func (q *RabbitMQQueue) Receive(ctx context.Context, queueName string, vt time.Duration, limit int32) ([]Message, error) {
	if err := requireNonEmpty(queueName, "queue name"); err != nil {
		return nil, err
	}
	msgs, err := q.receiveQueue(ctx, queueName, vt, limit)
	for i := range msgs {
		msgs[i].Queue = queueName
	}
	return msgs, err
}

// Subscribe 显式创建 topic 订阅队列并完成绑定。
func (q *RabbitMQQueue) Subscribe(ctx context.Context, topic, subscriber string) error {
	qn, err := requireTopicSub(topic, subscriber)
	if err != nil {
		return err
	}
	return q.withChannel(ctx, func(ch *amqp.Channel) error {
		if err := ch.ExchangeDeclare(q.exchange, "topic", true, false, false, false, nil); err != nil {
			return err
		}
		if err := declareQueue(ch, qn, nil); err != nil {
			return err
		}
		return ch.QueueBind(qn, topic, q.exchange, false, nil)
	})
}

func (q *RabbitMQQueue) withPending(ctx context.Context, queueName, messageID string, remove bool, fn func(*pendingRabbitMessage) error) error {
	return q.withOp(ctx, func() error {
		load := q.pending.Load
		if remove {
			load = q.pending.LoadAndDelete
		}
		val, ok := load(queueName + ":" + messageID)
		if !ok {
			return fmt.Errorf("rabbitmq message is not pending: %s", messageID)
		}
		p, ok := val.(*pendingRabbitMessage)
		if !ok {
			return errors.New("rabbitmq pending message has unexpected type")
		}
		return fn(p)
	})
}

// Ack 确认任务消息。
func (q *RabbitMQQueue) Ack(ctx context.Context, queueName, messageID string) error {
	if err := requireNonEmpty(queueName, "queue name"); err != nil {
		return err
	}
	return q.withPending(ctx, queueName, messageID, true, func(p *pendingRabbitMessage) error { p.closeTimer(&q.pendingTimers, true); return p.settle(false) })
}

// Extend 延长在途 RabbitMQ 消息的可见性超时时间（防止处理超时被提前 Nack 重投）。
func (q *RabbitMQQueue) Extend(ctx context.Context, queueName, messageID string, vt time.Duration) error {
	if err := cmp.Or(requireNonEmpty(queueName, "queue name"), requireVT(vt)); err != nil {
		return err
	}
	return q.withPending(ctx, queueName, messageID, false, func(p *pendingRabbitMessage) error {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.closed || p.timer == nil || !p.timer.Stop() {
			return fmt.Errorf("rabbitmq message is not pending: %s", messageID)
		}
		p.timer.Reset(vt)
		return nil
	})
}

func (q *RabbitMQQueue) receiveQueue(ctx context.Context, queueName string, vt time.Duration, limit int32) ([]Message, error) {
	if err := requireVT(vt); err != nil {
		return nil, err
	}
	n := max(int(limit), 1)
	var msgs []Message
	if err := q.withOp(ctx, func() error {
		msgs = make([]Message, 0, n)
		for len(msgs) < n {
			if err := ctx.Err(); err != nil {
				return err
			}
			ch, err := q.conn.Channel()
			if err != nil {
				return err
			}
			if err := declareQueue(ch, queueName, nil); err != nil {
				_ = ch.Close()
				return err
			}
			d, ok, err := ch.Get(queueName, false)
			if err != nil || !ok {
				_ = ch.Close()
				return err
			}
			id := strconv.FormatUint(q.nextID.Add(1), 10)
			key := queueName + ":" + id
			p, ready := &pendingRabbitMessage{ch: ch, delivery: d}, make(chan struct{})
			q.pendingTimers.Add(1)
			p.timer = time.AfterFunc(vt, func() { defer q.pendingTimers.Done(); <-ready; _ = q.nackPending(key, false) })
			q.pending.Store(key, p)
			close(ready)
			msgs = append(msgs, Message{ID: id, Payload: d.Body})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return msgs, nil
}

// Close 停止新操作、处理未确认消息并关闭 RabbitMQ 连接。
func (q *RabbitMQQueue) Close() error {
	if q == nil {
		return nil
	}
	q.closeOnce.Do(func() {
		q.operationsMu.Lock()
		q.closed = true
		q.operationsMu.Unlock()
		q.operations.Wait()
		var errs []error
		q.pending.Range(func(key, _ any) bool { errs = append(errs, q.nackPending(key, true)); return true })
		q.pendingTimers.Wait()
		if q.conn != nil {
			errs = append(errs, q.conn.Close())
		}
		q.closeErr = errors.Join(errs...)
	})
	return q.closeErr
}

func (q *RabbitMQQueue) nackPending(key any, stopTimer bool) error {
	val, ok := q.pending.LoadAndDelete(key)
	if !ok {
		return nil
	}
	p, ok := val.(*pendingRabbitMessage)
	if !ok {
		return errors.New("rabbitmq pending message has unexpected type")
	}
	p.closeTimer(&q.pendingTimers, stopTimer)
	return p.settle(true)
}

// HandlerFunc 定义消息处理函数。
type HandlerFunc func(ctx context.Context, msg Message) error

// WorkerConfig 保存 Worker 配置。
type WorkerConfig struct {
	Concurrency                     int
	BatchSize                       int32
	VisibilityTimeout, PollInterval time.Duration
}

// WorkerOption 配置 Worker 选项。
type WorkerOption func(*WorkerConfig)

// Fetcher 定义消息拉取和确认能力。
type Fetcher interface {
	Fetch(ctx context.Context, visibilityTimeout time.Duration, limit int32) ([]Message, error)
	Ack(ctx context.Context, msg Message) error
}
type extendableFetcher interface {
	Extend(ctx context.Context, msg Message, visibilityTimeout time.Duration) error
}

func setPos[T ~int | ~int32 | ~int64](dst func(*WorkerConfig) *T, v T) WorkerOption {
	return func(cfg *WorkerConfig) {
		if v > 0 {
			*dst(cfg) = v
		}
	}
}

// WithConcurrency 设置消费者并发度。
func WithConcurrency(c int) WorkerOption {
	return setPos(func(w *WorkerConfig) *int { return &w.Concurrency }, c)
}

// WithBatchSize 设置单次拉取消息批量大小。
func WithBatchSize(s int32) WorkerOption {
	return setPos(func(w *WorkerConfig) *int32 { return &w.BatchSize }, s)
}

// WithWorkerVisibilityTimeout 设置消息可见性超时。
func WithWorkerVisibilityTimeout(t time.Duration) WorkerOption {
	return setPos(func(w *WorkerConfig) *time.Duration { return &w.VisibilityTimeout }, t)
}

// WithPollInterval 设置队列空闲时的轮询间隔。
func WithPollInterval(d time.Duration) WorkerOption {
	return setPos(func(w *WorkerConfig) *time.Duration { return &w.PollInterval }, d)
}

type funcFetcher struct {
	fetch  func(context.Context, time.Duration, int32) ([]Message, error)
	ack    func(context.Context, Message) error
	extend func(context.Context, Message, time.Duration) error
}

func (f *funcFetcher) Fetch(ctx context.Context, vt time.Duration, n int32) ([]Message, error) {
	return f.fetch(ctx, vt, n)
}
func (f *funcFetcher) Ack(ctx context.Context, msg Message) error { return f.ack(ctx, msg) }
func (f *funcFetcher) Extend(ctx context.Context, msg Message, vt time.Duration) error {
	if f.extend == nil {
		return nil
	}
	return f.extend(ctx, msg, vt)
}

// Worker 负责拉取和并发处理队列或 Topic 消息。
type Worker struct {
	fetcher         Fetcher
	handler         HandlerFunc
	cfg             WorkerConfig
	mu              sync.Mutex
	started, closed bool
	cancel          context.CancelFunc
	wg              sync.WaitGroup
}

// NewQueueWorker 创建基于任务队列的 Worker。
func NewQueueWorker(q TaskQueue, queueName string, handler HandlerFunc, opts ...WorkerOption) (*Worker, error) {
	if err := cmp.Or(errIf(q == nil, "task queue is required"), errIf(queueName == "", "queue name is required"), errIf(handler == nil, "handler is required")); err != nil {
		return nil, err
	}
	f := &funcFetcher{
		fetch: func(ctx context.Context, vt time.Duration, n int32) ([]Message, error) {
			return q.Receive(ctx, queueName, vt, n)
		},
		ack: func(ctx context.Context, m Message) error { return q.Ack(ctx, queueName, m.ID) },
	}
	if ext, ok := q.(VisibilityExtender); ok {
		f.extend = func(ctx context.Context, m Message, vt time.Duration) error {
			return ext.Extend(ctx, queueName, m.ID, vt)
		}
	}
	return newWorker(f, handler, opts...), nil
}

// NewTopicWorker 创建基于 Topic 订阅的 Worker。
func NewTopicWorker(t TopicBus, topic, subscriber string, handler HandlerFunc, opts ...WorkerOption) (*Worker, error) {
	if err := cmp.Or(errIf(t == nil, "topic bus is required"), errIf(topic == "", "topic is required"), errIf(subscriber == "", "subscriber is required"), errIf(handler == nil, "handler is required")); err != nil {
		return nil, err
	}
	f := &funcFetcher{
		fetch: func(ctx context.Context, vt time.Duration, n int32) ([]Message, error) {
			return t.ReceiveTopic(ctx, topic, subscriber, vt, n)
		},
		ack: func(ctx context.Context, m Message) error { return t.AckTopic(ctx, topic, subscriber, m.ID) },
	}
	if ext, ok := t.(TopicVisibilityExtender); ok {
		f.extend = func(ctx context.Context, m Message, vt time.Duration) error {
			return ext.ExtendTopic(ctx, topic, subscriber, m.ID, vt)
		}
	}
	return newWorker(f, handler, opts...), nil
}

func newWorker(fetcher Fetcher, handler HandlerFunc, opts ...WorkerOption) *Worker {
	cfg := WorkerConfig{Concurrency: 1, BatchSize: 10, VisibilityTimeout: 30 * time.Second, PollInterval: time.Second}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return &Worker{fetcher: fetcher, handler: handler, cfg: cfg}
}

// Start 启动后台消费循环。
func (w *Worker) Start(ctx context.Context) error {
	w.mu.Lock()
	if w.started || w.closed {
		started := w.started
		w.mu.Unlock()
		if started {
			return errors.New("worker already started")
		}
		return errors.New("worker is closed")
	}
	w.started = true
	wCtx, cancel := context.WithCancel(ctx)
	w.cancel = cancel
	w.wg.Add(w.cfg.Concurrency)
	w.mu.Unlock()
	for i := range w.cfg.Concurrency {
		go func(id int) { defer w.wg.Done(); w.runLoop(wCtx, id) }(i)
	}
	return nil
}

func (w *Worker) runLoop(ctx context.Context, workerID int) {
	for ctx.Err() == nil {
		msgs, err := w.fetcher.Fetch(ctx, w.cfg.VisibilityTimeout, w.cfg.BatchSize)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("worker fetch messages failed", "worker_id", workerID, "err", err)
		}
		if err != nil || len(msgs) == 0 {
			t := time.NewTimer(w.cfg.PollInterval)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
				continue
			}
		}
		for _, msg := range msgs {
			if ctx.Err() != nil {
				return
			}
			w.processMessage(ctx, msg)
		}
	}
}

func (w *Worker) processMessage(ctx context.Context, msg Message) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("worker panic recovered", "message_id", msg.ID, "topic", msg.Topic, "queue", msg.Queue, "panic", fmt.Sprintf("%v", r))
		}
	}()
	stopExtend := w.startVisibilityRenewal(ctx, msg)
	err := w.handler(ctx, msg)
	stopExtend()
	if err != nil {
		slog.Warn("worker handle message failed", "message_id", msg.ID, "topic", msg.Topic, "queue", msg.Queue, "err", err)
		return
	}
	if err := w.fetcher.Ack(ctx, msg); err != nil {
		slog.Warn("worker ack message failed", "message_id", msg.ID, "topic", msg.Topic, "queue", msg.Queue, "err", err)
	}
}

func (w *Worker) startVisibilityRenewal(ctx context.Context, msg Message) func() {
	extender, ok := w.fetcher.(extendableFetcher)
	if !ok || w.cfg.VisibilityTimeout <= 0 {
		return func() {}
	}
	interval := max(w.cfg.VisibilityTimeout/3, 50*time.Millisecond)
	rCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-rCtx.Done():
				return
			case <-t.C:
				eCtx, eCancel := context.WithTimeout(rCtx, min(interval, 5*time.Second))
				err := extender.Extend(eCtx, msg, w.cfg.VisibilityTimeout)
				eCancel()
				if err != nil && rCtx.Err() == nil {
					slog.Warn("worker extend message visibility failed", "message_id", msg.ID, "topic", msg.Topic, "queue", msg.Queue, "err", err)
				}
			}
		}
	}()
	return func() { cancel(); <-done }
}

// Close 优雅停止 Worker，等待当前处理中的消息完成。
func (w *Worker) Close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if !w.started || w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	cancel := w.cancel
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	w.wg.Wait()
}
