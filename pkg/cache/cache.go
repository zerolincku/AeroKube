// Package cache 定义缓存接口并提供 PostgreSQL、Redis 实现。
package cache

import (
	"context"
	"time"
)

// Cache 表示带 TTL 的键值缓存接口。
type Cache interface {
	Set(ctx context.Context, key string, value any, ttl time.Duration) error
	Get(ctx context.Context, key string, dest any) (bool, error)
	Take(ctx context.Context, key string, dest any) (bool, error)
	Delete(ctx context.Context, key string) error
	Incr(ctx context.Context, key string, ttl time.Duration) (int64, time.Duration, error)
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
