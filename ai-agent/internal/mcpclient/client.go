// Package mcpclient 实现面向 AeroKube 平台 /api/v1/mcp 端点的 Streamable HTTP MCP 客户端，
// 自动透传当前用户 Bearer Token 与防伪造 HMAC-SHA256 AI 审计签名头，并将工具包装为 ADK-Go tool.Tool。
package mcpclient

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"google.golang.org/adk/v2/agent"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/toolutils"
	"google.golang.org/genai"
)

// CallMetadata 描述单次 MCP 工具调用携带的同权令牌与 AI 审计上下文。
type CallMetadata struct {
	BearerToken string
	SessionID   string
	RunID       string
	ApprovalID  string
	Mode        string
}

// ToolAnnotations 对应平台 MCP Server 声明的 ToolAnnotations。
type ToolAnnotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    bool   `json:"readOnlyHint"`
	DestructiveHint bool   `json:"destructiveHint"`
	IdempotentHint  bool   `json:"idempotentHint"`
}

// ToolDescriptor 表示从平台 MCP Server 发现的单个工具定义。
type ToolDescriptor struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema map[string]any  `json:"inputSchema"`
	Annotations ToolAnnotations `json:"annotations"`
}

// RiskLevel 返回 MCP Tool 对应的统一风险等级（read / write / destructive）。
func (d ToolDescriptor) RiskLevel() string {
	if d.Annotations.ReadOnlyHint {
		return "read"
	}
	if d.Annotations.DestructiveHint {
		return "destructive"
	}
	return "write"
}

// Client 封装对平台 /api/v1/mcp 的 JSON-RPC 2.0 通信。
type Client struct {
	endpoint     string
	sharedSecret string
	httpClient   *http.Client
	reqID        atomic.Int64
}

func NewClient(platformBaseURL, sharedSecret string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Client{
		endpoint:     strings.TrimRight(strings.TrimSpace(platformBaseURL), "/") + "/api/v1/mcp",
		sharedSecret: strings.TrimSpace(sharedSecret),
		httpClient:   &http.Client{Timeout: timeout},
	}
}

type rpcReq struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int64           `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *Client) doRPC(ctx context.Context, meta CallMetadata, toolName, method string, params any) (json.RawMessage, error) {
	id := c.reqID.Add(1)
	raw, err := json.Marshal(rpcReq{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(meta.BearerToken) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(meta.BearerToken))
	}
	if c.sharedSecret != "" {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		sig := computeHMAC(c.sharedSecret, ts, meta.BearerToken, meta.SessionID, meta.RunID, meta.ApprovalID, meta.Mode, toolName)
		req.Header.Set("X-Aero-AI-Session", meta.SessionID)
		req.Header.Set("X-Aero-AI-Run", meta.RunID)
		req.Header.Set("X-Aero-AI-Approval", meta.ApprovalID)
		req.Header.Set("X-Aero-AI-Mode", meta.Mode)
		req.Header.Set("X-Aero-AI-Tool", toolName)
		req.Header.Set("X-Aero-AI-Timestamp", ts)
		req.Header.Set("X-Aero-AI-Signature", sig)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("platform MCP HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var parsed rpcResp
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("decode MCP response: %w", err)
	}
	if parsed.Error != nil {
		return nil, fmt.Errorf("MCP error (%d): %s", parsed.Error.Code, parsed.Error.Message)
	}
	return parsed.Result, nil
}

// ListTools 拉取当前用户有权限看到的平台 MCP 工具列表。
func (c *Client) ListTools(ctx context.Context, meta CallMetadata) ([]ToolDescriptor, error) {
	raw, err := c.doRPC(ctx, meta, "", "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Tools []ToolDescriptor `json:"tools"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	return payload.Tools, nil
}

// CallTool 调用指定平台 MCP 工具并返回原始文本结果。
func (c *Client) CallTool(ctx context.Context, meta CallMetadata, toolName string, args map[string]any) (string, bool, error) {
	if args == nil {
		args = map[string]any{}
	}
	raw, err := c.doRPC(ctx, meta, toolName, "tools/call", map[string]any{
		"name":      toolName,
		"arguments": args,
	})
	if err != nil {
		return "", true, err
	}
	var res struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", true, err
	}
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

// MCPTool 将单个平台 MCP Tool 包装为 ADK-Go 可执行的 tool.Tool。
type MCPTool struct {
	descriptor ToolDescriptor
	client     *Client
	meta       CallMetadata
}

func NewADKTools(client *Client, meta CallMetadata, descriptors []ToolDescriptor) []tool.Tool {
	out := make([]tool.Tool, 0, len(descriptors))
	for _, d := range descriptors {
		out = append(out, &MCPTool{
			descriptor: d,
			client:     client,
			meta:       meta,
		})
	}
	return out
}

func (t *MCPTool) Name() string               { return t.descriptor.Name }
func (t *MCPTool) Description() string        { return t.descriptor.Description }
func (t *MCPTool) IsLongRunning() bool        { return false }
func (t *MCPTool) Descriptor() ToolDescriptor { return t.descriptor }

func (t *MCPTool) Declaration() *genai.FunctionDeclaration {
	schema := t.descriptor.InputSchema
	if schema == nil {
		schema = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	return &genai.FunctionDeclaration{
		Name:                 t.descriptor.Name,
		Description:          t.descriptor.Description,
		ParametersJsonSchema: schema,
	}
}

func (t *MCPTool) ProcessRequest(_ agent.Context, req *adkmodel.LLMRequest) error {
	return toolutils.PackTool(req, t)
}

func (t *MCPTool) Run(ctx agent.Context, args any) (map[string]any, error) {
	argMap, ok := args.(map[string]any)
	if !ok {
		argMap = map[string]any{}
	}
	text, isErr, err := t.client.CallTool(ctx, t.meta, t.descriptor.Name, argMap)
	if err != nil {
		return map[string]any{"error": err.Error()}, nil
	}
	if isErr {
		return map[string]any{"error": text}, nil
	}
	// 优先以 JSON 结构返回，便于模型精准解析字段；非 JSON 则以 text 返回。
	var decoded any
	if json.Unmarshal([]byte(text), &decoded) == nil {
		return map[string]any{"result": decoded}, nil
	}
	return map[string]any{"result": text}, nil
}

func computeHMAC(sharedSecret, timestamp, bearerToken, sessionID, runID, approvalID, mode, toolName string) string {
	tokenSum := sha256.Sum256([]byte(strings.TrimSpace(bearerToken)))
	canonical := strings.Join([]string{
		strings.TrimSpace(timestamp),
		hex.EncodeToString(tokenSum[:]),
		strings.TrimSpace(sessionID),
		strings.TrimSpace(runID),
		strings.TrimSpace(approvalID),
		strings.TrimSpace(mode),
		strings.TrimSpace(toolName),
	}, "\n")
	mac := hmac.New(sha256.New, []byte(sharedSecret))
	_, _ = mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

// ErrMCPToolUnavailable 表示平台 MCP 不可达。
var ErrMCPToolUnavailable = errors.New("platform MCP unavailable")
