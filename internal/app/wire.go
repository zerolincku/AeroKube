package app

import (
	"log/slog"
	"strings"

	"aero-kube/internal/handler"
	"aero-kube/internal/mcpserver"
	"aero-kube/internal/repository"
	"aero-kube/internal/service"
	"aero-kube/internal/worker"
	"aero-kube/pkg/lock"
	"aero-kube/pkg/queue"
)

type dependencies struct {
	rbacHandler    *handler.RBACHandler
	rbacService    *service.RBACService
	clusterHandler *handler.ClusterHandler
	clusterService *service.ClusterService
	taskHandler    *handler.TaskHandler
	taskService    *service.TaskService
	mcpServer      *mcpserver.Server
}

func (a *App) wire() dependencies {
	var policy service.RBACOptions
	var clusterOpts service.ClusterOptions
	if a.cfg != nil {
		policy = service.RBACOptions{
			SessionTTL:  a.cfg.Auth.SessionTTL,
			MaxSessions: a.cfg.Auth.MaxSessions,
		}
		clusterOpts = service.ClusterOptions{
			EncryptionKey:        a.cfg.Cluster.EncryptionKey,
			RequireEncryptionKey: strings.EqualFold(a.cfg.Server.Mode, "release"),
			SyncInterval:         a.cfg.Cluster.SyncInterval,
			RequestTimeout:       a.cfg.Cluster.RequestTimeout,
			IdleClusterTTL:       a.cfg.Cluster.IdleClusterTTL,
			MaxCachedClusters:    a.cfg.Cluster.MaxCachedClusters,
		}
	}
	if a.bgPool != nil {
		clusterOpts.Locker = lock.NewLeaseLocker(a.bgPool, "")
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
	taskService := service.NewTaskService(
		repository.NewTaskRepository(a.pool),
		taskQueue,
		service.DefaultAsyncTaskQueue,
		clusterService,
	)
	if taskQueue != nil && a.appCtx != nil && a.pool != nil {
		if tw, wErr := worker.NewTaskWorker(taskQueue, taskService.QueueName(), taskService); wErr != nil {
			slog.Warn("failed to initialize async task worker", "err", wErr)
		} else {
			if startErr := tw.Start(a.appCtx); startErr != nil {
				slog.Warn("failed to start async task worker", "err", startErr)
			} else {
				a.registerCloser(tw.Close)
			}
		}
	}

	return dependencies{
		rbacHandler:    handler.NewRBACHandler(rbacService),
		rbacService:    rbacService,
		clusterHandler: handler.NewClusterHandler(clusterService),
		clusterService: clusterService,
		taskHandler:    handler.NewTaskHandler(taskService),
		taskService:    taskService,
		mcpServer:      mcpserver.New(rbacService, clusterService),
	}
}
