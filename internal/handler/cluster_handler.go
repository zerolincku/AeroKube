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

// PermissionGuard 构造指定权限码的路由守卫中间件。
type PermissionGuard func(permission string) gin.HandlerFunc

// ClusterCoreService 定义集群生命周期、节点运维、实时指标与数据范围权限接口。
type ClusterCoreService interface {
	TestConnection(ctx context.Context, input model.ClusterTestConnectionInput) (model.ClusterTestConnectionResult, error)
	List(ctx context.Context, query model.ClusterQuery) (model.ClusterListResult, error)
	Get(ctx context.Context, id string) (model.Cluster, error)
	Create(ctx context.Context, input model.ClusterCreateInput) (model.Cluster, error)
	Patch(ctx context.Context, id string, input model.ClusterPatchInput) (model.Cluster, error)
	UpdateCredential(ctx context.Context, id string, input model.ClusterCredentialInput) (model.Cluster, error)
	Sync(ctx context.Context, id string) (model.Cluster, error)
	Delete(ctx context.Context, id string, version int64) error
	ListNodes(ctx context.Context, clusterID string) ([]model.ClusterNode, error)
	GetNode(ctx context.Context, clusterID, nodeName string) (model.ClusterNodeDetail, error)
	SetNodeUnschedulable(ctx context.Context, clusterID, nodeName string, input model.NodeCordonInput) (model.ClusterNode, error)
	DrainNode(ctx context.Context, clusterID, nodeName string, input model.NodeDrainInput) (model.NodeDrainResult, error)
	UpdateNodeMetadata(ctx context.Context, clusterID, nodeName string, input model.NodeMetadataInput) (model.ClusterNode, error)
	GetNodeMetrics(ctx context.Context, clusterID string) (model.NodeMetricsSnapshot, error)
	GetPodMetrics(ctx context.Context, clusterID, namespace string) (model.PodMetricsSnapshot, error)
	ListRoleClusterScopes(ctx context.Context, roleID string) ([]model.RoleClusterScope, error)
	ReplaceRoleClusterScopes(ctx context.Context, roleID string, input model.RoleClusterScopesUpdateInput) ([]model.RoleClusterScope, error)
}

// NamespaceService 定义集群原生命名空间与配额管理接口。
type NamespaceService interface {
	ListNamespaces(ctx context.Context, clusterID string, query model.NamespaceQuery) (model.RBACPage[model.ClusterNamespace], error)
	GetNamespace(ctx context.Context, clusterID string, name string) (model.ClusterNamespaceDetail, error)
	CreateNamespace(ctx context.Context, clusterID string, input model.NamespaceCreateInput) (model.ClusterNamespaceDetail, error)
	PatchNamespace(ctx context.Context, clusterID string, name string, input model.NamespacePatchInput) (model.ClusterNamespaceDetail, error)
	UpdateNamespaceQuota(ctx context.Context, clusterID string, name string, input model.NamespaceQuotaConfig) (model.ClusterNamespaceDetail, error)
	DeleteNamespace(ctx context.Context, clusterID string, name string) error
}

// WorkloadService 定义工作负载、Pod 诊断、事件查询与 Apply YAML 接口。
type WorkloadService interface {
	ApplyClusterYAML(ctx context.Context, clusterID string, input model.ApplyYAMLInput) (model.ApplyYAMLResult, error)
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
	ListPods(ctx context.Context, clusterID, namespace string, query model.PodQuery) (model.RBACPage[model.PodItem], error)
	GetPod(ctx context.Context, clusterID, namespace, podName string) (model.PodDetail, error)
	GetPodTopology(ctx context.Context, clusterID, namespace, podName string) (model.WorkloadTopology, error)
	DeletePod(ctx context.Context, clusterID, namespace, podName string) error
	GetPodLogs(ctx context.Context, clusterID, namespace, podName string, query model.PodLogsQuery) (model.PodLogsResult, error)
	ListEvents(ctx context.Context, clusterID, namespace string, query model.EventQuery) (model.RBACPage[model.K8sEventItem], error)
}

// K8sResourceService 定义网络、配置、存储与 CRD/CR 扩展资源接口。
type K8sResourceService interface {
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
	GetGatewayAPIStatus(ctx context.Context, clusterID string) (model.GatewayAPICapabilities, error)
	ListGatewayClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.GatewayClassItem], error)
	GetGatewayClass(ctx context.Context, clusterID, name string) (model.GatewayClassDetail, error)
	ApplyGatewayClassYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.GatewayClassDetail, error)
	DeleteGatewayClass(ctx context.Context, clusterID, name string) error
	ListGateways(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.GatewayItem], error)
	GetGateway(ctx context.Context, clusterID, namespace, name string) (model.GatewayDetail, error)
	ApplyGatewayYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.GatewayDetail, error)
	DeleteGateway(ctx context.Context, clusterID, namespace, name string) error
	ListHTTPRoutes(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.HTTPRouteItem], error)
	GetHTTPRoute(ctx context.Context, clusterID, namespace, name string) (model.HTTPRouteDetail, error)
	ApplyHTTPRouteYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.HTTPRouteDetail, error)
	DeleteHTTPRoute(ctx context.Context, clusterID, namespace, name string) error
}

// RemoteTerminalFileService 定义 WebSSH、Pod Exec/流式日志及宿主机/容器文件传输接口。
type RemoteTerminalFileService interface {
	GetNodeSSHProfile(ctx context.Context, clusterID, nodeName string) (model.NodeSSHProfile, error)
	DeleteNodeSSHProfile(ctx context.Context, clusterID, nodeName string) error
	SSHNode(ctx context.Context, clusterID, nodeName string, input model.NodeSSHInput, stdin io.Reader, stdout, stderr io.Writer, resizeCh <-chan model.TerminalSize) error
	StreamPodLogs(ctx context.Context, clusterID, namespace, podName string, query model.PodLogsQuery, onLine func(line string) error) error
	ExecPod(ctx context.Context, clusterID, namespace, podName, container, shell string, stdin io.Reader, stdout, stderr io.Writer, resizeCh <-chan model.TerminalSize) error
	ListNodeSSHFiles(ctx context.Context, clusterID, nodeName, dirPath string) (model.RemoteFileListResult, error)
	UploadNodeSSHFile(ctx context.Context, clusterID, nodeName, destDir, fileName string, reader io.Reader, size int64) (model.RemoteFileUploadResult, error)
	DownloadNodeSSHFile(ctx context.Context, clusterID, nodeName, filePath string, writer io.Writer) (string, error)
	ListPodFiles(ctx context.Context, clusterID, namespace, podName, container, dirPath string) (model.RemoteFileListResult, error)
	UploadPodFile(ctx context.Context, clusterID, namespace, podName, container, destDir, fileName string, reader io.Reader, size int64) (model.RemoteFileUploadResult, error)
	DownloadPodFile(ctx context.Context, clusterID, namespace, podName, container, filePath string, writer io.Writer) (string, error)
}

// ClusterPlatformService 组合上述领域子接口，用于向 ClusterHandler 注入完整集群平台能力。
type ClusterPlatformService interface {
	ClusterCoreService
	NamespaceService
	WorkloadService
	K8sResourceService
	RemoteTerminalFileService
	ClusterDiagnosticsHandlerService
	WorkloadOpsHandlerService
	ExtendedResourcesHandlerService
}

// AsyncTaskService 定义异步任务中心的 HTTP 层依赖接口。
type AsyncTaskService interface {
	ListTasks(ctx context.Context, query model.AsyncTaskQuery) (model.RBACPage[model.AsyncTask], error)
	GetTask(ctx context.Context, taskID string) (model.AsyncTask, error)
	SubmitNodeDrain(ctx context.Context, req model.AsyncNodeDrainRequest) (model.AsyncTask, error)
	SubmitApplyYAML(ctx context.Context, req model.AsyncApplyYAMLRequest) (model.AsyncTask, error)
	SubmitClusterSync(ctx context.Context, req model.AsyncClusterSyncRequest) (model.AsyncTask, error)
}

// ClusterHandler 提供多集群管理、节点查询及集群原生命名空间接口。
type ClusterHandler struct{ service ClusterPlatformService }

// NewClusterHandler 创建集群与命名空间 HTTP 处理器。
func NewClusterHandler(service ClusterPlatformService) *ClusterHandler {
	return &ClusterHandler{service: service}
}

// TaskHandler 提供异步运维任务中心的 REST 接口。
type TaskHandler struct{ service AsyncTaskService }

// NewTaskHandler 创建异步任务处理器。
func NewTaskHandler(service AsyncTaskService) *TaskHandler { return &TaskHandler{service: service} }

// Register 在 /api/v1 下注册异步任务中心路由。
func (h *TaskHandler) Register(api *gin.RouterGroup, auth gin.HandlerFunc, perm PermissionGuard) {
	if h == nil || h.service == nil {
		return
	}
	tasks := api.Group("/tasks", auth)
	tasks.GET("", perm("clusters.read"), queryHandler("查询参数非法", h.service.ListTasks))
	tasks.GET("/:taskId", perm("clusters.read"), func(ctx *gin.Context) {
		if id, ok := parseUUIDParam(ctx, "taskId", "任务 ID 格式非法"); ok {
			res, err := h.service.GetTask(ctx.Request.Context(), id)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	tasks.POST("/node-drain", perm("clusters.write"), jsonHandler(64<<10, http.StatusAccepted, h.service.SubmitNodeDrain))
	tasks.POST("/apply-yaml", jsonHandler(1<<20, http.StatusAccepted, h.service.SubmitApplyYAML))
	tasks.POST("/cluster-sync", perm("clusters.read"), jsonHandler(64<<10, http.StatusAccepted, h.service.SubmitClusterSync))
}

// Register 在 /api/v1 下注册受 RBAC 保护的集群与命名空间路由。
func (h *ClusterHandler) Register(api *gin.RouterGroup, auth gin.HandlerFunc, perm PermissionGuard) {
	s, clusters := h.service, api.Group("/clusters", auth)

	clusters.POST("/test-connection", perm("clusters.write"), jsonHandler(256<<10, http.StatusOK, s.TestConnection))
	clusters.GET("", perm("clusters.read"), queryHandler("查询参数非法", s.List))
	clusters.POST("", perm("clusters.write"), jsonHandler(256<<10, http.StatusCreated, s.Create))
	clusters.GET("/:clusterId", perm("clusters.read"), clusterGetHandler(s.Get))
	clusters.PATCH("/:clusterId", perm("clusters.write"), clusterJSONHandler(64<<10, http.StatusOK, s.Patch))
	clusters.PUT("/:clusterId/credential", perm("clusters.write"), clusterJSONHandler(256<<10, http.StatusOK, s.UpdateCredential))
	clusters.POST("/:clusterId/sync", perm("clusters.read"), clusterGetHandler(s.Sync))
	clusters.DELETE("/:clusterId", perm("clusters.write"), func(ctx *gin.Context) {
		var in model.ClusterDeleteInput
		if cid, ok := parseClusterUUID(ctx); ok && bindClusterJSON(ctx, &in, 8<<10) {
			writeDeleted(ctx, s.Delete(ctx.Request.Context(), cid, in.Version))
		}
	})
	clusters.GET("/:clusterId/nodes", perm("clusters.read"), func(ctx *gin.Context) {
		if cid, ok := parseClusterUUID(ctx); ok {
			nodes, err := s.ListNodes(ctx.Request.Context(), cid)
			writeResult(ctx, http.StatusOK, gin.H{"items": nodes}, err)
		}
	})
	clusters.GET("/:clusterId/nodes/:nodeName", perm("clusters.read"), func(ctx *gin.Context) {
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 253, "节点名称不能为空"); ok {
			res, err := s.GetNode(ctx.Request.Context(), cid, node)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.PUT("/:clusterId/nodes/:nodeName/cordon", perm("clusters.write"), nodeJSONHandler(16<<10, s.SetNodeUnschedulable))
	clusters.POST("/:clusterId/nodes/:nodeName/drain", perm("clusters.write"), nodeJSONHandler(16<<10, s.DrainNode))
	clusters.PATCH("/:clusterId/nodes/:nodeName/metadata", perm("clusters.write"), nodeJSONHandler(64<<10, s.UpdateNodeMetadata))

	clusters.GET("/:clusterId/namespaces", perm("namespaces.read"), clusterQueryHandler("查询参数非法", s.ListNamespaces))
	clusters.POST("/:clusterId/namespaces", perm("namespaces.write"), clusterJSONHandler(64<<10, http.StatusCreated, s.CreateNamespace))
	clusters.GET("/:clusterId/namespaces/:name", perm("namespaces.read"), func(ctx *gin.Context) {
		if cid, name, ok := parseClusterAndNamespace(ctx); ok {
			res, err := s.GetNamespace(ctx.Request.Context(), cid, name)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.PATCH("/:clusterId/namespaces/:name", perm("namespaces.write"), nsJSONHandler(64<<10, s.PatchNamespace))
	clusters.PUT("/:clusterId/namespaces/:name/quota", perm("namespaces.write"), nsJSONHandler(64<<10, s.UpdateNamespaceQuota))
	clusters.DELETE("/:clusterId/namespaces/:name", perm("namespaces.write"), func(ctx *gin.Context) {
		if cid, name, ok := parseClusterAndNamespace(ctx); ok {
			writeDeleted(ctx, s.DeleteNamespace(ctx.Request.Context(), cid, name))
		}
	})

	h.registerNamespaceResourceRoutes(clusters, perm)
	h.registerFileTransferRoutes(clusters, perm)
	RegisterDiagnosticsRoutes(clusters, perm, s)
	RegisterWorkloadOpsRoutes(clusters, perm, s)
	RegisterExtendedResourceRoutes(clusters, perm, s)

	roleScopes := api.Group("/rbac/roles", auth)
	roleScopes.GET("/:id/cluster-scopes", perm("rbac.roles.read"), func(ctx *gin.Context) {
		if roleID, ok := parseUUIDParam(ctx, "id", "roleId 必须为合法的 UUID"); ok {
			items, err := s.ListRoleClusterScopes(ctx.Request.Context(), roleID)
			writeResult(ctx, http.StatusOK, gin.H{"items": items}, err)
		}
	})
	roleScopes.PUT("/:id/cluster-scopes", perm("rbac.roles.write"), func(ctx *gin.Context) {
		var in model.RoleClusterScopesUpdateInput
		if roleID, ok := parseUUIDParam(ctx, "id", "roleId 必须为合法的 UUID"); ok && bindClusterJSON(ctx, &in, 256<<10) {
			items, err := s.ReplaceRoleClusterScopes(ctx.Request.Context(), roleID, in)
			writeResult(ctx, http.StatusOK, gin.H{"items": items}, err)
		}
	})
}

func jsonHandler[In, Out any](maxBytes int64, status int, fn func(context.Context, In) (Out, error)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var in In
		if bindClusterJSON(ctx, &in, maxBytes) {
			res, err := fn(ctx.Request.Context(), in)
			writeResult(ctx, status, res, err)
		}
	}
}

func queryHandler[Q, Out any](errMsg string, fn func(context.Context, Q) (Out, error)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var q Q
		if bindQuery(ctx, &q, errMsg) {
			res, err := fn(ctx.Request.Context(), q)
			writeResult(ctx, http.StatusOK, res, err)
		}
	}
}

func clusterGetHandler[Out any](fn func(context.Context, string) (Out, error)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if cid, ok := parseClusterUUID(ctx); ok {
			res, err := fn(ctx.Request.Context(), cid)
			writeResult(ctx, http.StatusOK, res, err)
		}
	}
}

func clusterQueryHandler[Q, Out any](errMsg string, fn func(context.Context, string, Q) (Out, error)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var q Q
		if cid, ok := parseClusterUUID(ctx); ok && bindQuery(ctx, &q, errMsg) {
			res, err := fn(ctx.Request.Context(), cid, q)
			writeResult(ctx, http.StatusOK, res, err)
		}
	}
}

func clusterJSONHandler[In, Out any](maxBytes int64, status int, fn func(context.Context, string, In) (Out, error)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var in In
		if cid, ok := parseClusterUUID(ctx); ok && bindClusterJSON(ctx, &in, maxBytes) {
			res, err := fn(ctx.Request.Context(), cid, in)
			writeResult(ctx, status, res, err)
		}
	}
}

func nodeJSONHandler[In, Out any](maxBytes int64, fn func(context.Context, string, string, In) (Out, error)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var in In
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 253, "节点名称不能为空"); ok && bindClusterJSON(ctx, &in, maxBytes) {
			res, err := fn(ctx.Request.Context(), cid, node, in)
			writeResult(ctx, http.StatusOK, res, err)
		}
	}
}

func nsJSONHandler[In, Out any](maxBytes int64, fn func(context.Context, string, string, In) (Out, error)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var in In
		if cid, ns, ok := parseClusterAndNamespace(ctx); ok && bindClusterJSON(ctx, &in, maxBytes) {
			res, err := fn(ctx.Request.Context(), cid, ns, in)
			writeResult(ctx, http.StatusOK, res, err)
		}
	}
}

func parseUUIDParam(ctx *gin.Context, param, errMsg string) (string, bool) {
	id := strings.TrimSpace(ctx.Param(param))
	if !uuidPathRegex.MatchString(id) {
		response.Error(ctx, response.BadRequest(errMsg, nil))
		return "", false
	}
	return id, true
}

func parseClusterUUID(ctx *gin.Context) (string, bool) {
	return parseUUIDParam(ctx, "clusterId", "clusterId 必须为合法的 UUID")
}

func parseNamespaceParam(ctx *gin.Context) (string, bool) {
	name := strings.TrimSpace(ctx.Param("name"))
	if name == "" || len(name) > 63 {
		response.Error(ctx, response.BadRequest("命名空间名称不合法", nil))
		return "", false
	}
	return name, true
}

func parseClusterAndParam(ctx *gin.Context, param string, maxLen int, errMsg string) (string, string, bool) {
	cid, ok := parseClusterUUID(ctx)
	if !ok {
		return "", "", false
	}
	v := strings.TrimSpace(ctx.Param(param))
	if v == "" || (maxLen > 0 && len(v) > maxLen) {
		response.Error(ctx, response.BadRequest(errMsg, nil))
		return "", "", false
	}
	return cid, v, true
}

func bindQuery(ctx *gin.Context, target any, errMsg string) bool {
	if err := ctx.ShouldBindQuery(target); err != nil {
		response.Error(ctx, response.BadRequest(errMsg, nil))
		return false
	}
	return true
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
	if statusCode != http.StatusOK {
		ctx.JSON(statusCode, data)
		return
	}
	response.Success(ctx, data)
}

func writeDeleted(ctx *gin.Context, err error) {
	writeResult(ctx, http.StatusOK, gin.H{"deleted": true}, err)
}
