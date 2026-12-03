// Package app 负责应用装配、路由注册和运行时生命周期管理。
package app

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"aero-kube/internal/config"
	"aero-kube/internal/metrics"
	"aero-kube/internal/middleware"
	"aero-kube/internal/response"
	"aero-kube/internal/webui"
	"aero-kube/pkg/cache"
	"aero-kube/pkg/outbox"
	"aero-kube/pkg/queue"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

// App 聚合应用配置、运行时资源和路由构建能力。
type App struct {
	cfg          *config.Config
	pool         *pgxpool.Pool
	bgPool       *pgxpool.Pool
	dbPinger     func(context.Context) error
	bgDbPinger   func(context.Context) error
	cacheRuntime *cache.Runtime
	queueRuntime *queue.Runtime
	publisher    *outbox.Publisher
	appCtx       context.Context
	ctxCancel    context.CancelFunc
	closersMu    sync.Mutex
	closers      []func()
	closeOnce    sync.Once
}

func (a *App) registerCloser(fn func()) {
	if a == nil || fn == nil {
		return
	}
	a.closersMu.Lock()
	a.closers = append(a.closers, fn)
	a.closersMu.Unlock()
}

// New 创建应用实例并初始化缓存、消息队列和 outbox publisher。
// 可选传入 bgPool 作为后台专用连接池，未传入时回退复用 pool。
func New(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, bgPool ...*pgxpool.Pool) (*App, error) {
	appCtx, cancel := context.WithCancel(ctx)
	backgroundPool := pool
	if len(bgPool) > 0 && bgPool[0] != nil {
		backgroundPool = bgPool[0]
	}
	cacheRuntime, err := cache.NewRuntime(appCtx, cfg.Cache, backgroundPool)
	if err != nil {
		cancel()
		return nil, err
	}
	queueRuntime, err := queue.NewRuntime(cfg.Queue, backgroundPool)
	if err != nil {
		cacheRuntime.Close()
		cancel()
		return nil, err
	}
	publisher := outbox.NewPublisher(backgroundPool, queueRuntime.Topics)
	publisher.Start(appCtx)

	if err := metrics.RegisterPoolCollector("main", pool); err != nil {
		slog.Warn("failed to register main pool metrics collector", "err", err)
	}
	if backgroundPool != pool {
		if err := metrics.RegisterPoolCollector("background", backgroundPool); err != nil {
			slog.Warn("failed to register background pool metrics collector", "err", err)
		}
	}

	return &App{
		cfg:          cfg,
		pool:         pool,
		bgPool:       backgroundPool,
		cacheRuntime: cacheRuntime,
		queueRuntime: queueRuntime,
		publisher:    publisher,
		appCtx:       appCtx,
		ctxCancel:    cancel,
	}, nil
}

// Close 关闭应用持有的运行时资源。
func (a *App) Close() {
	if a == nil {
		return
	}
	a.closeOnce.Do(func() {
		if a.ctxCancel != nil {
			a.ctxCancel()
		}
		a.closersMu.Lock()
		closers := append([]func(){}, a.closers...)
		a.closers = nil
		a.closersMu.Unlock()
		for _, fn := range closers {
			fn()
		}
		if a.publisher != nil {
			a.publisher.Close()
		}
		if a.queueRuntime != nil {
			a.queueRuntime.Close()
		}
		if a.cacheRuntime != nil {
			a.cacheRuntime.Close()
		}
	})
}

// CheckReadiness 综合检查数据库、缓存、队列等依赖就绪状态。
func (a *App) CheckReadiness(ctx context.Context) (bool, map[string]string) {
	components := make(map[string]string)
	if a == nil {
		return true, components
	}
	allReady := true

	// 1. 主数据库
	pingDB := a.dbPinger
	if pingDB == nil && a.pool != nil {
		pingDB = a.pool.Ping
	}
	if pingDB != nil {
		if err := pingDB(ctx); err != nil {
			components["database"] = "down: " + err.Error()
			allReady = false
		} else {
			components["database"] = "up"
		}
	}

	// 2. 后台专用数据库（若独立配置）
	pingBgDB := a.bgDbPinger
	if pingBgDB == nil && a.bgPool != nil && a.bgPool != a.pool {
		pingBgDB = a.bgPool.Ping
	}
	if pingBgDB != nil {
		if err := pingBgDB(ctx); err != nil {
			components["background_database"] = "down: " + err.Error()
			allReady = false
		} else {
			components["background_database"] = "up"
		}
	}

	// 3. 缓存运行时
	if a.cacheRuntime != nil {
		if err := a.cacheRuntime.Ping(ctx); err != nil {
			components["cache"] = "down: " + err.Error()
			allReady = false
		} else {
			components["cache"] = "up"
		}
	}

	// 4. 队列运行时
	if a.queueRuntime != nil {
		if err := a.queueRuntime.Ping(ctx); err != nil {
			components["queue"] = "down: " + err.Error()
			allReady = false
		} else {
			components["queue"] = "up"
		}
	}

	return allReady, components
}

// Router 构建并返回 HTTP 路由。
func (a *App) Router() *gin.Engine {
	if a.cfg != nil && a.cfg.Server.Mode != "" {
		gin.SetMode(a.cfg.Server.Mode)
	}

	r := gin.New()
	r.HandleMethodNotAllowed = true

	// 配置反向代理信任规则：
	// 若未配置可信代理，显式传入 nil 禁用代理头信任（防止伪造 X-Forwarded-For 绕过 IP 限流）；
	// 若配置了代理 CIDR/IP，则仅信任来自指定网段的转发头。
	if a.cfg != nil && len(a.cfg.Server.TrustedProxies) > 0 {
		if err := r.SetTrustedProxies(a.cfg.Server.TrustedProxies); err != nil {
			slog.Warn("failed to set trusted proxies", "err", err)
		}
	} else {
		_ = r.SetTrustedProxies(nil)
	}

	r.Use(middleware.RequestID())
	r.Use(middleware.Auth())
	r.Use(metrics.Middleware())
	r.Use(middleware.Recovery())
	if a.cfg != nil && strings.EqualFold(a.cfg.Server.Mode, "release") {
		r.Use(middleware.Logger())
	} else {
		r.Use(gin.Logger())
	}

	a.registerRoutes(r)

	embeddedUI, err := webui.RegisterRoutes(r)
	if err != nil {
		slog.Error("failed to register embedded web ui routes", "err", err)
	}
	if !embeddedUI {
		r.NoRoute(func(c *gin.Context) {
			response.Error(c, response.NotFound("接口不存在"))
		})
	}
	r.NoMethod(func(c *gin.Context) {
		response.Error(c, response.New(http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "不支持的请求方法", nil))
	})
	return r
}
