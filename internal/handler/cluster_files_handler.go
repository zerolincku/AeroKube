package handler

import (
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"

	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

const maxRemoteFileUploadBytes int64 = 100 << 20 // 100 MiB

type lazyDownloadWriter struct {
	ctx        *gin.Context
	fileName   string
	headerSent bool
}

func (w *lazyDownloadWriter) Write(p []byte) (int, error) {
	if !w.headerSent {
		safeName := strings.ReplaceAll(strings.TrimSpace(w.fileName), `"`, "_")
		if safeName == "" || safeName == "/" || safeName == "." {
			safeName = "download"
		}
		w.ctx.Header("Content-Type", "application/octet-stream")
		w.ctx.Header(
			"Content-Disposition",
			fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, safeName, url.PathEscape(safeName)),
		)
		w.ctx.Status(http.StatusOK)
		w.headerSent = true
	}
	return w.ctx.Writer.Write(p)
}

func (h *ClusterHandler) registerFileTransferRoutes(clusters *gin.RouterGroup, perm PermissionGuard) {
	// Node WebSSH 文件列表 / 上传 / 下载
	clusters.GET("/:clusterId/nodes/:nodeName/ssh/files", perm("clusters.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		nodeName := strings.TrimSpace(ctx.Param("nodeName"))
		if nodeName == "" || len(nodeName) > 253 {
			response.Error(ctx, response.BadRequest("节点名称不合法", nil))
			return
		}
		dirPath := strings.TrimSpace(ctx.DefaultQuery("path", "/"))
		res, err := h.service.ListNodeSSHFiles(ctx.Request.Context(), clusterID, nodeName, dirPath)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.POST("/:clusterId/nodes/:nodeName/ssh/files/upload", perm("clusters.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		nodeName := strings.TrimSpace(ctx.Param("nodeName"))
		if nodeName == "" || len(nodeName) > 253 {
			response.Error(ctx, response.BadRequest("节点名称不合法", nil))
			return
		}
		ctx.Request.Body = http.MaxBytesReader(ctx.Writer, ctx.Request.Body, maxRemoteFileUploadBytes+(4<<20))
		fh, err := ctx.FormFile("file")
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
		res, err := h.service.UploadNodeSSHFile(ctx.Request.Context(), clusterID, nodeName, destDir, fh.Filename, f, fh.Size)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/nodes/:nodeName/ssh/files/download", perm("clusters.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		nodeName := strings.TrimSpace(ctx.Param("nodeName"))
		if nodeName == "" || len(nodeName) > 253 {
			response.Error(ctx, response.BadRequest("节点名称不合法", nil))
			return
		}
		filePath := strings.TrimSpace(ctx.Query("path"))
		if filePath == "" {
			response.Error(ctx, response.BadRequest("path 参数不能为空", nil))
			return
		}
		w := &lazyDownloadWriter{ctx: ctx, fileName: path.Base(filePath)}
		if _, err := h.service.DownloadNodeSSHFile(ctx.Request.Context(), clusterID, nodeName, filePath, w); err != nil {
			if !w.headerSent {
				response.Error(ctx, err)
			}
			return
		}
		if !w.headerSent {
			// 空文件正常返回 0 字节附件
			_, _ = w.Write(nil)
		}
	})

	// Pod 容器终端文件列表 / 上传 / 下载
	clusters.GET("/:clusterId/namespaces/:name/pods/:podName/files", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		ns := strings.TrimSpace(ctx.Param("name"))
		podName := strings.TrimSpace(ctx.Param("podName"))
		if ns == "" || podName == "" {
			response.Error(ctx, response.BadRequest("命名空间与 Pod 名称不能为空", nil))
			return
		}
		container := strings.TrimSpace(ctx.Query("container"))
		dirPath := strings.TrimSpace(ctx.DefaultQuery("path", "/"))
		res, err := h.service.ListPodFiles(ctx.Request.Context(), clusterID, ns, podName, container, dirPath)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.POST("/:clusterId/namespaces/:name/pods/:podName/files/upload", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		ns := strings.TrimSpace(ctx.Param("name"))
		podName := strings.TrimSpace(ctx.Param("podName"))
		if ns == "" || podName == "" {
			response.Error(ctx, response.BadRequest("命名空间与 Pod 名称不能为空", nil))
			return
		}
		ctx.Request.Body = http.MaxBytesReader(ctx.Writer, ctx.Request.Body, maxRemoteFileUploadBytes+(4<<20))
		fh, err := ctx.FormFile("file")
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

		container := strings.TrimSpace(ctx.PostForm("container"))
		destDir := strings.TrimSpace(ctx.PostForm("path"))
		if destDir == "" {
			destDir = "/tmp"
		}
		res, err := h.service.UploadPodFile(ctx.Request.Context(), clusterID, ns, podName, container, destDir, fh.Filename, f, fh.Size)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/pods/:podName/files/download", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		ns := strings.TrimSpace(ctx.Param("name"))
		podName := strings.TrimSpace(ctx.Param("podName"))
		if ns == "" || podName == "" {
			response.Error(ctx, response.BadRequest("命名空间与 Pod 名称不能为空", nil))
			return
		}
		container := strings.TrimSpace(ctx.Query("container"))
		filePath := strings.TrimSpace(ctx.Query("path"))
		if filePath == "" {
			response.Error(ctx, response.BadRequest("path 参数不能为空", nil))
			return
		}
		w := &lazyDownloadWriter{ctx: ctx, fileName: path.Base(filePath)}
		if _, err := h.service.DownloadPodFile(ctx.Request.Context(), clusterID, ns, podName, container, filePath, w); err != nil {
			if !w.headerSent {
				response.Error(ctx, err)
			}
			return
		}
		if !w.headerSent {
			_, _ = w.Write(nil)
		}
	})
}
