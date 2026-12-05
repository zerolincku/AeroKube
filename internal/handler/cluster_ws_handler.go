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
	"unicode/utf8"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

const (
	wsPingInterval = 30 * time.Second
	wsPongWait     = 90 * time.Second
)

func checkWebSocketOrigin(r *http.Request) bool {
	if r == nil {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	// Release 模式下严格禁止跨站 localhost/127.0.0.1 来源，仅开发/测试模式放行本地调试前端。
	if gin.Mode() == gin.ReleaseMode {
		return false
	}
	host := u.Hostname()
	return host == "localhost" || host == "127.0.0.1"
}

var podExecUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     checkWebSocketOrigin,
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
	mu      *sync.Mutex
	conn    *websocket.Conn
	pending []byte
	send    func(wsExecOutbound) error
}

func (w *wsOutputWriter) writeFrameLocked(frame wsExecOutbound) error {
	if w.send != nil {
		return w.send(frame)
	}
	_ = w.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return w.conn.WriteJSON(frame)
}

func (w *wsOutputWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	var data []byte
	if len(w.pending) > 0 {
		data = make([]byte, 0, len(w.pending)+len(p))
		data = append(data, w.pending...)
		data = append(data, p...)
		w.pending = nil
	} else {
		data = p
	}

	split := len(data)
	for back := 1; back <= 3 && back <= len(data); back++ {
		if !utf8.FullRune(data[len(data)-back:]) {
			split = len(data) - back
			break
		}
	}
	if split < len(data) {
		w.pending = append([]byte(nil), data[split:]...)
	}
	if split == 0 {
		return len(p), nil
	}
	if err := w.writeFrameLocked(wsExecOutbound{Type: "output", Data: string(data[:split])}); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (w *wsOutputWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.pending) == 0 {
		return
	}
	remaining := w.pending
	w.pending = nil
	_ = w.writeFrameLocked(wsExecOutbound{Type: "output", Data: string(remaining)})
}

func (h *ClusterHandler) registerWebSocketRoutes(clusters *gin.RouterGroup, perm PermissionGuard) {
	// 节点 SSH 记忆配置查询与清除（仅返回非敏感元信息，绝不回显密码或私钥）
	clusters.GET("/:clusterId/nodes/:nodeName/ssh/profile", perm("nodes.ssh"), func(ctx *gin.Context) {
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

	clusters.DELETE("/:clusterId/nodes/:nodeName/ssh/profile", perm("nodes.ssh"), func(ctx *gin.Context) {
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
	clusters.GET("/:clusterId/nodes/:nodeName/ssh", perm("nodes.ssh"), func(ctx *gin.Context) {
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

		outWriter.Flush()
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

	clusters.GET("/:clusterId/namespaces/:name/pods/:podName/exec", perm("pods.exec"), func(ctx *gin.Context) {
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

		execErr := h.service.ExecPod(execCtx, clusterID, ns, podName, container, shell, stdinReader, outWriter, nil, resizeCh)
		outWriter.Flush()
		writeMu.Lock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if execErr != nil && execCtx.Err() == nil {
			_ = conn.WriteJSON(wsExecOutbound{Type: "error", Data: execErr.Error()})
		} else {
			_ = conn.WriteJSON(wsExecOutbound{Type: "exit", Data: "session closed"})
		}
		writeMu.Unlock()
	})
}
