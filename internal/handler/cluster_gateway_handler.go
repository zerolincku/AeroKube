package handler

import (
	"net/http"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

func (h *ClusterHandler) registerGatewayAPIRoutes(clusters *gin.RouterGroup, perm PermissionGuard) {
	clusters.GET("/:clusterId/gateway-api/status", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		res, err := h.service.GetGatewayAPIStatus(ctx.Request.Context(), clusterID)
		writeResult(ctx, http.StatusOK, res, err)
	})

	// 集群级 GatewayClass
	clusters.GET("/:clusterId/gatewayclasses", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		var query model.ResourceListQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListGatewayClasses(ctx.Request.Context(), clusterID, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/gatewayclasses/:resourceName", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		resName := strings.TrimSpace(ctx.Param("resourceName"))
		if resName == "" {
			response.Error(ctx, response.BadRequest("资源名称不能为空", nil))
			return
		}
		res, err := h.service.GetGatewayClass(ctx.Request.Context(), clusterID, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.PUT("/:clusterId/gatewayclasses/:resourceName/yaml", perm("resources.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		resName := strings.TrimSpace(ctx.Param("resourceName"))
		if resName == "" {
			response.Error(ctx, response.BadRequest("资源名称不能为空", nil))
			return
		}
		var input model.ResourceYAMLInput
		if !bindClusterJSON(ctx, &input, 512<<10) {
			return
		}
		res, err := h.service.ApplyGatewayClassYAML(ctx.Request.Context(), clusterID, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.DELETE("/:clusterId/gatewayclasses/:resourceName", perm("resources.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		resName := strings.TrimSpace(ctx.Param("resourceName"))
		if resName == "" {
			response.Error(ctx, response.BadRequest("资源名称不能为空", nil))
			return
		}
		if err := h.service.DeleteGatewayClass(ctx.Request.Context(), clusterID, resName); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
	})

	// 命名空间级 Gateway
	clusters.GET("/:clusterId/namespaces/:name/gateways", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		var query model.ResourceListQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListGateways(ctx.Request.Context(), clusterID, ns, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/gateways/:resourceName", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		res, err := h.service.GetGateway(ctx.Request.Context(), clusterID, ns, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.PUT("/:clusterId/namespaces/:name/gateways/:resourceName/yaml", perm("resources.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		var input model.ResourceYAMLInput
		if !bindClusterJSON(ctx, &input, 512<<10) {
			return
		}
		res, err := h.service.ApplyGatewayYAML(ctx.Request.Context(), clusterID, ns, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.DELETE("/:clusterId/namespaces/:name/gateways/:resourceName", perm("resources.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		if err := h.service.DeleteGateway(ctx.Request.Context(), clusterID, ns, resName); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
	})

	// 命名空间级 HTTPRoute
	clusters.GET("/:clusterId/namespaces/:name/httproutes", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		var query model.ResourceListQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListHTTPRoutes(ctx.Request.Context(), clusterID, ns, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/httproutes/:resourceName", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		res, err := h.service.GetHTTPRoute(ctx.Request.Context(), clusterID, ns, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.PUT("/:clusterId/namespaces/:name/httproutes/:resourceName/yaml", perm("resources.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		var input model.ResourceYAMLInput
		if !bindClusterJSON(ctx, &input, 512<<10) {
			return
		}
		res, err := h.service.ApplyHTTPRouteYAML(ctx.Request.Context(), clusterID, ns, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.DELETE("/:clusterId/namespaces/:name/httproutes/:resourceName", perm("resources.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		if err := h.service.DeleteHTTPRoute(ctx.Request.Context(), clusterID, ns, resName); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
	})
}
