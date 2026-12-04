package handler

import (
	"net/http"
	"regexp"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

var uuidPathRegex = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// PermissionGuard 构造指定权限码的路由守卫中间件。
type PermissionGuard func(permission string) gin.HandlerFunc

// ClusterHandler 提供多集群管理、节点查询及集群原生命名空间接口。
type ClusterHandler struct {
	service ClusterPlatformService
}

// NewClusterHandler 创建集群与命名空间 HTTP 处理器。
func NewClusterHandler(service ClusterPlatformService) *ClusterHandler {
	return &ClusterHandler{service: service}
}

// Register 在 /api/v1 下注册受 RBAC 保护的集群与命名空间路由。
func (h *ClusterHandler) Register(api *gin.RouterGroup, auth gin.HandlerFunc, perm PermissionGuard) {
	clusters := api.Group("/clusters", auth)

	clusters.POST("/test-connection", perm("clusters.write"), func(ctx *gin.Context) {
		var input model.ClusterTestConnectionInput
		if !bindClusterJSON(ctx, &input, 256<<10) {
			return
		}
		res, err := h.service.TestConnection(ctx.Request.Context(), input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("", perm("clusters.read"), func(ctx *gin.Context) {
		var query model.ClusterQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.List(ctx.Request.Context(), query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.POST("", perm("clusters.write"), func(ctx *gin.Context) {
		var input model.ClusterCreateInput
		if !bindClusterJSON(ctx, &input, 256<<10) {
			return
		}
		res, err := h.service.Create(ctx.Request.Context(), input)
		writeResult(ctx, http.StatusCreated, res, err)
	})

	clusters.GET("/:clusterId", perm("clusters.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		res, err := h.service.Get(ctx.Request.Context(), clusterID)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.PATCH("/:clusterId", perm("clusters.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		var input model.ClusterPatchInput
		if !bindClusterJSON(ctx, &input, 64<<10) {
			return
		}
		res, err := h.service.Patch(ctx.Request.Context(), clusterID, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.PUT("/:clusterId/credential", perm("clusters.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		var input model.ClusterCredentialInput
		if !bindClusterJSON(ctx, &input, 256<<10) {
			return
		}
		res, err := h.service.UpdateCredential(ctx.Request.Context(), clusterID, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.POST("/:clusterId/sync", perm("clusters.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		res, err := h.service.Sync(ctx.Request.Context(), clusterID)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.DELETE("/:clusterId", perm("clusters.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		var input model.ClusterDeleteInput
		if !bindClusterJSON(ctx, &input, 8<<10) {
			return
		}
		if err := h.service.Delete(ctx.Request.Context(), clusterID, input.Version); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
	})

	clusters.GET("/:clusterId/nodes", perm("clusters.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		nodes, err := h.service.ListNodes(ctx.Request.Context(), clusterID)
		writeResult(ctx, http.StatusOK, gin.H{"items": nodes}, err)
	})

	clusters.PUT("/:clusterId/nodes/:nodeName/cordon", perm("clusters.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		nodeName := strings.TrimSpace(ctx.Param("nodeName"))
		if nodeName == "" {
			response.Error(ctx, response.BadRequest("节点名称不能为空", nil))
			return
		}
		var input model.NodeCordonInput
		if !bindClusterJSON(ctx, &input, 16<<10) {
			return
		}
		res, err := h.service.SetNodeUnschedulable(ctx.Request.Context(), clusterID, nodeName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.POST("/:clusterId/nodes/:nodeName/drain", perm("clusters.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		nodeName := strings.TrimSpace(ctx.Param("nodeName"))
		if nodeName == "" {
			response.Error(ctx, response.BadRequest("节点名称不能为空", nil))
			return
		}
		var input model.NodeDrainInput
		if !bindClusterJSON(ctx, &input, 16<<10) {
			return
		}
		res, err := h.service.DrainNode(ctx.Request.Context(), clusterID, nodeName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.PATCH("/:clusterId/nodes/:nodeName/metadata", perm("clusters.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		nodeName := strings.TrimSpace(ctx.Param("nodeName"))
		if nodeName == "" {
			response.Error(ctx, response.BadRequest("节点名称不能为空", nil))
			return
		}
		var input model.NodeMetadataInput
		if !bindClusterJSON(ctx, &input, 64<<10) {
			return
		}
		res, err := h.service.UpdateNodeMetadata(ctx.Request.Context(), clusterID, nodeName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	// 原生 Namespace 与配额子路由
	clusters.GET("/:clusterId/namespaces", perm("namespaces.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		var query model.NamespaceQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListNamespaces(ctx.Request.Context(), clusterID, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.POST("/:clusterId/namespaces", perm("namespaces.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		var input model.NamespaceCreateInput
		if !bindClusterJSON(ctx, &input, 64<<10) {
			return
		}
		res, err := h.service.CreateNamespace(ctx.Request.Context(), clusterID, input)
		writeResult(ctx, http.StatusCreated, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name", perm("namespaces.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		name, ok := parseNamespaceParam(ctx)
		if !ok {
			return
		}
		res, err := h.service.GetNamespace(ctx.Request.Context(), clusterID, name)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.PATCH("/:clusterId/namespaces/:name", perm("namespaces.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		name, ok := parseNamespaceParam(ctx)
		if !ok {
			return
		}
		var input model.NamespacePatchInput
		if !bindClusterJSON(ctx, &input, 64<<10) {
			return
		}
		res, err := h.service.PatchNamespace(ctx.Request.Context(), clusterID, name, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.PUT("/:clusterId/namespaces/:name/quota", perm("namespaces.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		name, ok := parseNamespaceParam(ctx)
		if !ok {
			return
		}
		var input model.NamespaceQuotaConfig
		if !bindClusterJSON(ctx, &input, 64<<10) {
			return
		}
		res, err := h.service.UpdateNamespaceQuota(ctx.Request.Context(), clusterID, name, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.DELETE("/:clusterId/namespaces/:name", perm("namespaces.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		name, ok := parseNamespaceParam(ctx)
		if !ok {
			return
		}
		if err := h.service.DeleteNamespace(ctx.Request.Context(), clusterID, name); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
	})

	h.registerNamespaceResourceRoutes(clusters, perm)
	h.registerGatewayAPIRoutes(clusters, perm)
	h.registerFileTransferRoutes(clusters, perm)

	// 角色级集群与命名空间数据权限管理
	roleScopes := api.Group("/rbac/roles", auth)
	roleScopes.GET("/:id/cluster-scopes", perm("rbac.roles.read"), func(ctx *gin.Context) {
		roleID := strings.TrimSpace(ctx.Param("id"))
		if !uuidPathRegex.MatchString(roleID) {
			response.Error(ctx, response.BadRequest("roleId 必须为合法的 UUID", nil))
			return
		}
		items, err := h.service.ListRoleClusterScopes(ctx.Request.Context(), roleID)
		writeResult(ctx, http.StatusOK, gin.H{"items": items}, err)
	})

	roleScopes.PUT("/:id/cluster-scopes", perm("rbac.roles.write"), func(ctx *gin.Context) {
		roleID := strings.TrimSpace(ctx.Param("id"))
		if !uuidPathRegex.MatchString(roleID) {
			response.Error(ctx, response.BadRequest("roleId 必须为合法的 UUID", nil))
			return
		}
		var input model.RoleClusterScopesUpdateInput
		if !bindClusterJSON(ctx, &input, 256<<10) {
			return
		}
		items, err := h.service.ReplaceRoleClusterScopes(ctx.Request.Context(), roleID, input)
		writeResult(ctx, http.StatusOK, gin.H{"items": items}, err)
	})
}

func parseClusterUUID(ctx *gin.Context) (string, bool) {
	id := strings.TrimSpace(ctx.Param("clusterId"))
	if !uuidPathRegex.MatchString(id) {
		response.Error(ctx, response.BadRequest("clusterId 必须为合法的 UUID", nil))
		return "", false
	}
	return id, true
}

func parseNamespaceParam(ctx *gin.Context) (string, bool) {
	name := strings.TrimSpace(ctx.Param("name"))
	if name == "" || len(name) > 63 {
		response.Error(ctx, response.BadRequest("命名空间名称不合法", nil))
		return "", false
	}
	return name, true
}

func bindClusterJSON(ctx *gin.Context, target any, maxBytes int64) bool {
	ctx.Request.Body = http.MaxBytesReader(ctx.Writer, ctx.Request.Body, maxBytes)
	if err := ctx.ShouldBindJSON(target); err != nil {
		response.Error(ctx, response.BadRequest("请求 JSON 格式非法或超出大小限制", err))
		return false
	}
	return true
}

func writeResult(ctx *gin.Context, statusCode int, data any, err error) {
	if err != nil {
		response.Error(ctx, err)
		return
	}
	if statusCode == http.StatusCreated {
		ctx.JSON(http.StatusCreated, data)
		return
	}
	response.Success(ctx, data)
}
