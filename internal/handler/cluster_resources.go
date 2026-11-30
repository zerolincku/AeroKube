package handler

import (
	"net/http"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

func (h *ClusterHandler) registerNamespaceResourceRoutes(clusters *gin.RouterGroup, perm PermissionGuard) {
	// 工作负载管理（Deployment / StatefulSet / DaemonSet）
	clusters.GET("/:clusterId/namespaces/:name/workloads/:kind", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		var query model.ResourceListQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListWorkloads(ctx.Request.Context(), clusterID, ns, kind, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/workloads/:kind/:resourceName", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		res, err := h.service.GetWorkload(ctx.Request.Context(), clusterID, ns, kind, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.PUT("/:clusterId/namespaces/:name/workloads/:kind/:resourceName/scale", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		var input model.WorkloadScaleInput
		if !bindClusterJSON(ctx, &input, 16<<10) {
			return
		}
		res, err := h.service.ScaleWorkload(ctx.Request.Context(), clusterID, ns, kind, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.POST("/:clusterId/namespaces/:name/workloads/:kind/:resourceName/restart", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		res, err := h.service.RestartWorkload(ctx.Request.Context(), clusterID, ns, kind, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.POST("/:clusterId/namespaces/:name/workloads/:kind/:resourceName/trigger", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		res, err := h.service.TriggerCronJob(ctx.Request.Context(), clusterID, ns, kind, resName)
		writeResult(ctx, http.StatusCreated, res, err)
	})

	clusters.PUT("/:clusterId/namespaces/:name/workloads/:kind/:resourceName/suspend", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		var input model.WorkloadSuspendInput
		if !bindClusterJSON(ctx, &input, 16<<10) {
			return
		}
		res, err := h.service.SetWorkloadSuspended(ctx.Request.Context(), clusterID, ns, kind, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	// Pod 实例、容器日志与事件流
	clusters.GET("/:clusterId/namespaces/:name/pods", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		var query model.PodQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListPods(ctx.Request.Context(), clusterID, ns, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/pods/:podName", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, podName, ok := parseClusterNsResource(ctx, "podName")
		if !ok {
			return
		}
		res, err := h.service.GetPod(ctx.Request.Context(), clusterID, ns, podName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/pods/:podName/logs", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, podName, ok := parseClusterNsResource(ctx, "podName")
		if !ok {
			return
		}
		var query model.PodLogsQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("日志查询参数非法", nil))
			return
		}
		res, err := h.service.GetPodLogs(ctx.Request.Context(), clusterID, ns, podName, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/events", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		var query model.EventQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("事件查询参数非法", nil))
			return
		}
		res, err := h.service.ListEvents(ctx.Request.Context(), clusterID, ns, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	// Service / ConfigMap / Secret（默认脱敏 + 按需揭示）
	clusters.GET("/:clusterId/namespaces/:name/services", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		var query model.ResourceListQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListServices(ctx.Request.Context(), clusterID, ns, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/services/:resourceName", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		res, err := h.service.GetService(ctx.Request.Context(), clusterID, ns, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/configmaps", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		var query model.ResourceListQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListConfigMaps(ctx.Request.Context(), clusterID, ns, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/configmaps/:resourceName", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		res, err := h.service.GetConfigMap(ctx.Request.Context(), clusterID, ns, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/secrets", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		var query model.ResourceListQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListSecrets(ctx.Request.Context(), clusterID, ns, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/secrets/:resourceName", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		res, err := h.service.GetSecretMasked(ctx.Request.Context(), clusterID, ns, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.POST("/:clusterId/namespaces/:name/secrets/:resourceName/reveal", perm("resources.secrets.read"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		res, err := h.service.RevealSecretValues(ctx.Request.Context(), clusterID, ns, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})
}

func parseClusterAndNamespace(ctx *gin.Context) (string, string, bool) {
	clusterID, ok := parseClusterUUID(ctx)
	if !ok {
		return "", "", false
	}
	ns, ok := parseNamespaceParam(ctx)
	if !ok {
		return "", "", false
	}
	return clusterID, ns, true
}

func parseClusterNsResource(ctx *gin.Context, paramName string) (string, string, string, bool) {
	clusterID, ns, ok := parseClusterAndNamespace(ctx)
	if !ok {
		return "", "", "", false
	}
	resName := strings.TrimSpace(ctx.Param(paramName))
	if resName == "" || len(resName) > 253 {
		response.Error(ctx, response.BadRequest("资源名称不合法", nil))
		return "", "", "", false
	}
	return clusterID, ns, resName, true
}
