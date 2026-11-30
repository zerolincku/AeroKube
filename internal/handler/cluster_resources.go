package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

const (
	wsPingInterval = 30 * time.Second
	wsPongWait     = 90 * time.Second
)

var podExecUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin: func(r *http.Request) bool {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		if err != nil {
			return false
		}
		if strings.EqualFold(u.Host, r.Host) {
			return true
		}
		host := u.Hostname()
		return host == "localhost" || host == "127.0.0.1"
	},
}

type wsExecInbound struct {
	Type string `json:"type"`
	Data string `json:"data"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

type wsExecOutbound struct {
	Type string `json:"type"`
	Data string `json:"data"`
}

type wsOutputWriter struct {
	mu   *sync.Mutex
	conn *websocket.Conn
}

func (w *wsOutputWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.conn.WriteJSON(wsExecOutbound{Type: "output", Data: string(p)}); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (h *ClusterHandler) registerNamespaceResourceRoutes(clusters *gin.RouterGroup, perm PermissionGuard) {
	// 工作负载管理（Deployment / StatefulSet / DaemonSet）
	clusters.GET("/:clusterId/namespaces/:name/workloads/:kind", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		var query model.ResourceListQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListWorkloads(ctx.Request.Context(), clusterID, ns, kind, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/workloads/:kind/:resourceName", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		res, err := h.service.GetWorkload(ctx.Request.Context(), clusterID, ns, kind, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.PUT("/:clusterId/namespaces/:name/workloads/:kind/:resourceName/scale", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		var input model.WorkloadScaleInput
		if !bindClusterJSON(ctx, &input, 16<<10) {
			return
		}
		res, err := h.service.ScaleWorkload(ctx.Request.Context(), clusterID, ns, kind, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.POST("/:clusterId/namespaces/:name/workloads/:kind/:resourceName/restart", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		res, err := h.service.RestartWorkload(ctx.Request.Context(), clusterID, ns, kind, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.POST("/:clusterId/namespaces/:name/workloads/:kind/:resourceName/trigger", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		res, err := h.service.TriggerCronJob(ctx.Request.Context(), clusterID, ns, kind, resName)
		writeResult(ctx, http.StatusCreated, res, err)
	})

	clusters.PUT("/:clusterId/namespaces/:name/workloads/:kind/:resourceName/suspend", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		var input model.WorkloadSuspendInput
		if !bindClusterJSON(ctx, &input, 16<<10) {
			return
		}
		res, err := h.service.SetWorkloadSuspended(ctx.Request.Context(), clusterID, ns, kind, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/workloads/:kind/:resourceName/revisions", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		if strings.ToLower(strings.TrimSpace(ctx.Param("kind"))) != "deployments" {
			response.Error(ctx, response.BadRequest("仅 Deployment 支持历史版本查询", nil))
			return
		}
		items, err := h.service.ListDeploymentRevisions(ctx.Request.Context(), clusterID, ns, resName)
		writeResult(ctx, http.StatusOK, gin.H{"items": items}, err)
	})

	clusters.POST("/:clusterId/namespaces/:name/workloads/:kind/:resourceName/rollback", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		if strings.ToLower(strings.TrimSpace(ctx.Param("kind"))) != "deployments" {
			response.Error(ctx, response.BadRequest("仅 Deployment 支持版本回滚", nil))
			return
		}
		var input model.WorkloadRollbackInput
		if !bindClusterJSON(ctx, &input, 16<<10) {
			return
		}
		res, err := h.service.RollbackDeployment(ctx.Request.Context(), clusterID, ns, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.PUT("/:clusterId/namespaces/:name/workloads/:kind/:resourceName/yaml", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		var input model.ResourceYAMLInput
		if !bindClusterJSON(ctx, &input, 512<<10) {
			return
		}
		res, err := h.service.ApplyWorkloadYAML(ctx.Request.Context(), clusterID, ns, kind, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	// Pod 实例、容器日志与事件流
	clusters.GET("/:clusterId/namespaces/:name/pods", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		var query model.PodQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListPods(ctx.Request.Context(), clusterID, ns, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/pods/:podName", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, podName, ok := parseClusterNsResource(ctx, "podName")
		if !ok {
			return
		}
		res, err := h.service.GetPod(ctx.Request.Context(), clusterID, ns, podName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.DELETE("/:clusterId/namespaces/:name/pods/:podName", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, podName, ok := parseClusterNsResource(ctx, "podName")
		if !ok {
			return
		}
		if err := h.service.DeletePod(ctx.Request.Context(), clusterID, ns, podName); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
	})

	clusters.GET("/:clusterId/namespaces/:name/pods/:podName/logs", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, podName, ok := parseClusterNsResource(ctx, "podName")
		if !ok {
			return
		}
		var query model.PodLogsQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("日志查询参数非法", nil))
			return
		}
		res, err := h.service.GetPodLogs(ctx.Request.Context(), clusterID, ns, podName, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/pods/:podName/exec", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, podName, ok := parseClusterNsResource(ctx, "podName")
		if !ok {
			return
		}
		container := strings.TrimSpace(ctx.Query("container"))
		conn, err := podExecUpgrader.Upgrade(ctx.Writer, ctx.Request, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()

		execCtx, cancel := context.WithCancel(ctx.Request.Context())
		defer cancel()

		stdinReader, stdinWriter := io.Pipe()
		resizeCh := make(chan model.TerminalSize, 8)
		var writeMu sync.Mutex
		outWriter := &wsOutputWriter{mu: &writeMu, conn: conn}

		_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
		conn.SetPongHandler(func(string) error {
			return conn.SetReadDeadline(time.Now().Add(wsPongWait))
		})

		pingTicker := time.NewTicker(wsPingInterval)
		defer pingTicker.Stop()
		go func() {
			for {
				select {
				case <-execCtx.Done():
					return
				case <-pingTicker.C:
					writeMu.Lock()
					err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second))
					writeMu.Unlock()
					if err != nil {
						cancel()
						return
					}
				}
			}
		}()

		go func() {
			defer func() {
				_ = stdinWriter.Close()
				close(resizeCh)
				cancel()
			}()
			for {
				_, raw, readErr := conn.ReadMessage()
				if readErr != nil {
					return
				}
				var msg wsExecInbound
				if err := json.Unmarshal(raw, &msg); err != nil {
					_, _ = stdinWriter.Write(raw)
					continue
				}
				switch msg.Type {
				case "input":
					if msg.Data != "" {
						if _, err := stdinWriter.Write([]byte(msg.Data)); err != nil {
							return
						}
					}
				case "resize":
					if msg.Cols > 0 && msg.Rows > 0 {
						select {
						case resizeCh <- model.TerminalSize{Cols: msg.Cols, Rows: msg.Rows}:
						default:
						}
					}
				}
			}
		}()

		execErr := h.service.ExecPod(execCtx, clusterID, ns, podName, container, stdinReader, outWriter, outWriter, resizeCh)
		writeMu.Lock()
		if execErr != nil && execCtx.Err() == nil {
			_ = conn.WriteJSON(wsExecOutbound{Type: "error", Data: execErr.Error()})
		} else {
			_ = conn.WriteJSON(wsExecOutbound{Type: "exit", Data: "session closed"})
		}
		writeMu.Unlock()
	})

	clusters.GET("/:clusterId/namespaces/:name/events", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		var query model.EventQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("事件查询参数非法", nil))
			return
		}
		res, err := h.service.ListEvents(ctx.Request.Context(), clusterID, ns, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	// Service / ConfigMap / Secret（默认脱敏 + 按需揭示）
	clusters.GET("/:clusterId/namespaces/:name/services", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		var query model.ResourceListQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListServices(ctx.Request.Context(), clusterID, ns, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/services/:resourceName", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		res, err := h.service.GetService(ctx.Request.Context(), clusterID, ns, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/configmaps", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		var query model.ResourceListQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListConfigMaps(ctx.Request.Context(), clusterID, ns, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/configmaps/:resourceName", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		res, err := h.service.GetConfigMap(ctx.Request.Context(), clusterID, ns, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/secrets", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		var query model.ResourceListQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListSecrets(ctx.Request.Context(), clusterID, ns, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/secrets/:resourceName", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		res, err := h.service.GetSecretMasked(ctx.Request.Context(), clusterID, ns, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.POST("/:clusterId/namespaces/:name/secrets/:resourceName/reveal", perm("resources.secrets.read"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		res, err := h.service.RevealSecretValues(ctx.Request.Context(), clusterID, ns, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	// Ingress / PVC / StorageClass
	clusters.GET("/:clusterId/namespaces/:name/ingresses", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		var query model.ResourceListQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListIngresses(ctx.Request.Context(), clusterID, ns, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/ingresses/:resourceName", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		res, err := h.service.GetIngress(ctx.Request.Context(), clusterID, ns, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/pvcs", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		var query model.ResourceListQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListPVCs(ctx.Request.Context(), clusterID, ns, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/pvcs/:resourceName", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		res, err := h.service.GetPVC(ctx.Request.Context(), clusterID, ns, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/storageclasses", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		var query model.ResourceListQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("查询参数非法", nil))
			return
		}
		res, err := h.service.ListStorageClasses(ctx.Request.Context(), clusterID, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/storageclasses/:resourceName", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		resName := strings.TrimSpace(ctx.Param("resourceName"))
		if resName == "" || len(resName) > 253 {
			response.Error(ctx, response.BadRequest("资源名称不合法", nil))
			return
		}
		res, err := h.service.GetStorageClass(ctx.Request.Context(), clusterID, resName)
		writeResult(ctx, http.StatusOK, res, err)
	})
}

func parseClusterAndNamespace(ctx *gin.Context) (string, string, bool) {
	clusterID, ok := parseClusterUUID(ctx)
	if !ok {
		return "", "", false
	}
	ns, ok := parseNamespaceParam(ctx)
	if !ok {
		return "", "", false
	}
	return clusterID, ns, true
}

func parseClusterNsResource(ctx *gin.Context, paramName string) (string, string, string, bool) {
	clusterID, ns, ok := parseClusterAndNamespace(ctx)
	if !ok {
		return "", "", "", false
	}
	resName := strings.TrimSpace(ctx.Param(paramName))
	if resName == "" || len(resName) > 253 {
		response.Error(ctx, response.BadRequest("资源名称不合法", nil))
		return "", "", "", false
	}
	return clusterID, ns, resName, true
}
