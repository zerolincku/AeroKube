package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/cache"

	"github.com/gin-gonic/gin"
)

const (
	defaultWSTicketTTL   = 30 * time.Second
	wsTicketCacheKeyPref = "ws:ticket:"
)

type wsTicketEntry struct {
	user      model.UserContext
	expiresAt time.Time
}

// WSTicketStore 管理短效一次性 WebSocket 握手票据，避免长期会话 Token 暴露在 URL Query 与代理日志中。
// 注入共享 cache.Cache（PostgreSQL TTL / Redis）后支持控制面多副本部署，未注入时自动退化为进程内内存存储。
type WSTicketStore struct {
	ttl     time.Duration
	store   cache.Cache
	mu      sync.Mutex
	entries map[string]wsTicketEntry
}

// NewWSTicketStore 创建基于进程内内存的一次性 WS 票据存储。
func NewWSTicketStore(ttl time.Duration) *WSTicketStore {
	return NewWSTicketStoreWithCache(ttl, nil)
}

// NewWSTicketStoreWithCache 创建支持共享缓存（多副本可用）的一次性 WS 票据存储。
func NewWSTicketStoreWithCache(ttl time.Duration, store cache.Cache) *WSTicketStore {
	if ttl <= 0 {
		ttl = defaultWSTicketTTL
	}
	return &WSTicketStore{
		ttl:     ttl,
		store:   store,
		entries: make(map[string]wsTicketEntry),
	}
}

// Issue 为已通过认证的用户签发一次性随机票据。
func (s *WSTicketStore) Issue(user model.UserContext) (string, time.Duration, error) {
	return s.IssueCtx(context.Background(), user)
}

// IssueCtx 使用调用方上下文签发一次性随机票据（优先写入共享缓存）。
func (s *WSTicketStore) IssueCtx(ctx context.Context, user model.UserContext) (string, time.Duration, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", 0, err
	}
	ticket := hex.EncodeToString(buf)

	if s != nil && s.store != nil {
		if err := s.store.Set(ctx, wsTicketCacheKeyPref+ticket, user, s.ttl); err != nil {
			return "", 0, err
		}
		return ticket, s.ttl, nil
	}

	now := time.Now()
	s.mu.Lock()
	s.purgeExpiredLocked(now)
	s.entries[ticket] = wsTicketEntry{
		user:      user,
		expiresAt: now.Add(s.ttl),
	}
	s.mu.Unlock()

	return ticket, s.ttl, nil
}

// Consume 校验并原子销毁一次性票据，防止重放。
func (s *WSTicketStore) Consume(ticket string) (model.UserContext, bool) {
	return s.ConsumeCtx(context.Background(), ticket)
}

// ConsumeCtx 使用调用方上下文校验并原子销毁一次性票据（优先通过共享缓存 Take 原子消费）。
func (s *WSTicketStore) ConsumeCtx(ctx context.Context, ticket string) (model.UserContext, bool) {
	ticket = strings.TrimSpace(ticket)
	if ticket == "" || s == nil {
		return model.UserContext{}, false
	}

	if s.store != nil {
		var user model.UserContext
		ok, err := s.store.Take(ctx, wsTicketCacheKeyPref+ticket, &user)
		if err != nil || !ok || user.UserID == "" {
			return model.UserContext{}, false
		}
		return user, true
	}

	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[ticket]
	if !ok {
		return model.UserContext{}, false
	}
	delete(s.entries, ticket)
	if now.After(entry.expiresAt) {
		return model.UserContext{}, false
	}
	return entry.user, true
}

func (s *WSTicketStore) purgeExpiredLocked(now time.Time) {
	for k, v := range s.entries {
		if now.After(v.expiresAt) {
			delete(s.entries, k)
		}
	}
}

// IssueWSTicketHandler 为当前登录会话签发 30 秒有效、单次消费的 WebSocket 握手票据。
func IssueWSTicketHandler(store *WSTicketStore) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		user, ok := model.UserFromContext(ctx.Request.Context())
		if !ok || user.UserID == "" {
			response.Error(ctx, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "需要有效登录会话", nil))
			return
		}
		ticket, ttl, err := store.IssueCtx(ctx.Request.Context(), user)
		if err != nil {
			response.Error(ctx, response.Internal("签发 WebSocket 票据失败", err))
			return
		}
		response.Success(ctx, gin.H{
			"ticket":     ticket,
			"expires_in": int(ttl.Seconds()),
		})
	}
}
