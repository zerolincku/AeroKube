package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisCache 使用 Redis 保存缓存数据。
type RedisCache struct {
	client *redis.Client
	prefix string
}

// NewRedisCache 创建基于 Redis String 的缓存实现。
func NewRedisCache(client *redis.Client, prefix string) *RedisCache {
	return &RedisCache{
		client: client,
		prefix: prefix,
	}
}

// Set 写入缓存值并设置过期时间。
func (c *RedisCache) Set(ctx context.Context, key string, value any, ttl time.Duration) error {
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
	return c.client.Set(ctx, c.fullKey(key), payload, ttl).Err()
}

// Get 读取未过期的缓存值。
func (c *RedisCache) Get(ctx context.Context, key string, dest any) (bool, error) {
	if strings.TrimSpace(key) == "" {
		return false, fmt.Errorf("cache key is required")
	}
	payload, err := c.client.Get(ctx, c.fullKey(key)).Bytes()
	if errors.Is(err, redis.Nil) {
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

// Take 读取缓存值并删除该 key。
func (c *RedisCache) Take(ctx context.Context, key string, dest any) (bool, error) {
	if strings.TrimSpace(key) == "" {
		return false, fmt.Errorf("cache key is required")
	}
	payload, err := c.client.GetDel(ctx, c.fullKey(key)).Bytes()
	if errors.Is(err, redis.Nil) {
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
func (c *RedisCache) Delete(ctx context.Context, key string) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("cache key is required")
	}
	return c.client.Del(ctx, c.fullKey(key)).Err()
}

var redisIncrScript = redis.NewScript(`
local current = redis.call('INCR', KEYS[1])
if current == 1 then
    redis.call('PEXPIRE', KEYS[1], ARGV[1])
else
    local ttl = redis.call('PTTL', KEYS[1])
    if ttl == -1 then
        redis.call('PEXPIRE', KEYS[1], ARGV[1])
    end
end
local ttl = redis.call('PTTL', KEYS[1])
return {current, ttl}
`)

// Incr 在指定 key 上原子自增并设置/维护过期时间。
// 返回当前自增后的计数值以及该 key 实际剩余的有效 TTL。
func (c *RedisCache) Incr(ctx context.Context, key string, ttl time.Duration) (int64, time.Duration, error) {
	if strings.TrimSpace(key) == "" {
		return 0, 0, fmt.Errorf("cache key is required")
	}
	if ttl <= 0 {
		return 0, 0, fmt.Errorf("cache ttl must be greater than 0")
	}
	res, err := redisIncrScript.Run(ctx, c.client, []string{c.fullKey(key)}, durationMillisecondsCeil(ttl)).Slice()
	if err != nil {
		return 0, 0, err
	}
	if len(res) < 2 {
		return 0, 0, fmt.Errorf("unexpected redis script response: %v", res)
	}
	count, ok := res[0].(int64)
	if !ok {
		return 0, 0, fmt.Errorf("unexpected redis script count type: %T", res[0])
	}
	ttlMs, ok := res[1].(int64)
	if !ok {
		return 0, 0, fmt.Errorf("unexpected redis script ttl type: %T", res[1])
	}
	remainingTTL := time.Duration(ttlMs) * time.Millisecond
	if remainingTTL <= 0 {
		remainingTTL = ttl
	}
	return count, remainingTTL, nil
}

func (c *RedisCache) fullKey(key string) string {
	return c.prefix + key
}
