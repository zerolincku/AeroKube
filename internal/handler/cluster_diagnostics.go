package handler

import (
	"context"
	"net/http"
	"strings"

	"aero-kube/internal/model"

	"github.com/gin-gonic/gin"
)

// ClusterDiagnosticsHandlerService 定义集群诊断、跨命名空间事件、节点排空预检/YAML/SSH指纹重置及命名空间扩展治理接口。
type ClusterDiagnosticsHandlerService interface {
	GetClusterDiagnostics(ctx context.Context, clusterID string) (model.ClusterDiagnostics, error)
	ListClusterEvents(ctx context.Context, clusterID string, query model.ClusterEventQuery) (model.ClusterEventList, error)
	ListNodeEvents(ctx context.Context, clusterID, nodeName string, query model.EventQuery) (model.ClusterEventList, error)
	ApplyNodeYAML(ctx context.Context, clusterID, nodeName string, input model.ResourceYAMLInput) (model.ClusterNodeDetail, error)
	PreviewNodeDrain(ctx context.Context, clusterID, nodeName string) (model.NodeDrainPreview, error)
	ResetNodeSSHHostKey(ctx context.Context, clusterID, nodeName string) (model.NodeSSHProfile, error)
	GetNamespaceSummary(ctx context.Context, clusterID, name string) (model.NamespaceResourceSummary, error)
	ApplyNamespaceYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.ClusterNamespaceDetail, error)
	UpdateNamespacePSA(ctx context.Context, clusterID, name string, input model.NamespacePSAInput) (model.ClusterNamespaceDetail, error)
}

func isDryRunQuery(ctx *gin.Context) bool {
	q := strings.TrimSpace(ctx.Query("dry_run"))
	return strings.EqualFold(q, "true") || q == "1"
}

// RegisterDiagnosticsRoutes 在 /clusters 路由组下注册集群诊断、事件中心、节点高级运维与命名空间扩展路由。
func RegisterDiagnosticsRoutes(clusters *gin.RouterGroup, perm func(string) gin.HandlerFunc, svc ClusterDiagnosticsHandlerService) {
	if clusters == nil || svc == nil {
		return
	}
	if perm == nil {
		perm = func(string) gin.HandlerFunc { return func(c *gin.Context) { c.Next() } }
	}

	clusters.GET("/:clusterId/diagnostics", perm("clusters.read"), clusterGetHandler(svc.GetClusterDiagnostics))
	clusters.GET("/:clusterId/events", perm("clusters.read"), clusterQueryHandler("事件查询参数非法", svc.ListClusterEvents))

	clusters.GET("/:clusterId/nodes/:nodeName/events", perm("clusters.read"), func(ctx *gin.Context) {
		var q model.EventQuery
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 253, "节点名称不能为空"); ok && bindQuery(ctx, &q, "事件查询参数非法") {
			res, err := svc.ListNodeEvents(ctx.Request.Context(), cid, node, q)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.PUT("/:clusterId/nodes/:nodeName/yaml", perm("clusters.write"), func(ctx *gin.Context) {
		var in model.ResourceYAMLInput
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 253, "节点名称不能为空"); ok && bindClusterJSON(ctx, &in, 512<<10) {
			if isDryRunQuery(ctx) {
				in.DryRun = true
			}
			res, err := svc.ApplyNodeYAML(ctx.Request.Context(), cid, node, in)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.GET("/:clusterId/nodes/:nodeName/drain-preview", perm("clusters.read"), func(ctx *gin.Context) {
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 253, "节点名称不能为空"); ok {
			res, err := svc.PreviewNodeDrain(ctx.Request.Context(), cid, node)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.POST("/:clusterId/nodes/:nodeName/ssh/reset-host-key", perm("nodes.ssh"), func(ctx *gin.Context) {
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 253, "节点名称不能为空"); ok {
			res, err := svc.ResetNodeSSHHostKey(ctx.Request.Context(), cid, node)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})

	clusters.GET("/:clusterId/namespaces/:name/summary", perm("namespaces.read"), func(ctx *gin.Context) {
		if cid, ns, ok := parseClusterAndNamespace(ctx); ok {
			res, err := svc.GetNamespaceSummary(ctx.Request.Context(), cid, ns)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.PUT("/:clusterId/namespaces/:name/yaml", perm("namespaces.write"), func(ctx *gin.Context) {
		var in model.ResourceYAMLInput
		if cid, ns, ok := parseClusterAndNamespace(ctx); ok && bindClusterJSON(ctx, &in, 512<<10) {
			if isDryRunQuery(ctx) {
				in.DryRun = true
			}
			res, err := svc.ApplyNamespaceYAML(ctx.Request.Context(), cid, ns, in)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.PUT("/:clusterId/namespaces/:name/psa", perm("namespaces.write"), func(ctx *gin.Context) {
		var in model.NamespacePSAInput
		if cid, ns, ok := parseClusterAndNamespace(ctx); ok && bindClusterJSON(ctx, &in, 32<<10) {
			res, err := svc.UpdateNamespacePSA(ctx.Request.Context(), cid, ns, in)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
}
