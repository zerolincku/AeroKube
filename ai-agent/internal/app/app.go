package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"aero-kube/ai-agent/internal/auth"
	"aero-kube/ai-agent/internal/config"
	"aero-kube/ai-agent/internal/crypto"
	"aero-kube/ai-agent/internal/handler"
	"aero-kube/ai-agent/internal/logger"
	"aero-kube/ai-agent/internal/mcpclient"
	"aero-kube/ai-agent/internal/runner"
	"aero-kube/ai-agent/internal/store"

	"github.com/gin-gonic/gin"
)

type App struct {
	cfg     *config.Config
	store   *store.Store
	handler *handler.Handler
	auth    *auth.Client
}

func New(ctx context.Context, cfg *config.Config) (*App, error) {
	if err := store.Migrate(cfg.Database.DSN, cfg.Database.MigrationsDir); err != nil {
		return nil, err
	}
	st, err := store.New(ctx, cfg.Database.DSN, cfg.Database.MaxOpenConns, cfg.Database.MinOpenConns)
	if err != nil {
		return nil, err
	}
	if recovered, recErr := st.FailOrphanedRunningRuns(ctx); recErr != nil {
		slog.Warn("recover orphaned ai runs failed", "err", recErr)
	} else if recovered > 0 {
		slog.Info("recovered orphaned ai runs on startup", "count", recovered)
	}
	cipher, err := crypto.NewCipher(cfg.Security.EncryptionKey, strings.EqualFold(cfg.Server.Mode, "release"))
	if err != nil {
		st.Close()
		return nil, err
	}
	authClient := auth.NewClient(cfg.Platform.BaseURL, cfg.Platform.RequestTimeout)
	mcp := mcpclient.NewClient(cfg.Platform.BaseURL, cfg.Platform.SharedSecret, cfg.Platform.RequestTimeout)
	mgr := runner.NewManager(st, cipher, mcp)

	return &App{
		cfg:     cfg,
		store:   st,
		handler: handler.New(st, cipher, mgr),
		auth:    authClient,
	}, nil
}

func (a *App) Close() {
	if a != nil && a.store != nil {
		a.store.Close()
	}
}

const (
	requestIDKey    = "request_id"
	requestIDHeader = "X-Request-ID"
)

func (a *App) Router() *gin.Engine {
	isRelease := a.cfg != nil && strings.EqualFold(a.cfg.Server.Mode, "release")
	if a.cfg != nil && a.cfg.Server.Mode != "" {
		gin.SetMode(a.cfg.Server.Mode)
	}
	r := gin.New()
	r.Use(requestIDMiddleware(), recoveryMiddleware())
	if isRelease {
		r.Use(loggerMiddleware())
	} else {
		r.Use(gin.Logger())
	}

	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	r.GET("/readyz", func(c *gin.Context) {
		if err := a.store.Ping(c.Request.Context()); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "not_ready", "database": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ready", "database": "up"})
	})

	api := r.Group("/api/v1")
	a.handler.Register(api, a.auth.Middleware())
	return r
}

func requestIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := c.GetHeader(requestIDHeader)
		if requestID == "" {
			requestID = generateRequestID()
		}
		c.Set(requestIDKey, requestID)
		c.Writer.Header().Set(requestIDHeader, requestID)
		c.Request = c.Request.WithContext(logger.WithRequestID(c.Request.Context(), requestID))
		c.Next()
	}
}

func generateRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return time.Now().UTC().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(b[:])
}

func recoveryMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if v := recover(); v != nil {
				err := fmt.Errorf("%v", v)
				slog.Error("panic recovered",
					"request_id", c.GetString(requestIDKey),
					"path", c.Request.URL.Path,
					"err", err,
					"stack", string(debug.Stack()),
				)
				c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
					"code":       "INTERNAL",
					"message":    "服务器内部错误",
					"request_id": c.GetString(requestIDKey),
				})
			}
		}()
		c.Next()
	}
}

func loggerMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		slog.Info("request",
			"request_id", c.GetString(requestIDKey),
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"latency_ms", time.Since(start).Milliseconds(),
		)
	}
}
