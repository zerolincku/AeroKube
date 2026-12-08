package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

type stubAuth struct {
	perms []string
}

func (a stubAuth) Me(_ context.Context) (model.RBACIdentity, error) {
	return model.RBACIdentity{Permissions: a.perms}, nil
}

func (a stubAuth) Authorize(_ context.Context, permission string) error {
	if slices.Contains(a.perms, permission) {
		return nil
	}
	return response.New(http.StatusForbidden, "FORBIDDEN", "缺少权限: "+permission, nil)
}

type stubClusters struct {
	ClusterService
	listResult   model.ClusterListResult
	scaled       int32
	lastLogQuery model.PodLogsQuery
}

func (c *stubClusters) List(_ context.Context, _ model.ClusterQuery) (model.ClusterListResult, error) {
	return c.listResult, nil
}

func (c *stubClusters) ScaleWorkload(_ context.Context, _, _, _, _ string, in model.WorkloadScaleInput) (model.WorkloadItem, error) {
	c.scaled = in.Replicas
	return model.WorkloadItem{Name: "web"}, nil
}

func (c *stubClusters) GetPodLogs(_ context.Context, _, _, _ string, q model.PodLogsQuery) (model.PodLogsResult, error) {
	c.lastLogQuery = q
	return model.PodLogsResult{Content: "ok"}, nil
}

func doRPC(t *testing.T, r *gin.Engine, payload map[string]any) rpcResponse {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal rpc: %v", err)
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/mcp", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", w.Code, w.Body.String())
	}
	var resp rpcResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal rpc resp: %v", err)
	}
	return resp
}

func TestMCPServerInitializeListAndCall(t *testing.T) {
	gin.SetMode(gin.TestMode)

	clusters := &stubClusters{
		listResult: model.ClusterListResult{
			Items: []model.Cluster{{ID: "c-1", Code: "prod-1", Name: "Prod 1"}},
			Total: 1,
		},
	}

	srv := New(stubAuth{perms: []string{"clusters.read"}}, clusters)
	r := gin.New()
	api := r.Group("/api/v1")
	srv.Register(api)

	// 1. initialize
	initResp := doRPC(t, r, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize"})
	if initResp.Error != nil {
		t.Fatalf("initialize error: %+v", initResp.Error)
	}

	// 2. tools/list should only expose clusters.read tools
	listResp := doRPC(t, r, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	if listResp.Error != nil {
		t.Fatalf("tools/list error: %+v", listResp.Error)
	}
	rawResult, _ := json.Marshal(listResp.Result)
	var listPayload struct {
		Tools []ToolDescriptor `json:"tools"`
	}
	if err := json.Unmarshal(rawResult, &listPayload); err != nil {
		t.Fatalf("decode tools: %v", err)
	}
	if len(listPayload.Tools) == 0 {
		t.Fatalf("expected non-empty authorized tools")
	}
	for _, tool := range listPayload.Tools {
		if tool.Name == "scale_workload" || tool.Name == "delete_pod" {
			t.Fatalf("unauthorized tool %s should be filtered from tools/list", tool.Name)
		}
	}

	// 3. tools/call authorized read tool succeeds
	callResp := doRPC(t, r, map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "list_clusters",
			"arguments": map[string]any{},
		},
	})
	rawCall, _ := json.Marshal(callResp.Result)
	var toolRes callToolResult
	_ = json.Unmarshal(rawCall, &toolRes)
	if toolRes.IsError || len(toolRes.Content) == 0 {
		t.Fatalf("expected success tool result, got %+v", toolRes)
	}

	// 4. tools/call unauthorized write tool is denied
	denyResp := doRPC(t, r, map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "scale_workload",
			"arguments": map[string]any{
				"cluster_id": "c-1",
				"namespace":  "default",
				"kind":       "deployments",
				"name":       "web",
				"replicas":   3,
			},
		},
	})
	rawDeny, _ := json.Marshal(denyResp.Result)
	var denyRes callToolResult
	_ = json.Unmarshal(rawDeny, &denyRes)
	if !denyRes.IsError {
		t.Fatalf("expected forbidden tool result, got %+v", denyRes)
	}
	if clusters.scaled != 0 {
		t.Fatalf("unauthorized scale should not execute")
	}
}

func TestMCPServerHardening(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("oversized body returns 413 Request Entity Too Large", func(t *testing.T) {
		srv := New(stubAuth{perms: []string{"clusters.read"}}, &stubClusters{})
		r := gin.New()
		srv.Register(r.Group("/api/v1"))

		oversized := bytes.Repeat([]byte("a"), maxMCPBodyBytes+1)
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/mcp", bytes.NewReader(oversized))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("expected 413, got %d (%s)", w.Code, w.Body.String())
		}
	})

	t.Run("AI context tool mismatch is rejected", func(t *testing.T) {
		clusters := &stubClusters{}
		srv := New(stubAuth{perms: []string{"workloads.write"}}, clusters)

		ctx := model.WithAIContext(context.Background(), model.AIContext{
			Source: model.ExecutionSourceAI,
			Tool:   "list_clusters",
		})
		res := srv.callTool(ctx, "scale_workload", json.RawMessage(`{"cluster_id":"c-1","namespace":"default","kind":"deployments","name":"web","replicas":3}`))
		if !res.IsError {
			t.Fatalf("expected error on mismatched AI tool header, got %+v", res)
		}
		if clusters.scaled != 0 {
			t.Fatalf("mismatched tool call should not execute")
		}
	})

	t.Run("get_pod_logs caps tail_lines at 5000", func(t *testing.T) {
		clusters := &stubClusters{}
		srv := New(stubAuth{perms: []string{"workloads.read"}}, clusters)

		res := srv.callTool(context.Background(), "get_pod_logs", json.RawMessage(`{"cluster_id":"c-1","namespace":"default","pod_name":"p1","tail_lines":999999}`))
		if res.IsError {
			t.Fatalf("unexpected error: %+v", res)
		}
		if clusters.lastLogQuery.TailLines != 5000 {
			t.Fatalf("expected tail_lines capped at 5000, got %d", clusters.lastLogQuery.TailLines)
		}
	})

	t.Run("test_cluster_connection is non-readonly and openWorld", func(t *testing.T) {
		srv := New(nil, &stubClusters{})
		def, ok := srv.toolMap["test_cluster_connection"]
		if !ok {
			t.Fatalf("test_cluster_connection tool not registered")
		}
		if def.descriptor.Annotations.ReadOnlyHint {
			t.Fatalf("test_cluster_connection must not be ReadOnlyHint=true")
		}
		if !def.descriptor.Annotations.OpenWorldHint {
			t.Fatalf("test_cluster_connection must have OpenWorldHint=true")
		}
	})
}

func TestMCPServerInProcessListAndCall(t *testing.T) {
	clusters := &stubClusters{}
	srv := New(stubAuth{perms: []string{"clusters.read", "workloads.write"}}, clusters)

	tools, err := srv.ListTools(context.Background())
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(tools) == 0 {
		t.Fatal("expected authorized tools")
	}

	ctx := model.WithAIContext(context.Background(), model.AIContext{
		Source:    model.ExecutionSourceAI,
		SessionID: "sess-1",
		RunID:     "run-1",
		Tool:      "scale_workload",
	})
	text, isErr, err := srv.CallTool(ctx, "scale_workload", map[string]any{
		"cluster_id": "c-1",
		"namespace":  "default",
		"kind":       "deployments",
		"name":       "web",
		"replicas":   3,
	})
	if err != nil || isErr || text == "" {
		t.Fatalf("CallTool failed: text=%q isErr=%v err=%v", text, isErr, err)
	}
	if clusters.scaled != 3 {
		t.Fatalf("expected scaled replicas=3, got %d", clusters.scaled)
	}
}
