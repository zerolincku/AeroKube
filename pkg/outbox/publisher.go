// Package outbox 提供可靠事件投递 worker。
package outbox

import (
	"cmp"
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
	sqlCleanup   = `DELETE FROM outbox_events WHERE status = 'published' AND published_at <= now() - ($1::bigint * interval '1 millisecond')`
	sqlClaim     = `WITH picked AS (SELECT id FROM outbox_events WHERE (status = 'pending' AND next_attempt_at <= now()) OR (status = 'processing' AND updated_at <= now() - ($1::bigint * interval '1 millisecond')) ORDER BY created_at, id LIMIT $2 FOR UPDATE SKIP LOCKED) UPDATE outbox_events SET status = 'processing', attempts = attempts + 1, updated_at = now() FROM picked WHERE outbox_events.id = picked.id RETURNING outbox_events.id::text, outbox_events.topic, outbox_events.payload`
	sqlPublished = `UPDATE outbox_events SET status = 'published', published_at = now(), updated_at = now() WHERE id = $1::uuid`
	sqlFailed    = `UPDATE outbox_events SET status = 'pending', last_error = $1, next_attempt_at = now() + ($2::bigint * interval '1 millisecond'), updated_at = now() WHERE id = $3::uuid`
)

// Option 配置 Publisher 属性。
type Option func(*Publisher)

// WithRetention 配置已投递事件的保留时长。
func WithRetention(d time.Duration) Option {
	return func(p *Publisher) {
		if d > 0 {
			p.retention = d
		}
	}
}

// WithCleanupInterval 配置清理历史事件的执行周期。
func WithCleanupInterval(d time.Duration) Option {
	return func(p *Publisher) {
		if d > 0 {
			p.cleanupInterval = d
		}
	}
}

// DBTX 定义 outbox publisher 使用的最小数据库接口。
type DBTX interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Event represents a single event to be published.
type Event struct {
	ID, Topic string
	Payload   []byte
}

// Publisher 从 outbox 表读取事件并投递到 topic bus。
type Publisher struct {
	db                                                                DBTX
	topics                                                            queue.TopicBus
	batchSize                                                         int32
	interval, retryDelay, inFlightTimeout, retention, cleanupInterval time.Duration
	mu                                                                sync.Mutex
	started, closed                                                   bool
	cancel                                                            context.CancelFunc
	done                                                              chan struct{}
}

// NewPublisher 创建 outbox publisher。
func NewPublisher(db DBTX, topics queue.TopicBus, opts ...Option) *Publisher {
	p := &Publisher{db: db, topics: topics, batchSize: 32, interval: time.Second, retryDelay: 5 * time.Second, inFlightTimeout: time.Minute, retention: 7 * 24 * time.Hour, cleanupInterval: time.Hour}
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
	wCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	p.started, p.cancel, p.done = true, cancel, done
	p.mu.Unlock()
	go func() {
		defer close(done)
		t, ct := time.NewTicker(p.interval), time.NewTicker(p.cleanupInterval)
		defer t.Stop()
		defer ct.Stop()
		warn := func(msg string, err error) {
			if err != nil && wCtx.Err() == nil {
				slog.Warn(msg, "err", err)
			}
		}
		for wCtx.Err() == nil {
			warn("publish outbox events failed", p.PublishOnce(wCtx))
			select {
			case <-wCtx.Done():
				return
			case <-ct.C:
				_, err := p.CleanupOnce(wCtx)
				warn("cleanup outbox events failed", err)
			case <-t.C:
			}
		}
	}()
}

// CleanupOnce 清理已投递且已超过保留时限的历史事件。
func (p *Publisher) CleanupOnce(ctx context.Context) (int64, error) {
	if p == nil || p.db == nil {
		return 0, nil
	}
	tag, err := p.db.Exec(ctx, sqlCleanup, durationMillisecondsCeil(p.retention))
	return tag.RowsAffected(), err
}

// Close 停止 publisher 并等待后台投递循环退出。
func (p *Publisher) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.closed = true
	cancel, done := p.cancel, p.done
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

// PublishOnce 执行一次 outbox 事件 claim 和投递。
func (p *Publisher) PublishOnce(ctx context.Context) error {
	rows, err := p.db.Query(ctx, sqlClaim, durationMillisecondsCeil(p.inFlightTimeout), p.batchSize)
	if err != nil {
		return err
	}
	defer rows.Close()
	events, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Event, error) {
		var e Event
		err := r.Scan(&e.ID, &e.Topic, &e.Payload)
		return e, err
	})
	if err != nil {
		return err
	}
	errs := make([]error, 0, len(events))
	for _, e := range events {
		errs = append(errs, p.publishEvent(ctx, e))
	}
	return errors.Join(errs...)
}

func (p *Publisher) publishEvent(ctx context.Context, e Event) error {
	if !json.Valid(e.Payload) {
		return p.markFailed(ctx, e.ID, "outbox payload is not valid json")
	}
	if _, err := p.topics.Publish(ctx, e.Topic, json.RawMessage(e.Payload)); err != nil {
		return cmp.Or(p.markFailed(ctx, e.ID, err.Error()), err)
	}
	_, err := p.db.Exec(ctx, sqlPublished, e.ID)
	return err
}

func (p *Publisher) markFailed(ctx context.Context, id, msg string) error {
	_, err := p.db.Exec(ctx, sqlFailed, msg, durationMillisecondsCeil(p.retryDelay), id)
	return err
}

func durationMillisecondsCeil(d time.Duration) int64 {
	return max(int64((max(d, 0)+time.Millisecond-1)/time.Millisecond), 1)
}
