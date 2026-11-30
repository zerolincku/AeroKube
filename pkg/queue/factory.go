// Package queue 定义任务队列和 topic 广播接口，并提供 PGMQ、RabbitMQ 实现。
package queue

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"aero-kube/internal/config"

	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"
)

// Runtime 表示消息队列运行时及其关闭逻辑。
type Runtime struct {
	Tasks     TaskQueue
	Topics    TopicBus
	close     func() error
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
		return &Runtime{
			Tasks:  q,
			Topics: q,
			ping:   pool.Ping,
		}, nil
	case "rabbitmq":
		conn, err := amqp.Dial(cfg.RabbitMQ.URL)
		if err != nil {
			return nil, fmt.Errorf("connect rabbitmq failed: %w", err)
		}
		q := NewRabbitMQQueue(conn, cfg.RabbitMQ.Exchange)
		return &Runtime{
			Tasks:  q,
			Topics: q,
			close:  q.Close,
			ping: func(_ context.Context) error {
				if conn.IsClosed() {
					return fmt.Errorf("rabbitmq connection is closed")
				}
				return nil
			},
		}, nil
	default:
		return nil, fmt.Errorf("unsupported queue provider: %s", cfg.Provider)
	}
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
	if r == nil {
		return
	}
	r.closeOnce.Do(func() {
		if r.close != nil {
			if err := r.close(); err != nil {
				slog.Warn("close queue runtime failed", "err", err)
			}
		}
	})
}

// NewRuntimeWithPinger 创建带有自定义 Ping 探活逻辑的消息队列运行时（主要用于测试及就绪探针验证）。
func NewRuntimeWithPinger(tasks TaskQueue, topics TopicBus, ping func(context.Context) error) *Runtime {
	return &Runtime{
		Tasks:  tasks,
		Topics: topics,
		ping:   ping,
	}
}
