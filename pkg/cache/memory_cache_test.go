package cache

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestMemoryCacheSetGetTakeDeleteAndIncr(t *testing.T) {
	ctx := context.Background()
	mc := NewMemoryCache()

	if err := mc.Set(ctx, "k1", map[string]string{"role": "admin"}, 200*time.Millisecond); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	var out map[string]string
	ok, err := mc.Get(ctx, "k1", &out)
	if err != nil || !ok || out["role"] != "admin" {
		t.Fatalf("Get = (%v, %v, %#v)", ok, err, out)
	}

	var taken map[string]string
	ok, err = mc.Take(ctx, "k1", &taken)
	if err != nil || !ok || taken["role"] != "admin" {
		t.Fatalf("Take = (%v, %v, %#v)", ok, err, taken)
	}
	ok, _ = mc.Get(ctx, "k1", &out)
	if ok {
		t.Fatalf("expected key deleted after Take")
	}

	c1, rem1, err := mc.Incr(ctx, "rl:u1", 120*time.Millisecond)
	if err != nil || c1 != 1 || rem1 <= 0 {
		t.Fatalf("first Incr = (%d, %v, %v)", c1, rem1, err)
	}
	c2, rem2, err := mc.Incr(ctx, "rl:u1", 120*time.Millisecond)
	if err != nil || c2 != 2 || rem2 <= 0 || rem2 > 120*time.Millisecond {
		t.Fatalf("second Incr = (%d, %v, %v)", c2, rem2, err)
	}

	time.Sleep(140 * time.Millisecond)
	c3, _, err := mc.Incr(ctx, "rl:u1", 120*time.Millisecond)
	if err != nil || c3 != 1 {
		t.Fatalf("expected counter reset after TTL, got %d (err=%v)", c3, err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, _ = mc.Incr(ctx, "rl:concurrent", time.Second)
		}()
	}
	wg.Wait()
	final, _, err := mc.Incr(ctx, "rl:concurrent", time.Second)
	if err != nil || final != 21 {
		t.Fatalf("expected final concurrent count 21, got %d (err=%v)", final, err)
	}
}

func TestMemoryCacheCleanupAndStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	mc := NewMemoryCache()
	if err := mc.Set(ctx, "short", "v", 20*time.Millisecond); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	if _, _, err := mc.Incr(ctx, "cnt", 20*time.Millisecond); err != nil {
		t.Fatalf("Incr failed: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	removed := mc.CleanupExpired(time.Now())
	if removed != 2 {
		t.Fatalf("expected 2 expired entries cleaned, got %d", removed)
	}
	done := mc.StartCleanup(ctx, 10*time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cleanup goroutine did not stop on cancel")
	}
}
