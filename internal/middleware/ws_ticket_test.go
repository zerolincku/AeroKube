package middleware

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

type stubAuthorizer struct {
	user model.UserContext
}

func (s stubAuthorizer) Authenticate(_ context.Context, token string) (model.UserContext, error) {
	if token == "valid-token" {
		return s.user, nil
	}
	return model.UserContext{}, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "invalid token", nil)
}

func (s stubAuthorizer) Authorize(_ context.Context, _ string) error {
	return nil
}

func TestWSTicketStoreSingleUseAndTTL(t *testing.T) {
	store := NewWSTicketStore(80 * time.Millisecond)
	user := model.UserContext{
		UserID:   "u-1",
		Username: "admin",
	}

	ticket, ttl, err := store.Issue(user)
	if err != nil {
		t.Fatalf("Issue returned error: %v", err)
	}
	if ticket == "" || ttl <= 0 {
		t.Fatalf("unexpected ticket=%q ttl=%v", ticket, ttl)
	}

	got, ok := store.Consume(ticket)
	if !ok || got.UserID != "u-1" {
		t.Fatalf("expected valid user on first Consume, got ok=%v user=%+v", ok, got)
	}

	// Second consume must fail (single-use).
	if _, ok := store.Consume(ticket); ok {
		t.Fatalf("expected second Consume to fail for single-use ticket")
	}

	// Expired ticket must fail.
	expiredTicket, _, err := store.Issue(user)
	if err != nil {
		t.Fatalf("Issue returned error: %v", err)
	}
	time.Sleep(110 * time.Millisecond)
	if _, ok := store.Consume(expiredTicket); ok {
		t.Fatalf("expected expired ticket Consume to fail")
	}
}

func TestRBACAuthWithWSTicketsRejectsQueryTokenAndAcceptsOneTimeTicket(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := NewWSTicketStore(30 * time.Second)
	user := model.UserContext{UserID: "u-2", Username: "ops"}

	router := gin.New()
	router.GET("/ws", RBACAuthWithWSTickets(stubAuthorizer{user: user}, store), func(c *gin.Context) {
		u, ok := model.UserFromContext(c.Request.Context())
		if !ok {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.String(http.StatusOK, u.Username)
	})

	ctx := context.Background()

	// 1. Raw ?token= on WebSocket upgrade MUST be rejected (no long-lived token in URL).
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/ws?token=valid-token", nil)
	req.Header.Set("Upgrade", "websocket")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when passing raw ?token= on WS upgrade, got %d", rec.Code)
	}

	// 2. Valid one-time ?ticket= on WebSocket upgrade MUST succeed once, then fail on replay.
	ticket, _, err := store.Issue(user)
	if err != nil {
		t.Fatalf("Issue error: %v", err)
	}
	req = httptest.NewRequestWithContext(ctx, http.MethodGet, "/ws?ticket="+ticket, nil)
	req.Header.Set("Upgrade", "websocket")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "ops" {
		t.Fatalf("expected 200 ops with valid ticket, got %d %q", rec.Code, rec.Body.String())
	}

	// Replay same ticket must be rejected.
	req = httptest.NewRequestWithContext(ctx, http.MethodGet, "/ws?ticket="+ticket, nil)
	req.Header.Set("Upgrade", "websocket")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on replayed ticket, got %d", rec.Code)
	}

	// 3. ?ticket= on non-WebSocket HTTP request MUST be rejected.
	ticket2, _, _ := store.Issue(user)
	req = httptest.NewRequestWithContext(ctx, http.MethodGet, "/ws?ticket="+ticket2, nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when using ?ticket= on regular HTTP request, got %d", rec.Code)
	}
}

type fakeSharedCache struct {
	data map[string][]byte
}

func (c *fakeSharedCache) Set(_ context.Context, key string, value any, _ time.Duration) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	c.data[key] = raw
	return nil
}

func (c *fakeSharedCache) Get(_ context.Context, key string, dest any) (bool, error) {
	raw, ok := c.data[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, dest)
}

func (c *fakeSharedCache) Take(_ context.Context, key string, dest any) (bool, error) {
	raw, ok := c.data[key]
	if !ok {
		return false, nil
	}
	delete(c.data, key)
	return true, json.Unmarshal(raw, dest)
}

func (c *fakeSharedCache) Delete(_ context.Context, key string) error {
	delete(c.data, key)
	return nil
}

func (c *fakeSharedCache) Incr(_ context.Context, _ string, _ time.Duration) (int64, time.Duration, error) {
	return 1, time.Minute, nil
}

func TestWSTicketStoreWithSharedCacheCrossReplica(t *testing.T) {
	shared := &fakeSharedCache{data: make(map[string][]byte)}
	replicaA := NewWSTicketStoreWithCache(30*time.Second, shared)
	replicaB := NewWSTicketStoreWithCache(30*time.Second, shared)

	user := model.UserContext{UserID: "u-99", Username: "sre", SessionHash: "sha256-session-hash-abc", MustChangePassword: true}
	ticket, _, err := replicaA.IssueCtx(context.Background(), user)
	if err != nil {
		t.Fatalf("replicaA IssueCtx error: %v", err)
	}

	got, ok := replicaB.ConsumeCtx(context.Background(), ticket)
	if !ok || got.UserID != "u-99" || got.Username != "sre" || got.SessionHash != "sha256-session-hash-abc" || !got.MustChangePassword {
		t.Fatalf("expected replicaB to consume full user context from shared cache, got ok=%v user=%+v", ok, got)
	}
	if _, ok := replicaA.ConsumeCtx(context.Background(), ticket); ok {
		t.Fatalf("expected replay after cross-replica consume to fail")
	}
}

func TestWSTicketStoreInMemoryCapAndEviction(t *testing.T) {
	store := NewWSTicketStore(time.Minute)
	now := time.Now()
	store.mu.Lock()
	// Pre-populate to maxInMemoryTickets with one earliest-expiring entry.
	for i := range maxInMemoryTickets {
		exp := now.Add(time.Minute)
		if i == 0 {
			exp = now.Add(10 * time.Second)
		}
		store.entries[string(rune(i+1))+"-k"] = wsTicketEntry{
			user:      model.UserContext{UserID: "u"},
			expiresAt: exp,
		}
	}
	store.mu.Unlock()

	if _, _, err := store.Issue(model.UserContext{UserID: "new-user"}); err != nil {
		t.Fatalf("Issue failed at cap: %v", err)
	}
	store.mu.Lock()
	size := len(store.entries)
	store.mu.Unlock()
	if size > maxInMemoryTickets {
		t.Fatalf("expected map size <= %d, got %d", maxInMemoryTickets, size)
	}
}
