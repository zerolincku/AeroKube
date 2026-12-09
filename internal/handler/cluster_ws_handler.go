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
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	host := u.Hostname()
	return gin.Mode() != gin.ReleaseMode && (host == "localhost" || host == "127.0.0.1")
}

var podExecUpgrader = websocket.Upgrader{ReadBufferSize: 4096, WriteBufferSize: 4096, CheckOrigin: checkWebSocketOrigin}

type wsExecInbound struct {
	Type string `json:"type"`
	Data string `json:"data"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

type wsSSHAuthFrame struct {
	Type string `json:"type"`
	model.NodeSSHInput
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
	data := p
	if len(w.pending) > 0 {
		data = append(append(make([]byte, 0, len(w.pending)+len(p)), w.pending...), p...)
		w.pending = nil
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

func startWSKeepalive(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, writeMu *sync.Mutex) func() {
	_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(wsPongWait)) })
	ticker := time.NewTicker(wsPingInterval)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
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
	return ticker.Stop
}

func writeWSFrame(conn *websocket.Conn, writeMu *sync.Mutex, kind, data string) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return conn.WriteJSON(wsExecOutbound{Type: kind, Data: data})
}

func runWSTerminalSession(parentCtx context.Context, conn *websocket.Conn, writeMu *sync.Mutex, run func(context.Context, io.Reader, io.Writer, <-chan model.TerminalSize) error) {
	sessCtx, cancel := context.WithCancel(parentCtx)
	defer cancel()
	conn.SetReadLimit(64 << 10)
	stdinReader, stdinWriter := io.Pipe()
	defer func() { _ = stdinReader.Close() }()
	resizeCh := make(chan model.TerminalSize, 8)
	outWriter := &wsOutputWriter{mu: writeMu, conn: conn}
	defer startWSKeepalive(sessCtx, cancel, conn, writeMu)()

	go func() {
		defer func() { _ = stdinWriter.Close(); close(resizeCh); cancel() }()
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg wsExecInbound
			if json.Unmarshal(raw, &msg) != nil {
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

	err := run(sessCtx, stdinReader, outWriter, resizeCh)
	outWriter.Flush()
	if err != nil && sessCtx.Err() == nil {
		_ = writeWSFrame(conn, writeMu, "error", err.Error())
	} else {
		_ = writeWSFrame(conn, writeMu, "exit", "session closed")
	}
}

func (h *ClusterHandler) registerWebSocketRoutes(clusters *gin.RouterGroup, perm PermissionGuard) {
	s := h.service
	clusters.GET("/:clusterId/nodes/:nodeName/ssh/profile", perm("nodes.ssh"), func(ctx *gin.Context) {
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 0, "节点名称不能为空"); ok {
			res, err := s.GetNodeSSHProfile(ctx.Request.Context(), cid, node)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.DELETE("/:clusterId/nodes/:nodeName/ssh/profile", perm("nodes.ssh"), func(ctx *gin.Context) {
		if cid, node, ok := parseClusterAndParam(ctx, "nodeName", 0, "节点名称不能为空"); ok {
			writeDeleted(ctx, s.DeleteNodeSSHProfile(ctx.Request.Context(), cid, node))
		}
	})
	clusters.GET("/:clusterId/nodes/:nodeName/ssh", perm("nodes.ssh"), func(ctx *gin.Context) {
		cid, node, ok := parseClusterAndParam(ctx, "nodeName", 0, "节点名称不能为空")
		if !ok {
			return
		}
		conn, err := podExecUpgrader.Upgrade(ctx.Writer, ctx.Request, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		conn.SetReadLimit(256 << 10)
		var (
			writeMu                  sync.Mutex
			authFrame                wsSSHAuthFrame
			pendingCols, pendingRows uint16
		)
		_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
		for {
			_, raw, readErr := conn.ReadMessage()
			if readErr != nil {
				_ = writeWSFrame(conn, &writeMu, "error", "等待 SSH 认证参数超时或连接已断开")
				return
			}
			var probe wsSSHAuthFrame
			if json.Unmarshal(raw, &probe) != nil || (probe.Type != "resize" && probe.Type != "auth") {
				_ = writeWSFrame(conn, &writeMu, "error", "无效的 SSH 认证握手消息")
				return
			}
			if probe.Type == "resize" {
				if probe.Cols > 0 && probe.Rows > 0 {
					pendingCols, pendingRows = probe.Cols, probe.Rows
				}
				continue
			}
			authFrame = probe
			if authFrame.Cols == 0 {
				authFrame.Cols = pendingCols
			}
			if authFrame.Rows == 0 {
				authFrame.Rows = pendingRows
			}
			break
		}
		runWSTerminalSession(ctx.Request.Context(), conn, &writeMu, func(sessCtx context.Context, stdin io.Reader, out io.Writer, resizeCh <-chan model.TerminalSize) error {
			return s.SSHNode(sessCtx, cid, node, authFrame.NodeSSHInput, stdin, out, out, resizeCh)
		})
	})

	clusters.GET("/:clusterId/namespaces/:name/pods/:podName/logs/stream", perm("workloads.read"), func(ctx *gin.Context) {
		var q model.PodLogsQuery
		cid, ns, pod, ok := parseClusterNsResource(ctx, "podName")
		if !ok || !bindQuery(ctx, &q, "日志流查询参数非法") {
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
		defer startWSKeepalive(streamCtx, cancel, conn, &writeMu)()
		go func() {
			defer cancel()
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					return
				}
			}
		}()
		if err := s.StreamPodLogs(streamCtx, cid, ns, pod, q, func(line string) error { return writeWSFrame(conn, &writeMu, "log", line) }); err != nil && streamCtx.Err() == nil {
			_ = writeWSFrame(conn, &writeMu, "error", err.Error())
		} else {
			_ = writeWSFrame(conn, &writeMu, "end", "stream closed")
		}
	})

	clusters.GET("/:clusterId/namespaces/:name/pods/:podName/exec", perm("pods.exec"), func(ctx *gin.Context) {
		cid, ns, pod, ok := parseClusterNsResource(ctx, "podName")
		if !ok {
			return
		}
		conn, err := podExecUpgrader.Upgrade(ctx.Writer, ctx.Request, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		var writeMu sync.Mutex
		container, shell := strings.TrimSpace(ctx.Query("container")), strings.TrimSpace(ctx.Query("shell"))
		runWSTerminalSession(ctx.Request.Context(), conn, &writeMu, func(sessCtx context.Context, stdin io.Reader, out io.Writer, resizeCh <-chan model.TerminalSize) error {
			return s.ExecPod(sessCtx, cid, ns, pod, container, shell, stdin, out, nil, resizeCh)
		})
	})
}
