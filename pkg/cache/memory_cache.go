package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

type memoryValueEntry struct {
	payload   []byte
	expiresAt time.Time
}

type memoryCounterEntry struct {
	count     int64
	expiresAt time.Time
}

// MemoryCache 提供进程内线程安全的 Cache 接口实现，主要用于 PG 模式下高频全局 API 限流，
// 避免每次请求写入 PostgreSQL 引发不必要磁盘写放大。
type MemoryCache struct {
	mu       sync.Mutex
	values   map[string]memoryValueEntry
	counters map[string]memoryCounterEntry
}

// NewMemoryCache 创建一个进程内内存缓存实例。
func NewMemoryCache() *MemoryCache {
	return &MemoryCache{
		values:   make(map[string]memoryValueEntry),
		counters: make(map[string]memoryCounterEntry),
	}
}

// Set 写入缓存值并设置 TTL。
func (m *MemoryCache) Set(_ context.Context, key string, value any, ttl time.Duration) error {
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
	expiresAt := time.Now().Add(ttl)

	m.mu.Lock()
	m.values[key] = memoryValueEntry{payload: payload, expiresAt: expiresAt}
	m.mu.Unlock()
	return nil
}

// Get 读取未过期的缓存值。
func (m *MemoryCache) Get(_ context.Context, key string, dest any) (bool, error) {
	if strings.TrimSpace(key) == "" {
		return false, fmt.Errorf("cache key is required")
	}
	now := time.Now()
	m.mu.Lock()
	entry, ok := m.values[key]
	if !ok {
		m.mu.Unlock()
		return false, nil
	}
	if !now.Before(entry.expiresAt) {
		delete(m.values, key)
		m.mu.Unlock()
		return false, nil
	}
	payload := append([]byte(nil), entry.payload...)
	m.mu.Unlock()

	if err := json.Unmarshal(payload, dest); err != nil {
		return false, err
	}
	return true, nil
}

// Take 读取未过期的缓存值并原子删除该 key。
func (m *MemoryCache) Take(_ context.Context, key string, dest any) (bool, error) {
	if strings.TrimSpace(key) == "" {
		return false, fmt.Errorf("cache key is required")
	}
	now := time.Now()
	m.mu.Lock()
	entry, ok := m.values[key]
	if ok {
		delete(m.values, key)
	}
	m.mu.Unlock()
	if !ok || !now.Before(entry.expiresAt) {
		return false, nil
	}
	if err := json.Unmarshal(entry.payload, dest); err != nil {
		return false, err
	}
	return true, nil
}

// Delete 删除指定 key（含计数器与普通键值）。
func (m *MemoryCache) Delete(_ context.Context, key string) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("cache key is required")
	}
	m.mu.Lock()
	delete(m.values, key)
	delete(m.counters, key)
	m.mu.Unlock()
	return nil
}

// Incr 对指定 key 进行固定窗口原子自增，并返回当前计数值和剩余窗口 TTL。
func (m *MemoryCache) Incr(_ context.Context, key string, ttl time.Duration) (int64, time.Duration, error) {
	if strings.TrimSpace(key) == "" {
		return 0, 0, fmt.Errorf("cache key is required")
	}
	if ttl <= 0 {
		return 0, 0, fmt.Errorf("cache ttl must be greater than 0")
	}
	now := time.Now()
	m.mu.Lock()
	entry, ok := m.counters[key]
	if !ok || !now.Before(entry.expiresAt) {
		entry = memoryCounterEntry{
			count:     1,
			expiresAt: now.Add(ttl),
		}
		m.counters[key] = entry
		m.mu.Unlock()
		return 1, ttl, nil
	}
	entry.count++
	m.counters[key] = entry
	remaining := entry.expiresAt.Sub(now)
	m.mu.Unlock()

	if remaining <= 0 {
		remaining = time.Millisecond
	}
	return entry.count, remaining, nil
}

// CleanupExpired 清理全部已过期的键与计数器，返回清理条数。
func (m *MemoryCache) CleanupExpired(now time.Time) int {
	if now.IsZero() {
		now = time.Now()
	}
	removed := 0
	m.mu.Lock()
	for k, v := range m.values {
		if !now.Before(v.expiresAt) {
			delete(m.values, k)
			removed++
		}
	}
	for k, c := range m.counters {
		if !now.Before(c.expiresAt) {
			delete(m.counters, k)
			removed++
		}
	}
	m.mu.Unlock()
	return removed
}

// StartCleanup 启动后台定时过期清理任务，ctx 取消后退出并关闭返回通道。
func (m *MemoryCache) StartCleanup(ctx context.Context, interval time.Duration) <-chan struct{} {
	if interval <= 0 {
		interval = time.Minute
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				m.CleanupExpired(now)
			}
		}
	}()
	return done
}
