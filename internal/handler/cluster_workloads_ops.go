package handler

import (
	"context"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// WorkloadOpsHandlerService 定义 R3.4 / R3.5 工作负载进阶运维、Pod 调试/端口转发及远程文件管理接口。
type WorkloadOpsHandlerService interface {
	ListWorkloadPods(ctx context.Context, clusterID, namespace, kind, name string, query model.PodQuery) (model.RBACPage[model.PodItem], error)
	ListWorkloadEvents(ctx context.Context, clusterID, namespace, kind, name string, query model.EventQuery) (model.RBACPage[model.K8sEventItem], error)
	ListCronJobJobs(ctx context.Context, clusterID, namespace, name string, query model.ResourceListQuery) (model.RBACPage[model.WorkloadItem], error)
	ListWorkloadRevisions(ctx context.Context, clusterID, namespace, kind, name string) ([]model.DeploymentRevisionItem, error)
	RollbackWorkload(ctx context.Context, clusterID, namespace, kind, name string, input model.WorkloadRollbackInput) (model.WorkloadItem, error)
	RerunJob(ctx context.Context, clusterID, namespace, name string) (model.WorkloadItem, error)
	CleanupJobs(ctx context.Context, clusterID, namespace string, input model.JobCleanupInput) (model.JobCleanupResult, error)
	QuickUpdateWorkload(ctx context.Context, clusterID, namespace, kind, name string, input model.QuickUpdateWorkloadInput) (model.WorkloadDetail, error)
	GetWorkloadLogs(ctx context.Context, clusterID, namespace, kind, name string, query model.WorkloadLogsQuery) (model.WorkloadLogsResult, error)

	EvictPod(ctx context.Context, clusterID, namespace, podName string) (model.PodEvictResult, error)
	ForceDeletePod(ctx context.Context, clusterID, namespace, podName string) error
	CreatePodEphemeralContainer(ctx context.Context, clusterID, namespace, podName string, input model.EphemeralContainerInput) (model.PodDetail, error)
	PortForwardPod(ctx context.Context, clusterID, namespace, podName string, port int, stream io.ReadWriteCloser) error
	ProbePodPortForwardHTTP(ctx context.Context, clusterID, namespace, podName string, input model.PortForwardHTTPInput) (model.PortForwardHTTPResponse, error)
	DownloadPodLogs(ctx context.Context, clusterID, namespace, podName string, query model.PodLogsQuery, writer io.Writer) (string, error)

	MkdirPodFile(ctx context.Context, clusterID, namespace, podName, container, dirPath string) (model.RemoteFileActionResult, error)
	DeletePodFile(ctx context.Context, clusterID, namespace, podName, container, targetPath string) error
	RenamePodFile(ctx context.Context, clusterID, namespace, podName, container, oldPath, newPath string) (model.RemoteFileActionResult, error)
	ReadPodFile(ctx context.Context, clusterID, namespace, podName, container, filePath string) (model.RemoteFileContent, error)
	WritePodFile(ctx context.Context, clusterID, namespace, podName, container, filePath, content string) (model.RemoteFileContent, error)
	ArchivePodDir(ctx context.Context, clusterID, namespace, podName, container, dirPath string, writer io.Writer) (string, error)

	MkdirNodeSSH(ctx context.Context, clusterID, nodeName, dirPath string) (model.RemoteFileActionResult, error)
	DeleteNodeSSHFile(ctx context.Context, clusterID, nodeName, targetPath string) error
	RenameNodeSSHFile(ctx context.Context, clusterID, nodeName, oldPath, newPath string) (model.RemoteFileActionResult, error)
	ReadNodeSSHFile(ctx context.Context, clusterID, nodeName, filePath string) (model.RemoteFileContent, error)
	WriteNodeSSHFile(ctx context.Context, clusterID, nodeName, filePath, content string) (model.RemoteFileContent, error)
	ArchiveNodeSSHDir(ctx context.Context, clusterID, nodeName, dirPath string, writer io.Writer) (string, error)
}

// RegisterWorkloadOpsRoutes 在 /api/v1/clusters 分组下注册 R3.4 / R3.5 工作负载、Pod 及文件进阶路由。
func RegisterWorkloadOpsRoutes(clusters *gin.RouterGroup, perm PermissionGuard, svc WorkloadOpsHandlerService) {
	if clusters == nil || svc == nil {
		return
	}

	wkItem := "/:clusterId/namespaces/:name/workloads/:kind/:resourceName"
	clusters.GET(wkItem+"/pods", perm("workloads.read"), func(ctx *gin.Context) {
		var q model.PodQuery
		if cid, ns, name, ok := parseClusterNsResource(ctx, "resourceName"); ok && bindQuery(ctx, &q, "查询参数非法") {
			res, err := svc.ListWorkloadPods(ctx.Request.Context(), cid, ns, strings.TrimSpace(ctx.Param("kind")), name, q)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.GET(wkItem+"/events", perm("workloads.read"), func(ctx *gin.Context) {
		var q model.EventQuery
		if cid, ns, name, ok := parseClusterNsResource(ctx, "resourceName"); ok && bindQuery(ctx, &q, "事件查询参数非法") {
			res, err := svc.ListWorkloadEvents(ctx.Request.Context(), cid, ns, strings.TrimSpace(ctx.Param("kind")), name, q)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.GET(wkItem+"/logs", perm("workloads.read"), func(ctx *gin.Context) {
		var q model.WorkloadLogsQuery
		if cid, ns, name, ok := parseClusterNsResource(ctx, "resourceName"); ok && bindQuery(ctx, &q, "日志查询参数非法") {
			res, err := svc.GetWorkloadLogs(ctx.Request.Context(), cid, ns, strings.TrimSpace(ctx.Param("kind")), name, q)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.GET(wkItem+"/jobs", perm("workloads.read"), func(ctx *gin.Context) {
		var q model.ResourceListQuery
		if cid, ns, name, ok := parseClusterNsResource(ctx, "resourceName"); ok && bindQuery(ctx, &q, "查询参数非法") {
			k := strings.ToLower(strings.TrimSpace(ctx.Param("kind")))
			if k != "cronjobs" && k != "cronjob" {
				response.Error(ctx, response.BadRequest("仅 CronJob 支持关联 Job 历史查询", nil))
				return
			}
			res, err := svc.ListCronJobJobs(ctx.Request.Context(), cid, ns, name, q)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.PATCH(wkItem+"/quick-update", perm("workloads.write"), workloadJSONHandler(128<<10, svc.QuickUpdateWorkload))
	clusters.POST(wkItem+"/rerun", perm("workloads.write"), func(ctx *gin.Context) {
		if cid, ns, name, ok := parseClusterNsResource(ctx, "resourceName"); ok {
			k := strings.ToLower(strings.TrimSpace(ctx.Param("kind")))
			if k != "jobs" && k != "job" {
				response.Error(ctx, response.BadRequest("仅 Job 支持重新运行", nil))
				return
			}
			res, err := svc.RerunJob(ctx.Request.Context(), cid, ns, name)
			writeResult(ctx, http.StatusCreated, res, err)
		}
	})

	clusters.POST("/:clusterId/namespaces/:name/jobs/cleanup", perm("workloads.write"), nsJSONHandler(32<<10, svc.CleanupJobs))

	podItem := "/:clusterId/namespaces/:name/pods/:podName"
	clusters.POST(podItem+"/evict", perm("workloads.write"), nsResourceGetHandler("podName", svc.EvictPod))
	clusters.POST(podItem+"/force-delete", perm("workloads.write"), nsResourceDeleteHandler("podName", svc.ForceDeletePod))
	clusters.POST(podItem+"/ephemeral-containers", perm("pods.exec"), nsResourceJSONHandler("podName", 64<<10, svc.CreatePodEphemeralContainer))
	clusters.POST(podItem+"/port-forward/http", perm("pods.exec"), nsResourceJSONHandler("podName", 512<<10, svc.ProbePodPortForwardHTTP))
	clusters.GET(podItem+"/port-forward", perm("pods.exec"), func(ctx *gin.Context) {
		cid, ns, pod, ok := parseClusterNsResource(ctx, "podName")
		if !ok {
			return
		}
		port, err := strconv.Atoi(strings.TrimSpace(ctx.Query("port")))
		if err != nil || port < 1 || port > 65535 {
			response.Error(ctx, response.BadRequest("port 参数必须在 1-65535 之间", nil))
			return
		}
		conn, err := podExecUpgrader.Upgrade(ctx.Writer, ctx.Request, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		pfCtx, cancel := context.WithCancel(ctx.Request.Context())
		defer cancel()
		var writeMu sync.Mutex
		defer startWSKeepalive(pfCtx, cancel, conn, &writeMu)()
		wsStream := newWSBinaryStream(conn, &writeMu)
		if pfErr := svc.PortForwardPod(pfCtx, cid, ns, pod, port, wsStream); pfErr != nil && pfCtx.Err() == nil {
			writeMu.Lock()
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseInternalServerErr, truncateWSCloseReason(pfErr.Error())), time.Now().Add(5*time.Second))
			writeMu.Unlock()
		}
	})
	clusters.GET(podItem+"/logs/download", perm("workloads.read"), func(ctx *gin.Context) {
		var q model.PodLogsQuery
		if cid, ns, pod, ok := parseClusterNsResource(ctx, "podName"); ok && bindQuery(ctx, &q, "日志下载参数非法") {
			w := &lazyTextDownloadWriter{ctx: ctx, defaultName: sanitizePodDownloadName(pod) + ".log", contentType: "text/plain; charset=utf-8"}
			filename, err := svc.DownloadPodLogs(ctx.Request.Context(), cid, ns, pod, q, w)
			if err != nil {
				if !w.headerSent {
					response.Error(ctx, err)
				}
				return
			}
			if !w.headerSent {
				if safeName := sanitizeDownloadFilename(filename); safeName != "" && safeName != "download" {
					w.fileName = safeName
				}
				_, _ = w.Write(nil)
			}
		}
	})

	// Pod container extended file operations
	podFiles := podItem + "/files"
	clusters.POST(podFiles+"/mkdir", perm("pods.exec"), func(ctx *gin.Context) {
		var in model.RemoteFileMkdirInput
		if cid, ns, pod, ok := parsePodFileParams(ctx); ok && bindClusterJSON(ctx, &in, 32<<10) {
			res, err := svc.MkdirPodFile(ctx.Request.Context(), cid, ns, pod, strings.TrimSpace(in.Container), in.Path)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.DELETE(podFiles, perm("pods.exec"), func(ctx *gin.Context) {
		if cid, ns, pod, ok := parsePodFileParams(ctx); ok {
			targetPath := strings.TrimSpace(ctx.Query("path"))
			if targetPath == "" {
				response.Error(ctx, response.BadRequest("path 参数不能为空", nil))
				return
			}
			writeDeleted(ctx, svc.DeletePodFile(ctx.Request.Context(), cid, ns, pod, strings.TrimSpace(ctx.Query("container")), targetPath))
		}
	})
	clusters.POST(podFiles+"/rename", perm("pods.exec"), func(ctx *gin.Context) {
		var in model.RemoteFileRenameInput
		if cid, ns, pod, ok := parsePodFileParams(ctx); ok && bindClusterJSON(ctx, &in, 32<<10) {
			res, err := svc.RenamePodFile(ctx.Request.Context(), cid, ns, pod, strings.TrimSpace(in.Container), in.OldPath, in.NewPath)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.GET(podFiles+"/read", perm("pods.exec"), func(ctx *gin.Context) {
		if cid, ns, pod, ok := parsePodFileParams(ctx); ok {
			filePath := strings.TrimSpace(ctx.Query("path"))
			if filePath == "" {
				response.Error(ctx, response.BadRequest("path 参数不能为空", nil))
				return
			}
			res, err := svc.ReadPodFile(ctx.Request.Context(), cid, ns, pod, strings.TrimSpace(ctx.Query("container")), filePath)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.PUT(podFiles+"/write", perm("pods.exec"), func(ctx *gin.Context) {
		var in model.RemoteFileContent
		if cid, ns, pod, ok := parsePodFileParams(ctx); ok && bindClusterJSON(ctx, &in, 2<<20) {
			res, err := svc.WritePodFile(ctx.Request.Context(), cid, ns, pod, strings.TrimSpace(in.Container), in.Path, in.Content)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.GET(podFiles+"/archive", perm("pods.exec"), func(ctx *gin.Context) {
		if cid, ns, pod, ok := parsePodFileParams(ctx); ok {
			handleArchiveDownload(ctx, func(dirPath string, w io.Writer) (string, error) {
				return svc.ArchivePodDir(ctx.Request.Context(), cid, ns, pod, strings.TrimSpace(ctx.Query("container")), dirPath, w)
			})
		}
	})

	// Node SSH extended file operations
	sshFiles := "/:clusterId/nodes/:nodeName/ssh/files"
	clusters.POST(sshFiles+"/mkdir", perm("nodes.ssh"), func(ctx *gin.Context) {
		var in model.RemoteFileMkdirInput
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 253, "节点名称不合法"); ok && bindClusterJSON(ctx, &in, 32<<10) {
			res, err := svc.MkdirNodeSSH(ctx.Request.Context(), cid, node, in.Path)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.DELETE(sshFiles, perm("nodes.ssh"), func(ctx *gin.Context) {
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 253, "节点名称不合法"); ok {
			targetPath := strings.TrimSpace(ctx.Query("path"))
			if targetPath == "" {
				response.Error(ctx, response.BadRequest("path 参数不能为空", nil))
				return
			}
			writeDeleted(ctx, svc.DeleteNodeSSHFile(ctx.Request.Context(), cid, node, targetPath))
		}
	})
	clusters.POST(sshFiles+"/rename", perm("nodes.ssh"), func(ctx *gin.Context) {
		var in model.RemoteFileRenameInput
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 253, "节点名称不合法"); ok && bindClusterJSON(ctx, &in, 32<<10) {
			res, err := svc.RenameNodeSSHFile(ctx.Request.Context(), cid, node, in.OldPath, in.NewPath)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.GET(sshFiles+"/read", perm("nodes.ssh"), func(ctx *gin.Context) {
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 253, "节点名称不合法"); ok {
			filePath := strings.TrimSpace(ctx.Query("path"))
			if filePath == "" {
				response.Error(ctx, response.BadRequest("path 参数不能为空", nil))
				return
			}
			res, err := svc.ReadNodeSSHFile(ctx.Request.Context(), cid, node, filePath)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.PUT(sshFiles+"/write", perm("nodes.ssh"), func(ctx *gin.Context) {
		var in model.RemoteFileContent
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 253, "节点名称不合法"); ok && bindClusterJSON(ctx, &in, 2<<20) {
			res, err := svc.WriteNodeSSHFile(ctx.Request.Context(), cid, node, in.Path, in.Content)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.GET(sshFiles+"/archive", perm("nodes.ssh"), func(ctx *gin.Context) {
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 253, "节点名称不合法"); ok {
			handleArchiveDownload(ctx, func(dirPath string, w io.Writer) (string, error) {
				return svc.ArchiveNodeSSHDir(ctx.Request.Context(), cid, node, dirPath, w)
			})
		}
	})
}

func handleArchiveDownload(ctx *gin.Context, archiveFn func(dirPath string, w io.Writer) (string, error)) {
	dirPath := strings.TrimSpace(ctx.Query("path"))
	if dirPath == "" {
		response.Error(ctx, response.BadRequest("path 参数不能为空", nil))
		return
	}
	base := path.Base(dirPath)
	if base == "/" || base == "." || base == "" {
		base = "root"
	}
	w := &lazyTextDownloadWriter{ctx: ctx, defaultName: base + ".tar.gz", contentType: "application/gzip"}
	if _, err := archiveFn(dirPath, w); err != nil {
		if !w.headerSent {
			response.Error(ctx, err)
		}
		return
	}
	if !w.headerSent {
		_, _ = w.Write(nil)
	}
}

type lazyTextDownloadWriter struct {
	ctx         *gin.Context
	defaultName string
	fileName    string
	contentType string
	headerSent  bool
}

func (w *lazyTextDownloadWriter) Write(p []byte) (int, error) {
	if !w.headerSent {
		name := w.fileName
		if name == "" {
			name = w.defaultName
		}
		disp := mime.FormatMediaType("attachment", map[string]string{"filename": sanitizeDownloadFilename(name)})
		if disp == "" {
			disp = `attachment; filename="download"`
		}
		ct := w.contentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		w.ctx.Header("X-Content-Type-Options", "nosniff")
		w.ctx.Header("Content-Type", ct)
		w.ctx.Header("Content-Disposition", disp)
		w.ctx.Status(http.StatusOK)
		w.headerSent = true
	}
	return w.ctx.Writer.Write(p)
}

type wsBinaryStream struct {
	conn      *websocket.Conn
	writeMu   *sync.Mutex
	closeOnce sync.Once
	reader    io.Reader
}

func newWSBinaryStream(conn *websocket.Conn, writeMu *sync.Mutex) *wsBinaryStream {
	return &wsBinaryStream{conn: conn, writeMu: writeMu}
}

func (s *wsBinaryStream) Read(p []byte) (int, error) {
	for {
		if s.reader == nil {
			_, r, err := s.conn.NextReader()
			if err != nil {
				return 0, io.EOF
			}
			s.reader = r
		}
		n, err := s.reader.Read(p)
		if err == io.EOF {
			s.reader = nil
			if n > 0 {
				return n, nil
			}
			continue
		}
		return n, err
	}
}

func (s *wsBinaryStream) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := s.conn.WriteMessage(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (s *wsBinaryStream) Close() error {
	var err error
	s.closeOnce.Do(func() {
		err = s.conn.Close()
	})
	return err
}

func sanitizePodDownloadName(pod string) string {
	cleaned := strings.TrimLeft(sanitizeDownloadFilename(pod), ".")
	if cleaned == "" || cleaned == "download" {
		return "pod"
	}
	return cleaned
}

func truncateWSCloseReason(msg string) string {
	const maxLen = 100
	if len(msg) <= maxLen {
		return msg
	}
	return msg[:maxLen]
}
