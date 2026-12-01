package middleware

import (
	"context"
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

	// 1. Raw ?token= on WebSocket upgrade MUST be rejected (no long-lived token in URL).
	req := httptest.NewRequest(http.MethodGet, "/ws?token=valid-token", nil)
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
	req = httptest.NewRequest(http.MethodGet, "/ws?ticket="+ticket, nil)
	req.Header.Set("Upgrade", "websocket")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "ops" {
		t.Fatalf("expected 200 ops with valid ticket, got %d %q", rec.Code, rec.Body.String())
	}

	// Replay same ticket must be rejected.
	req = httptest.NewRequest(http.MethodGet, "/ws?ticket="+ticket, nil)
	req.Header.Set("Upgrade", "websocket")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on replayed ticket, got %d", rec.Code)
	}

	// 3. ?ticket= on non-WebSocket HTTP request MUST be rejected.
	ticket2, _, _ := store.Issue(user)
	req = httptest.NewRequest(http.MethodGet, "/ws?ticket="+ticket2, nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when using ?ticket= on regular HTTP request, got %d", rec.Code)
	}
}
