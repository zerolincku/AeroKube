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
	maxMCPBodyBytes = 4 << 20 // 4 MiB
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
	GetNodeMetrics(ctx context.Context, clusterID string) (model.NodeMetricsSnapshot, error)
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
	ScaleWorkload(ctx context.Context, clusterID, namespace, kind, name string, input model.WorkloadScaleInput) (model.WorkloadItem, error)
	RestartWorkload(ctx context.Context, clusterID, namespace, kind, name string) (model.WorkloadItem, error)
	SetWorkloadSuspended(ctx context.Context, clusterID, namespace, kind, name string, input model.WorkloadSuspendInput) (model.WorkloadItem, error)
	TriggerCronJob(ctx context.Context, clusterID, namespace, kind, name string) (model.WorkloadItem, error)
	RollbackDeployment(ctx context.Context, clusterID, namespace, name string, input model.WorkloadRollbackInput) (model.WorkloadItem, error)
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

	ListCRDs(ctx context.Context, clusterID string, query model.CRDQuery) (model.RBACPage[model.CRDItem], error)
	ListCustomObjects(ctx context.Context, clusterID, crdName string, query model.CustomObjectQuery) (model.RBACPage[model.CustomObjectItem], error)
	GetCustomObject(ctx context.Context, clusterID, crdName, version, namespace, objectName string) (model.CustomObjectDetail, error)
	GetCustomObjectTopology(ctx context.Context, clusterID, crdName, version, namespace, objectName string) (model.WorkloadTopology, error)
	DeleteCustomObject(ctx context.Context, clusterID, crdName, version, namespace, objectName string) error

	ApplyClusterYAML(ctx context.Context, clusterID string, input model.ApplyYAMLInput) (model.ApplyYAMLResult, error)
}

// ToolAnnotations 遵循 MCP 规范的工具风险提示注解。
type ToolAnnotations = model.MCPToolAnnotations

// ToolDescriptor 表示 MCP tools/list 返回的工具定义。
type ToolDescriptor = model.MCPToolDescriptor

type toolDefinition struct {
	descriptor ToolDescriptor
	permission string
	handler    func(ctx context.Context, rawArgs json.RawMessage) (any, error)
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
	s := &Server{
		auth:     auth,
		clusters: clusters,
		toolMap:  make(map[string]toolDefinition),
	}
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
	var sb strings.Builder
	for _, item := range res.Content {
		if item.Text != "" {
			if sb.Len() > 0 {
				sb.WriteByte('\n')
			}
			sb.WriteString(item.Text)
		}
	}
	return sb.String(), res.IsError, nil
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type callToolParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type callToolResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

func (s *Server) handleHTTP(c *gin.Context) {
	switch c.Request.Method {
	case http.MethodDelete:
		c.Status(http.StatusNoContent)
		return
	case http.MethodGet:
		// Streamable HTTP 规范允许无 SSE 会话时返回 405 Method Not Allowed。
		c.Status(http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxMCPBodyBytes+1))
	if err != nil {
		c.JSON(http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32700, Message: "读取请求体失败"},
		})
		return
	}
	if len(body) > maxMCPBodyBytes {
		c.JSON(http.StatusRequestEntityTooLarge, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32600, Message: "请求体超过大小限制"},
		})
		return
	}

	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil {
		c.JSON(http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32700, Message: "JSON-RPC 解析失败"},
		})
		return
	}
	if req.JSONRPC == "" {
		req.JSONRPC = "2.0"
	}

	// JSON-RPC Notification（无 id）按规范返回 202 Accepted。
	if len(req.ID) == 0 || string(req.ID) == "null" {
		if req.Method == "notifications/initialized" || strings.HasPrefix(req.Method, "notifications/") {
			c.Status(http.StatusAccepted)
			return
		}
	}

	ctx := c.Request.Context()
	switch req.Method {
	case "initialize":
		c.JSON(http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": protocolVersion,
				"capabilities": map[string]any{
					"tools": map[string]any{
						"listChanged": false,
					},
				},
				"serverInfo": map[string]any{
					"name":    serverName,
					"version": serverVersion,
				},
			},
		})
	case "ping":
		c.JSON(http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{},
		})
	case "tools/list":
		tools, err := s.listAuthorizedTools(ctx)
		if err != nil {
			c.JSON(http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32603, Message: err.Error()},
			})
			return
		}
		c.JSON(http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": tools},
		})
	case "tools/call":
		var params callToolParams
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
			c.JSON(http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "tools/call 参数非法"},
			})
			return
		}
		res := s.callTool(ctx, params.Name, params.Arguments)
		c.JSON(http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  res,
		})
	default:
		c.JSON(http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("不支持的方法: %s", req.Method)},
		})
	}
}

func (s *Server) listAuthorizedTools(ctx context.Context) ([]ToolDescriptor, error) {
	if s.auth == nil {
		out := make([]ToolDescriptor, 0, len(s.tools))
		for _, t := range s.tools {
			out = append(out, t.descriptor)
		}
		return out, nil
	}
	identity, err := s.auth.Me(ctx)
	if err != nil {
		return nil, err
	}
	allowed := make([]ToolDescriptor, 0, len(s.tools))
	for _, t := range s.tools {
		if t.permission == "" || slices.Contains(identity.Permissions, t.permission) {
			allowed = append(allowed, t.descriptor)
		}
	}
	return allowed, nil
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
	if s.auth != nil && def.permission != "" {
		if err := s.auth.Authorize(ctx, def.permission); err != nil {
			return errorToolResult(formatServiceError(err))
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
	return callToolResult{
		Content: []toolContent{{Type: "text", Text: string(encoded)}},
	}
}

func errorToolResult(msg string) callToolResult {
	return callToolResult{
		Content: []toolContent{{Type: "text", Text: msg}},
		IsError: true,
	}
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
