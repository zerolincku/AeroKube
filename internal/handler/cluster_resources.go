package handler

import (
	"context"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

const maxRemoteFileUploadBytes int64 = 100 << 20 // 100 MiB

func (h *ClusterHandler) registerNamespaceResourceRoutes(clusters *gin.RouterGroup, perm PermissionGuard) {
	s := h.service
	wkBase := "/:clusterId/namespaces/:name/workloads/:kind"
	wkItem := wkBase + "/:resourceName"

	clusters.GET(wkBase, perm("workloads.read"), func(ctx *gin.Context) {
		var q model.ResourceListQuery
		if cid, ns, ok := parseClusterAndNamespace(ctx); ok && bindQuery(ctx, &q, "查询参数非法") {
			res, err := s.ListWorkloads(ctx.Request.Context(), cid, ns, strings.TrimSpace(ctx.Param("kind")), q)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.GET(wkItem, perm("workloads.read"), workloadActionHandler(http.StatusOK, s.GetWorkload))
	clusters.GET(wkItem+"/topology", perm("workloads.read"), workloadActionHandler(http.StatusOK, s.GetWorkloadTopology))
	clusters.PUT(wkItem+"/scale", perm("workloads.write"), workloadJSONHandler(16<<10, s.ScaleWorkload))
	clusters.POST(wkItem+"/restart", perm("workloads.write"), workloadActionHandler(http.StatusOK, s.RestartWorkload))
	clusters.POST(wkItem+"/trigger", perm("workloads.write"), workloadActionHandler(http.StatusCreated, s.TriggerCronJob))
	clusters.PUT(wkItem+"/suspend", perm("workloads.write"), workloadJSONHandler(16<<10, s.SetWorkloadSuspended))
	clusters.PUT(wkItem+"/yaml", perm("workloads.write"), func(ctx *gin.Context) {
		var in model.ResourceYAMLInput
		if cid, ns, name, ok := parseClusterNsResource(ctx, "resourceName"); ok && bindClusterJSON(ctx, &in, 512<<10) {
			applyDryRunQueryFlag(ctx, &in)
			res, err := s.ApplyWorkloadYAML(ctx.Request.Context(), cid, ns, strings.TrimSpace(ctx.Param("kind")), name, in)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.DELETE(wkItem, perm("workloads.write"), func(ctx *gin.Context) {
		if cid, ns, name, ok := parseClusterNsResource(ctx, "resourceName"); ok {
			writeDeleted(ctx, s.DeleteWorkload(ctx.Request.Context(), cid, ns, strings.TrimSpace(ctx.Param("kind")), name))
		}
	})
	clusters.GET(wkItem+"/revisions", perm("workloads.read"), func(ctx *gin.Context) {
		cid, ns, name, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		switch strings.ToLower(kind) {
		case "deployments", "deployment", "statefulsets", "statefulset", "daemonsets", "daemonset":
			items, err := s.ListWorkloadRevisions(ctx.Request.Context(), cid, ns, kind, name)
			writeResult(ctx, http.StatusOK, gin.H{"items": items}, err)
		default:
			response.Error(ctx, response.BadRequest("仅 Deployment、StatefulSet 与 DaemonSet 支持历史版本查询", nil))
		}
	})
	clusters.POST(wkItem+"/rollback", perm("workloads.write"), func(ctx *gin.Context) {
		cid, ns, name, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		switch strings.ToLower(kind) {
		case "deployments", "deployment", "statefulsets", "statefulset", "daemonsets", "daemonset":
			var in model.WorkloadRollbackInput
			if bindClusterJSON(ctx, &in, 16<<10) {
				res, err := s.RollbackWorkload(ctx.Request.Context(), cid, ns, kind, name, in)
				writeResult(ctx, http.StatusOK, res, err)
			}
		default:
			response.Error(ctx, response.BadRequest("仅 Deployment、StatefulSet 与 DaemonSet 支持版本回滚", nil))
		}
	})

	clusters.POST("/:clusterId/apply-yaml", clusterJSONHandler(1<<20, http.StatusOK, s.ApplyClusterYAML))

	podBase := "/:clusterId/namespaces/:name/pods"
	podItem := podBase + "/:podName"
	clusters.GET(podBase, perm("workloads.read"), nsQueryHandler("查询参数非法", s.ListPods))
	clusters.GET(podItem, perm("workloads.read"), nsResourceGetHandler("podName", s.GetPod))
	clusters.GET(podItem+"/topology", perm("workloads.read"), nsResourceGetHandler("podName", s.GetPodTopology))
	clusters.DELETE(podItem, perm("workloads.write"), func(ctx *gin.Context) {
		if cid, ns, pod, ok := parseClusterNsResource(ctx, "podName"); ok {
			if force := strings.TrimSpace(ctx.Query("force")); strings.EqualFold(force, "true") || force == "1" {
				writeDeleted(ctx, s.ForceDeletePod(ctx.Request.Context(), cid, ns, pod))
				return
			}
			writeDeleted(ctx, s.DeletePod(ctx.Request.Context(), cid, ns, pod))
		}
	})
	clusters.GET(podItem+"/logs", perm("workloads.read"), func(ctx *gin.Context) {
		var q model.PodLogsQuery
		if cid, ns, pod, ok := parseClusterNsResource(ctx, "podName"); ok && bindQuery(ctx, &q, "日志查询参数非法") {
			res, err := s.GetPodLogs(ctx.Request.Context(), cid, ns, pod, q)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	h.registerWebSocketRoutes(clusters, perm)
	clusters.GET("/:clusterId/namespaces/:name/events", perm("workloads.read"), nsQueryHandler("事件查询参数非法", s.ListEvents))

	regNSResourceCRUD(clusters, perm, "services", "resources.read", "resources.write", s.ListServices, s.GetService, s.ApplyServiceYAML, s.DeleteService)
	regNSResourceCRUD(clusters, perm, "configmaps", "resources.read", "resources.write", s.ListConfigMaps, s.GetConfigMap, s.ApplyConfigMapYAML, s.DeleteConfigMap)
	clusters.PUT("/:clusterId/namespaces/:name/configmaps/:resourceName/data", perm("resources.write"), nsResourceJSONHandler("resourceName", 512<<10, s.UpdateConfigMapData))

	regNSResourceCRUD(clusters, perm, "secrets", "resources.read", "resources.secrets.write", s.ListSecrets, s.GetSecretMasked, s.ApplySecretYAML, s.DeleteSecret)
	clusters.POST("/:clusterId/namespaces/:name/secrets/:resourceName/reveal", perm("resources.secrets.read"), nsResourceGetHandler("resourceName", s.RevealSecretValues))
	clusters.PUT("/:clusterId/namespaces/:name/secrets/:resourceName/data", perm("resources.secrets.write"), nsResourceJSONHandler("resourceName", 512<<10, s.UpdateSecretData))

	regNSResourceCRUD(clusters, perm, "ingresses", "resources.read", "resources.write", s.ListIngresses, s.GetIngress, s.ApplyIngressYAML, s.DeleteIngress)
	regNSResourceCRUD(clusters, perm, "pvcs", "resources.read", "resources.write", s.ListPVCs, s.GetPVC, s.ApplyPVCYAML, s.DeletePVC)

	clusters.GET("/:clusterId/gateway-api/status", perm("resources.read"), clusterGetHandler(s.GetGatewayAPIStatus))
	clusters.GET("/:clusterId/namespaces/:name/gateway-api/topology", perm("resources.read"), func(ctx *gin.Context) {
		if cid, ns, ok := parseClusterAndNamespace(ctx); ok {
			res, err := s.GetGatewayAPITopology(ctx.Request.Context(), cid, ns)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	regClusterResourceCRUD(clusters, perm, "gatewayclasses", "resources.read", "resources.write", s.ListGatewayClasses, s.GetGatewayClass, s.ApplyGatewayClassYAML, s.DeleteGatewayClass)
	regNSResourceCRUD(clusters, perm, "gateways", "resources.read", "resources.write", s.ListGateways, s.GetGateway, s.ApplyGatewayYAML, s.DeleteGateway)
	regNSResourceCRUD(clusters, perm, "httproutes", "resources.read", "resources.write", s.ListHTTPRoutes, s.GetHTTPRoute, s.ApplyHTTPRouteYAML, s.DeleteHTTPRoute)
	clusters.GET("/:clusterId/namespaces/:name/httproutes/:resourceName/topology", perm("resources.read"), nsResourceGetHandler("resourceName", s.GetHTTPRouteTopology))
	regClusterResourceCRUD(clusters, perm, "storageclasses", "resources.read", "resources.write", s.ListStorageClasses, s.GetStorageClass, s.ApplyStorageClassYAML, s.DeleteStorageClass)

	clusters.GET("/:clusterId/crds", perm("resources.read"), clusterQueryHandler("CRD 查询参数非法", s.ListCRDs))
	clusters.GET("/:clusterId/crds/:crdName/objects", perm("resources.read"), func(ctx *gin.Context) {
		var q model.CustomObjectQuery
		if cid, crd, ok := parseClusterAndParam(ctx, "crdName", 253, "CRD 名称不合法"); ok && bindQuery(ctx, &q, "CR 实例查询参数非法") {
			res, err := s.ListCustomObjects(ctx.Request.Context(), cid, crd, q)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	crItem := "/:clusterId/crds/:crdName/objects/:objectName"
	clusters.GET(crItem, perm("resources.read"), customObjHandler(s.GetCustomObject))
	clusters.GET(crItem+"/topology", perm("resources.read"), customObjHandler(s.GetCustomObjectTopology))
	clusters.PUT(crItem+"/yaml", perm("resources.write"), func(ctx *gin.Context) {
		var in model.ResourceYAMLInput
		if cid, crd, obj, ver, ns, ok := parseCustomObjParams(ctx); ok && bindClusterJSON(ctx, &in, 1<<20) {
			applyDryRunQueryFlag(ctx, &in)
			res, err := s.ApplyCustomObjectYAML(ctx.Request.Context(), cid, crd, ver, ns, obj, in)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.DELETE(crItem, perm("resources.write"), func(ctx *gin.Context) {
		if cid, crd, obj, ver, ns, ok := parseCustomObjParams(ctx); ok {
			writeDeleted(ctx, s.DeleteCustomObject(ctx.Request.Context(), cid, crd, ver, ns, obj))
		}
	})

	clusters.GET("/:clusterId/metrics/nodes", perm("clusters.read"), clusterGetHandler(s.GetNodeMetrics))
	clusters.GET("/:clusterId/namespaces/:name/metrics/pods", perm("workloads.read"), func(ctx *gin.Context) {
		if cid, ns, ok := parseClusterAndNamespace(ctx); ok {
			res, err := s.GetPodMetrics(ctx.Request.Context(), cid, ns)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
}

func regNSResourceCRUD[L, D any](
	g *gin.RouterGroup, perm PermissionGuard, plural, readPerm, writePerm string,
	listFn func(context.Context, string, string, model.ResourceListQuery) (L, error),
	getFn func(context.Context, string, string, string) (D, error),
	applyFn func(context.Context, string, string, string, model.ResourceYAMLInput) (D, error),
	delFn func(context.Context, string, string, string) error,
) {
	base := "/:clusterId/namespaces/:name/" + plural
	item := base + "/:resourceName"
	g.GET(base, perm(readPerm), nsQueryHandler("查询参数非法", listFn))
	g.GET(item, perm(readPerm), nsResourceGetHandler("resourceName", getFn))
	g.PUT(item+"/yaml", perm(writePerm), func(ctx *gin.Context) {
		var in model.ResourceYAMLInput
		if cid, ns, name, ok := parseClusterNsResource(ctx, "resourceName"); ok && bindClusterJSON(ctx, &in, 512<<10) {
			applyDryRunQueryFlag(ctx, &in)
			res, err := applyFn(ctx.Request.Context(), cid, ns, name, in)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	g.DELETE(item, perm(writePerm), nsResourceDeleteHandler("resourceName", delFn))
}

func regClusterResourceCRUD[L, D any](
	g *gin.RouterGroup, perm PermissionGuard, plural, readPerm, writePerm string,
	listFn func(context.Context, string, model.ResourceListQuery) (L, error),
	getFn func(context.Context, string, string) (D, error),
	applyFn func(context.Context, string, string, model.ResourceYAMLInput) (D, error),
	delFn func(context.Context, string, string) error,
) {
	base := "/:clusterId/" + plural
	item := base + "/:resourceName"
	g.GET(base, perm(readPerm), clusterQueryHandler("查询参数非法", listFn))
	g.GET(item, perm(readPerm), func(ctx *gin.Context) {
		if cid, name, ok := parseClusterAndParam(ctx, "resourceName", 253, "资源名称不合法"); ok {
			res, err := getFn(ctx.Request.Context(), cid, name)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	g.PUT(item+"/yaml", perm(writePerm), func(ctx *gin.Context) {
		var in model.ResourceYAMLInput
		if cid, name, ok := parseClusterAndParam(ctx, "resourceName", 253, "资源名称不合法"); ok && bindClusterJSON(ctx, &in, 512<<10) {
			applyDryRunQueryFlag(ctx, &in)
			res, err := applyFn(ctx.Request.Context(), cid, name, in)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	g.DELETE(item, perm(writePerm), func(ctx *gin.Context) {
		if cid, name, ok := parseClusterAndParam(ctx, "resourceName", 253, "资源名称不合法"); ok {
			writeDeleted(ctx, delFn(ctx.Request.Context(), cid, name))
		}
	})
}

func nsQueryHandler[Q, Out any](errMsg string, fn func(context.Context, string, string, Q) (Out, error)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var q Q
		if cid, ns, ok := parseClusterAndNamespace(ctx); ok && bindQuery(ctx, &q, errMsg) {
			res, err := fn(ctx.Request.Context(), cid, ns, q)
			writeResult(ctx, http.StatusOK, res, err)
		}
	}
}

func nsResourceGetHandler[Out any](param string, fn func(context.Context, string, string, string) (Out, error)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if cid, ns, name, ok := parseClusterNsResource(ctx, param); ok {
			res, err := fn(ctx.Request.Context(), cid, ns, name)
			writeResult(ctx, http.StatusOK, res, err)
		}
	}
}

func nsResourceJSONHandler[In, Out any](param string, maxBytes int64, fn func(context.Context, string, string, string, In) (Out, error)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var in In
		if cid, ns, name, ok := parseClusterNsResource(ctx, param); ok && bindClusterJSON(ctx, &in, maxBytes) {
			res, err := fn(ctx.Request.Context(), cid, ns, name, in)
			writeResult(ctx, http.StatusOK, res, err)
		}
	}
}

func nsResourceDeleteHandler(param string, fn func(context.Context, string, string, string) error) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if cid, ns, name, ok := parseClusterNsResource(ctx, param); ok {
			writeDeleted(ctx, fn(ctx.Request.Context(), cid, ns, name))
		}
	}
}

func workloadActionHandler[Out any](status int, fn func(context.Context, string, string, string, string) (Out, error)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if cid, ns, name, ok := parseClusterNsResource(ctx, "resourceName"); ok {
			res, err := fn(ctx.Request.Context(), cid, ns, strings.TrimSpace(ctx.Param("kind")), name)
			writeResult(ctx, status, res, err)
		}
	}
}

func workloadJSONHandler[In, Out any](maxBytes int64, fn func(context.Context, string, string, string, string, In) (Out, error)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var in In
		if cid, ns, name, ok := parseClusterNsResource(ctx, "resourceName"); ok && bindClusterJSON(ctx, &in, maxBytes) {
			res, err := fn(ctx.Request.Context(), cid, ns, strings.TrimSpace(ctx.Param("kind")), name, in)
			writeResult(ctx, http.StatusOK, res, err)
		}
	}
}

func customObjHandler[Out any](fn func(context.Context, string, string, string, string, string) (Out, error)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if cid, crd, obj, ver, ns, ok := parseCustomObjParams(ctx); ok {
			res, err := fn(ctx.Request.Context(), cid, crd, ver, ns, obj)
			writeResult(ctx, http.StatusOK, res, err)
		}
	}
}

func parseCustomObjParams(ctx *gin.Context) (clusterID, crdName, objName, version, namespace string, ok bool) {
	if clusterID, ok = parseClusterUUID(ctx); !ok {
		return
	}
	crdName, objName = strings.TrimSpace(ctx.Param("crdName")), strings.TrimSpace(ctx.Param("objectName"))
	if crdName == "" || len(crdName) > 253 || objName == "" || len(objName) > 253 {
		response.Error(ctx, response.BadRequest("资源名称不合法", nil))
		return "", "", "", "", "", false
	}
	return clusterID, crdName, objName, strings.TrimSpace(ctx.Query("version")), strings.TrimSpace(ctx.Query("namespace")), true
}

func parseClusterAndNamespace(ctx *gin.Context) (string, string, bool) {
	cid, ok := parseClusterUUID(ctx)
	if !ok {
		return "", "", false
	}
	ns, ok := parseNamespaceParam(ctx)
	return cid, ns, ok
}

func parseClusterNsResource(ctx *gin.Context, paramName string) (string, string, string, bool) {
	cid, ns, ok := parseClusterAndNamespace(ctx)
	if !ok {
		return "", "", "", false
	}
	resName := strings.TrimSpace(ctx.Param(paramName))
	if resName == "" || len(resName) > 253 {
		response.Error(ctx, response.BadRequest("资源名称不合法", nil))
		return "", "", "", false
	}
	return cid, ns, resName, true
}

// ---- Remote File Transfer ----

type lazyDownloadWriter struct {
	ctx        *gin.Context
	fileName   string
	headerSent bool
}

func sanitizeDownloadFilename(raw string) string {
	name := strings.TrimSpace(raw)
	if name != "" {
		name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	}
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		switch {
		case r < 0x20 || r == 0x7f:
		case r == '/' || r == '\\' || r == '"':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	safe := strings.TrimSpace(b.String())
	if safe == "" || safe == "." || safe == ".." {
		return "download"
	}
	return safe
}

func (w *lazyDownloadWriter) Write(p []byte) (int, error) {
	if !w.headerSent {
		disp := mime.FormatMediaType("attachment", map[string]string{"filename": sanitizeDownloadFilename(w.fileName)})
		if disp == "" {
			disp = `attachment; filename="download"`
		}
		w.ctx.Header("X-Content-Type-Options", "nosniff")
		w.ctx.Header("Content-Type", "application/octet-stream")
		w.ctx.Header("Content-Disposition", disp)
		w.ctx.Status(http.StatusOK)
		w.headerSent = true
	}
	return w.ctx.Writer.Write(p)
}

func (h *ClusterHandler) registerFileTransferRoutes(clusters *gin.RouterGroup, perm PermissionGuard) {
	s := h.service
	clusters.GET("/:clusterId/nodes/:nodeName/ssh/files", perm("nodes.ssh"), func(ctx *gin.Context) {
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 253, "节点名称不合法"); ok {
			res, err := s.ListNodeSSHFiles(ctx.Request.Context(), cid, node, strings.TrimSpace(ctx.DefaultQuery("path", "/")))
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.POST("/:clusterId/nodes/:nodeName/ssh/files/upload", perm("nodes.ssh"), func(ctx *gin.Context) {
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 253, "节点名称不合法"); ok {
			handleRemoteUpload(ctx, func(destDir, filename string, r io.Reader, size int64) (model.RemoteFileUploadResult, error) {
				return s.UploadNodeSSHFile(ctx.Request.Context(), cid, node, destDir, filename, r, size)
			})
		}
	})
	clusters.GET("/:clusterId/nodes/:nodeName/ssh/files/download", perm("nodes.ssh"), func(ctx *gin.Context) {
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 253, "节点名称不合法"); ok {
			handleRemoteDownload(ctx, func(filePath string, w io.Writer) (string, error) {
				return s.DownloadNodeSSHFile(ctx.Request.Context(), cid, node, filePath, w)
			})
		}
	})

	clusters.GET("/:clusterId/namespaces/:name/pods/:podName/files", perm("pods.exec"), func(ctx *gin.Context) {
		if cid, ns, pod, ok := parsePodFileParams(ctx); ok {
			res, err := s.ListPodFiles(ctx.Request.Context(), cid, ns, pod, strings.TrimSpace(ctx.Query("container")), strings.TrimSpace(ctx.DefaultQuery("path", "/")))
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.POST("/:clusterId/namespaces/:name/pods/:podName/files/upload", perm("pods.exec"), func(ctx *gin.Context) {
		if cid, ns, pod, ok := parsePodFileParams(ctx); ok {
			handleRemoteUpload(ctx, func(destDir, filename string, r io.Reader, size int64) (model.RemoteFileUploadResult, error) {
				return s.UploadPodFile(ctx.Request.Context(), cid, ns, pod, strings.TrimSpace(ctx.PostForm("container")), destDir, filename, r, size)
			})
		}
	})
	clusters.GET("/:clusterId/namespaces/:name/pods/:podName/files/download", perm("pods.exec"), func(ctx *gin.Context) {
		if cid, ns, pod, ok := parsePodFileParams(ctx); ok {
			handleRemoteDownload(ctx, func(filePath string, w io.Writer) (string, error) {
				return s.DownloadPodFile(ctx.Request.Context(), cid, ns, pod, strings.TrimSpace(ctx.Query("container")), filePath, w)
			})
		}
	})
}

func parsePodFileParams(ctx *gin.Context) (string, string, string, bool) {
	cid, ok := parseClusterUUID(ctx)
	if !ok {
		return "", "", "", false
	}
	ns, pod := strings.TrimSpace(ctx.Param("name")), strings.TrimSpace(ctx.Param("podName"))
	if ns == "" || pod == "" {
		response.Error(ctx, response.BadRequest("命名空间与 Pod 名称不能为空", nil))
		return "", "", "", false
	}
	return cid, ns, pod, true
}

func handleRemoteUpload(ctx *gin.Context, upload func(destDir, filename string, r io.Reader, size int64) (model.RemoteFileUploadResult, error)) {
	ctx.Request.Body = http.MaxBytesReader(ctx.Writer, ctx.Request.Body, maxRemoteFileUploadBytes+(4<<20))
	fh, err := ctx.FormFile("file")
	defer func() {
		if ctx.Request.MultipartForm != nil {
			_ = ctx.Request.MultipartForm.RemoveAll()
		}
	}()
	if err != nil {
		response.Error(ctx, response.BadRequest("请上传有效文件（单文件最大 100MB）", err))
		return
	}
	if fh.Size > maxRemoteFileUploadBytes {
		response.Error(ctx, response.BadRequest("单文件大小不能超过 100MB", nil))
		return
	}
	f, err := fh.Open()
	if err != nil {
		response.Error(ctx, response.BadRequest("读取上传文件失败", err))
		return
	}
	defer func() { _ = f.Close() }()
	destDir := strings.TrimSpace(ctx.PostForm("path"))
	if destDir == "" {
		destDir = "/tmp"
	}
	res, err := upload(destDir, fh.Filename, f, fh.Size)
	writeResult(ctx, http.StatusOK, res, err)
}

func handleRemoteDownload(ctx *gin.Context, download func(filePath string, w io.Writer) (string, error)) {
	filePath := strings.TrimSpace(ctx.Query("path"))
	if filePath == "" {
		response.Error(ctx, response.BadRequest("path 参数不能为空", nil))
		return
	}
	w := &lazyDownloadWriter{ctx: ctx, fileName: path.Base(filePath)}
	if _, err := download(filePath, w); err != nil {
		if !w.headerSent {
			response.Error(ctx, err)
		}
		return
	}
	if !w.headerSent {
		_, _ = w.Write(nil)
	}
}
