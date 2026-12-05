// Package queue 提供队列消费者运行时骨架。
package queue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// HandlerFunc 定义消息处理函数。
type HandlerFunc func(ctx context.Context, msg Message) error

// WorkerConfig 保存 Worker 配置。
type WorkerConfig struct {
	Concurrency       int
	BatchSize         int32
	VisibilityTimeout time.Duration
	PollInterval      time.Duration
}

// WorkerOption 配置 Worker 选项。
type WorkerOption func(*WorkerConfig)

// WithConcurrency 设置消费者并发度。
func WithConcurrency(c int) WorkerOption {
	return func(cfg *WorkerConfig) {
		if c > 0 {
			cfg.Concurrency = c
		}
	}
}

// WithBatchSize 设置单次拉取消息批量大小。
func WithBatchSize(size int32) WorkerOption {
	return func(cfg *WorkerConfig) {
		if size > 0 {
			cfg.BatchSize = size
		}
	}
}

// WithWorkerVisibilityTimeout 设置消息可见性超时。
func WithWorkerVisibilityTimeout(timeout time.Duration) WorkerOption {
	return func(cfg *WorkerConfig) {
		if timeout > 0 {
			cfg.VisibilityTimeout = timeout
		}
	}
}

// WithPollInterval 设置队列空闲时的轮询间隔。
func WithPollInterval(interval time.Duration) WorkerOption {
	return func(cfg *WorkerConfig) {
		if interval > 0 {
			cfg.PollInterval = interval
		}
	}
}

func defaultWorkerConfig() WorkerConfig {
	return WorkerConfig{
		Concurrency:       1,
		BatchSize:         10,
		VisibilityTimeout: 30 * time.Second,
		PollInterval:      time.Second,
	}
}

// Fetcher 定义消息拉取和确认能力。
type Fetcher interface {
	Fetch(ctx context.Context, visibilityTimeout time.Duration, limit int32) ([]Message, error)
	Ack(ctx context.Context, msg Message) error
}

type extendableFetcher interface {
	Extend(ctx context.Context, msg Message, visibilityTimeout time.Duration) error
}

type queueFetcher struct {
	q         TaskQueue
	queueName string
}

func (f *queueFetcher) Fetch(ctx context.Context, visibilityTimeout time.Duration, limit int32) ([]Message, error) {
	return f.q.Receive(ctx, f.queueName, visibilityTimeout, limit)
}

func (f *queueFetcher) Ack(ctx context.Context, msg Message) error {
	return f.q.Ack(ctx, f.queueName, msg.ID)
}

func (f *queueFetcher) Extend(ctx context.Context, msg Message, visibilityTimeout time.Duration) error {
	extender, ok := f.q.(VisibilityExtender)
	if !ok {
		return nil
	}
	return extender.Extend(ctx, f.queueName, msg.ID, visibilityTimeout)
}

type topicFetcher struct {
	t          TopicBus
	topic      string
	subscriber string
}

func (f *topicFetcher) Fetch(ctx context.Context, visibilityTimeout time.Duration, limit int32) ([]Message, error) {
	return f.t.ReceiveTopic(ctx, f.topic, f.subscriber, visibilityTimeout, limit)
}

func (f *topicFetcher) Ack(ctx context.Context, msg Message) error {
	return f.t.AckTopic(ctx, f.topic, f.subscriber, msg.ID)
}

func (f *topicFetcher) Extend(ctx context.Context, msg Message, visibilityTimeout time.Duration) error {
	extender, ok := f.t.(TopicVisibilityExtender)
	if !ok {
		return nil
	}
	return extender.ExtendTopic(ctx, f.topic, f.subscriber, msg.ID, visibilityTimeout)
}

// Worker 负责拉取和并发处理队列或 Topic 消息。
type Worker struct {
	fetcher Fetcher
	handler HandlerFunc
	cfg     WorkerConfig
	mu      sync.Mutex
	started bool
	closed  bool
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// NewQueueWorker 创建基于任务队列的 Worker。
func NewQueueWorker(q TaskQueue, queueName string, handler HandlerFunc, opts ...WorkerOption) (*Worker, error) {
	if q == nil {
		return nil, errors.New("task queue is required")
	}
	if queueName == "" {
		return nil, errors.New("queue name is required")
	}
	if handler == nil {
		return nil, errors.New("handler is required")
	}
	return newWorker(&queueFetcher{q: q, queueName: queueName}, handler, opts...), nil
}

// NewTopicWorker 创建基于 Topic 订阅的 Worker。
func NewTopicWorker(t TopicBus, topic string, subscriber string, handler HandlerFunc, opts ...WorkerOption) (*Worker, error) {
	if t == nil {
		return nil, errors.New("topic bus is required")
	}
	if topic == "" {
		return nil, errors.New("topic is required")
	}
	if subscriber == "" {
		return nil, errors.New("subscriber is required")
	}
	if handler == nil {
		return nil, errors.New("handler is required")
	}
	return newWorker(&topicFetcher{t: t, topic: topic, subscriber: subscriber}, handler, opts...), nil
}

func newWorker(fetcher Fetcher, handler HandlerFunc, opts ...WorkerOption) *Worker {
	cfg := defaultWorkerConfig()
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return &Worker{
		fetcher: fetcher,
		handler: handler,
		cfg:     cfg,
	}
}

// Start 启动后台消费循环。
func (w *Worker) Start(ctx context.Context) error {
	w.mu.Lock()
	if w.started {
		w.mu.Unlock()
		return errors.New("worker already started")
	}
	if w.closed {
		w.mu.Unlock()
		return errors.New("worker is closed")
	}
	w.started = true
	workerCtx, cancel := context.WithCancel(ctx)
	w.cancel = cancel
	w.wg.Add(w.cfg.Concurrency)
	w.mu.Unlock()

	for i := 0; i < w.cfg.Concurrency; i++ {
		go func(workerID int) {
			defer w.wg.Done()
			w.runLoop(workerCtx, workerID)
		}(i)
	}
	return nil
}

func (w *Worker) runLoop(ctx context.Context, workerID int) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		messages, err := w.fetcher.Fetch(ctx, w.cfg.VisibilityTimeout, w.cfg.BatchSize)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("worker fetch messages failed", "worker_id", workerID, "err", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(w.cfg.PollInterval):
				continue
			}
		}

		if len(messages) == 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(w.cfg.PollInterval):
				continue
			}
		}

		for _, msg := range messages {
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
			slog.Error("worker panic recovered",
				"message_id", msg.ID,
				"topic", msg.Topic,
				"queue", msg.Queue,
				"panic", fmt.Sprintf("%v", r),
			)
		}
	}()

	stopExtend := w.startVisibilityRenewal(ctx, msg)
	err := w.handler(ctx, msg)
	stopExtend()
	if err != nil {
		slog.Warn("worker handle message failed",
			"message_id", msg.ID,
			"topic", msg.Topic,
			"queue", msg.Queue,
			"err", err,
		)
		return
	}

	if err := w.fetcher.Ack(ctx, msg); err != nil {
		slog.Warn("worker ack message failed",
			"message_id", msg.ID,
			"topic", msg.Topic,
			"queue", msg.Queue,
			"err", err,
		)
	}
}

func (w *Worker) startVisibilityRenewal(ctx context.Context, msg Message) func() {
	extender, ok := w.fetcher.(extendableFetcher)
	if !ok || w.cfg.VisibilityTimeout <= 0 {
		return func() {}
	}
	interval := max(w.cfg.VisibilityTimeout/3, 50*time.Millisecond)
	renewCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-renewCtx.Done():
				return
			case <-ticker.C:
				extendCtx, extendCancel := context.WithTimeout(renewCtx, min(interval, 5*time.Second))
				err := extender.Extend(extendCtx, msg, w.cfg.VisibilityTimeout)
				extendCancel()
				if err != nil && renewCtx.Err() == nil {
					slog.Warn("worker extend message visibility failed",
						"message_id", msg.ID,
						"topic", msg.Topic,
						"queue", msg.Queue,
						"err", err,
					)
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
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
