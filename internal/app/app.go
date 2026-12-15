// Package app 负责应用装配、路由注册和运行时生命周期管理。
package app

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"aero-kube/internal/config"
	"aero-kube/internal/handler"
	"aero-kube/internal/mcpserver"
	"aero-kube/internal/metrics"
	"aero-kube/internal/middleware"
	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/response"
	"aero-kube/internal/service"
	"aero-kube/internal/webui"
	"aero-kube/internal/worker"
	"aero-kube/pkg/cache"
	"aero-kube/pkg/lock"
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
		cfg: cfg, pool: pool, bgPool: backgroundPool, cacheRuntime: cacheRuntime,
		queueRuntime: queueRuntime, publisher: publisher, appCtx: appCtx, ctxCancel: cancel,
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
	probe := func(name string, fn func(context.Context) error) {
		if fn == nil {
			return
		}
		if err := fn(ctx); err != nil {
			components[name], allReady = "down: "+err.Error(), false
		} else {
			components[name] = "up"
		}
	}
	pingDB := a.dbPinger
	if pingDB == nil && a.pool != nil {
		pingDB = a.pool.Ping
	}
	probe("database", pingDB)
	pingBgDB := a.bgDbPinger
	if pingBgDB == nil && a.bgPool != nil && a.bgPool != a.pool {
		pingBgDB = a.bgPool.Ping
	}
	probe("background_database", pingBgDB)
	if a.cacheRuntime != nil {
		probe("cache", a.cacheRuntime.Ping)
	}
	if a.queueRuntime != nil {
		probe("queue", a.queueRuntime.Ping)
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
	if a.cfg != nil && len(a.cfg.Server.TrustedProxies) > 0 {
		if err := r.SetTrustedProxies(a.cfg.Server.TrustedProxies); err != nil {
			slog.Warn("failed to set trusted proxies", "err", err)
		}
	} else {
		_ = r.SetTrustedProxies(nil)
	}
	r.Use(middleware.RequestID(), middleware.Auth(), metrics.Middleware(), middleware.Recovery())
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
		r.NoRoute(func(c *gin.Context) { response.Error(c, response.NotFound("接口不存在")) })
	}
	r.NoMethod(func(c *gin.Context) {
		response.Error(c, response.New(http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "不支持的请求方法", nil))
	})
	return r
}

func (a *App) registerRoutes(r *gin.Engine) {
	var (
		policy      service.RBACOptions
		clusterOpts service.ClusterOptions
		aiKey       string
		aiSecret    string
		releaseMode bool
	)
	if a.cfg != nil {
		releaseMode = strings.EqualFold(a.cfg.Server.Mode, "release")
		policy = service.RBACOptions{SessionTTL: a.cfg.Auth.SessionTTL, MaxSessions: a.cfg.Auth.MaxSessions}
		clusterOpts = service.ClusterOptions{
			EncryptionKey: a.cfg.Cluster.EncryptionKey, RequireEncryptionKey: releaseMode,
			SyncInterval: a.cfg.Cluster.SyncInterval, RequestTimeout: a.cfg.Cluster.RequestTimeout,
			IdleClusterTTL: a.cfg.Cluster.IdleClusterTTL, MaxCachedClusters: a.cfg.Cluster.MaxCachedClusters,
		}
		aiSecret = a.cfg.AI.SharedSecret
		if aiKey = strings.TrimSpace(a.cfg.AI.EncryptionKey); aiKey == "" {
			aiKey = strings.TrimSpace(a.cfg.Cluster.EncryptionKey)
		}
	}
	if lp := a.bgPool; lp != nil {
		clusterOpts.Locker = lock.NewLeaseLocker(lp, "")
	} else if a.pool != nil {
		clusterOpts.Locker = lock.NewLeaseLocker(a.pool, "")
	}

	rbacService := service.NewRBACService(repository.NewRBACRepository(a.pool), policy)
	clusterOpts.Authorizer = rbacService
	clusterService, err := service.NewClusterService(repository.NewClusterRepository(a.pool), clusterOpts)
	if err != nil {
		panic(err)
	}
	if clusterService != nil {
		a.registerCloser(clusterService.Close)
		if a.appCtx != nil && a.pool != nil {
			clusterService.StartReconciler(a.appCtx)
		}
	}

	var taskQueue queue.TaskQueue
	if a.queueRuntime != nil {
		taskQueue = a.queueRuntime.Tasks
	}
	taskService := service.NewTaskService(repository.NewTaskRepository(a.pool), taskQueue, service.DefaultAsyncTaskQueue, clusterService).WithAuthorizer(rbacService)
	if taskQueue != nil && a.appCtx != nil && a.pool != nil {
		if tw, err := worker.NewTaskWorker(taskQueue, taskService.QueueName(), taskService); err != nil {
			slog.Warn("failed to initialize async task worker", "err", err)
		} else if err := tw.Start(a.appCtx); err != nil {
			slog.Warn("failed to start async task worker", "err", err)
		} else {
			a.registerCloser(tw.Close)
		}
	}

	mcpServer := mcpserver.New(rbacService, clusterService)
	aiService, err := service.NewAIService(repository.NewAIRepository(a.pool), mcpServer, service.AIOptions{
		EncryptionKey: aiKey, RequireEncryptionKey: releaseMode, Authorizer: rbacService,
	})
	if err != nil {
		panic(err)
	}
	a.registerCloser(aiService.Close)
	if a.appCtx != nil && a.pool != nil {
		aiService.RecoverOrphanedRuns(a.appCtx)
	}
	var resourceCatalogStore service.ResourceCatalogStore
	if a.pool != nil {
		resourceCatalogStore = repository.NewResourceCatalogRepository(a.pool)
	}
	resourceCatalogService := service.NewResourceCatalogService(resourceCatalogStore)

	r.GET("/healthz", func(c *gin.Context) { response.Success(c, gin.H{"status": "ok"}) })
	r.GET("/readyz", func(c *gin.Context) {
		ready, components := a.CheckReadiness(c.Request.Context())
		if !ready {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "not_ready", "components": components})
			return
		}
		response.Success(c, gin.H{"status": "ready", "components": components})
	})
	r.GET("/metrics", metrics.Handler())

	api := r.Group("/api/v1")
	var rateLimitStore, wsTicketCache cache.Cache
	if a.cacheRuntime != nil {
		wsTicketCache = a.cacheRuntime.Store
		if a.cacheRuntime.Store != nil {
			if a.cfg != nil && strings.EqualFold(strings.TrimSpace(a.cfg.Cache.Provider), "redis") {
				rateLimitStore = a.cacheRuntime.Store
			} else {
				memLimiter := cache.NewMemoryCache()
				cleanupCtx, cancel := context.WithCancel(context.Background())
				done := memLimiter.StartCleanup(cleanupCtx, time.Minute)
				a.registerCloser(func() { cancel(); <-done })
				rateLimitStore = memLimiter
			}
		}
	}
	if rateLimitStore != nil {
		readLimiter := middleware.RateLimit(rateLimitStore, "global-read", 600, time.Minute)
		writeLimiter := middleware.RateLimit(rateLimitStore, "global-write", 120, time.Minute)
		api.Use(func(c *gin.Context) {
			if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead || c.Request.Method == http.MethodOptions {
				readLimiter(c)
			} else {
				writeLimiter(c)
			}
		})
	}
	wsTickets := middleware.NewWSTicketStoreWithCache(30*time.Second, wsTicketCache)
	auth := middleware.RBACAuthWithWSTickets(rbacService, wsTickets)
	perm := func(p string) gin.HandlerFunc { return middleware.RBACPermission(rbacService, p) }

	standardAPI := api.Group("")
	standardAPI.Use(middleware.AISignature(aiSecret, model.ExecutionSourceHuman))
	standardAPI.POST("/auth/ws-ticket", auth, middleware.IssueWSTicketHandler(wsTickets))
	handler.NewRBACHandler(rbacService).Register(standardAPI, auth)
	handler.NewClusterHandler(clusterService).Register(standardAPI, auth, perm)
	handler.NewTaskHandler(taskService).Register(standardAPI, auth, perm)
	handler.NewAIHandler(aiService).Register(standardAPI, auth, perm)
	handler.NewResourceCatalogHandler(resourceCatalogService).Register(standardAPI, auth, perm)
	mcpServer.Register(api, auth, middleware.AISignature(aiSecret, model.ExecutionSourceMCP))
}
