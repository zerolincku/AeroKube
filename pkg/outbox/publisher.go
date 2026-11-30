// Package outbox 提供可靠事件投递 worker。
package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"aero-kube/pkg/queue"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	defaultBatchSize       int32 = 32
	defaultInterval              = time.Second
	defaultRetryDelay            = 5 * time.Second
	defaultInFlightTimeout       = time.Minute
	defaultRetention             = 7 * 24 * time.Hour
	defaultCleanupInterval       = time.Hour
)

// Option 配置 Publisher 属性。
type Option func(*Publisher)

// WithRetention 配置已投递事件的保留时长。
func WithRetention(retention time.Duration) Option {
	return func(p *Publisher) {
		if retention > 0 {
			p.retention = retention
		}
	}
}

// WithCleanupInterval 配置清理历史事件的执行周期。
func WithCleanupInterval(interval time.Duration) Option {
	return func(p *Publisher) {
		if interval > 0 {
			p.cleanupInterval = interval
		}
	}
}

// Publisher 从 outbox 表读取事件并投递到 topic bus。
type Publisher struct {
	db              DBTX
	topics          queue.TopicBus
	batchSize       int32
	interval        time.Duration
	retryDelay      time.Duration
	inFlightTimeout time.Duration
	retention       time.Duration
	cleanupInterval time.Duration
	mu              sync.Mutex
	started         bool
	closed          bool
	cancel          context.CancelFunc
	done            chan struct{}
}

// DBTX 定义 outbox publisher 使用的最小数据库接口。
type DBTX interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// NewPublisher 创建 outbox publisher。
func NewPublisher(db DBTX, topics queue.TopicBus, opts ...Option) *Publisher {
	p := &Publisher{
		db:              db,
		topics:          topics,
		batchSize:       defaultBatchSize,
		interval:        defaultInterval,
		retryDelay:      defaultRetryDelay,
		inFlightTimeout: defaultInFlightTimeout,
		retention:       defaultRetention,
		cleanupInterval: defaultCleanupInterval,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Start 启动后台投递循环。
func (p *Publisher) Start(ctx context.Context) {
	if p == nil || p.db == nil || p.topics == nil {
		return
	}
	p.mu.Lock()
	if p.started || p.closed {
		p.mu.Unlock()
		return
	}
	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	p.started = true
	p.cancel = cancel
	p.done = done
	p.mu.Unlock()

	go func() {
		defer close(done)
		ticker := time.NewTicker(p.interval)
		defer ticker.Stop()
		cleanupTicker := time.NewTicker(p.cleanupInterval)
		defer cleanupTicker.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			default:
			}
			if err := p.PublishOnce(workerCtx); err != nil && workerCtx.Err() == nil {
				slog.Warn("publish outbox events failed", "err", err)
			}
			select {
			case <-workerCtx.Done():
				return
			case <-cleanupTicker.C:
				if _, err := p.CleanupOnce(workerCtx); err != nil && workerCtx.Err() == nil {
					slog.Warn("cleanup outbox events failed", "err", err)
				}
			case <-ticker.C:
			}
		}
	}()
}

// CleanupOnce 清理已投递且已超过保留时限的历史事件。
func (p *Publisher) CleanupOnce(ctx context.Context) (int64, error) {
	if p == nil || p.db == nil {
		return 0, nil
	}
	const query = `
DELETE FROM outbox_events
WHERE status = 'published' AND published_at <= now() - ($1::bigint * interval '1 millisecond')`

	tag, err := p.db.Exec(ctx, query, durationMillisecondsCeil(p.retention))
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// Close 停止 publisher 并等待后台投递循环退出。
func (p *Publisher) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.closed = true
	cancel := p.cancel
	done := p.done
	p.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

// Event represents a single event to be published.
type Event struct {
	ID      string
	Topic   string
	Payload []byte
}

// PublishOnce 执行一次 outbox 事件 claim 和投递。
func (p *Publisher) PublishOnce(ctx context.Context) error {
	const query = `
WITH picked AS (
  SELECT id
  FROM outbox_events
  WHERE (status = 'pending' AND next_attempt_at <= now())
     OR (status = 'processing' AND updated_at <= now() - ($1::bigint * interval '1 millisecond'))
  ORDER BY created_at, id
  LIMIT $2
  FOR UPDATE SKIP LOCKED
)
UPDATE outbox_events
SET status = 'processing',
    attempts = attempts + 1,
    updated_at = now()
FROM picked
WHERE outbox_events.id = picked.id
RETURNING outbox_events.id::text, outbox_events.topic, outbox_events.payload`

	rows, err := p.db.Query(ctx, query, durationMillisecondsCeil(p.inFlightTimeout), p.batchSize)
	if err != nil {
		return err
	}
	defer rows.Close()

	var events []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.Topic, &e.Payload); err != nil {
			return err
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var errs []error
	for _, event := range events {
		if err := p.publishEvent(ctx, event); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (p *Publisher) publishEvent(ctx context.Context, event Event) error {
	if !json.Valid(event.Payload) {
		return p.markFailed(ctx, event.ID, "outbox payload is not valid json")
	}
	if _, err := p.topics.Publish(ctx, event.Topic, json.RawMessage(event.Payload)); err != nil {
		if markErr := p.markFailed(ctx, event.ID, err.Error()); markErr != nil {
			return markErr
		}
		return err
	}

	const query = `
UPDATE outbox_events
SET status = 'published',
    published_at = now(),
    updated_at = now()
WHERE id = $1::uuid`

	_, err := p.db.Exec(ctx, query, event.ID)
	return err
}

func (p *Publisher) markFailed(ctx context.Context, eventID string, message string) error {
	const query = `
UPDATE outbox_events
SET status = 'pending',
    last_error = $1,
	    next_attempt_at = now() + ($2::bigint * interval '1 millisecond'),
    updated_at = now()
WHERE id = $3::uuid`

	_, err := p.db.Exec(ctx, query, message, durationMillisecondsCeil(p.retryDelay), eventID)
	return err
}

func durationMillisecondsCeil(duration time.Duration) int64 {
	milliseconds := duration / time.Millisecond
	if duration%time.Millisecond != 0 {
		milliseconds++
	}
	if milliseconds <= 0 {
		return 1
	}
	return int64(milliseconds)
}
