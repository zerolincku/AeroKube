package handler

import (
	"net/http"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

func (h *ClusterHandler) registerCRDAndMetricsRoutes(clusters *gin.RouterGroup, perm PermissionGuard) {
	// 通用 CRD（CustomResourceDefinition）浏览器与 CR 实例 CRUD
	clusters.GET("/:clusterId/crds", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		var query model.CRDQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("CRD 查询参数非法", nil))
			return
		}
		res, err := h.service.ListCRDs(ctx.Request.Context(), clusterID, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/crds/:crdName/objects", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		crdName := strings.TrimSpace(ctx.Param("crdName"))
		if crdName == "" || len(crdName) > 253 {
			response.Error(ctx, response.BadRequest("CRD 名称不合法", nil))
			return
		}
		var query model.CustomObjectQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("CR 实例查询参数非法", nil))
			return
		}
		res, err := h.service.ListCustomObjects(ctx.Request.Context(), clusterID, crdName, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/crds/:crdName/objects/:objectName", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		crdName := strings.TrimSpace(ctx.Param("crdName"))
		objectName := strings.TrimSpace(ctx.Param("objectName"))
		if crdName == "" || len(crdName) > 253 || objectName == "" || len(objectName) > 253 {
			response.Error(ctx, response.BadRequest("资源名称不合法", nil))
			return
		}
		version := strings.TrimSpace(ctx.Query("version"))
		namespace := strings.TrimSpace(ctx.Query("namespace"))
		res, err := h.service.GetCustomObject(ctx.Request.Context(), clusterID, crdName, version, namespace, objectName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/crds/:crdName/objects/:objectName/topology", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		crdName := strings.TrimSpace(ctx.Param("crdName"))
		objectName := strings.TrimSpace(ctx.Param("objectName"))
		if crdName == "" || len(crdName) > 253 || objectName == "" || len(objectName) > 253 {
			response.Error(ctx, response.BadRequest("资源名称不合法", nil))
			return
		}
		version := strings.TrimSpace(ctx.Query("version"))
		namespace := strings.TrimSpace(ctx.Query("namespace"))
		res, err := h.service.GetCustomObjectTopology(ctx.Request.Context(), clusterID, crdName, version, namespace, objectName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.PUT("/:clusterId/crds/:crdName/objects/:objectName/yaml", perm("resources.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		crdName := strings.TrimSpace(ctx.Param("crdName"))
		objectName := strings.TrimSpace(ctx.Param("objectName"))
		if crdName == "" || len(crdName) > 253 || objectName == "" || len(objectName) > 253 {
			response.Error(ctx, response.BadRequest("资源名称不合法", nil))
			return
		}
		var input model.ResourceYAMLInput
		if !bindClusterJSON(ctx, &input, 1<<20) {
			return
		}
		version := strings.TrimSpace(ctx.Query("version"))
		namespace := strings.TrimSpace(ctx.Query("namespace"))
		res, err := h.service.ApplyCustomObjectYAML(ctx.Request.Context(), clusterID, crdName, version, namespace, objectName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.DELETE("/:clusterId/crds/:crdName/objects/:objectName", perm("resources.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		crdName := strings.TrimSpace(ctx.Param("crdName"))
		objectName := strings.TrimSpace(ctx.Param("objectName"))
		if crdName == "" || len(crdName) > 253 || objectName == "" || len(objectName) > 253 {
			response.Error(ctx, response.BadRequest("资源名称不合法", nil))
			return
		}
		version := strings.TrimSpace(ctx.Query("version"))
		namespace := strings.TrimSpace(ctx.Query("namespace"))
		if err := h.service.DeleteCustomObject(ctx.Request.Context(), clusterID, crdName, version, namespace, objectName); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
	})

	// 实时资源监控指标（Metrics Server: metrics.k8s.io/v1beta1，未安装时优雅降级）
	clusters.GET("/:clusterId/metrics/nodes", perm("clusters.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		res, err := h.service.GetNodeMetrics(ctx.Request.Context(), clusterID)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/metrics/pods", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		res, err := h.service.GetPodMetrics(ctx.Request.Context(), clusterID, ns)
		writeResult(ctx, http.StatusOK, res, err)
	})
}
