package cache

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"aero-kube/internal/config"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// Runtime 表示缓存运行时及其关闭逻辑。
type Runtime struct {
	Store     Cache
	cancel    context.CancelFunc
	done      <-chan struct{}
	close     func() error
	ping      func(context.Context) error
	closeOnce sync.Once
}

// NewRuntime 根据配置创建缓存运行时。
func NewRuntime(ctx context.Context, cfg config.CacheConfig, pool *pgxpool.Pool) (*Runtime, error) {
	switch cfg.Provider {
	case "pg":
		if pool == nil {
			return nil, fmt.Errorf("postgres cache pool is required")
		}
		store := NewPostgresCache(pool)
		cleanupCtx, cancel := context.WithCancel(ctx)
		done := store.StartCleanup(cleanupCtx, cfg.CleanupInterval)
		return &Runtime{
			Store:  store,
			cancel: cancel,
			done:   done,
			ping:   pool.Ping,
		}, nil
	case "redis":
		client := redis.NewClient(&redis.Options{
			Addr:     cfg.Redis.Addr,
			Username: cfg.Redis.Username,
			Password: cfg.Redis.Password,
			DB:       cfg.Redis.DB,
		})
		if err := client.Ping(ctx).Err(); err != nil {
			_ = client.Close()
			return nil, fmt.Errorf("connect redis cache failed: %w", err)
		}
		return &Runtime{
			Store: NewRedisCache(client, cfg.Redis.KeyPrefix),
			close: client.Close,
			ping: func(c context.Context) error {
				return client.Ping(c).Err()
			},
		}, nil
	default:
		return nil, fmt.Errorf("unsupported cache provider: %s", cfg.Provider)
	}
}

// Ping 检查缓存服务的健康连通性。
func (r *Runtime) Ping(ctx context.Context) error {
	if r == nil || r.ping == nil {
		return nil
	}
	return r.ping(ctx)
}

// Close 关闭缓存运行时持有的外部连接。
func (r *Runtime) Close() {
	if r == nil {
		return
	}
	r.closeOnce.Do(func() {
		if r.cancel != nil {
			r.cancel()
		}
		if r.done != nil {
			<-r.done
		}
		if r.close != nil {
			if err := r.close(); err != nil {
				slog.Warn("close cache runtime failed", "err", err)
			}
		}
	})
}

// NewRuntimeWithPinger 创建带有自定义 Ping 探活逻辑的缓存运行时（主要用于测试及就绪探针验证）。
func NewRuntimeWithPinger(store Cache, ping func(context.Context) error) *Runtime {
	return &Runtime{
		Store: store,
		ping:  ping,
	}
}
