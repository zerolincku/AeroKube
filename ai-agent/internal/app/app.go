package app

import (
	"context"
	"net/http"
	"strings"

	"aero-kube/ai-agent/internal/auth"
	"aero-kube/ai-agent/internal/config"
	"aero-kube/ai-agent/internal/crypto"
	"aero-kube/ai-agent/internal/handler"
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

func (a *App) Router() *gin.Engine {
	if a.cfg != nil && a.cfg.Server.Mode != "" {
		gin.SetMode(a.cfg.Server.Mode)
	}
	r := gin.New()
	r.Use(gin.Recovery(), gin.Logger())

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
