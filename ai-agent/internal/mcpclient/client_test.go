package mcpclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMCPClientListAndCallWithSignature(t *testing.T) {
	const secret = "shared-secret-test"
	var sawSig, sawAuth, sawTool string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawSig = r.Header.Get("X-Aero-AI-Signature")
		sawAuth = r.Header.Get("Authorization")
		sawTool = r.Header.Get("X-Aero-AI-Tool")

		var req rpcReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "tools/list":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"list_clusters","description":"list","annotations":{"readOnlyHint":true,"destructiveHint":false}}]}}`))
		case "tools/call":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":2,"result":{"content":[{"type":"text","text":"{\"total\":2}"}]}}`))
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, secret, 0)
	meta := CallMetadata{
		BearerToken: "user-tok-123",
		SessionID:   "sess-1",
		RunID:       "run-1",
		Mode:        "read_only",
	}

	tools, err := c.ListTools(context.Background(), meta)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(tools) != 1 || tools[0].RiskLevel() != "read" {
		t.Fatalf("unexpected tools: %+v", tools)
	}

	out, isErr, err := c.CallTool(context.Background(), meta, "list_clusters", map[string]any{})
	if err != nil || isErr || out != `{"total":2}` {
		t.Fatalf("unexpected CallTool: out=%q isErr=%v err=%v", out, isErr, err)
	}
	if sawAuth != "Bearer user-tok-123" || sawSig == "" || sawTool != "list_clusters" {
		t.Fatalf("missing expected headers: auth=%q sig=%q tool=%q", sawAuth, sawSig, sawTool)
	}
}
