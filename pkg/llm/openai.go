// Package llm 实现面向裁剪版 Google ADK-Go 的纯 OpenAI 兼容协议 model.LLM 适配器。
// 统一支持 OpenAI、DeepSeek、Qwen、vLLM、Ollama 及企业内部大模型网关，无 Gemini 依赖。
package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

var blockedMetadataPrefixes = []netip.Prefix{
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("100.100.100.200/32"),
	netip.MustParsePrefix("fd00:ec2::254/128"),
}

func isBlockedMetadataIP(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	unmapped := addr.Unmap()
	for _, p := range blockedMetadataPrefixes {
		if p.Contains(unmapped) {
			return true
		}
	}
	return false
}

// ValidateBaseURL 校验 LLM BaseURL 的协议、主机及云元数据/链路本地地址防护。
func ValidateBaseURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return errors.New("base_url 不能为空")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("base_url 格式非法: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return errors.New("base_url 仅支持 http 或 https 协议")
	}
	host := strings.TrimSpace(u.Hostname())
	if u.Host == "" || host == "" {
		return errors.New("base_url 必须包含有效主机地址")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if isBlockedMetadataIP(addr) {
			return fmt.Errorf("禁止访问云元数据或链路本地地址: %s", addr.String())
		}
	}
	return nil
}

var sharedSafeTransport = newSafeTransport()

func newSafeTransport() *http.Transport {
	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			addr, err := netip.ParseAddr(host)
			if err != nil {
				return fmt.Errorf("invalid dial address %q: %w", host, err)
			}
			if isBlockedMetadataIP(addr) {
				return fmt.Errorf("禁止访问云元数据或链路本地地址: %s", addr.String())
			}
			return nil
		},
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = dialer.DialContext
	transport.MaxIdleConns = 100
	transport.MaxIdleConnsPerHost = 20
	transport.IdleConnTimeout = 90 * time.Second
	return transport
}

func newSafeHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: sharedSafeTransport,
	}
}

// OpenAIConfig 描述单个 OpenAI 兼容协议模型端点的连接参数。
type OpenAIConfig struct {
	BaseURL         string
	APIKey          string
	ModelName       string
	Temperature     float32
	ContextWindow   int // 模型上下文窗口（默认 131072 即 128K）
	MaxOutputTokens int // 单次最大输出 Token（0 表示不限制，由服务端决定）
	Timeout         time.Duration
}

// OpenAIModel 实现 ADK-Go 的 model.LLM 接口。
type OpenAIModel struct {
	cfg               OpenAIConfig
	httpClient        *http.Client
	streamClient      *http.Client
	streamIdleTimeout time.Duration
}

// NewOpenAIModel 创建 OpenAI 兼容协议模型实例。
func NewOpenAIModel(cfg OpenAIConfig) *OpenAIModel {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	return &OpenAIModel{
		cfg:               cfg,
		httpClient:        newSafeHTTPClient(timeout),
		streamClient:      newSafeHTTPClient(0), // 流式响应取消整请求硬超时，改由上下文和空闲读看门狗控制
		streamIdleTimeout: timeout,
	}
}

type idleResetReader struct {
	r        io.Reader
	timer    *time.Timer
	timeout  time.Duration
	timedOut *atomic.Bool
}

func (ir *idleResetReader) Read(p []byte) (int, error) {
	n, err := ir.r.Read(p)
	if n > 0 && ir.timer != nil {
		ir.timer.Reset(ir.timeout)
	}
	if err != nil && ir.timedOut != nil && ir.timedOut.Load() {
		return n, fmt.Errorf("openai stream idle timeout (%s): %w", ir.timeout, err)
	}
	return n, err
}

// Name 返回当前配置的模型名称。
func (m *OpenAIModel) Name() string {
	return m.cfg.ModelName
}

// TestConnection 发起一次轻量 Chat Completions 请求验证模型地址、名称与 API Key 连通性。
func (m *OpenAIModel) TestConnection(ctx context.Context) (time.Duration, error) {
	if err := ValidateBaseURL(m.cfg.BaseURL); err != nil {
		return 0, err
	}
	start := time.Now()
	body := map[string]any{
		"model": m.cfg.ModelName,
		"messages": []map[string]any{
			{"role": "user", "content": "ping"},
		},
		"max_tokens": 8,
		"stream":     false,
	}
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.completionsURL(), bytes.NewReader(raw))
	if err != nil {
		return 0, err
	}
	m.applyHeaders(req)

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return time.Since(start), fmt.Errorf("LLM 返回 HTTP %d: %s", resp.StatusCode, sanitizeUpstreamError(resp.StatusCode, respBody))
	}
	return time.Since(start), nil
}

func sanitizeUpstreamError(statusCode int, body []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil {
		msg := strings.TrimSpace(parsed.Error.Message)
		if msg == "" {
			msg = strings.TrimSpace(parsed.Message)
		}
		if msg != "" {
			msg = strings.Join(strings.Fields(msg), " ")
			runes := []rune(msg)
			if len(runes) > 160 {
				return string(runes[:160]) + "..."
			}
			return msg
		}
	}
	if txt := http.StatusText(statusCode); txt != "" {
		return txt
	}
	return "上游服务返回异常响应"
}

// GenerateContent 将 ADK-Go LLMRequest 映射为 OpenAI Chat Completions 协议并返回流式或完整响应。
func (m *OpenAIModel) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		if err := ValidateBaseURL(m.cfg.BaseURL); err != nil {
			yield(nil, err)
			return
		}
		payload := m.buildRequestPayload(req, stream)
		raw, err := json.Marshal(payload)
		if err != nil {
			yield(nil, fmt.Errorf("marshal openai request: %w", err))
			return
		}

		if stream {
			streamCtx, cancelStream := context.WithCancel(ctx)
			defer cancelStream()

			var timedOut atomic.Bool
			idleTimer := time.AfterFunc(m.streamIdleTimeout, func() {
				timedOut.Store(true)
				cancelStream()
			})
			defer idleTimer.Stop()

			httpReq, err := http.NewRequestWithContext(streamCtx, http.MethodPost, m.completionsURL(), bytes.NewReader(raw))
			if err != nil {
				yield(nil, err)
				return
			}
			m.applyHeaders(httpReq)

			resp, err := m.streamClient.Do(httpReq)
			if err != nil {
				if timedOut.Load() && ctx.Err() == nil {
					yield(nil, fmt.Errorf("request openai stream idle timeout (%s): %w", m.streamIdleTimeout, err))
					return
				}
				yield(nil, fmt.Errorf("request openai model: %w", err))
				return
			}
			defer func() { _ = resp.Body.Close() }()

			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				errBody, _ := io.ReadAll(io.LimitReader(&idleResetReader{
					r:        resp.Body,
					timer:    idleTimer,
					timeout:  m.streamIdleTimeout,
					timedOut: &timedOut,
				}, 64<<10))
				yield(nil, fmt.Errorf("openai API error (%d): %s", resp.StatusCode, strings.TrimSpace(string(errBody))))
				return
			}

			m.consumeStream(&idleResetReader{
				r:        resp.Body,
				timer:    idleTimer,
				timeout:  m.streamIdleTimeout,
				timedOut: &timedOut,
			}, yield)
			return
		}

		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, m.completionsURL(), bytes.NewReader(raw))
		if err != nil {
			yield(nil, err)
			return
		}
		m.applyHeaders(httpReq)

		resp, err := m.httpClient.Do(httpReq)
		if err != nil {
			yield(nil, fmt.Errorf("request openai model: %w", err))
			return
		}
		defer func() { _ = resp.Body.Close() }()

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
			yield(nil, fmt.Errorf("openai API error (%d): %s", resp.StatusCode, strings.TrimSpace(string(errBody))))
			return
		}
		m.consumeSingle(resp.Body, yield)
	}
}

func (m *OpenAIModel) completionsURL() string {
	base := m.cfg.BaseURL
	if strings.HasSuffix(base, "/chat/completions") {
		return base
	}
	return base + "/chat/completions"
}

func (m *OpenAIModel) applyHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(m.cfg.APIKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(m.cfg.APIKey))
	}
}

type openAIMessage struct {
	Role       string           `json:"role"`
	Content    any              `json:"content,omitempty"`
	ToolCalls  []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
	Name       string           `json:"name,omitempty"`
}

type openAIToolCall struct {
	Index    int                `json:"index,omitempty"`
	ID       string             `json:"id,omitempty"`
	Type     string             `json:"type,omitempty"`
	Function openAIFunctionCall `json:"function"`
}

type openAIFunctionCall struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

func (m *OpenAIModel) buildRequestPayload(req *adkmodel.LLMRequest, stream bool) map[string]any {
	msgs := make([]openAIMessage, 0, len(req.Contents)+1)

	if req.Config != nil && req.Config.SystemInstruction != nil {
		var sysText strings.Builder
		for _, p := range req.Config.SystemInstruction.Parts {
			if p != nil && p.Text != "" {
				sysText.WriteString(p.Text)
			}
		}
		if sysText.Len() > 0 {
			msgs = append(msgs, openAIMessage{Role: "system", Content: sysText.String()})
		}
	}

	for _, c := range req.Contents {
		if c == nil {
			continue
		}
		role := c.Role
		if role == "model" {
			role = "assistant"
		}
		if role == "" {
			role = "user"
		}

		var textBuf strings.Builder
		var toolCalls []openAIToolCall
		var toolResponses []*genai.FunctionResponse

		for _, part := range c.Parts {
			if part == nil {
				continue
			}
			if part.Text != "" {
				textBuf.WriteString(part.Text)
			}
			if part.FunctionCall != nil {
				argsJSON, _ := json.Marshal(part.FunctionCall.Args)
				callID := part.FunctionCall.ID
				if callID == "" {
					callID = "call_" + part.FunctionCall.Name
				}
				toolCalls = append(toolCalls, openAIToolCall{
					ID:   callID,
					Type: "function",
					Function: openAIFunctionCall{
						Name:      part.FunctionCall.Name,
						Arguments: string(argsJSON),
					},
				})
			}
			if part.FunctionResponse != nil {
				toolResponses = append(toolResponses, part.FunctionResponse)
			}
		}

		if textBuf.Len() > 0 || len(toolCalls) > 0 {
			msg := openAIMessage{Role: role, ToolCalls: toolCalls}
			if textBuf.Len() > 0 {
				msg.Content = textBuf.String()
			}
			msgs = append(msgs, msg)
		}
		for _, fr := range toolResponses {
			respJSON, _ := json.Marshal(fr.Response)
			callID := fr.ID
			if callID == "" {
				callID = "call_" + fr.Name
			}
			msgs = append(msgs, openAIMessage{
				Role:       "tool",
				ToolCallID: callID,
				Name:       fr.Name,
				Content:    string(respJSON),
			})
		}
	}

	payload := map[string]any{
		"model":       m.cfg.ModelName,
		"messages":    msgs,
		"temperature": m.cfg.Temperature,
		"stream":      stream,
	}
	if m.cfg.MaxOutputTokens > 0 {
		payload["max_tokens"] = m.cfg.MaxOutputTokens
	}

	tools := extractOpenAITools(req)
	if len(tools) > 0 {
		payload["tools"] = tools
		payload["tool_choice"] = "auto"
	}
	return payload
}

func extractOpenAITools(req *adkmodel.LLMRequest) []map[string]any {
	if req == nil || req.Config == nil {
		return nil
	}
	var out []map[string]any
	for _, t := range req.Config.Tools {
		if t == nil {
			continue
		}
		for _, decl := range t.FunctionDeclarations {
			if decl == nil || decl.Name == "" {
				continue
			}
			params := map[string]any{"type": "object", "properties": map[string]any{}}
			if decl.ParametersJsonSchema != nil {
				if m, ok := decl.ParametersJsonSchema.(map[string]any); ok {
					params = m
				}
			} else if decl.Parameters != nil {
				params = convertGenaiSchema(decl.Parameters)
			}
			out = append(out, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        decl.Name,
					"description": decl.Description,
					"parameters":  params,
				},
			})
		}
	}
	return out
}

func convertGenaiSchema(s *genai.Schema) map[string]any {
	if s == nil {
		return map[string]any{"type": "object"}
	}
	out := map[string]any{}
	if s.Type != "" {
		out["type"] = strings.ToLower(string(s.Type))
	}
	if s.Description != "" {
		out["description"] = s.Description
	}
	if len(s.Enum) > 0 {
		out["enum"] = s.Enum
	}
	if len(s.Required) > 0 {
		out["required"] = s.Required
	}
	if len(s.Properties) > 0 {
		props := make(map[string]any, len(s.Properties))
		for k, v := range s.Properties {
			props[k] = convertGenaiSchema(v)
		}
		out["properties"] = props
	}
	if s.Items != nil {
		out["items"] = convertGenaiSchema(s.Items)
	}
	return out
}

func (m *OpenAIModel) consumeSingle(body io.Reader, yield func(*adkmodel.LLMResponse, error) bool) {
	var parsed struct {
		Choices []struct {
			Message struct {
				Content   string           `json:"content"`
				ToolCalls []openAIToolCall `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(body).Decode(&parsed); err != nil {
		yield(nil, fmt.Errorf("decode openai response: %w", err))
		return
	}
	if len(parsed.Choices) == 0 {
		yield(nil, errors.New("empty choices from openai model"))
		return
	}
	choice := parsed.Choices[0]
	parts := buildResponseParts(choice.Message.Content, choice.Message.ToolCalls)
	yield(&adkmodel.LLMResponse{
		Content:      &genai.Content{Role: "model", Parts: parts},
		TurnComplete: true,
	}, nil)
}

func (m *OpenAIModel) consumeStream(body io.Reader, yield func(*adkmodel.LLMResponse, error) bool) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64<<10), 2<<20)

	var fullText strings.Builder
	toolCalls := make(map[int]*openAIToolCall)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}

		var chunk struct {
			Choices []struct {
				Delta struct {
					Content   string           `json:"content"`
					ToolCalls []openAIToolCall `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta
		if delta.Content != "" {
			fullText.WriteString(delta.Content)
			if !yield(&adkmodel.LLMResponse{
				Content: &genai.Content{
					Role:  "model",
					Parts: []*genai.Part{{Text: delta.Content}},
				},
				Partial: true,
			}, nil) {
				return
			}
		}
		for _, tc := range delta.ToolCalls {
			acc, ok := toolCalls[tc.Index]
			if !ok {
				acc = &openAIToolCall{Index: tc.Index, Type: "function"}
				toolCalls[tc.Index] = acc
			}
			if tc.ID != "" {
				acc.ID = tc.ID
			}
			if tc.Function.Name != "" {
				acc.Function.Name += tc.Function.Name
			}
			if tc.Function.Arguments != "" {
				acc.Function.Arguments += tc.Function.Arguments
			}
		}
	}
	if err := scanner.Err(); err != nil {
		yield(nil, fmt.Errorf("read openai stream: %w", err))
		return
	}

	indices := make([]int, 0, len(toolCalls))
	for idx := range toolCalls {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	orderedCalls := make([]openAIToolCall, 0, len(indices))
	for _, idx := range indices {
		orderedCalls = append(orderedCalls, *toolCalls[idx])
	}

	parts := buildResponseParts(fullText.String(), orderedCalls)
	yield(&adkmodel.LLMResponse{
		Content:      &genai.Content{Role: "model", Parts: parts},
		Partial:      false,
		TurnComplete: true,
	}, nil)
}

func buildResponseParts(text string, calls []openAIToolCall) []*genai.Part {
	parts := make([]*genai.Part, 0, 1+len(calls))
	if text != "" {
		parts = append(parts, &genai.Part{Text: text})
	}
	for i, tc := range calls {
		args := map[string]any{}
		if strings.TrimSpace(tc.Function.Arguments) != "" {
			_ = json.Unmarshal([]byte(tc.Function.Arguments), &args)
		}
		id := tc.ID
		if id == "" {
			id = fmt.Sprintf("call_%d_%s", i, tc.Function.Name)
		}
		parts = append(parts, &genai.Part{
			FunctionCall: &genai.FunctionCall{
				ID:   id,
				Name: tc.Function.Name,
				Args: args,
			},
		})
	}
	return parts
}
