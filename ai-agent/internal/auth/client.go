package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type contextKey string

const identityContextKey contextKey = "ai:identity"

// Identity 表示经主控制面 GET /api/v1/auth/me 校验后的实时用户身份。
type Identity struct {
	User struct {
		ID          string `json:"id"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
	} `json:"user"`
	Roles []struct {
		ID      string `json:"id"`
		Code    string `json:"code"`
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	} `json:"roles"`
	Permissions []string `json:"permissions"`
	BearerToken string   `json:"-"`
}

func (i Identity) HasPermission(code string) bool {
	if code == "" {
		return true
	}
	return slices.Contains(i.Permissions, code)
}

func IdentityFromContext(ctx context.Context) (Identity, bool) {
	if ctx == nil {
		return Identity{}, false
	}
	id, ok := ctx.Value(identityContextKey).(Identity)
	return id, ok
}

func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityContextKey, id)
}

type cacheEntry struct {
	identity  Identity
	expiresAt time.Time
}

const defaultMaxCacheEntries = 1000

// Client 通过调用主控制面 /api/v1/auth/me 校验 Bearer Token，并做极短 TTL 缓存。
type Client struct {
	baseURL         string
	httpClient      *http.Client
	ttl             time.Duration
	maxCacheEntries int

	mu    sync.RWMutex
	cache map[string]cacheEntry
}

func NewClient(baseURL string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Client{
		baseURL:         strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		httpClient:      &http.Client{Timeout: timeout},
		ttl:             5 * time.Second,
		maxCacheEntries: defaultMaxCacheEntries,
		cache:           make(map[string]cacheEntry),
	}
}

func (c *Client) Authenticate(ctx context.Context, token string) (Identity, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return Identity{}, errors.New("missing bearer token")
	}
	sum := sha256.Sum256([]byte(token))
	key := hex.EncodeToString(sum[:])

	now := time.Now()
	c.mu.RLock()
	if entry, ok := c.cache[key]; ok && now.Before(entry.expiresAt) {
		c.mu.RUnlock()
		return entry.identity, nil
	}
	c.mu.RUnlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/auth/me", nil)
	if err != nil {
		return Identity{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return Identity{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return Identity{}, errors.New("unauthorized")
	}

	var id Identity
	if err := json.NewDecoder(resp.Body).Decode(&id); err != nil {
		return Identity{}, err
	}
	if id.User.ID == "" {
		return Identity{}, errors.New("invalid identity payload")
	}
	id.BearerToken = token

	c.mu.Lock()
	c.evictLocked(now, key)
	c.cache[key] = cacheEntry{identity: id, expiresAt: now.Add(c.ttl)}
	c.mu.Unlock()
	return id, nil
}

func (c *Client) evictLocked(now time.Time, incomingKey string) {
	maxEntries := c.maxCacheEntries
	if maxEntries <= 0 {
		maxEntries = defaultMaxCacheEntries
	}
	for k, entry := range c.cache {
		if !now.Before(entry.expiresAt) {
			delete(c.cache, k)
		}
	}
	if _, exists := c.cache[incomingKey]; exists {
		return
	}
	for len(c.cache) >= maxEntries {
		var oldestKey string
		var oldestExp time.Time
		first := true
		for k, entry := range c.cache {
			if first || entry.expiresAt.Before(oldestExp) {
				oldestKey = k
				oldestExp = entry.expiresAt
				first = false
			}
		}
		if first {
			break
		}
		delete(c.cache, oldestKey)
	}
}

// Middleware 校验当前请求的 Bearer Token（支持 SSE 的 ?token= 回退或 Header）。
func (c *Client) Middleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		token := extractBearer(ctx.GetHeader("Authorization"))
		if token == "" {
			ctx.JSON(http.StatusUnauthorized, gin.H{"code": "UNAUTHORIZED", "message": "需要有效登录会话"})
			ctx.Abort()
			return
		}
		id, err := c.Authenticate(ctx.Request.Context(), token)
		if err != nil {
			ctx.JSON(http.StatusUnauthorized, gin.H{"code": "UNAUTHORIZED", "message": "登录会话无效或已过期"})
			ctx.Abort()
			return
		}
		ctx.Request = ctx.Request.WithContext(WithIdentity(ctx.Request.Context(), id))
		ctx.Next()
	}
}

// RequirePermission 校验当前用户是否拥有指定平台 RBAC 权限码。
func RequirePermission(code string) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		id, ok := IdentityFromContext(ctx.Request.Context())
		if !ok {
			ctx.JSON(http.StatusUnauthorized, gin.H{"code": "UNAUTHORIZED", "message": "未认证"})
			ctx.Abort()
			return
		}
		if !id.HasPermission(code) {
			ctx.JSON(http.StatusForbidden, gin.H{"code": "FORBIDDEN", "message": "缺少所需权限: " + code})
			ctx.Abort()
			return
		}
		ctx.Next()
	}
}

func extractBearer(header string) string {
	parts := strings.Fields(strings.TrimSpace(header))
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return parts[1]
	}
	return ""
}
