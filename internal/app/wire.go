package app

import (
	"strings"

	"aero-kube/internal/handler"
	"aero-kube/internal/repository"
	"aero-kube/internal/service"
	"aero-kube/pkg/lock"
)

type dependencies struct {
	rbacHandler    *handler.RBACHandler
	rbacService    *service.RBACService
	clusterHandler *handler.ClusterHandler
	clusterService *service.ClusterService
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
		}
	}
	if a.bgPool != nil {
		clusterOpts.Locker = lock.NewLeaseLocker(a.bgPool, "")
	} else if a.pool != nil {
		clusterOpts.Locker = lock.NewLeaseLocker(a.pool, "")
	}

	rbacService := service.NewRBACService(repository.NewRBACRepository(a.pool), policy)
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

	return dependencies{
		rbacHandler:    handler.NewRBACHandler(rbacService),
		rbacService:    rbacService,
		clusterHandler: handler.NewClusterHandler(clusterService),
		clusterService: clusterService,
	}
}
