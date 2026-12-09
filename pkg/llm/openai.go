// Package llm 实现面向裁剪版 Google ADK-Go 的纯 OpenAI 兼容协议 model.LLM 适配器。
package llm

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

var (
	blockedMetadataPrefixes = []netip.Prefix{
		netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("fe80::/10"),
		netip.MustParsePrefix("100.100.100.200/32"), netip.MustParsePrefix("fd00:ec2::254/128"),
	}
	sharedSafeTransport = func() *http.Transport {
		dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			addr, err := netip.ParseAddr(host)
			if err != nil {
				return fmt.Errorf("invalid dial address %q: %w", host, err)
			}
			return checkMetadataIP(addr)
		}}
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.DialContext, tr.MaxIdleConns, tr.MaxIdleConnsPerHost, tr.IdleConnTimeout = dialer.DialContext, 100, 20, 90*time.Second
		return tr
	}()
)

func checkMetadataIP(addr netip.Addr) error {
	if !addr.IsValid() || slices.ContainsFunc(blockedMetadataPrefixes, func(p netip.Prefix) bool { return p.Contains(addr.Unmap()) }) {
		return fmt.Errorf("禁止访问云元数据或链路本地地址: %s", addr)
	}
	return nil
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
	host := strings.TrimSpace(u.Hostname())
	switch {
	case strings.ToLower(u.Scheme) != "http" && strings.ToLower(u.Scheme) != "https":
		return errors.New("base_url 仅支持 http 或 https 协议")
	case u.Host == "" || host == "":
		return errors.New("base_url 必须包含有效主机地址")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return checkMetadataIP(addr)
	}
	return nil
}

// OpenAIConfig 描述单个 OpenAI 兼容协议模型端点的连接参数。
type OpenAIConfig struct {
	BaseURL, APIKey, ModelName     string
	Temperature                    float32
	ContextWindow, MaxOutputTokens int
	Timeout                        time.Duration
}

// OpenAIModel 实现 ADK-Go 的 model.LLM 接口。
type OpenAIModel struct {
	cfg                      OpenAIConfig
	httpClient, streamClient *http.Client
	streamIdleTimeout        time.Duration
}

// NewOpenAIModel 创建 OpenAI 兼容协议模型实例。
func NewOpenAIModel(cfg OpenAIConfig) *OpenAIModel {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	return &OpenAIModel{
		cfg: cfg, streamIdleTimeout: timeout,
		httpClient:   &http.Client{Timeout: timeout, Transport: sharedSafeTransport},
		streamClient: &http.Client{Timeout: 0, Transport: sharedSafeTransport},
	}
}

// Name 返回当前配置的模型名称。
func (m *OpenAIModel) Name() string { return m.cfg.ModelName }

type idleResetReader struct {
	r        io.Reader
	timer    *time.Timer
	timeout  time.Duration
	timedOut *atomic.Bool
}

func (ir *idleResetReader) Read(p []byte) (int, error) {
	n, err := ir.r.Read(p)
	if n > 0 {
		ir.timer.Reset(ir.timeout)
	}
	if err != nil && ir.timedOut.Load() {
		return n, fmt.Errorf("openai stream idle timeout (%s): %w", ir.timeout, err)
	}
	return n, err
}

func (m *OpenAIModel) newJSONRequest(ctx context.Context, payload any) (*http.Request, error) {
	if err := ValidateBaseURL(m.cfg.BaseURL); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal openai request: %w", err)
	}
	u := m.cfg.BaseURL
	if !strings.HasSuffix(u, "/chat/completions") {
		u += "/chat/completions"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if key := strings.TrimSpace(m.cfg.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	return req, nil
}

// TestConnection 发起一次轻量 Chat Completions 请求验证模型地址、名称与 API Key 连通性。
func (m *OpenAIModel) TestConnection(ctx context.Context) (time.Duration, error) {
	start := time.Now()
	httpReq, err := m.newJSONRequest(ctx, map[string]any{"model": m.cfg.ModelName, "max_tokens": 8, "stream": false, "messages": []map[string]any{{"role": "user", "content": "ping"}}})
	if err != nil {
		return 0, err
	}
	resp, err := m.httpClient.Do(httpReq)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return time.Since(start), fmt.Errorf("LLM 返回 HTTP %d: %s", resp.StatusCode, sanitizeUpstreamError(resp.StatusCode, body))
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
	if json.Unmarshal(body, &parsed) == nil {
		if msg := strings.Join(strings.Fields(cmp.Or(strings.TrimSpace(parsed.Error.Message), strings.TrimSpace(parsed.Message))), " "); msg != "" {
			if runes := []rune(msg); len(runes) > 160 {
				return string(runes[:160]) + "..."
			}
			return msg
		}
	}
	return cmp.Or(http.StatusText(statusCode), "上游服务返回异常响应")
}

// GenerateContent 将 ADK-Go LLMRequest 映射为 OpenAI Chat Completions 协议并返回流式或完整响应。
func (m *OpenAIModel) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		if err := m.generate(ctx, req, stream, yield); err != nil {
			yield(nil, err)
		}
	}
}

func (m *OpenAIModel) generate(ctx context.Context, req *adkmodel.LLMRequest, stream bool, yield func(*adkmodel.LLMResponse, error) bool) error {
	reqCtx, client := ctx, m.httpClient
	var timedOut atomic.Bool
	var idleTimer *time.Timer
	if stream {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithCancel(ctx)
		defer cancel()
		idleTimer = time.AfterFunc(m.streamIdleTimeout, func() { timedOut.Store(true); cancel() })
		defer idleTimer.Stop()
		client = m.streamClient
	}
	httpReq, err := m.newJSONRequest(reqCtx, m.buildRequestPayload(req, stream))
	if err != nil {
		return err
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		if stream && timedOut.Load() && ctx.Err() == nil {
			return fmt.Errorf("request openai stream idle timeout (%s): %w", m.streamIdleTimeout, err)
		}
		return fmt.Errorf("request openai model: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var body io.Reader = resp.Body
	if stream {
		body = &idleResetReader{r: resp.Body, timer: idleTimer, timeout: m.streamIdleTimeout, timedOut: &timedOut}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(body, 64<<10))
		return fmt.Errorf("openai API error (%d): %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}
	if stream {
		return m.consumeStream(body, yield)
	}
	var parsed openAIResp
	if err := json.NewDecoder(body).Decode(&parsed); err != nil {
		return fmt.Errorf("decode openai response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return errors.New("empty choices from openai model")
	}
	yieldFinal(yield, parsed.Choices[0].Message.Content, parsed.Choices[0].Message.ToolCalls)
	return nil
}

type openAIMessage struct {
	Role       string           `json:"role"`
	Content    any              `json:"content,omitempty"`
	ToolCalls  []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
	Name       string           `json:"name,omitempty"`
}
type openAIToolCall struct {
	Index    int    `json:"index,omitempty"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments,omitempty"`
	} `json:"function"`
}
type openAIMsg struct {
	Content   string           `json:"content"`
	ToolCalls []openAIToolCall `json:"tool_calls"`
}
type openAIResp struct {
	Choices []struct {
		Message openAIMsg `json:"message"`
		Delta   openAIMsg `json:"delta"`
	} `json:"choices"`
}

func (m *OpenAIModel) buildRequestPayload(req *adkmodel.LLMRequest, stream bool) map[string]any {
	msgs := make([]openAIMessage, 0, len(req.Contents)+1)
	if req.Config != nil && req.Config.SystemInstruction != nil {
		var sys strings.Builder
		for _, p := range req.Config.SystemInstruction.Parts {
			if p != nil {
				sys.WriteString(p.Text)
			}
		}
		if sys.Len() > 0 {
			msgs = append(msgs, openAIMessage{Role: "system", Content: sys.String()})
		}
	}
	for _, c := range req.Contents {
		if c == nil {
			continue
		}
		role := cmp.Or(c.Role, "user")
		if role == "model" {
			role = "assistant"
		}
		var (
			textBuf   strings.Builder
			toolCalls []openAIToolCall
			toolMsgs  []openAIMessage
		)
		for _, p := range c.Parts {
			if p == nil {
				continue
			}
			textBuf.WriteString(p.Text)
			if fc := p.FunctionCall; fc != nil {
				argsJSON, _ := json.Marshal(fc.Args)
				tc := openAIToolCall{ID: cmp.Or(fc.ID, "call_"+fc.Name), Type: "function"}
				tc.Function.Name, tc.Function.Arguments = fc.Name, string(argsJSON)
				toolCalls = append(toolCalls, tc)
			}
			if fr := p.FunctionResponse; fr != nil {
				respJSON, _ := json.Marshal(fr.Response)
				toolMsgs = append(toolMsgs, openAIMessage{Role: "tool", ToolCallID: cmp.Or(fr.ID, "call_"+fr.Name), Name: fr.Name, Content: string(respJSON)})
			}
		}
		if textBuf.Len() > 0 || len(toolCalls) > 0 {
			msg := openAIMessage{Role: role, ToolCalls: toolCalls}
			if textBuf.Len() > 0 {
				msg.Content = textBuf.String()
			}
			msgs = append(msgs, msg)
		}
		msgs = append(msgs, toolMsgs...)
	}
	payload := map[string]any{"model": m.cfg.ModelName, "messages": msgs, "temperature": m.cfg.Temperature, "stream": stream}
	if m.cfg.MaxOutputTokens > 0 {
		payload["max_tokens"] = m.cfg.MaxOutputTokens
	}
	if req != nil && req.Config != nil {
		var tools []map[string]any
		for _, t := range req.Config.Tools {
			if t == nil {
				continue
			}
			for _, decl := range t.FunctionDeclarations {
				if decl == nil || decl.Name == "" {
					continue
				}
				params := map[string]any{"type": "object", "properties": map[string]any{}}
				if pm, ok := decl.ParametersJsonSchema.(map[string]any); ok && decl.ParametersJsonSchema != nil {
					params = pm
				} else if decl.Parameters != nil {
					params = convertGenaiSchema(decl.Parameters)
				}
				tools = append(tools, map[string]any{"type": "function", "function": map[string]any{"name": decl.Name, "description": decl.Description, "parameters": params}})
			}
		}
		if len(tools) > 0 {
			payload["tools"], payload["tool_choice"] = tools, "auto"
		}
	}
	return payload
}

func putIf(m map[string]any, k string, ok bool, v any) {
	if ok {
		m[k] = v
	}
}

func convertGenaiSchema(s *genai.Schema) map[string]any {
	if s == nil {
		return map[string]any{"type": "object"}
	}
	out := map[string]any{}
	putIf(out, "type", s.Type != "", strings.ToLower(string(s.Type)))
	putIf(out, "description", s.Description != "", s.Description)
	putIf(out, "enum", len(s.Enum) > 0, s.Enum)
	putIf(out, "required", len(s.Required) > 0, s.Required)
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

func (m *OpenAIModel) consumeStream(body io.Reader, yield func(*adkmodel.LLMResponse, error) bool) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64<<10), 2<<20)
	var fullText strings.Builder
	toolCalls := map[int]*openAIToolCall{}
	for scanner.Scan() {
		data, ok := strings.CutPrefix(strings.TrimSpace(scanner.Text()), "data:")
		if !ok {
			continue
		}
		if data = strings.TrimSpace(data); data == "[DONE]" {
			break
		}
		var chunk openAIResp
		if json.Unmarshal([]byte(data), &chunk) != nil || len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta
		if delta.Content != "" {
			fullText.WriteString(delta.Content)
			if !yield(&adkmodel.LLMResponse{Content: &genai.Content{Role: "model", Parts: []*genai.Part{{Text: delta.Content}}}, Partial: true}, nil) {
				return nil
			}
		}
		for _, tc := range delta.ToolCalls {
			acc := toolCalls[tc.Index]
			if acc == nil {
				acc = &openAIToolCall{Index: tc.Index, Type: "function"}
				toolCalls[tc.Index] = acc
			}
			acc.ID = cmp.Or(tc.ID, acc.ID)
			acc.Function.Name += tc.Function.Name
			acc.Function.Arguments += tc.Function.Arguments
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read openai stream: %w", err)
	}
	ordered := make([]openAIToolCall, 0, len(toolCalls))
	for _, idx := range slices.Sorted(maps.Keys(toolCalls)) {
		ordered = append(ordered, *toolCalls[idx])
	}
	yieldFinal(yield, fullText.String(), ordered)
	return nil
}

func yieldFinal(yield func(*adkmodel.LLMResponse, error) bool, text string, calls []openAIToolCall) {
	parts := make([]*genai.Part, 0, 1+len(calls))
	if text != "" {
		parts = append(parts, &genai.Part{Text: text})
	}
	for i, tc := range calls {
		args := map[string]any{}
		if strings.TrimSpace(tc.Function.Arguments) != "" {
			_ = json.Unmarshal([]byte(tc.Function.Arguments), &args)
		}
		id := cmp.Or(strings.TrimSpace(tc.ID), fmt.Sprintf("call_%d_%s", i, tc.Function.Name))
		parts = append(parts, &genai.Part{FunctionCall: &genai.FunctionCall{ID: id, Name: tc.Function.Name, Args: args}})
	}
	yield(&adkmodel.LLMResponse{Content: &genai.Content{Role: "model", Parts: parts}, TurnComplete: true}, nil)
}
