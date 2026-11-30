package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"aero-kube/internal/middleware"
	"aero-kube/internal/model"

	"github.com/gin-gonic/gin"
)

type mockCache struct {
	mu           sync.Mutex
	counts       map[string]int64
	remainingTTL time.Duration
}

func newMockCache() *mockCache {
	return &mockCache{counts: make(map[string]int64)}
}

func (m *mockCache) Set(_ context.Context, _ string, _ any, _ time.Duration) error {
	return nil
}

func (m *mockCache) Get(_ context.Context, _ string, _ any) (bool, error) {
	return false, nil
}

func (m *mockCache) Take(_ context.Context, _ string, _ any) (bool, error) {
	return false, nil
}

func (m *mockCache) Delete(_ context.Context, _ string) error {
	return nil
}

func (m *mockCache) Incr(_ context.Context, key string, ttl time.Duration) (int64, time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.counts[key]++
	rem := m.remainingTTL
	if rem <= 0 {
		rem = ttl
	}
	return m.counts[key], rem, nil
}

func TestRateLimitMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("allow within limit and reject when exceeded", func(t *testing.T) {
		store := newMockCache()
		r := gin.New()
		r.Use(middleware.RateLimit(store, "test", 2, time.Minute))
		r.GET("/test", func(c *gin.Context) {
			c.String(http.StatusOK, "ok")
		})

		// 1st request -> 200, remaining=1
		req1 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/test", nil)
		w1 := httptest.NewRecorder()
		r.ServeHTTP(w1, req1)
		if w1.Code != http.StatusOK {
			t.Fatalf("req1 status = %d, want 200", w1.Code)
		}
		if rem := w1.Header().Get("X-RateLimit-Remaining"); rem != "1" {
			t.Fatalf("req1 remaining = %s, want 1", rem)
		}

		// 2nd request -> 200, remaining=0
		req2 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/test", nil)
		w2 := httptest.NewRecorder()
		r.ServeHTTP(w2, req2)
		if w2.Code != http.StatusOK {
			t.Fatalf("req2 status = %d, want 200", w2.Code)
		}
		if rem := w2.Header().Get("X-RateLimit-Remaining"); rem != "0" {
			t.Fatalf("req2 remaining = %s, want 0", rem)
		}

		// 3rd request -> 429 Too Many Requests
		req3 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/test", nil)
		w3 := httptest.NewRecorder()
		r.ServeHTTP(w3, req3)
		if w3.Code != http.StatusTooManyRequests {
			t.Fatalf("req3 status = %d, want 429", w3.Code)
		}
		if retry := w3.Header().Get("Retry-After"); retry == "" {
			t.Fatal("expected Retry-After header on 429")
		}
		if reset := w3.Header().Get("X-RateLimit-Reset"); reset == "" {
			t.Fatal("expected X-RateLimit-Reset header")
		}
	})

	t.Run("subsecond window ensures at least 1s Retry-After", func(t *testing.T) {
		store := newMockCache()
		r := gin.New()
		r.Use(middleware.RateLimit(store, "fast", 1, 500*time.Millisecond))
		r.GET("/fast", func(c *gin.Context) {
			c.String(http.StatusOK, "ok")
		})

		req1 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/fast", nil)
		w1 := httptest.NewRecorder()
		r.ServeHTTP(w1, req1)
		if w1.Code != http.StatusOK {
			t.Fatalf("req1 status = %d, want 200", w1.Code)
		}

		req2 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/fast", nil)
		w2 := httptest.NewRecorder()
		r.ServeHTTP(w2, req2)
		if w2.Code != http.StatusTooManyRequests {
			t.Fatalf("req2 status = %d, want 429", w2.Code)
		}
		if retry := w2.Header().Get("Retry-After"); retry != "1" {
			t.Fatalf("Retry-After = %q, want at least 1s", retry)
		}
	})

	t.Run("rate limit headers reflect actual remaining ttl", func(t *testing.T) {
		store := newMockCache()
		store.remainingTTL = 5 * time.Second // 模拟窗口已过去 55 秒，仅剩 5 秒
		r := gin.New()
		r.Use(middleware.RateLimit(store, "ttl_check", 1, time.Minute))
		r.GET("/ttl", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

		req1 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ttl", nil)
		w1 := httptest.NewRecorder()
		r.ServeHTTP(w1, req1)
		if w1.Code != http.StatusOK {
			t.Fatalf("req1 status = %d, want 200", w1.Code)
		}

		req2 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ttl", nil)
		w2 := httptest.NewRecorder()
		r.ServeHTTP(w2, req2)
		if w2.Code != http.StatusTooManyRequests {
			t.Fatalf("req2 status = %d, want 429", w2.Code)
		}
		if retry := w2.Header().Get("Retry-After"); retry != "5" {
			t.Fatalf("Retry-After = %q, want 5 (actual remaining TTL)", retry)
		}
	})

	t.Run("multi scope rate limiting does not crosstalk", func(t *testing.T) {
		store := newMockCache()
		r := gin.New()
		_ = r.SetTrustedProxies(nil)

		// 全局限流 2 次/分钟
		r.Use(middleware.RateLimit(store, "global", 2, time.Minute))

		// 局部限流 1 次/分钟
		orders := r.Group("/orders")
		orders.Use(middleware.RateLimit(store, "orders", 1, time.Minute))
		orders.GET("", func(c *gin.Context) { c.String(http.StatusOK, "orders") })

		// 请求 1 -> global(1/2), orders(1/1) -> 200
		req1 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/orders", nil)
		req1.RemoteAddr = "10.0.0.1:1234"
		w1 := httptest.NewRecorder()
		r.ServeHTTP(w1, req1)
		if w1.Code != http.StatusOK {
			t.Fatalf("req1 status = %d, want 200", w1.Code)
		}

		// 请求 2 -> global(2/2), orders(2/1 -> 触发 429)
		req2 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/orders", nil)
		req2.RemoteAddr = "10.0.0.1:1234"
		w2 := httptest.NewRecorder()
		r.ServeHTTP(w2, req2)
		if w2.Code != http.StatusTooManyRequests {
			t.Fatalf("req2 status = %d, want 429 triggered by orders scope", w2.Code)
		}

		// 校验计数器各自独立命名空间
		if store.counts["ratelimit:global:ip:10.0.0.1"] != 2 {
			t.Fatalf("global count = %d, want 2", store.counts["ratelimit:global:ip:10.0.0.1"])
		}
		if store.counts["ratelimit:orders:ip:10.0.0.1"] != 2 {
			t.Fatalf("orders count = %d, want 2", store.counts["ratelimit:orders:ip:10.0.0.1"])
		}
	})

	t.Run("ip rate limit cannot be bypassed with spoofed X-Forwarded-For when trusted proxies disabled", func(t *testing.T) {
		store := newMockCache()
		r := gin.New()
		_ = r.SetTrustedProxies(nil) // 显式禁用代理信任（直连部署）
		r.Use(middleware.RateLimit(store, "spoof_check", 1, time.Minute))
		r.GET("/secure", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

		// 请求 1: 客户端 IP 为 192.168.1.100，携带伪造 X-Forwarded-For: 1.1.1.1
		req1 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/secure", nil)
		req1.RemoteAddr = "192.168.1.100:12345"
		req1.Header.Set("X-Forwarded-For", "1.1.1.1")
		w1 := httptest.NewRecorder()
		r.ServeHTTP(w1, req1)
		if w1.Code != http.StatusOK {
			t.Fatalf("req1 status = %d, want 200", w1.Code)
		}

		// 请求 2: 相同客户端 IP 192.168.1.100，更换伪造 X-Forwarded-For: 2.2.2.2
		// 由于禁用了可信代理，Gin 不受伪造头影响，依然解析为 192.168.1.100，命中 429
		req2 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/secure", nil)
		req2.RemoteAddr = "192.168.1.100:54321"
		req2.Header.Set("X-Forwarded-For", "2.2.2.2")
		w2 := httptest.NewRecorder()
		r.ServeHTTP(w2, req2)
		if w2.Code != http.StatusTooManyRequests {
			t.Fatalf("req2 status = %d, want 429 (spoofed IP should not bypass rate limit)", w2.Code)
		}
	})

	t.Run("differentiate authenticated user and ip", func(t *testing.T) {
		store := newMockCache()
		r := gin.New()
		r.Use(func(c *gin.Context) {
			if uid := c.GetHeader("X-User-ID"); uid != "" {
				c.Request = c.Request.WithContext(model.WithUser(c.Request.Context(), model.UserContext{UserID: uid}))
			}
			c.Next()
		})
		r.Use(middleware.RateLimit(store, "api", 1, time.Minute))
		r.GET("/api", func(c *gin.Context) {
			c.String(http.StatusOK, "ok")
		})

		// User A req 1 -> 200
		reqA1 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api", nil)
		reqA1.Header.Set("X-User-ID", "user_a")
		wA1 := httptest.NewRecorder()
		r.ServeHTTP(wA1, reqA1)
		if wA1.Code != http.StatusOK {
			t.Fatalf("user A req1 status = %d, want 200", wA1.Code)
		}

		// User A req 2 -> 429
		reqA2 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api", nil)
		reqA2.Header.Set("X-User-ID", "user_a")
		wA2 := httptest.NewRecorder()
		r.ServeHTTP(wA2, reqA2)
		if wA2.Code != http.StatusTooManyRequests {
			t.Fatalf("user A req2 status = %d, want 429", wA2.Code)
		}

		// User B req 1 -> 200 (isolated from user A)
		reqB1 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api", nil)
		reqB1.Header.Set("X-User-ID", "user_b")
		wB1 := httptest.NewRecorder()
		r.ServeHTTP(wB1, reqB1)
		if wB1.Code != http.StatusOK {
			t.Fatalf("user B req1 status = %d, want 200", wB1.Code)
		}
	})
}
