package handler

import (
	"context"
	"io"
	"net/http"
	"regexp"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

var uuidPathRegex = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ClusterPlatformService 定义 HTTP 层依赖的集群与原生命名空间服务接口。
type ClusterPlatformService interface {
	TestConnection(ctx context.Context, input model.ClusterTestConnectionInput) (model.ClusterTestConnectionResult, error)
	List(ctx context.Context, query model.ClusterQuery) (model.ClusterListResult, error)
	Get(ctx context.Context, id string) (model.Cluster, error)
	Create(ctx context.Context, input model.ClusterCreateInput) (model.Cluster, error)
	Patch(ctx context.Context, id string, input model.ClusterPatchInput) (model.Cluster, error)
	UpdateCredential(ctx context.Context, id string, input model.ClusterCredentialInput) (model.Cluster, error)
	Sync(ctx context.Context, id string) (model.Cluster, error)
	Delete(ctx context.Context, id string, version int64) error

	ListNodes(ctx context.Context, clusterID string) ([]model.ClusterNode, error)
	SetNodeUnschedulable(ctx context.Context, clusterID, nodeName string, input model.NodeCordonInput) (model.ClusterNode, error)
	DrainNode(ctx context.Context, clusterID, nodeName string, input model.NodeDrainInput) (model.NodeDrainResult, error)
	UpdateNodeMetadata(ctx context.Context, clusterID, nodeName string, input model.NodeMetadataInput) (model.ClusterNode, error)
	GetNodeSSHProfile(ctx context.Context, clusterID, nodeName string) (model.NodeSSHProfile, error)
	DeleteNodeSSHProfile(ctx context.Context, clusterID, nodeName string) error
	SSHNode(ctx context.Context, clusterID, nodeName string, input model.NodeSSHInput, stdin io.Reader, stdout, stderr io.Writer, resizeCh <-chan model.TerminalSize) error

	ListNamespaces(ctx context.Context, clusterID string, query model.NamespaceQuery) (model.RBACPage[model.ClusterNamespace], error)
	GetNamespace(ctx context.Context, clusterID string, name string) (model.ClusterNamespaceDetail, error)
	CreateNamespace(ctx context.Context, clusterID string, input model.NamespaceCreateInput) (model.ClusterNamespaceDetail, error)
	PatchNamespace(ctx context.Context, clusterID string, name string, input model.NamespacePatchInput) (model.ClusterNamespaceDetail, error)
	UpdateNamespaceQuota(ctx context.Context, clusterID string, name string, input model.NamespaceQuotaConfig) (model.ClusterNamespaceDetail, error)
	DeleteNamespace(ctx context.Context, clusterID string, name string) error

	ListWorkloads(ctx context.Context, clusterID, namespace, kind string, query model.ResourceListQuery) (model.RBACPage[model.WorkloadItem], error)
	GetWorkload(ctx context.Context, clusterID, namespace, kind, name string) (model.WorkloadDetail, error)
	GetWorkloadTopology(ctx context.Context, clusterID, namespace, kind, name string) (model.WorkloadTopology, error)
	ScaleWorkload(ctx context.Context, clusterID, namespace, kind, name string, input model.WorkloadScaleInput) (model.WorkloadItem, error)
	RestartWorkload(ctx context.Context, clusterID, namespace, kind, name string) (model.WorkloadItem, error)
	TriggerCronJob(ctx context.Context, clusterID, namespace, kind, name string) (model.WorkloadItem, error)
	SetWorkloadSuspended(ctx context.Context, clusterID, namespace, kind, name string, input model.WorkloadSuspendInput) (model.WorkloadItem, error)
	ListDeploymentRevisions(ctx context.Context, clusterID, namespace, name string) ([]model.DeploymentRevisionItem, error)
	RollbackDeployment(ctx context.Context, clusterID, namespace, name string, input model.WorkloadRollbackInput) (model.WorkloadItem, error)
	ApplyWorkloadYAML(ctx context.Context, clusterID, namespace, kind, name string, input model.ResourceYAMLInput) (model.WorkloadDetail, error)
	DeleteWorkload(ctx context.Context, clusterID, namespace, kind, name string) error

	ApplyClusterYAML(ctx context.Context, clusterID string, input model.ApplyYAMLInput) (model.ApplyYAMLResult, error)

	ListPods(ctx context.Context, clusterID, namespace string, query model.PodQuery) (model.RBACPage[model.PodItem], error)
	GetPod(ctx context.Context, clusterID, namespace, podName string) (model.PodDetail, error)
	GetPodTopology(ctx context.Context, clusterID, namespace, podName string) (model.WorkloadTopology, error)
	DeletePod(ctx context.Context, clusterID, namespace, podName string) error
	GetPodLogs(ctx context.Context, clusterID, namespace, podName string, query model.PodLogsQuery) (model.PodLogsResult, error)
	StreamPodLogs(ctx context.Context, clusterID, namespace, podName string, query model.PodLogsQuery, onLine func(line string) error) error
	ExecPod(ctx context.Context, clusterID, namespace, podName, container, shell string, stdin io.Reader, stdout, stderr io.Writer, resizeCh <-chan model.TerminalSize) error
	ListEvents(ctx context.Context, clusterID, namespace string, query model.EventQuery) (model.RBACPage[model.K8sEventItem], error)

	ListServices(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ServiceItem], error)
	GetService(ctx context.Context, clusterID, namespace, name string) (model.ServiceDetail, error)
	ApplyServiceYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.ServiceDetail, error)
	DeleteService(ctx context.Context, clusterID, namespace, name string) error
	ListConfigMaps(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ConfigMapItem], error)
	GetConfigMap(ctx context.Context, clusterID, namespace, name string) (model.ConfigMapDetail, error)
	ApplyConfigMapYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.ConfigMapDetail, error)
	UpdateConfigMapData(ctx context.Context, clusterID, namespace, name string, input model.ResourceDataInput) (model.ConfigMapDetail, error)
	DeleteConfigMap(ctx context.Context, clusterID, namespace, name string) error
	ListSecrets(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.SecretItem], error)
	GetSecretMasked(ctx context.Context, clusterID, namespace, name string) (model.SecretDetail, error)
	RevealSecretValues(ctx context.Context, clusterID, namespace, name string) (model.SecretRevealResult, error)
	ApplySecretYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.SecretDetail, error)
	UpdateSecretData(ctx context.Context, clusterID, namespace, name string, input model.ResourceDataInput) (model.SecretDetail, error)
	DeleteSecret(ctx context.Context, clusterID, namespace, name string) error

	ListIngresses(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.IngressItem], error)
	GetIngress(ctx context.Context, clusterID, namespace, name string) (model.IngressDetail, error)
	ApplyIngressYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.IngressDetail, error)
	DeleteIngress(ctx context.Context, clusterID, namespace, name string) error
	ListPVCs(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.PVCItem], error)
	GetPVC(ctx context.Context, clusterID, namespace, name string) (model.PVCDetail, error)
	ApplyPVCYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.PVCDetail, error)
	DeletePVC(ctx context.Context, clusterID, namespace, name string) error
	ListStorageClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.StorageClassItem], error)
	GetStorageClass(ctx context.Context, clusterID, name string) (model.StorageClassDetail, error)
	ApplyStorageClassYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.StorageClassDetail, error)
	DeleteStorageClass(ctx context.Context, clusterID, name string) error

	ListCRDs(ctx context.Context, clusterID string, query model.CRDQuery) (model.RBACPage[model.CRDItem], error)
	ListCustomObjects(ctx context.Context, clusterID, crdName string, query model.CustomObjectQuery) (model.RBACPage[model.CustomObjectItem], error)
	GetCustomObject(ctx context.Context, clusterID, crdName, version, namespace, objectName string) (model.CustomObjectDetail, error)
	GetCustomObjectTopology(ctx context.Context, clusterID, crdName, version, namespace, objectName string) (model.WorkloadTopology, error)
	ApplyCustomObjectYAML(ctx context.Context, clusterID, crdName, version, namespace, objectName string, input model.ResourceYAMLInput) (model.CustomObjectDetail, error)
	DeleteCustomObject(ctx context.Context, clusterID, crdName, version, namespace, objectName string) error

	GetNodeMetrics(ctx context.Context, clusterID string) (model.NodeMetricsSnapshot, error)
	GetPodMetrics(ctx context.Context, clusterID, namespace string) (model.PodMetricsSnapshot, error)

	ListRoleClusterScopes(ctx context.Context, roleID string) ([]model.RoleClusterScope, error)
	ReplaceRoleClusterScopes(ctx context.Context, roleID string, input model.RoleClusterScopesUpdateInput) ([]model.RoleClusterScope, error)

	ListNodeSSHFiles(ctx context.Context, clusterID, nodeName, dirPath string) (model.RemoteFileListResult, error)
	UploadNodeSSHFile(ctx context.Context, clusterID, nodeName, destDir, fileName string, reader io.Reader, size int64) (model.RemoteFileUploadResult, error)
	DownloadNodeSSHFile(ctx context.Context, clusterID, nodeName, filePath string, writer io.Writer) (string, error)
	ListPodFiles(ctx context.Context, clusterID, namespace, podName, container, dirPath string) (model.RemoteFileListResult, error)
	UploadPodFile(ctx context.Context, clusterID, namespace, podName, container, destDir, fileName string, reader io.Reader, size int64) (model.RemoteFileUploadResult, error)
	DownloadPodFile(ctx context.Context, clusterID, namespace, podName, container, filePath string, writer io.Writer) (string, error)
}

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
