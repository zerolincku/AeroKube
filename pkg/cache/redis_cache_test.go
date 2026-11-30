package cache

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

type cachePayload struct {
	Name string `json:"name"`
	Age  int    `json:"age"`
}

func TestRedisCacheSetGetTakeDeleteAndTTL(t *testing.T) {
	ctx := context.Background()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer func() {
		_ = client.Close()
	}()

	store := NewRedisCache(client, "test:")
	want := cachePayload{Name: "alice", Age: 18}

	if err := store.Set(ctx, "user:1", want, time.Minute); err != nil {
		t.Fatalf("set cache: %v", err)
	}

	var got cachePayload
	found, err := store.Get(ctx, "user:1", &got)
	if err != nil {
		t.Fatalf("get cache: %v", err)
	}
	if !found {
		t.Fatal("expected cache hit")
	}
	if got != want {
		t.Fatalf("cache payload mismatch: got %+v want %+v", got, want)
	}

	var taken cachePayload
	found, err = store.Take(ctx, "user:1", &taken)
	if err != nil {
		t.Fatalf("take cache: %v", err)
	}
	if !found || taken != want {
		t.Fatalf("take payload mismatch: found=%v got=%+v want=%+v", found, taken, want)
	}
	found, err = store.Get(ctx, "user:1", &got)
	if err != nil {
		t.Fatalf("get after take: %v", err)
	}
	if found {
		t.Fatal("expected cache miss after take")
	}

	if err := store.Set(ctx, "user:2", want, time.Second); err != nil {
		t.Fatalf("set cache for ttl: %v", err)
	}
	server.FastForward(2 * time.Second)
	found, err = store.Get(ctx, "user:2", &got)
	if err != nil {
		t.Fatalf("get expired cache: %v", err)
	}
	if found {
		t.Fatal("expected cache miss after ttl")
	}

	if err := store.Set(ctx, "user:3", want, time.Minute); err != nil {
		t.Fatalf("set cache for delete: %v", err)
	}
	if err := store.Delete(ctx, "user:3"); err != nil {
		t.Fatalf("delete cache: %v", err)
	}
	found, err = store.Get(ctx, "user:3", &got)
	if err != nil {
		t.Fatalf("get deleted cache: %v", err)
	}
	if found {
		t.Fatal("expected cache miss after delete")
	}
}

func TestRedisCacheValidation(t *testing.T) {
	ctx := context.Background()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer func() {
		_ = client.Close()
	}()

	store := NewRedisCache(client, "test:")
	if err := store.Set(ctx, "", cachePayload{}, time.Minute); err == nil {
		t.Fatal("expected empty key error")
	}
	if err := store.Set(ctx, "key", cachePayload{}, 0); err == nil {
		t.Fatal("expected ttl error")
	}
	if _, err := store.Get(ctx, "", &cachePayload{}); err == nil {
		t.Fatal("expected empty get key error")
	}
	if _, err := store.Take(ctx, "", &cachePayload{}); err == nil {
		t.Fatal("expected empty take key error")
	}
	if err := store.Delete(ctx, ""); err == nil {
		t.Fatal("expected empty delete key error")
	}
}

func TestRedisCacheUnmarshalError(t *testing.T) {
	ctx := context.Background()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer func() {
		_ = client.Close()
	}()

	store := NewRedisCache(client, "test:")
	if err := server.Set("test:corrupt", "corrupt-json-string"); err != nil {
		t.Fatalf("setup miniredis corrupt key: %v", err)
	}

	var got cachePayload
	if _, err := store.Get(ctx, "corrupt", &got); err == nil {
		t.Fatal("expected unmarshal error on Get")
	}
	if _, err := store.Take(ctx, "corrupt", &got); err == nil {
		t.Fatal("expected unmarshal error on Take")
	}
}

func TestRedisCacheCancelledContext(t *testing.T) {
	ctx := context.Background()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer func() {
		_ = client.Close()
	}()

	store := NewRedisCache(client, "test:")
	cancelledCtx, cancel := context.WithCancel(ctx)
	cancel()

	var got cachePayload
	if _, err := store.Get(cancelledCtx, "any", &got); err == nil {
		t.Fatal("expected error with cancelled context on Get")
	}
	if _, err := store.Take(cancelledCtx, "any", &got); err == nil {
		t.Fatal("expected error with cancelled context on Take")
	}
	if err := store.Delete(cancelledCtx, "any"); err == nil {
		t.Fatal("expected error with cancelled context on Delete")
	}
	if err := store.Set(cancelledCtx, "any", cachePayload{Name: "test"}, time.Minute); err == nil {
		t.Fatal("expected error with cancelled context on Set")
	}
	if _, _, err := store.Incr(cancelledCtx, "any", time.Minute); err == nil {
		t.Fatal("expected error with cancelled context on Incr")
	}
}

func TestRedisCacheIncr(t *testing.T) {
	ctx := context.Background()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer func() {
		_ = client.Close()
	}()

	store := NewRedisCache(client, "rate:")

	// 1. 首次自增应返回 1 及有效 remainingTTL
	n, remTTL, err := store.Incr(ctx, "ip:127.0.0.1", time.Minute)
	if err != nil {
		t.Fatalf("incr: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1, got %d", n)
	}
	if remTTL <= 0 || remTTL > time.Minute {
		t.Fatalf("expected remaining TTL between 0 and 1m, got %v", remTTL)
	}

	// 2. 再次自增应累加返回 2 及有效 remainingTTL
	n, remTTL, err = store.Incr(ctx, "ip:127.0.0.1", time.Minute)
	if err != nil {
		t.Fatalf("incr: %v", err)
	}
	if n != 2 {
		t.Fatalf("expected 2, got %d", n)
	}
	if remTTL <= 0 || remTTL > time.Minute {
		t.Fatalf("expected remaining TTL between 0 and 1m, got %v", remTTL)
	}

	// 3. 参数校验
	if _, _, err := store.Incr(ctx, "", time.Minute); err == nil {
		t.Fatal("expected error for empty key")
	}
	if _, _, err := store.Incr(ctx, "key", 0); err == nil {
		t.Fatal("expected error for non-positive ttl")
	}
}
