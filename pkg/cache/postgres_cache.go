package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DBTX 定义 pgx 执行查询的最小接口。
type DBTX interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// PostgresCache 使用 PostgreSQL 表保存缓存数据。
type PostgresCache struct {
	db          DBTX
	cleanupOnce sync.Once
	cleanupDone chan struct{}
}

// NewPostgresCache 创建基于 PostgreSQL 表的缓存实现。
func NewPostgresCache(db DBTX) *PostgresCache {
	return &PostgresCache{db: db}
}

// Set 写入缓存值并设置过期时间。
func (c *PostgresCache) Set(ctx context.Context, key string, value any, ttl time.Duration) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("cache key is required")
	}
	if ttl <= 0 {
		return fmt.Errorf("cache ttl must be greater than 0")
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	const query = `
	INSERT INTO app_runtime.cache_entries (key, value, expires_at)
	VALUES ($1, $2, now() + ($3::bigint * interval '1 millisecond'))
	ON CONFLICT (key) DO UPDATE
SET value = EXCLUDED.value,
    expires_at = EXCLUDED.expires_at,
    updated_at = now()`

	_, err = c.db.Exec(ctx, query, key, payload, durationMillisecondsCeil(ttl))
	return err
}

// Get 读取未过期的缓存值。
func (c *PostgresCache) Get(ctx context.Context, key string, dest any) (bool, error) {
	if strings.TrimSpace(key) == "" {
		return false, fmt.Errorf("cache key is required")
	}
	const query = `
SELECT value
FROM app_runtime.cache_entries
WHERE key = $1 AND expires_at > now()`

	var payload []byte
	err := c.db.QueryRow(ctx, query, key).Scan(&payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(payload, dest); err != nil {
		return false, err
	}
	return true, nil
}

// Incr 在指定 key 上原子自增并设置/维护过期时间。
// 若 key 不存在或已过期，则计数值重置为 1 并设置 TTL；若未过期，则累加计数值。
// 返回当前自增后的计数值以及该 key 实际剩余的有效 TTL。
func (c *PostgresCache) Incr(ctx context.Context, key string, ttl time.Duration) (int64, time.Duration, error) {
	if strings.TrimSpace(key) == "" {
		return 0, 0, fmt.Errorf("cache key is required")
	}
	if ttl <= 0 {
		return 0, 0, fmt.Errorf("cache ttl must be greater than 0")
	}
	const query = `
INSERT INTO app_runtime.cache_entries (key, value, expires_at)
VALUES ($1, to_jsonb(1::bigint), now() + ($2::bigint * interval '1 millisecond'))
ON CONFLICT (key) DO UPDATE
SET value = CASE
        WHEN app_runtime.cache_entries.expires_at <= now() THEN to_jsonb(1::bigint)
        ELSE to_jsonb(COALESCE((app_runtime.cache_entries.value #>> '{}')::bigint, 0) + 1)
    END,
    expires_at = CASE
        WHEN app_runtime.cache_entries.expires_at <= now() THEN now() + ($2::bigint * interval '1 millisecond')
        ELSE app_runtime.cache_entries.expires_at
    END,
    updated_at = now()
RETURNING (value #>> '{}')::bigint, GREATEST(0, CEIL(EXTRACT(EPOCH FROM (expires_at - now())) * 1000))::bigint`

	var (
		count int64
		ttlMs int64
	)
	err := c.db.QueryRow(ctx, query, key, durationMillisecondsCeil(ttl)).Scan(&count, &ttlMs)
	if err != nil {
		return 0, 0, err
	}
	remainingTTL := time.Duration(ttlMs) * time.Millisecond
	if remainingTTL <= 0 {
		remainingTTL = ttl
	}
	return count, remainingTTL, nil
}

// Take 读取未过期的缓存值并删除该 key。
func (c *PostgresCache) Take(ctx context.Context, key string, dest any) (bool, error) {
	if strings.TrimSpace(key) == "" {
		return false, fmt.Errorf("cache key is required")
	}
	const query = `
DELETE FROM app_runtime.cache_entries
WHERE key = $1 AND expires_at > now()
RETURNING value`

	var payload []byte
	err := c.db.QueryRow(ctx, query, key).Scan(&payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(payload, dest); err != nil {
		return false, err
	}
	return true, nil
}

// Delete 删除缓存 key。
func (c *PostgresCache) Delete(ctx context.Context, key string) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("cache key is required")
	}
	const query = `
DELETE FROM app_runtime.cache_entries
WHERE key = $1`

	_, err := c.db.Exec(ctx, query, key)
	return err
}

// StartCleanup 启动 PostgreSQL 缓存过期数据清理循环并返回完成信号。
func (c *PostgresCache) StartCleanup(ctx context.Context, interval time.Duration) <-chan struct{} {
	if c == nil || c.db == nil || interval <= 0 {
		return closedSignal()
	}
	c.cleanupOnce.Do(func() {
		c.cleanupDone = make(chan struct{})
		go func() {
			defer close(c.cleanupDone)
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					const query = `
	DELETE FROM app_runtime.cache_entries
	WHERE expires_at <= now()`

					res, err := c.db.Exec(ctx, query)
					if err != nil {
						if ctx.Err() != nil {
							return
						}
						slog.Warn("cleanup expired cache entries failed", "err", err)
						continue
					}
					deleted := res.RowsAffected()
					if deleted > 0 {
						slog.Debug("cleanup expired cache entries", "deleted", deleted)
					}
				}
			}
		}()
	})
	return c.cleanupDone
}

func closedSignal() <-chan struct{} {
	done := make(chan struct{})
	close(done)
	return done
}
