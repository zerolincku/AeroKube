// Package cache 定义缓存接口并提供 PostgreSQL、Redis 与内存实现。
package cache

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"aero-kube/internal/config"

	"github.com/redis/go-redis/v9"
)

const (
	sqlPGSet   = `INSERT INTO app_runtime.cache_entries (key, value, expires_at) VALUES ($1, $2, now() + ($3::bigint * interval '1 millisecond')) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, expires_at = EXCLUDED.expires_at, updated_at = now()`
	sqlPGGet   = `SELECT value FROM app_runtime.cache_entries WHERE key = $1 AND expires_at > now()`
	sqlPGTake  = `DELETE FROM app_runtime.cache_entries WHERE key = $1 AND expires_at > now() RETURNING value`
	sqlPGDel   = `DELETE FROM app_runtime.cache_entries WHERE key = $1`
	sqlPGClean = `DELETE FROM app_runtime.cache_entries WHERE expires_at <= now()`
	sqlPGIncr  = `INSERT INTO app_runtime.cache_entries (key, value, expires_at) VALUES ($1, to_jsonb(1::bigint), now() + ($2::bigint * interval '1 millisecond')) ON CONFLICT (key) DO UPDATE SET value = CASE WHEN app_runtime.cache_entries.expires_at <= now() THEN to_jsonb(1::bigint) ELSE to_jsonb(COALESCE((app_runtime.cache_entries.value #>> '{}')::bigint, 0) + 1) END, expires_at = CASE WHEN app_runtime.cache_entries.expires_at <= now() THEN now() + ($2::bigint * interval '1 millisecond') ELSE app_runtime.cache_entries.expires_at END, updated_at = now() RETURNING (value #>> '{}')::bigint, GREATEST(0, CEIL(EXTRACT(EPOCH FROM (expires_at - now())) * 1000))::bigint`
)

// Cache 表示带 TTL 的键值缓存接口。
type Cache interface {
	Set(ctx context.Context, key string, value any, ttl time.Duration) error
	Get(ctx context.Context, key string, dest any) (bool, error)
	Take(ctx context.Context, key string, dest any) (bool, error)
	Delete(ctx context.Context, key string) error
	Incr(ctx context.Context, key string, ttl time.Duration) (int64, time.Duration, error)
}

// Runtime 表示缓存运行时及其关闭逻辑。
type Runtime struct {
	Store     Cache
	stop      func()
	ping      func(context.Context) error
	closeOnce sync.Once
}

// NewRuntime 根据配置创建缓存运行时。
func NewRuntime(ctx context.Context, cfg config.CacheConfig, db *sql.DB) (*Runtime, error) {
	switch cfg.Provider {
	case "memory":
		store := NewMemoryCache()
		cCtx, cancel := context.WithCancel(ctx)
		done := store.StartCleanup(cCtx, cfg.CleanupInterval)
		return &Runtime{Store: store, stop: func() { cancel(); <-done }}, nil
	case "pg":
		if db == nil {
			return nil, fmt.Errorf("postgres cache pool is required")
		}
		store := NewPostgresCache(SQLDBTX(db))
		cCtx, cancel := context.WithCancel(ctx)
		done := store.StartCleanup(cCtx, cfg.CleanupInterval)
		return &Runtime{Store: store, stop: func() { cancel(); <-done }, ping: db.PingContext}, nil
	case "redis":
		cl := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr, Username: cfg.Redis.Username, Password: cfg.Redis.Password, DB: cfg.Redis.DB})
		if err := cl.Ping(ctx).Err(); err != nil {
			_ = cl.Close()
			return nil, fmt.Errorf("connect redis cache failed: %w", err)
		}
		stop := func() {
			if err := cl.Close(); err != nil {
				slog.Warn("close cache runtime failed", "err", err)
			}
		}
		return &Runtime{Store: NewRedisCache(cl, cfg.Redis.KeyPrefix), stop: stop, ping: func(c context.Context) error { return cl.Ping(c).Err() }}, nil
	default:
		return nil, fmt.Errorf("unsupported cache provider: %s", cfg.Provider)
	}
}

// NewRuntimeWithPinger 创建带有自定义 Ping 探活逻辑的缓存运行时（主要用于测试及就绪探针验证）。
func NewRuntimeWithPinger(store Cache, ping func(context.Context) error) *Runtime {
	return &Runtime{Store: store, ping: ping}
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
	if r != nil {
		r.closeOnce.Do(func() {
			if r.stop != nil {
				r.stop()
			}
		})
	}
}

var errCacheMiss = errors.New("cache miss")

func durationMillisecondsCeil(d time.Duration) int64 {
	return max(int64((max(d, 0)+time.Millisecond-1)/time.Millisecond), 1)
}
func checkKey(key string, ttl ...time.Duration) error {
	if strings.TrimSpace(key) == "" {
		return errors.New("cache key is required")
	}
	if len(ttl) > 0 && ttl[0] <= 0 {
		return errors.New("cache ttl must be greater than 0")
	}
	return nil
}
func remTTL(ms int64, fallback time.Duration) time.Duration {
	if rem := time.Duration(ms) * time.Millisecond; rem > 0 {
		return rem
	}
	return fallback
}
func startTickerLoop(ctx context.Context, interval time.Duration, tick func(time.Time) bool) chan struct{} {
	done := make(chan struct{})
	if interval <= 0 {
		close(done)
		return done
	}
	go func() {
		defer close(done)
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				if !tick(now) {
					return
				}
			}
		}
	}()
	return done
}

type baseCache struct {
	miss error
	set  func(context.Context, string, []byte, time.Duration) error
	get  func(context.Context, string, bool) ([]byte, error)
	del  func(context.Context, string) error
	incr func(context.Context, string, time.Duration) (int64, time.Duration, error)
}

// Set 写入缓存值并设置过期时间。
func (b *baseCache) Set(ctx context.Context, key string, value any, ttl time.Duration) error {
	if err := checkKey(key, ttl); err != nil {
		return err
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return b.set(ctx, key, payload, ttl)
}

// Get 读取未过期的缓存值。
func (b *baseCache) Get(ctx context.Context, key string, dest any) (bool, error) {
	return b.read(ctx, key, dest, false)
}

// Take 读取未过期的缓存值并删除该 key。
func (b *baseCache) Take(ctx context.Context, key string, dest any) (bool, error) {
	return b.read(ctx, key, dest, true)
}

func (b *baseCache) read(ctx context.Context, key string, dest any, take bool) (bool, error) {
	if err := checkKey(key); err != nil {
		return false, err
	}
	payload, err := b.get(ctx, key, take)
	if errors.Is(err, b.miss) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	err = json.Unmarshal(payload, dest)
	return err == nil, err
}

// Delete 删除缓存 key。
func (b *baseCache) Delete(ctx context.Context, key string) error {
	if err := checkKey(key); err != nil {
		return err
	}
	return b.del(ctx, key)
}

// Incr 在指定 key 上原子自增并设置/维护过期时间。
func (b *baseCache) Incr(ctx context.Context, key string, ttl time.Duration) (int64, time.Duration, error) {
	if err := checkKey(key, ttl); err != nil {
		return 0, 0, err
	}
	return b.incr(ctx, key, ttl)
}

type memoryEntry[T any] struct {
	val       T
	expiresAt time.Time
}

// MemoryCache 提供进程内线程安全的 Cache 接口实现，主要用于 PG 模式下高频全局 API 限流。
type MemoryCache struct {
	baseCache
	mu       sync.Mutex
	values   map[string]memoryEntry[[]byte]
	counters map[string]memoryEntry[int64]
}

// NewMemoryCache 创建一个进程内内存缓存实例。
func NewMemoryCache() *MemoryCache {
	m := &MemoryCache{values: map[string]memoryEntry[[]byte]{}, counters: map[string]memoryEntry[int64]{}}
	m.baseCache = baseCache{
		miss: errCacheMiss,
		set: func(_ context.Context, k string, b []byte, ttl time.Duration) error {
			m.mu.Lock()
			m.values[k] = memoryEntry[[]byte]{val: b, expiresAt: time.Now().Add(ttl)}
			m.mu.Unlock()
			return nil
		},
		get: func(_ context.Context, k string, take bool) ([]byte, error) {
			now := time.Now()
			m.mu.Lock()
			defer m.mu.Unlock()
			e, ok := m.values[k]
			expired := !ok || !now.Before(e.expiresAt)
			if ok && (take || expired) {
				delete(m.values, k)
			}
			if expired {
				return nil, errCacheMiss
			}
			return append([]byte(nil), e.val...), nil
		},
		del: func(_ context.Context, k string) error {
			m.mu.Lock()
			delete(m.values, k)
			delete(m.counters, k)
			m.mu.Unlock()
			return nil
		},
		incr: func(_ context.Context, k string, ttl time.Duration) (int64, time.Duration, error) {
			now := time.Now()
			m.mu.Lock()
			defer m.mu.Unlock()
			if e, ok := m.counters[k]; ok && now.Before(e.expiresAt) {
				e.val++
				m.counters[k] = e
				return e.val, max(e.expiresAt.Sub(now), time.Millisecond), nil
			}
			m.counters[k] = memoryEntry[int64]{val: 1, expiresAt: now.Add(ttl)}
			return 1, ttl, nil
		},
	}
	return m
}

func purgeExpired[T any](entries map[string]memoryEntry[T], now time.Time) int {
	n := 0
	for k, e := range entries {
		if !now.Before(e.expiresAt) {
			delete(entries, k)
			n++
		}
	}
	return n
}

// CleanupExpired 清理全部已过期的键与计数器，返回清理条数。
func (m *MemoryCache) CleanupExpired(now time.Time) int {
	if now.IsZero() {
		now = time.Now()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return purgeExpired(m.values, now) + purgeExpired(m.counters, now)
}

// StartCleanup 启动后台定时过期清理任务，ctx 取消后退出并关闭返回通道。
func (m *MemoryCache) StartCleanup(ctx context.Context, interval time.Duration) <-chan struct{} {
	if interval <= 0 {
		interval = time.Minute
	}
	return startTickerLoop(ctx, interval, func(now time.Time) bool { m.CleanupExpired(now); return true })
}

// Row 抽象单行扫描接口。
type Row interface {
	Scan(dest ...any) error
}

// DBTX 定义 database/sql 执行查询的最小接口。
type DBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) Row
}

type sqlDBTXAdapter struct{ db *sql.DB }

func (a sqlDBTXAdapter) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return a.db.ExecContext(ctx, query, args...)
}

func (a sqlDBTXAdapter) QueryRowContext(ctx context.Context, query string, args ...any) Row {
	return a.db.QueryRowContext(ctx, query, args...)
}

// SQLDBTX 将 *sql.DB 适配为 DBTX 接口。
func SQLDBTX(db *sql.DB) DBTX { return sqlDBTXAdapter{db: db} }

// PostgresCache 使用 PostgreSQL 表保存缓存数据。
type PostgresCache struct {
	baseCache
	db          DBTX
	cleanupOnce sync.Once
	cleanupDone chan struct{}
}

// NewPostgresCache 创建基于 PostgreSQL 表的缓存实现。
func NewPostgresCache(db DBTX) *PostgresCache {
	c := &PostgresCache{db: db}
	c.baseCache = baseCache{
		miss: sql.ErrNoRows,
		set: func(ctx context.Context, k string, b []byte, ttl time.Duration) error {
			_, err := db.ExecContext(ctx, sqlPGSet, k, b, durationMillisecondsCeil(ttl))
			return err
		},
		get: func(ctx context.Context, k string, take bool) ([]byte, error) {
			q := sqlPGGet
			if take {
				q = sqlPGTake
			}
			var b []byte
			err := db.QueryRowContext(ctx, q, k).Scan(&b)
			return b, err
		},
		del: func(ctx context.Context, k string) error { _, err := db.ExecContext(ctx, sqlPGDel, k); return err },
		incr: func(ctx context.Context, k string, ttl time.Duration) (int64, time.Duration, error) {
			var n, ms int64
			if err := db.QueryRowContext(ctx, sqlPGIncr, k, durationMillisecondsCeil(ttl)).Scan(&n, &ms); err != nil {
				return 0, 0, err
			}
			return n, remTTL(ms, ttl), nil
		},
	}
	return c
}

// StartCleanup 启动 PostgreSQL 缓存过期数据清理循环并返回完成信号。
func (c *PostgresCache) StartCleanup(ctx context.Context, interval time.Duration) <-chan struct{} {
	if c == nil || c.db == nil || interval <= 0 {
		return startTickerLoop(ctx, 0, nil)
	}
	c.cleanupOnce.Do(func() {
		c.cleanupDone = startTickerLoop(ctx, interval, func(time.Time) bool {
			if res, err := c.db.ExecContext(ctx, sqlPGClean); err != nil {
				if ctx.Err() != nil {
					return false
				}
				slog.Warn("cleanup expired cache entries failed", "err", err)
			} else if n, err := res.RowsAffected(); err == nil && n > 0 {
				slog.Debug("cleanup expired cache entries", "deleted", n)
			}
			return true
		})
	})
	return c.cleanupDone
}

// RedisCache 使用 Redis 保存缓存数据。
type RedisCache struct{ baseCache }

var redisIncrScript = redis.NewScript("local c = redis.call('INCR', KEYS[1])\nif c == 1 or redis.call('PTTL', KEYS[1]) == -1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end\nreturn {c, redis.call('PTTL', KEYS[1])}")

// NewRedisCache 创建基于 Redis String 的缓存实现。
func NewRedisCache(client *redis.Client, prefix string) *RedisCache {
	return &RedisCache{baseCache: baseCache{
		miss: redis.Nil,
		set: func(ctx context.Context, k string, b []byte, ttl time.Duration) error {
			return client.Set(ctx, prefix+k, b, ttl).Err()
		},
		get: func(ctx context.Context, k string, take bool) ([]byte, error) {
			if take {
				return client.GetDel(ctx, prefix+k).Bytes()
			}
			return client.Get(ctx, prefix+k).Bytes()
		},
		del: func(ctx context.Context, k string) error { return client.Del(ctx, prefix+k).Err() },
		incr: func(ctx context.Context, k string, ttl time.Duration) (int64, time.Duration, error) {
			res, err := redisIncrScript.Run(ctx, client, []string{prefix + k}, durationMillisecondsCeil(ttl)).Int64Slice()
			if err != nil || len(res) < 2 {
				return 0, 0, cmp.Or(err, fmt.Errorf("unexpected redis script response: %v", res))
			}
			return res[0], remTTL(res[1], ttl), nil
		},
	}}
}
