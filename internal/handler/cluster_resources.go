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

type wsSSHAuthFrame struct {
	Type           string `json:"type"`
	Host           string `json:"host"`
	Port           int    `json:"port"`
	Username       string `json:"username"`
	AuthType       string `json:"auth_type"`
	Password       string `json:"password"`
	PrivateKey     string `json:"private_key"`
	Passphrase     string `json:"passphrase"`
	Remember       bool   `json:"remember"`
	UseSavedSecret bool   `json:"use_saved_secret"`
	Cols           uint16 `json:"cols"`
	Rows           uint16 `json:"rows"`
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
	_ = w.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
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

	clusters.DELETE("/:clusterId/namespaces/:name/workloads/:kind/:resourceName", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		kind := strings.TrimSpace(ctx.Param("kind"))
		if err := h.service.DeleteWorkload(ctx.Request.Context(), clusterID, ns, kind, resName); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
	})

	// 集群级统一多文档 YAML 创建/应用（支持 Dry-Run 预检）
	clusters.POST("/:clusterId/apply-yaml", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		var input model.ApplyYAMLInput
		if !bindClusterJSON(ctx, &input, 1<<20) {
			return
		}
		res, err := h.service.ApplyClusterYAML(ctx.Request.Context(), clusterID, input)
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

	// 节点 SSH 记忆配置查询与清除（仅返回非敏感元信息，绝不回显密码或私钥）
	clusters.GET("/:clusterId/nodes/:nodeName/ssh/profile", perm("clusters.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		nodeName := strings.TrimSpace(ctx.Param("nodeName"))
		if nodeName == "" {
			response.Error(ctx, response.BadRequest("节点名称不能为空", nil))
			return
		}
		res, err := h.service.GetNodeSSHProfile(ctx.Request.Context(), clusterID, nodeName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.DELETE("/:clusterId/nodes/:nodeName/ssh/profile", perm("clusters.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		nodeName := strings.TrimSpace(ctx.Param("nodeName"))
		if nodeName == "" {
			response.Error(ctx, response.BadRequest("节点名称不能为空", nil))
			return
		}
		if err := h.service.DeleteNodeSSHProfile(ctx.Request.Context(), clusterID, nodeName); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
	})

	// 节点直连 WebSSH 终端（支持自定义主机 IP 与加密凭证记忆，凭证通过首帧传递不走 URL）
	clusters.GET("/:clusterId/nodes/:nodeName/ssh", perm("clusters.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		nodeName := strings.TrimSpace(ctx.Param("nodeName"))
		if nodeName == "" {
			response.Error(ctx, response.BadRequest("节点名称不能为空", nil))
			return
		}

		conn, err := podExecUpgrader.Upgrade(ctx.Writer, ctx.Request, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		conn.SetReadLimit(256 << 10)

		var writeMu sync.Mutex
		sendFrame := func(kind, data string) {
			writeMu.Lock()
			defer writeMu.Unlock()
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			_ = conn.WriteJSON(wsExecOutbound{Type: kind, Data: data})
		}

		// 首帧握手容错循环：在 15s 超时内忽略先于 auth 到达的 resize 等控制帧，直到收到 auth 帧
		_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
		var (
			authFrame   wsSSHAuthFrame
			pendingCols uint16
			pendingRows uint16
		)
		for {
			_, raw, readErr := conn.ReadMessage()
			if readErr != nil {
				sendFrame("error", "等待 SSH 认证参数超时或连接已断开")
				return
			}
			var probe wsSSHAuthFrame
			if err := json.Unmarshal(raw, &probe); err != nil {
				sendFrame("error", "无效的 SSH 认证握手消息")
				return
			}
			if probe.Type == "resize" {
				if probe.Cols > 0 && probe.Rows > 0 {
					pendingCols = probe.Cols
					pendingRows = probe.Rows
				}
				continue
			}
			if probe.Type != "auth" {
				sendFrame("error", "无效的 SSH 认证握手消息")
				return
			}
			authFrame = probe
			if authFrame.Cols == 0 && pendingCols > 0 {
				authFrame.Cols = pendingCols
			}
			if authFrame.Rows == 0 && pendingRows > 0 {
				authFrame.Rows = pendingRows
			}
			break
		}

		sshCtx, cancel := context.WithCancel(ctx.Request.Context())
		defer cancel()
		conn.SetReadLimit(64 << 10)

		stdinReader, stdinWriter := io.Pipe()
		defer func() { _ = stdinReader.Close() }()
		resizeCh := make(chan model.TerminalSize, 8)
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
				case <-sshCtx.Done():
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
				_, raw, err := conn.ReadMessage()
				if err != nil {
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

		sshErr := h.service.SSHNode(sshCtx, clusterID, nodeName, model.NodeSSHInput{
			Host:           authFrame.Host,
			Port:           authFrame.Port,
			Username:       authFrame.Username,
			AuthType:       authFrame.AuthType,
			Password:       authFrame.Password,
			PrivateKey:     authFrame.PrivateKey,
			Passphrase:     authFrame.Passphrase,
			Remember:       authFrame.Remember,
			UseSavedSecret: authFrame.UseSavedSecret,
			Cols:           authFrame.Cols,
			Rows:           authFrame.Rows,
		}, stdinReader, outWriter, outWriter, resizeCh)

		if sshErr != nil && sshCtx.Err() == nil {
			sendFrame("error", sshErr.Error())
		} else {
			sendFrame("exit", "session closed")
		}
	})

	clusters.GET("/:clusterId/namespaces/:name/pods/:podName/logs/stream", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, podName, ok := parseClusterNsResource(ctx, "podName")
		if !ok {
			return
		}
		var query model.PodLogsQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("日志流查询参数非法", nil))
			return
		}
		conn, err := podExecUpgrader.Upgrade(ctx.Writer, ctx.Request, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		conn.SetReadLimit(4 << 10)

		streamCtx, cancel := context.WithCancel(ctx.Request.Context())
		defer cancel()

		var writeMu sync.Mutex
		sendFrame := func(kind, data string) error {
			writeMu.Lock()
			defer writeMu.Unlock()
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			return conn.WriteJSON(wsExecOutbound{Type: kind, Data: data})
		}

		_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
		conn.SetPongHandler(func(string) error {
			return conn.SetReadDeadline(time.Now().Add(wsPongWait))
		})

		pingTicker := time.NewTicker(wsPingInterval)
		defer pingTicker.Stop()
		go func() {
			for {
				select {
				case <-streamCtx.Done():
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
			defer cancel()
			for {
				if _, _, readErr := conn.ReadMessage(); readErr != nil {
					return
				}
			}
		}()

		streamErr := h.service.StreamPodLogs(streamCtx, clusterID, ns, podName, query, func(line string) error {
			return sendFrame("log", line)
		})
		if streamErr != nil && streamCtx.Err() == nil {
			_ = sendFrame("error", streamErr.Error())
		} else {
			_ = sendFrame("end", "stream closed")
		}
	})

	clusters.GET("/:clusterId/namespaces/:name/pods/:podName/exec", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, podName, ok := parseClusterNsResource(ctx, "podName")
		if !ok {
			return
		}
		container := strings.TrimSpace(ctx.Query("container"))
		shell := strings.TrimSpace(ctx.Query("shell"))
		conn, err := podExecUpgrader.Upgrade(ctx.Writer, ctx.Request, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		conn.SetReadLimit(64 << 10)

		execCtx, cancel := context.WithCancel(ctx.Request.Context())
		defer cancel()

		stdinReader, stdinWriter := io.Pipe()
		defer func() { _ = stdinReader.Close() }()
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

		execErr := h.service.ExecPod(execCtx, clusterID, ns, podName, container, shell, stdinReader, outWriter, outWriter, resizeCh)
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

	clusters.PUT("/:clusterId/namespaces/:name/services/:resourceName/yaml", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		var input model.ResourceYAMLInput
		if !bindClusterJSON(ctx, &input, 512<<10) {
			return
		}
		res, err := h.service.ApplyServiceYAML(ctx.Request.Context(), clusterID, ns, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.DELETE("/:clusterId/namespaces/:name/services/:resourceName", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		if err := h.service.DeleteService(ctx.Request.Context(), clusterID, ns, resName); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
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

	clusters.PUT("/:clusterId/namespaces/:name/configmaps/:resourceName/yaml", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		var input model.ResourceYAMLInput
		if !bindClusterJSON(ctx, &input, 512<<10) {
			return
		}
		res, err := h.service.ApplyConfigMapYAML(ctx.Request.Context(), clusterID, ns, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.PUT("/:clusterId/namespaces/:name/configmaps/:resourceName/data", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		var input model.ResourceDataInput
		if !bindClusterJSON(ctx, &input, 512<<10) {
			return
		}
		res, err := h.service.UpdateConfigMapData(ctx.Request.Context(), clusterID, ns, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.DELETE("/:clusterId/namespaces/:name/configmaps/:resourceName", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		if err := h.service.DeleteConfigMap(ctx.Request.Context(), clusterID, ns, resName); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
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

	clusters.PUT("/:clusterId/namespaces/:name/secrets/:resourceName/yaml", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		var input model.ResourceYAMLInput
		if !bindClusterJSON(ctx, &input, 512<<10) {
			return
		}
		res, err := h.service.ApplySecretYAML(ctx.Request.Context(), clusterID, ns, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.PUT("/:clusterId/namespaces/:name/secrets/:resourceName/data", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		var input model.ResourceDataInput
		if !bindClusterJSON(ctx, &input, 512<<10) {
			return
		}
		res, err := h.service.UpdateSecretData(ctx.Request.Context(), clusterID, ns, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.DELETE("/:clusterId/namespaces/:name/secrets/:resourceName", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		if err := h.service.DeleteSecret(ctx.Request.Context(), clusterID, ns, resName); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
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

	clusters.PUT("/:clusterId/namespaces/:name/ingresses/:resourceName/yaml", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		var input model.ResourceYAMLInput
		if !bindClusterJSON(ctx, &input, 512<<10) {
			return
		}
		res, err := h.service.ApplyIngressYAML(ctx.Request.Context(), clusterID, ns, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.DELETE("/:clusterId/namespaces/:name/ingresses/:resourceName", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		if err := h.service.DeleteIngress(ctx.Request.Context(), clusterID, ns, resName); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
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

	clusters.PUT("/:clusterId/namespaces/:name/pvcs/:resourceName/yaml", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		var input model.ResourceYAMLInput
		if !bindClusterJSON(ctx, &input, 512<<10) {
			return
		}
		res, err := h.service.ApplyPVCYAML(ctx.Request.Context(), clusterID, ns, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.DELETE("/:clusterId/namespaces/:name/pvcs/:resourceName", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ns, resName, ok := parseClusterNsResource(ctx, "resourceName")
		if !ok {
			return
		}
		if err := h.service.DeletePVC(ctx.Request.Context(), clusterID, ns, resName); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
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

	clusters.PUT("/:clusterId/storageclasses/:resourceName/yaml", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		resName := strings.TrimSpace(ctx.Param("resourceName"))
		if resName == "" || len(resName) > 253 {
			response.Error(ctx, response.BadRequest("资源名称不合法", nil))
			return
		}
		var input model.ResourceYAMLInput
		if !bindClusterJSON(ctx, &input, 512<<10) {
			return
		}
		res, err := h.service.ApplyStorageClassYAML(ctx.Request.Context(), clusterID, resName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.DELETE("/:clusterId/storageclasses/:resourceName", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		resName := strings.TrimSpace(ctx.Param("resourceName"))
		if resName == "" || len(resName) > 253 {
			response.Error(ctx, response.BadRequest("资源名称不合法", nil))
			return
		}
		if err := h.service.DeleteStorageClass(ctx.Request.Context(), clusterID, resName); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
	})

	// 通用 CRD（CustomResourceDefinition）浏览器与 CR 实例 CRUD
	clusters.GET("/:clusterId/crds", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		var query model.CRDQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("CRD 查询参数非法", nil))
			return
		}
		res, err := h.service.ListCRDs(ctx.Request.Context(), clusterID, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/crds/:crdName/objects", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		crdName := strings.TrimSpace(ctx.Param("crdName"))
		if crdName == "" || len(crdName) > 253 {
			response.Error(ctx, response.BadRequest("CRD 名称不合法", nil))
			return
		}
		var query model.CustomObjectQuery
		if err := ctx.ShouldBindQuery(&query); err != nil {
			response.Error(ctx, response.BadRequest("CR 实例查询参数非法", nil))
			return
		}
		res, err := h.service.ListCustomObjects(ctx.Request.Context(), clusterID, crdName, query)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/crds/:crdName/objects/:objectName", perm("resources.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		crdName := strings.TrimSpace(ctx.Param("crdName"))
		objectName := strings.TrimSpace(ctx.Param("objectName"))
		if crdName == "" || len(crdName) > 253 || objectName == "" || len(objectName) > 253 {
			response.Error(ctx, response.BadRequest("资源名称不合法", nil))
			return
		}
		version := strings.TrimSpace(ctx.Query("version"))
		namespace := strings.TrimSpace(ctx.Query("namespace"))
		res, err := h.service.GetCustomObject(ctx.Request.Context(), clusterID, crdName, version, namespace, objectName)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.PUT("/:clusterId/crds/:crdName/objects/:objectName/yaml", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		crdName := strings.TrimSpace(ctx.Param("crdName"))
		objectName := strings.TrimSpace(ctx.Param("objectName"))
		if crdName == "" || len(crdName) > 253 || objectName == "" || len(objectName) > 253 {
			response.Error(ctx, response.BadRequest("资源名称不合法", nil))
			return
		}
		var input model.ResourceYAMLInput
		if !bindClusterJSON(ctx, &input, 1<<20) {
			return
		}
		version := strings.TrimSpace(ctx.Query("version"))
		namespace := strings.TrimSpace(ctx.Query("namespace"))
		res, err := h.service.ApplyCustomObjectYAML(ctx.Request.Context(), clusterID, crdName, version, namespace, objectName, input)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.DELETE("/:clusterId/crds/:crdName/objects/:objectName", perm("workloads.write"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		crdName := strings.TrimSpace(ctx.Param("crdName"))
		objectName := strings.TrimSpace(ctx.Param("objectName"))
		if crdName == "" || len(crdName) > 253 || objectName == "" || len(objectName) > 253 {
			response.Error(ctx, response.BadRequest("资源名称不合法", nil))
			return
		}
		version := strings.TrimSpace(ctx.Query("version"))
		namespace := strings.TrimSpace(ctx.Query("namespace"))
		if err := h.service.DeleteCustomObject(ctx.Request.Context(), clusterID, crdName, version, namespace, objectName); err != nil {
			response.Error(ctx, err)
			return
		}
		response.Success(ctx, gin.H{"deleted": true})
	})

	// 实时资源监控指标（Metrics Server: metrics.k8s.io/v1beta1，未安装时优雅降级）
	clusters.GET("/:clusterId/metrics/nodes", perm("clusters.read"), func(ctx *gin.Context) {
		clusterID, ok := parseClusterUUID(ctx)
		if !ok {
			return
		}
		res, err := h.service.GetNodeMetrics(ctx.Request.Context(), clusterID)
		writeResult(ctx, http.StatusOK, res, err)
	})

	clusters.GET("/:clusterId/namespaces/:name/metrics/pods", perm("workloads.read"), func(ctx *gin.Context) {
		clusterID, ns, ok := parseClusterAndNamespace(ctx)
		if !ok {
			return
		}
		res, err := h.service.GetPodMetrics(ctx.Request.Context(), clusterID, ns)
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
