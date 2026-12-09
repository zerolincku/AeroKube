// Package mcpserver 提供基于 Streamable HTTP (JSON-RPC 2.0) 的 AeroKube 平台统一 MCP 服务。
// 所有工具调用均复用当前登录用户的 RBAC 权限码、角色集群/Namespace 数据范围及审计日志链路。
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

const (
	protocolVersion = "2025-03-26"
	serverName      = "aero-kube-mcp"
	serverVersion   = "1.0.0"
	maxMCPBodyBytes = 4 << 20
)

// Authorizer 抽象 MCP 层所需的 RBAC 身份与权限校验接口。
type Authorizer interface {
	Me(ctx context.Context) (model.RBACIdentity, error)
	Authorize(ctx context.Context, permission string) error
}

// ClusterService 抽象 MCP 层所需的集群、命名空间、工作负载、Pod、网络配置与 CRD 能力接口。
type ClusterService interface {
	List(ctx context.Context, query model.ClusterQuery) (model.ClusterListResult, error)
	Get(ctx context.Context, id string) (model.Cluster, error)
	Sync(ctx context.Context, id string) (model.Cluster, error)
	TestConnection(ctx context.Context, input model.ClusterTestConnectionInput) (model.ClusterTestConnectionResult, error)
	Create(ctx context.Context, input model.ClusterCreateInput) (model.Cluster, error)
	Patch(ctx context.Context, id string, input model.ClusterPatchInput) (model.Cluster, error)
	UpdateCredential(ctx context.Context, id string, input model.ClusterCredentialInput) (model.Cluster, error)
	Delete(ctx context.Context, id string, expectedVersion int64) error
	ListNodes(ctx context.Context, clusterID string) ([]model.ClusterNode, error)
	GetNode(ctx context.Context, clusterID, nodeName string) (model.ClusterNodeDetail, error)
	GetNodeMetrics(ctx context.Context, clusterID string) (model.NodeMetricsSnapshot, error)
	GetClusterDiagnostics(ctx context.Context, clusterID string) (model.ClusterDiagnostics, error)
	ListClusterEvents(ctx context.Context, clusterID string, query model.ClusterEventQuery) (model.ClusterEventList, error)
	ListNodeEvents(ctx context.Context, clusterID, nodeName string, query model.EventQuery) (model.ClusterEventList, error)
	PreviewNodeDrain(ctx context.Context, clusterID, nodeName string) (model.NodeDrainPreview, error)
	SetNodeUnschedulable(ctx context.Context, clusterID, nodeName string, input model.NodeCordonInput) (model.ClusterNode, error)
	DrainNode(ctx context.Context, clusterID, nodeName string, input model.NodeDrainInput) (model.NodeDrainResult, error)
	UpdateNodeMetadata(ctx context.Context, clusterID, nodeName string, input model.NodeMetadataInput) (model.ClusterNode, error)
	GetNodeSSHProfile(ctx context.Context, clusterID, nodeName string) (model.NodeSSHProfile, error)
	ListNodeSSHFiles(ctx context.Context, clusterID, nodeName, dirPath string) (model.RemoteFileListResult, error)
	ExecNodeSSHCommand(ctx context.Context, clusterID, nodeName, command string, timeoutSeconds int) (model.RemoteCommandResult, error)
	ListNamespaces(ctx context.Context, clusterID string, query model.NamespaceQuery) (model.RBACPage[model.ClusterNamespace], error)
	GetNamespace(ctx context.Context, clusterID string, name string) (model.ClusterNamespaceDetail, error)
	CreateNamespace(ctx context.Context, clusterID string, input model.NamespaceCreateInput) (model.ClusterNamespaceDetail, error)
	UpdateNamespaceQuota(ctx context.Context, clusterID string, name string, input model.NamespaceQuotaConfig) (model.ClusterNamespaceDetail, error)
	ListWorkloads(ctx context.Context, clusterID, namespace, kind string, query model.ResourceListQuery) (model.RBACPage[model.WorkloadItem], error)
	GetWorkload(ctx context.Context, clusterID, namespace, kind, name string) (model.WorkloadDetail, error)
	GetWorkloadTopology(ctx context.Context, clusterID, namespace, kind, name string) (model.WorkloadTopology, error)
	ListDeploymentRevisions(ctx context.Context, clusterID, namespace, name string) ([]model.DeploymentRevisionItem, error)
	ListWorkloadRevisions(ctx context.Context, clusterID, namespace, kind, name string) ([]model.DeploymentRevisionItem, error)
	ScaleWorkload(ctx context.Context, clusterID, namespace, kind, name string, input model.WorkloadScaleInput) (model.WorkloadItem, error)
	RestartWorkload(ctx context.Context, clusterID, namespace, kind, name string) (model.WorkloadItem, error)
	SetWorkloadSuspended(ctx context.Context, clusterID, namespace, kind, name string, input model.WorkloadSuspendInput) (model.WorkloadItem, error)
	TriggerCronJob(ctx context.Context, clusterID, namespace, kind, name string) (model.WorkloadItem, error)
	RollbackDeployment(ctx context.Context, clusterID, namespace, name string, input model.WorkloadRollbackInput) (model.WorkloadItem, error)
	RollbackWorkload(ctx context.Context, clusterID, namespace, kind, name string, input model.WorkloadRollbackInput) (model.WorkloadItem, error)
	RerunJob(ctx context.Context, clusterID, namespace, name string) (model.WorkloadItem, error)
	CleanupJobs(ctx context.Context, clusterID, namespace string, input model.JobCleanupInput) (model.JobCleanupResult, error)
	DeleteWorkload(ctx context.Context, clusterID, namespace, kind, name string) error
	ListPods(ctx context.Context, clusterID, namespace string, query model.PodQuery) (model.RBACPage[model.PodItem], error)
	GetPod(ctx context.Context, clusterID, namespace, podName string) (model.PodDetail, error)
	GetPodTopology(ctx context.Context, clusterID, namespace, podName string) (model.WorkloadTopology, error)
	GetPodLogs(ctx context.Context, clusterID, namespace, podName string, query model.PodLogsQuery) (model.PodLogsResult, error)
	GetPodMetrics(ctx context.Context, clusterID, namespace string) (model.PodMetricsSnapshot, error)
	DeletePod(ctx context.Context, clusterID, namespace, podName string) error
	ListPodFiles(ctx context.Context, clusterID, namespace, podName, container, dirPath string) (model.RemoteFileListResult, error)
	ExecPodCommand(ctx context.Context, clusterID, namespace, podName, container, command string, timeoutSeconds int) (model.RemoteCommandResult, error)
	ListEvents(ctx context.Context, clusterID, namespace string, query model.EventQuery) (model.RBACPage[model.K8sEventItem], error)
	ListServices(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ServiceItem], error)
	GetService(ctx context.Context, clusterID, namespace, name string) (model.ServiceDetail, error)
	DeleteService(ctx context.Context, clusterID, namespace, name string) error
	ListIngresses(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.IngressItem], error)
	GetIngress(ctx context.Context, clusterID, namespace, name string) (model.IngressDetail, error)
	DeleteIngress(ctx context.Context, clusterID, namespace, name string) error
	ListConfigMaps(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ConfigMapItem], error)
	GetConfigMap(ctx context.Context, clusterID, namespace, name string) (model.ConfigMapDetail, error)
	UpdateConfigMapData(ctx context.Context, clusterID, namespace, name string, input model.ResourceDataInput) (model.ConfigMapDetail, error)
	DeleteConfigMap(ctx context.Context, clusterID, namespace, name string) error
	ListSecrets(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.SecretItem], error)
	GetSecretMasked(ctx context.Context, clusterID, namespace, name string) (model.SecretDetail, error)
	DeleteSecret(ctx context.Context, clusterID, namespace, name string) error
	ListPVCs(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.PVCItem], error)
	GetPVC(ctx context.Context, clusterID, namespace, name string) (model.PVCDetail, error)
	DeletePVC(ctx context.Context, clusterID, namespace, name string) error
	ListStorageClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.StorageClassItem], error)
	GetStorageClass(ctx context.Context, clusterID, name string) (model.StorageClassDetail, error)
	DeleteStorageClass(ctx context.Context, clusterID, name string) error
	GetGatewayAPIStatus(ctx context.Context, clusterID string) (model.GatewayAPICapabilities, error)
	ListGatewayClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.GatewayClassItem], error)
	GetGatewayClass(ctx context.Context, clusterID, name string) (model.GatewayClassDetail, error)
	DeleteGatewayClass(ctx context.Context, clusterID, name string) error
	ListGateways(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.GatewayItem], error)
	GetGateway(ctx context.Context, clusterID, namespace, name string) (model.GatewayDetail, error)
	DeleteGateway(ctx context.Context, clusterID, namespace, name string) error
	ListHTTPRoutes(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.HTTPRouteItem], error)
	GetHTTPRoute(ctx context.Context, clusterID, namespace, name string) (model.HTTPRouteDetail, error)
	DeleteHTTPRoute(ctx context.Context, clusterID, namespace, name string) error
	ListGRPCRoutes(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.GRPCRouteItem], error)
	GetGRPCRoute(ctx context.Context, clusterID, namespace, name string) (model.GRPCRouteDetail, error)
	DeleteGRPCRoute(ctx context.Context, clusterID, namespace, name string) error
	ListTCPRoutes(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.TCPRouteItem], error)
	GetTCPRoute(ctx context.Context, clusterID, namespace, name string) (model.TCPRouteDetail, error)
	DeleteTCPRoute(ctx context.Context, clusterID, namespace, name string) error
	ListTLSRoutes(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.TLSRouteItem], error)
	GetTLSRoute(ctx context.Context, clusterID, namespace, name string) (model.TLSRouteDetail, error)
	DeleteTLSRoute(ctx context.Context, clusterID, namespace, name string) error
	ListReferenceGrants(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ReferenceGrantItem], error)
	GetReferenceGrant(ctx context.Context, clusterID, namespace, name string) (model.ReferenceGrantDetail, error)
	DeleteReferenceGrant(ctx context.Context, clusterID, namespace, name string) error
	ListBackendTLSPolicies(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.BackendTLSPolicyItem], error)
	GetBackendTLSPolicy(ctx context.Context, clusterID, namespace, name string) (model.BackendTLSPolicyDetail, error)
	DeleteBackendTLSPolicy(ctx context.Context, clusterID, namespace, name string) error
	ListCRDs(ctx context.Context, clusterID string, query model.CRDQuery) (model.RBACPage[model.CRDItem], error)
	GetCRD(ctx context.Context, clusterID, crdName string) (model.CRDDetail, error)
	DeleteCRD(ctx context.Context, clusterID, crdName string) error
	ListCustomObjects(ctx context.Context, clusterID, crdName string, query model.CustomObjectQuery) (model.RBACPage[model.CustomObjectItem], error)
	GetCustomObject(ctx context.Context, clusterID, crdName, version, namespace, objectName string) (model.CustomObjectDetail, error)
	GetCustomObjectTopology(ctx context.Context, clusterID, crdName, version, namespace, objectName string) (model.WorkloadTopology, error)
	DeleteCustomObject(ctx context.Context, clusterID, crdName, version, namespace, objectName string) error
	ApplyClusterYAML(ctx context.Context, clusterID string, input model.ApplyYAMLInput) (model.ApplyYAMLResult, error)
	ListPVs(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.PVItem], error)
	GetPV(ctx context.Context, clusterID, name string) (model.PVDetail, error)
	DeletePV(ctx context.Context, clusterID, name string) error
	GetVolumeSnapshotStatus(ctx context.Context, clusterID string) (model.VolumeSnapshotStatus, error)
	ListVolumeSnapshots(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.VolumeSnapshotItem], error)
	GetVolumeSnapshot(ctx context.Context, clusterID, namespace, name string) (model.VolumeSnapshotDetail, error)
	DeleteVolumeSnapshot(ctx context.Context, clusterID, namespace, name string) error
	ListVolumeSnapshotClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.VolumeSnapshotClassItem], error)
	GetVolumeSnapshotClass(ctx context.Context, clusterID, name string) (model.VolumeSnapshotClassDetail, error)
	DeleteVolumeSnapshotClass(ctx context.Context, clusterID, name string) error
	ListCSIDrivers(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.CSIDriverItem], error)
	GetCSIDriver(ctx context.Context, clusterID, name string) (model.CSIDriverDetail, error)
	DeleteCSIDriver(ctx context.Context, clusterID, name string) error
	ListHPAs(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.HPAItem], error)
	GetHPA(ctx context.Context, clusterID, namespace, name string) (model.HPADetail, error)
	DeleteHPA(ctx context.Context, clusterID, namespace, name string) error
	ListPDBs(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.PDBItem], error)
	GetPDB(ctx context.Context, clusterID, namespace, name string) (model.PDBDetail, error)
	DeletePDB(ctx context.Context, clusterID, namespace, name string) error
	ListReplicaSets(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ReplicaSetItem], error)
	GetReplicaSet(ctx context.Context, clusterID, namespace, name string) (model.ReplicaSetDetail, error)
	DeleteReplicaSet(ctx context.Context, clusterID, namespace, name string) error
	ListNetworkPolicies(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.NetworkPolicyItem], error)
	GetNetworkPolicy(ctx context.Context, clusterID, namespace, name string) (model.NetworkPolicyDetail, error)
	DeleteNetworkPolicy(ctx context.Context, clusterID, namespace, name string) error
	ListIngressClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.IngressClassItem], error)
	GetIngressClass(ctx context.Context, clusterID, name string) (model.IngressClassDetail, error)
	DeleteIngressClass(ctx context.Context, clusterID, name string) error
	ListEndpointSlices(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.EndpointSliceItem], error)
	GetEndpointSlice(ctx context.Context, clusterID, namespace, name string) (model.EndpointSliceDetail, error)
	ListServiceAccounts(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ServiceAccountItem], error)
	GetServiceAccount(ctx context.Context, clusterID, namespace, name string) (model.ServiceAccountDetail, error)
	DeleteServiceAccount(ctx context.Context, clusterID, namespace, name string) error
	ListK8sRoles(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.K8sRoleItem], error)
	GetK8sRole(ctx context.Context, clusterID, namespace, name string) (model.K8sRoleDetail, error)
	DeleteK8sRole(ctx context.Context, clusterID, namespace, name string) error
	ListK8sClusterRoles(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.K8sRoleItem], error)
	GetK8sClusterRole(ctx context.Context, clusterID, name string) (model.K8sRoleDetail, error)
	DeleteK8sClusterRole(ctx context.Context, clusterID, name string) error
	ListK8sRoleBindings(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.K8sRoleBindingItem], error)
	GetK8sRoleBinding(ctx context.Context, clusterID, namespace, name string) (model.K8sRoleBindingDetail, error)
	DeleteK8sRoleBinding(ctx context.Context, clusterID, namespace, name string) error
	ListK8sClusterRoleBindings(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.K8sRoleBindingItem], error)
	GetK8sClusterRoleBinding(ctx context.Context, clusterID, name string) (model.K8sRoleBindingDetail, error)
	DeleteK8sClusterRoleBinding(ctx context.Context, clusterID, name string) error
	ListResourceQuotas(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ResourceQuotaItem], error)
	GetResourceQuota(ctx context.Context, clusterID, namespace, name string) (model.ResourceQuotaDetail, error)
	DeleteResourceQuota(ctx context.Context, clusterID, namespace, name string) error
	ListLimitRanges(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.K8sLimitRangeItem], error)
	GetLimitRange(ctx context.Context, clusterID, namespace, name string) (model.K8sLimitRangeDetail, error)
	DeleteLimitRange(ctx context.Context, clusterID, namespace, name string) error
	ListPriorityClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.PriorityClassItem], error)
	GetPriorityClass(ctx context.Context, clusterID, name string) (model.PriorityClassDetail, error)
	DeletePriorityClass(ctx context.Context, clusterID, name string) error
	ListRuntimeClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.RuntimeClassItem], error)
	GetRuntimeClass(ctx context.Context, clusterID, name string) (model.RuntimeClassDetail, error)
	DeleteRuntimeClass(ctx context.Context, clusterID, name string) error
	ListLeases(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.LeaseItem], error)
	GetLease(ctx context.Context, clusterID, namespace, name string) (model.LeaseDetail, error)
	DeleteLease(ctx context.Context, clusterID, namespace, name string) error
	ListMutatingWebhooks(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.WebhookConfigurationItem], error)
	GetMutatingWebhook(ctx context.Context, clusterID, name string) (model.WebhookConfigurationDetail, error)
	DeleteMutatingWebhook(ctx context.Context, clusterID, name string) error
	ListValidatingWebhooks(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.WebhookConfigurationItem], error)
	GetValidatingWebhook(ctx context.Context, clusterID, name string) (model.WebhookConfigurationDetail, error)
	DeleteValidatingWebhook(ctx context.Context, clusterID, name string) error
	ListHelmReleases(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.HelmReleaseItem], error)
	GetHelmRelease(ctx context.Context, clusterID, namespace, releaseName string) (model.HelmReleaseDetail, error)
	RollbackHelmRelease(ctx context.Context, clusterID, namespace, releaseName string, input model.HelmReleaseRollbackInput) (model.HelmReleaseDetail, error)
	UninstallHelmRelease(ctx context.Context, clusterID, namespace, releaseName string) error
}

// ToolAnnotations 遵循 MCP 规范的工具风险提示注解。
type ToolAnnotations = model.MCPToolAnnotations

// ToolDescriptor 表示 MCP tools/list 返回的工具定义。
type ToolDescriptor = model.MCPToolDescriptor

type toolDefinition struct {
	descriptor     ToolDescriptor
	permission     string
	anyPermissions []string
	handler        func(ctx context.Context, rawArgs json.RawMessage) (any, error)
}

// Server 承载平台 MCP 工具注册与 JSON-RPC 2.0 请求分发。
type Server struct {
	auth     Authorizer
	clusters ClusterService
	tools    []toolDefinition
	toolMap  map[string]toolDefinition
}

// New 创建并初始化注册全量平台运维工具的 MCP Server。
func New(auth Authorizer, clusters ClusterService) *Server {
	s := &Server{auth: auth, clusters: clusters, toolMap: make(map[string]toolDefinition)}
	s.registerDefaultTools()
	return s
}

func (s *Server) registerTool(def toolDefinition) {
	s.tools = append(s.tools, def)
	s.toolMap[def.descriptor.Name] = def
}

// Register 在指定路由组挂载 /mcp Streamable HTTP 端点（需先经过 RBACAuth 与 AISignature 中间件）。
func (s *Server) Register(group *gin.RouterGroup, middlewares ...gin.HandlerFunc) {
	handlers := append(middlewares, s.handleHTTP)
	group.POST("/mcp", handlers...)
	group.GET("/mcp", handlers...)
	group.DELETE("/mcp", handlers...)
}

// ListTools 在进程内返回当前上下文用户有权限访问的 MCP 工具列表。
func (s *Server) ListTools(ctx context.Context) ([]ToolDescriptor, error) {
	return s.listAuthorizedTools(ctx)
}

// CallTool 在进程内执行指定的 MCP 工具，复用意图一致的 RBAC 权限校验与 AI 审计溯源链路。
func (s *Server) CallTool(ctx context.Context, name string, args map[string]any) (string, bool, error) {
	if args == nil {
		args = map[string]any{}
	}
	rawArgs, err := json.Marshal(args)
	if err != nil {
		return "", true, fmt.Errorf("marshal tool args: %w", err)
	}
	res := s.callTool(ctx, name, rawArgs)
	var parts []string
	for _, item := range res.Content {
		if item.Text != "" {
			parts = append(parts, item.Text)
		}
	}
	return strings.Join(parts, "\n"), res.IsError, nil
}

type (
	rpcRequest struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id,omitempty"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params,omitempty"`
	}
	rpcError struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	rpcResponse struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id,omitempty"`
		Result  any             `json:"result,omitempty"`
		Error   *rpcError       `json:"error,omitempty"`
	}
	callToolParams struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	toolContent struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	callToolResult struct {
		Content []toolContent `json:"content"`
		IsError bool          `json:"isError,omitempty"`
	}
)

func writeRPC(c *gin.Context, status int, id json.RawMessage, result any, err *rpcError) {
	c.JSON(status, rpcResponse{JSONRPC: "2.0", ID: id, Result: result, Error: err})
}

func (s *Server) handleHTTP(c *gin.Context) {
	switch c.Request.Method {
	case http.MethodDelete:
		c.Status(http.StatusNoContent)
		return
	case http.MethodGet:
		c.Status(http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxMCPBodyBytes+1))
	if err != nil {
		writeRPC(c, http.StatusBadRequest, nil, nil, &rpcError{Code: -32700, Message: "读取请求体失败"})
		return
	}
	if len(body) > maxMCPBodyBytes {
		writeRPC(c, http.StatusRequestEntityTooLarge, nil, nil, &rpcError{Code: -32600, Message: "请求体超过大小限制"})
		return
	}
	var req rpcRequest
	if json.Unmarshal(body, &req) != nil {
		writeRPC(c, http.StatusBadRequest, nil, nil, &rpcError{Code: -32700, Message: "JSON-RPC 解析失败"})
		return
	}
	if (len(req.ID) == 0 || string(req.ID) == "null") && strings.HasPrefix(req.Method, "notifications/") {
		c.Status(http.StatusAccepted)
		return
	}

	ctx := c.Request.Context()
	switch req.Method {
	case "initialize":
		writeRPC(c, http.StatusOK, req.ID, map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": serverName, "version": serverVersion},
		}, nil)
	case "ping":
		writeRPC(c, http.StatusOK, req.ID, map[string]any{}, nil)
	case "tools/list":
		tools, err := s.listAuthorizedTools(ctx)
		if err != nil {
			writeRPC(c, http.StatusOK, req.ID, nil, &rpcError{Code: -32603, Message: err.Error()})
			return
		}
		writeRPC(c, http.StatusOK, req.ID, map[string]any{"tools": tools}, nil)
	case "tools/call":
		var params callToolParams
		if json.Unmarshal(req.Params, &params) != nil || strings.TrimSpace(params.Name) == "" {
			writeRPC(c, http.StatusOK, req.ID, nil, &rpcError{Code: -32602, Message: "tools/call 参数非法"})
			return
		}
		writeRPC(c, http.StatusOK, req.ID, s.callTool(ctx, params.Name, params.Arguments), nil)
	default:
		writeRPC(c, http.StatusOK, req.ID, nil, &rpcError{Code: -32601, Message: fmt.Sprintf("不支持的方法: %s", req.Method)})
	}
}

func (s *Server) listAuthorizedTools(ctx context.Context) ([]ToolDescriptor, error) {
	var perms []string
	if s.auth != nil {
		identity, err := s.auth.Me(ctx)
		if err != nil {
			return nil, err
		}
		perms = identity.Permissions
	}
	out := make([]ToolDescriptor, 0, len(s.tools))
	for _, t := range s.tools {
		allowed := s.auth == nil
		if !allowed && len(t.anyPermissions) > 0 {
			for _, p := range t.anyPermissions {
				if slices.Contains(perms, p) {
					allowed = true
					break
				}
			}
		} else if !allowed {
			allowed = t.permission == "" || slices.Contains(perms, t.permission)
		}
		if allowed {
			out = append(out, t.descriptor)
		}
	}
	return out, nil
}

func (s *Server) callTool(ctx context.Context, name string, rawArgs json.RawMessage) callToolResult {
	toolName := strings.TrimSpace(name)
	if aiCtx, ok := model.AIContextFromContext(ctx); ok && aiCtx.Source == model.ExecutionSourceAI && aiCtx.Tool != "" && aiCtx.Tool != toolName {
		return errorToolResult(fmt.Sprintf("AI 签名绑定的工具 (%s) 与请求工具 (%s) 不一致", aiCtx.Tool, toolName))
	}
	def, ok := s.toolMap[toolName]
	if !ok {
		return errorToolResult(fmt.Sprintf("未知的 MCP 工具: %s", name))
	}
	if s.auth != nil {
		if len(def.anyPermissions) > 0 {
			var authErr error
			authorized := false
			for _, p := range def.anyPermissions {
				if err := s.auth.Authorize(ctx, p); err == nil {
					authorized = true
					break
				} else {
					authErr = err
				}
			}
			if !authorized {
				return errorToolResult(formatServiceError(authErr))
			}
		} else if def.permission != "" {
			if err := s.auth.Authorize(ctx, def.permission); err != nil {
				return errorToolResult(formatServiceError(err))
			}
		}
	}
	if s.clusters == nil {
		return errorToolResult("集群服务尚未初始化")
	}
	if len(rawArgs) == 0 {
		rawArgs = json.RawMessage(`{}`)
	}
	data, err := def.handler(ctx, rawArgs)
	if err != nil {
		return errorToolResult(formatServiceError(err))
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return errorToolResult("序列化工具响应失败: " + err.Error())
	}
	return callToolResult{Content: []toolContent{{Type: "text", Text: string(encoded)}}}
}

func errorToolResult(msg string) callToolResult {
	return callToolResult{Content: []toolContent{{Type: "text", Text: msg}}, IsError: true}
}

func formatServiceError(err error) string {
	var appErr *response.AppError
	if errors.As(err, &appErr) {
		if appErr.Code != "" {
			return fmt.Sprintf("[%s] %s", appErr.Code, appErr.Message)
		}
		return appErr.Message
	}
	return err.Error()
}
