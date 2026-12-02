package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func TestOpenAIModelStreamAndToolCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-test" {
			t.Errorf("unexpected auth header: %s", got)
		}
		body, _ := io.ReadAll(r.Body)
		var req map[string]any
		_ = json.Unmarshal(body, &req)
		if req["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"检查\"}}]}\n\n"))
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"完成\"}}]}\n\n"))
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok","tool_calls":[{"id":"c1","type":"function","function":{"name":"list_pods","arguments":"{\"namespace\":\"default\"}"}}]}}]}`))
	}))
	defer srv.Close()

	m := NewOpenAIModel(OpenAIConfig{
		BaseURL:         srv.URL + "/v1",
		APIKey:          "sk-test",
		ModelName:       "gpt-4o-mini",
		Temperature:     0.1,
		ContextWindow:   131072,
		MaxOutputTokens: 256,
	})

	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{{Role: "user", Parts: []*genai.Part{{Text: "查一下 Pod"}}}},
	}

	var gotText strings.Builder
	var completed bool
	for resp, err := range m.GenerateContent(context.Background(), req, true) {
		if err != nil {
			t.Fatalf("stream error: %v", err)
		}
		if resp.Partial && resp.Content != nil {
			for _, p := range resp.Content.Parts {
				gotText.WriteString(p.Text)
			}
		}
		if resp.TurnComplete {
			completed = true
		}
	}
	if !completed || gotText.String() != "检查完成" {
		t.Fatalf("unexpected stream result: completed=%v text=%q", completed, gotText.String())
	}

	// 非流式 tool call 解析
	var gotTool string
	for resp, err := range m.GenerateContent(context.Background(), req, false) {
		if err != nil {
			t.Fatalf("single error: %v", err)
		}
		for _, p := range resp.Content.Parts {
			if p.FunctionCall != nil {
				gotTool = p.FunctionCall.Name
			}
		}
	}
	if gotTool != "list_pods" {
		t.Fatalf("expected tool call list_pods, got %q", gotTool)
	}
}
