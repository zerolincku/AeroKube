package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClientCacheEvictionAndCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := extractBearer(r.Header.Get("Authorization"))
		var id Identity
		id.User.ID = "user-" + tok
		id.User.Username = tok
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(id)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, 5*time.Second)
	c.maxCacheEntries = 3
	c.ttl = 50 * time.Millisecond

	// Insert 5 tokens; cap must hold at <= 3.
	for i := 0; i < 5; i++ {
		if _, err := c.Authenticate(context.Background(), fmt.Sprintf("tok-%d", i)); err != nil {
			t.Fatalf("authenticate tok-%d: %v", i, err)
		}
		c.mu.RLock()
		n := len(c.cache)
		c.mu.RUnlock()
		if n > 3 {
			t.Fatalf("cache size exceeded cap 3: got %d", n)
		}
	}

	// Wait for TTL expiry, then insert 1 new token -> all expired entries must be evicted.
	time.Sleep(70 * time.Millisecond)
	if _, err := c.Authenticate(context.Background(), "tok-fresh"); err != nil {
		t.Fatalf("authenticate tok-fresh: %v", err)
	}
	c.mu.RLock()
	n := len(c.cache)
	c.mu.RUnlock()
	if n != 1 {
		t.Fatalf("expected only 1 fresh entry after expired eviction, got %d", n)
	}
}
