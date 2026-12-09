package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/cache"

	"github.com/gin-gonic/gin"
)

// TokenValidator 用于验证 Bearer Token 并提取合法用户上下文。
type TokenValidator func(ctx context.Context, token string) (model.UserContext, error)

// AuthOption 配置认证中间件选项。
type AuthOption func(*authConfig)

type authConfig struct {
	required       bool
	tokenValidator TokenValidator
	trustGateway   bool
}

// WithRequiredAuth 设置是否强制需要身份认证。
func WithRequiredAuth(required bool) AuthOption { return func(c *authConfig) { c.required = required } }

// WithTokenValidator 设置 Bearer Token 校验器。
func WithTokenValidator(v TokenValidator) AuthOption {
	return func(c *authConfig) { c.tokenValidator = v }
}

// WithTrustGateway 设置是否信任网关透传的身份头部（X-User-ID / X-Username / X-Role）。
func WithTrustGateway(trust bool) AuthOption { return func(c *authConfig) { c.trustGateway = trust } }

func extractBearerToken(authHeader string) string {
	if parts := strings.Fields(strings.TrimSpace(authHeader)); len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return parts[1]
	}
	return ""
}

func attachUser(c *gin.Context, u model.UserContext) {
	c.Set("user", u)
	c.Request = c.Request.WithContext(model.WithUser(c.Request.Context(), u))
}

// Auth 提供身份认证中间件脚手架。
func Auth(opts ...AuthOption) gin.HandlerFunc {
	var cfg authConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return func(c *gin.Context) {
		var user model.UserContext
		if cfg.trustGateway {
			if uid := strings.TrimSpace(c.GetHeader("X-User-ID")); uid != "" {
				user = model.UserContext{UserID: uid, Username: strings.TrimSpace(c.GetHeader("X-Username")), Role: strings.TrimSpace(c.GetHeader("X-Role"))}
			}
		}
		if user.UserID == "" {
			if token := extractBearerToken(c.GetHeader("Authorization")); token != "" {
				if cfg.tokenValidator != nil {
					validated, err := cfg.tokenValidator(c.Request.Context(), token)
					if err != nil {
						abortErr(c, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "身份凭证无效", nil))
						return
					}
					user = validated
				} else if cfg.required {
					abortErr(c, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "未配置身份验证服务或未提供有效凭证", nil))
					return
				}
			}
		}
		if cfg.required && user.UserID == "" {
			abortErr(c, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "未提供有效身份凭证", nil))
			return
		}
		if user.UserID != "" {
			attachUser(c, user)
		}
		c.Next()
	}
}

// ---- RBAC Auth & Permission ----

// RBACAuthorizer 定义会话认证及实时权限检查能力。
type RBACAuthorizer interface {
	Authenticate(context.Context, string) (model.UserContext, error)
	Authorize(context.Context, string) error
}

// RBACAuth 校验服务端会话，不信任客户端传入的用户或角色头。
func RBACAuth(authorizer RBACAuthorizer) gin.HandlerFunc {
	return RBACAuthWithWSTickets(authorizer, nil)
}

// RBACAuthWithWSTickets 校验服务端会话；对 WebSocket 握手优先接受一次性短效 ?ticket=。
func RBACAuthWithWSTickets(authorizer RBACAuthorizer, tickets *WSTicketStore) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		ctx.Header("Cache-Control", "no-store")
		if ctx.Request.Method == http.MethodGet && strings.EqualFold(ctx.GetHeader("Upgrade"), "websocket") && tickets != nil {
			if ticket := strings.TrimSpace(ctx.Query("ticket")); ticket != "" {
				user, ok := tickets.ConsumeCtx(ctx.Request.Context(), ticket)
				if !ok {
					abortErr(ctx, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "WebSocket 握手票据无效或已过期", nil))
					return
				}
				attachUser(ctx, user)
				ctx.Next()
				return
			}
		}
		token := extractBearerToken(ctx.GetHeader("Authorization"))
		if token == "" {
			ctx.Header("WWW-Authenticate", "Bearer")
			abortErr(ctx, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "需要 Bearer 身份凭证", nil))
			return
		}
		user, err := authorizer.Authenticate(ctx.Request.Context(), token)
		if err != nil {
			abortErr(ctx, err)
			return
		}
		attachUser(ctx, user)
		ctx.Next()
	}
}

// RBACPermission 在执行请求前检查指定权限。
func RBACPermission(authorizer RBACAuthorizer, permission string) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if err := authorizer.Authorize(ctx.Request.Context(), permission); err != nil {
			abortErr(ctx, err)
			return
		}
		ctx.Next()
	}
}

// ---- WebSocket One-Time Ticket ----

const (
	defaultWSTicketTTL   = 30 * time.Second
	wsTicketCacheKeyPref = "ws:ticket:"
	maxInMemoryTickets   = 10000
)

type wsTicketEntry struct {
	user      model.UserContext
	expiresAt time.Time
}

type wsCachedUser struct {
	UserID             string `json:"user_id"`
	Username           string `json:"username"`
	Role               string `json:"role,omitempty"`
	SessionHash        string `json:"session_hash"`
	MustChangePassword bool   `json:"must_change_password,omitempty"`
}

// WSTicketStore 管理短效一次性 WebSocket 握手票据，避免长期会话 Token 暴露在 URL Query 与代理日志中。
type WSTicketStore struct {
	ttl     time.Duration
	store   cache.Cache
	mu      sync.Mutex
	entries map[string]wsTicketEntry
}

// NewWSTicketStore 创建基于进程内内存的一次性 WS 票据存储。
func NewWSTicketStore(ttl time.Duration) *WSTicketStore { return NewWSTicketStoreWithCache(ttl, nil) }

// NewWSTicketStoreWithCache 创建支持共享缓存（多副本可用）的一次性 WS 票据存储。
func NewWSTicketStoreWithCache(ttl time.Duration, store cache.Cache) *WSTicketStore {
	if ttl <= 0 {
		ttl = defaultWSTicketTTL
	}
	return &WSTicketStore{ttl: ttl, store: store, entries: make(map[string]wsTicketEntry)}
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
		if err := s.store.Set(ctx, wsTicketCacheKeyPref+ticket, wsCachedUser(user), s.ttl); err != nil {
			return "", 0, err
		}
		return ticket, s.ttl, nil
	}
	now := time.Now()
	s.mu.Lock()
	for k, v := range s.entries {
		if now.After(v.expiresAt) {
			delete(s.entries, k)
		}
	}
	if len(s.entries) >= maxInMemoryTickets {
		var oldestKey string
		var oldestExp time.Time
		for k, v := range s.entries {
			if oldestKey == "" || v.expiresAt.Before(oldestExp) {
				oldestKey, oldestExp = k, v.expiresAt
			}
		}
		delete(s.entries, oldestKey)
	}
	s.entries[ticket] = wsTicketEntry{user: user, expiresAt: now.Add(s.ttl)}
	s.mu.Unlock()
	return ticket, s.ttl, nil
}

// Consume 校验并原子销毁一次性票据，防止重放。
func (s *WSTicketStore) Consume(ticket string) (model.UserContext, bool) {
	return s.ConsumeCtx(context.Background(), ticket)
}

// ConsumeCtx 使用调用方上下文校验并原子销毁一次性票据（优先通过共享缓存 Take 原子消费）。
func (s *WSTicketStore) ConsumeCtx(ctx context.Context, ticket string) (model.UserContext, bool) {
	if ticket = strings.TrimSpace(ticket); ticket == "" || s == nil {
		return model.UserContext{}, false
	}
	if s.store != nil {
		var c wsCachedUser
		if ok, err := s.store.Take(ctx, wsTicketCacheKeyPref+ticket, &c); err != nil || !ok || c.UserID == "" {
			return model.UserContext{}, false
		}
		return model.UserContext(c), true
	}
	s.mu.Lock()
	entry, ok := s.entries[ticket]
	delete(s.entries, ticket)
	s.mu.Unlock()
	if !ok || time.Now().After(entry.expiresAt) {
		return model.UserContext{}, false
	}
	return entry.user, true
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
		response.Success(ctx, gin.H{"ticket": ticket, "expires_in": int(ttl.Seconds())})
	}
}

// ---- AI Signature ----

// AI 签名与执行溯源 HTTP 请求头常量。
const (
	HeaderAISession    = "X-Aero-AI-Session"
	HeaderAIRun        = "X-Aero-AI-Run"
	HeaderAIApproval   = "X-Aero-AI-Approval"
	HeaderAIMode       = "X-Aero-AI-Mode"
	HeaderAITool       = "X-Aero-AI-Tool"
	HeaderAITimestamp  = "X-Aero-AI-Timestamp"
	HeaderAISignature  = "X-Aero-AI-Signature"
	aiSignatureMaxSkew = 60 * time.Second
)

// ComputeAISignature 计算与独立 ai-agent 服务约定的 HMAC-SHA256 签名。
func ComputeAISignature(sharedSecret, timestamp, bearerToken, sessionID, runID, approvalID, mode, toolName string) string {
	tokenSum := sha256.Sum256([]byte(strings.TrimSpace(bearerToken)))
	canonical := strings.Join([]string{
		strings.TrimSpace(timestamp), hex.EncodeToString(tokenSum[:]),
		strings.TrimSpace(sessionID), strings.TrimSpace(runID),
		strings.TrimSpace(approvalID), strings.TrimSpace(mode), strings.TrimSpace(toolName),
	}, "\n")
	mac := hmac.New(sha256.New, []byte(sharedSecret))
	_, _ = mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

// AISignature 校验独立 ai-agent 服务透传的 HMAC 签名头，防伪造 AI 审计来源。
func AISignature(sharedSecret, defaultSource string) gin.HandlerFunc {
	secret := strings.TrimSpace(sharedSecret)
	if defaultSource == "" {
		defaultSource = model.ExecutionSourceHuman
	}
	deny := func(c *gin.Context, code, msg string) {
		abortErr(c, response.New(http.StatusForbidden, code, msg, nil))
	}
	return func(c *gin.Context) {
		hdr := func(k string) string { return strings.TrimSpace(c.GetHeader(k)) }
		sig, tsRaw := hdr(HeaderAISignature), hdr(HeaderAITimestamp)
		sessionID, runID, approvalID, mode, toolName := hdr(HeaderAISession), hdr(HeaderAIRun), hdr(HeaderAIApproval), hdr(HeaderAIMode), hdr(HeaderAITool)
		if sig == "" && tsRaw == "" && sessionID == "" && runID == "" && approvalID == "" && mode == "" && toolName == "" {
			if defaultSource != model.ExecutionSourceHuman {
				c.Request = c.Request.WithContext(model.WithAIContext(c.Request.Context(), model.AIContext{Source: defaultSource}))
			}
			c.Next()
			return
		}
		if secret == "" {
			deny(c, "AI_SIGNATURE_DISABLED", "未配置 AI 签名共享密钥")
			return
		}
		if sig == "" || tsRaw == "" {
			deny(c, "INVALID_AI_SIGNATURE", "缺少有效的 AI 签名头")
			return
		}
		tsSec, err := strconv.ParseInt(tsRaw, 10, 64)
		if err != nil {
			deny(c, "INVALID_AI_SIGNATURE", "AI 签名时间戳格式非法")
			return
		}
		if skew := time.Since(time.Unix(tsSec, 0)); skew < -aiSignatureMaxSkew || skew > aiSignatureMaxSkew {
			deny(c, "AI_SIGNATURE_EXPIRED", "AI 签名已过期")
			return
		}
		expected := ComputeAISignature(secret, tsRaw, extractBearerToken(c.GetHeader("Authorization")), sessionID, runID, approvalID, mode, toolName)
		if !hmac.Equal([]byte(strings.ToLower(sig)), []byte(expected)) {
			deny(c, "INVALID_AI_SIGNATURE", "AI 签名校验失败")
			return
		}
		c.Request = c.Request.WithContext(model.WithAIContext(c.Request.Context(), model.AIContext{
			Source: model.ExecutionSourceAI, SessionID: sessionID, RunID: runID, ApprovalID: approvalID, Mode: mode, Tool: toolName,
		}))
		c.Next()
	}
}
