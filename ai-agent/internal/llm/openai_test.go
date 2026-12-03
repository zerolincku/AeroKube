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

func TestValidateBaseURL(t *testing.T) {
	valid := []string{
		"http://127.0.0.1:11434/v1",
		"http://localhost:8000/v1",
		"https://api.openai.com/v1",
		"http://10.0.0.12:8080/v1",
	}
	for _, u := range valid {
		if err := ValidateBaseURL(u); err != nil {
			t.Fatalf("expected %q to be valid, got err: %v", u, err)
		}
	}

	invalid := []string{
		"",
		"ftp://example.com/v1",
		"file:///etc/passwd",
		"http:///v1",
		"http://169.254.169.254/latest/meta-data",
		"http://169.254.0.1/v1",
		"http://[fe80::1]/v1",
		"http://100.100.100.200/latest/meta-data",
		"http://[fd00:ec2::254]/latest/meta-data",
	}
	for _, u := range invalid {
		if err := ValidateBaseURL(u); err == nil {
			t.Fatalf("expected %q to be rejected", u)
		}
	}
}

func TestConnectionSanitizesUpstreamErrors(t *testing.T) {
	secretPayload := "<html><body>TOP_SECRET_METADATA_" + strings.Repeat("X", 4096) + "</body></html>"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/html/chat/completions":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(secretPayload))
		case "/json/chat/completions":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"Incorrect API key provided"}}`))
		}
	}))
	defer srv.Close()

	mHTML := NewOpenAIModel(OpenAIConfig{BaseURL: srv.URL + "/html", ModelName: "gpt-4o"})
	_, err := mHTML.TestConnection(context.Background())
	if err == nil {
		t.Fatalf("expected error for 502 response")
	}
	if strings.Contains(err.Error(), "TOP_SECRET_METADATA") {
		t.Fatalf("raw upstream HTML body leaked in error: %s", err.Error())
	}
	if !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected status code 502 in error, got: %s", err.Error())
	}

	mJSON := NewOpenAIModel(OpenAIConfig{BaseURL: srv.URL + "/json", ModelName: "gpt-4o"})
	_, err = mJSON.TestConnection(context.Background())
	if err == nil {
		t.Fatalf("expected error for 401 response")
	}
	if !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "Incorrect API key provided") {
		t.Fatalf("expected sanitized JSON error message, got: %s", err.Error())
	}
}
