package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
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
	nodeDetail   model.ClusterNodeDetail
	scaled       int32
	lastLogQuery model.PodLogsQuery
	lastApply    model.ApplyYAMLInput
	lastCRDQuery model.CRDQuery
	lastRollback string
	deletedKind  string
	deletedName  string
}

func (c *stubClusters) GetNode(_ context.Context, _, _ string) (model.ClusterNodeDetail, error) {
	return c.nodeDetail, nil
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

func (c *stubClusters) GetClusterDiagnostics(_ context.Context, cid string) (model.ClusterDiagnostics, error) {
	return model.ClusterDiagnostics{ClusterID: cid, OverallStatus: "healthy"}, nil
}

func (c *stubClusters) ListClusterEvents(_ context.Context, _ string, _ model.ClusterEventQuery) (model.ClusterEventList, error) {
	return model.ClusterEventList{Items: []model.K8sEventItem{{Name: "ev-cluster"}}, Total: 1}, nil
}

func (c *stubClusters) ListNodeEvents(_ context.Context, _, node string, _ model.EventQuery) (model.ClusterEventList, error) {
	return model.ClusterEventList{Items: []model.K8sEventItem{{Name: "ev-node", InvolvedName: node}}, Total: 1}, nil
}

func (c *stubClusters) PreviewNodeDrain(_ context.Context, _, node string) (model.NodeDrainPreview, error) {
	return model.NodeDrainPreview{Node: node, EvictablePods: 2}, nil
}

func (c *stubClusters) GetVolumeSnapshotStatus(_ context.Context, _ string) (model.VolumeSnapshotStatus, error) {
	return model.VolumeSnapshotStatus{Installed: true, VolumeSnapshotVersion: "v1"}, nil
}

func (c *stubClusters) GetCRD(_ context.Context, _, name string) (model.CRDDetail, error) {
	return model.CRDDetail{CRDItem: model.CRDItem{Name: name}}, nil
}

func (c *stubClusters) DeleteCRD(_ context.Context, _, name string) error {
	c.deletedKind, c.deletedName = "CRD", name
	return nil
}

func (c *stubClusters) ListHelmReleases(_ context.Context, _, _ string, _ model.ResourceListQuery) (model.RBACPage[model.HelmReleaseItem], error) {
	return model.RBACPage[model.HelmReleaseItem]{Items: []model.HelmReleaseItem{{Name: "nginx"}}, Total: 1}, nil
}

func (c *stubClusters) GetHelmRelease(_ context.Context, _, _, rel string) (model.HelmReleaseDetail, error) {
	return model.HelmReleaseDetail{HelmReleaseItem: model.HelmReleaseItem{Name: rel, Revision: 2}}, nil
}

func (c *stubClusters) RollbackHelmRelease(_ context.Context, _, _, rel string, in model.HelmReleaseRollbackInput) (model.HelmReleaseDetail, error) {
	return model.HelmReleaseDetail{HelmReleaseItem: model.HelmReleaseItem{Name: rel, Revision: in.Revision}}, nil
}

func (c *stubClusters) UninstallHelmRelease(_ context.Context, _, _, rel string) error {
	c.deletedKind, c.deletedName = "HelmRelease", rel
	return nil
}

func (c *stubClusters) RerunJob(_ context.Context, _, _, name string) (model.WorkloadItem, error) {
	return model.WorkloadItem{Name: name + "-rerun", Kind: "jobs"}, nil
}

func (c *stubClusters) CleanupJobs(_ context.Context, _, _ string, _ model.JobCleanupInput) (model.JobCleanupResult, error) {
	return model.JobCleanupResult{DeletedCount: 3}, nil
}

func (c *stubClusters) RollbackWorkload(_ context.Context, _, _, kind, name string, _ model.WorkloadRollbackInput) (model.WorkloadItem, error) {
	c.lastRollback = kind + "/" + name
	return model.WorkloadItem{Kind: kind, Name: name}, nil
}

func (c *stubClusters) ApplyClusterYAML(_ context.Context, _ string, in model.ApplyYAMLInput) (model.ApplyYAMLResult, error) {
	c.lastApply = in
	return model.ApplyYAMLResult{DryRun: in.DryRun}, nil
}

func (c *stubClusters) ListPVs(_ context.Context, _ string, _ model.ResourceListQuery) (model.RBACPage[model.PVItem], error) {
	return model.RBACPage[model.PVItem]{Items: []model.PVItem{{Name: "pv-1"}}, Total: 1}, nil
}

func (c *stubClusters) GetPV(_ context.Context, _, name string) (model.PVDetail, error) {
	return model.PVDetail{PVItem: model.PVItem{Name: name}}, nil
}

func (c *stubClusters) ListVolumeSnapshots(_ context.Context, _, _ string, _ model.ResourceListQuery) (model.RBACPage[model.VolumeSnapshotItem], error) {
	return model.RBACPage[model.VolumeSnapshotItem]{Items: []model.VolumeSnapshotItem{{Name: "snap-1"}}, Total: 1}, nil
}

func (c *stubClusters) GetVolumeSnapshot(_ context.Context, _, _, name string) (model.VolumeSnapshotDetail, error) {
	return model.VolumeSnapshotDetail{VolumeSnapshotItem: model.VolumeSnapshotItem{Name: name}}, nil
}

func (c *stubClusters) ListCSIDrivers(_ context.Context, _ string, _ model.ResourceListQuery) (model.RBACPage[model.CSIDriverItem], error) {
	return model.RBACPage[model.CSIDriverItem]{Items: []model.CSIDriverItem{{Name: "ebs.csi.aws.com"}}, Total: 1}, nil
}

func (c *stubClusters) ListHPAs(_ context.Context, _, _ string, _ model.ResourceListQuery) (model.RBACPage[model.HPAItem], error) {
	return model.RBACPage[model.HPAItem]{Items: []model.HPAItem{{Name: "web-hpa"}}, Total: 1}, nil
}

func (c *stubClusters) GetHPA(_ context.Context, _, _, name string) (model.HPADetail, error) {
	return model.HPADetail{HPAItem: model.HPAItem{Name: name}}, nil
}

func (c *stubClusters) ListPDBs(_ context.Context, _, _ string, _ model.ResourceListQuery) (model.RBACPage[model.PDBItem], error) {
	return model.RBACPage[model.PDBItem]{Items: []model.PDBItem{{Name: "web-pdb"}}, Total: 1}, nil
}

func (c *stubClusters) GetPDB(_ context.Context, _, _, name string) (model.PDBDetail, error) {
	return model.PDBDetail{PDBItem: model.PDBItem{Name: name}}, nil
}

func (c *stubClusters) ListEndpointSlices(_ context.Context, _, _ string, _ model.ResourceListQuery) (model.RBACPage[model.EndpointSliceItem], error) {
	return model.RBACPage[model.EndpointSliceItem]{Items: []model.EndpointSliceItem{{Name: "es-1"}}, Total: 1}, nil
}

func (c *stubClusters) ListNetworkPolicies(_ context.Context, _, _ string, _ model.ResourceListQuery) (model.RBACPage[model.NetworkPolicyItem], error) {
	return model.RBACPage[model.NetworkPolicyItem]{Items: []model.NetworkPolicyItem{{Name: "np-1"}}, Total: 1}, nil
}

func (c *stubClusters) DeleteNetworkPolicy(_ context.Context, _, _, name string) error {
	c.deletedKind, c.deletedName = "NetworkPolicy", name
	return nil
}

func (c *stubClusters) ListK8sClusterRoles(_ context.Context, _ string, _ model.ResourceListQuery) (model.RBACPage[model.K8sRoleItem], error) {
	return model.RBACPage[model.K8sRoleItem]{Items: []model.K8sRoleItem{{Name: "view"}}, Total: 1}, nil
}

func (c *stubClusters) GetK8sClusterRole(_ context.Context, _, name string) (model.K8sRoleDetail, error) {
	return model.K8sRoleDetail{K8sRoleItem: model.K8sRoleItem{Name: name}}, nil
}

func (c *stubClusters) ListPriorityClasses(_ context.Context, _ string, _ model.ResourceListQuery) (model.RBACPage[model.PriorityClassItem], error) {
	return model.RBACPage[model.PriorityClassItem]{Items: []model.PriorityClassItem{{Name: "high"}}, Total: 1}, nil
}

func (c *stubClusters) ListGRPCRoutes(_ context.Context, _, _ string, _ model.ResourceListQuery) (model.RBACPage[model.GRPCRouteItem], error) {
	return model.RBACPage[model.GRPCRouteItem]{Items: []model.GRPCRouteItem{{Name: "grpc-1"}}, Total: 1}, nil
}

func (c *stubClusters) DeleteHPA(_ context.Context, _, _, name string) error {
	c.deletedKind, c.deletedName = "HPA", name
	return nil
}

func (c *stubClusters) DeletePV(_ context.Context, _, name string) error {
	c.deletedKind, c.deletedName = "PV", name
	return nil
}

func (c *stubClusters) DeleteSecret(_ context.Context, _, _, name string) error {
	c.deletedKind, c.deletedName = "Secret", name
	return nil
}

func (c *stubClusters) UpdateConfigMapData(_ context.Context, _, namespace, name string, _ model.ResourceDataInput) (model.ConfigMapDetail, error) {
	return model.ConfigMapDetail{ConfigMapItem: model.ConfigMapItem{Name: name, Namespace: namespace}}, nil
}

func (c *stubClusters) ListCRDs(_ context.Context, _ string, query model.CRDQuery) (model.RBACPage[model.CRDItem], error) {
	c.lastCRDQuery = query
	return model.RBACPage[model.CRDItem]{Items: []model.CRDItem{{Name: "apps.example.io"}}, Total: 1}, nil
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

func TestMCPGetNodeIncludesImagesSourceNote(t *testing.T) {
	clusters := &stubClusters{
		nodeDetail: model.ClusterNodeDetail{
			ClusterNode: model.ClusterNode{Name: "node-1", Status: "Ready"},
			Images: []model.NodeImage{
				{Names: []string{"docker.io/library/nginx:1.27"}, SizeBytes: 188000000},
			},
		},
	}
	srv := New(stubAuth{perms: []string{"clusters.read"}}, clusters)
	def, ok := srv.toolMap["get_node"]
	if !ok || !strings.Contains(def.descriptor.Description, "Node.status.images") {
		t.Fatalf("expected get_node description to explain Node.status.images source, got %q", def.descriptor.Description)
	}
	res := srv.callTool(context.Background(), "get_node", json.RawMessage(`{"cluster_id":"c-1","node_name":"node-1"}`))
	if res.IsError || len(res.Content) == 0 {
		t.Fatalf("unexpected get_node error: %+v", res)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(res.Content[0].Text), &payload); err != nil {
		t.Fatalf("unmarshal get_node output: %v", err)
	}
	if payload["images_source"] != "kubelet:node.status.images" {
		t.Fatalf("unexpected images_source: %v", payload["images_source"])
	}
	note, _ := payload["images_note"].(string)
	if !strings.Contains(note, "nodeStatusMaxImages") || !strings.Contains(note, "crictl") {
		t.Fatalf("expected images_note to mention kubelet cap and crictl fallback, got %q", note)
	}
	imgs, _ := payload["images"].([]any)
	if len(imgs) != 1 {
		t.Fatalf("expected 1 image in get_node output, got %+v", payload["images"])
	}
}

func TestMCPR3R4ToolsAndRBAC(t *testing.T) {
	allPerms := []string{
		"clusters.read", "clusters.write",
		"workloads.read", "workloads.write",
		"resources.read", "resources.write", "resources.secrets.write",
	}
	clusters := &stubClusters{}
	srv := New(stubAuth{perms: allPerms}, clusters)

	// Verify all expected R3/R4 tools are registered and round-trip cleanly.
	calls := []struct {
		name string
		args map[string]any
		want string
	}{
		{"get_cluster_diagnostics", map[string]any{"cluster_id": "c1"}, "healthy"},
		{"list_cluster_events", map[string]any{"cluster_id": "c1"}, "ev-cluster"},
		{"list_node_events", map[string]any{"cluster_id": "c1", "node_name": "n1"}, "ev-node"},
		{"preview_node_drain", map[string]any{"cluster_id": "c1", "node_name": "n1"}, `"evictable_pods":2`},
		{"get_volumesnapshot_status", map[string]any{"cluster_id": "c1"}, `"installed":true`},
		{"get_crd", map[string]any{"cluster_id": "c1", "crd_name": "apps.example.io"}, "apps.example.io"},
		{"delete_crd", map[string]any{"cluster_id": "c1", "crd_name": "apps.example.io"}, `"deleted":true`},
		{"list_helm_releases", map[string]any{"cluster_id": "c1", "namespace": "default"}, "nginx"},
		{"get_helm_release", map[string]any{"cluster_id": "c1", "namespace": "default", "release_name": "nginx"}, `"revision":2`},
		{"rollback_helm_release", map[string]any{"cluster_id": "c1", "namespace": "default", "release_name": "nginx", "revision": 1}, `"revision":1`},
		{"uninstall_helm_release", map[string]any{"cluster_id": "c1", "namespace": "default", "release_name": "nginx"}, `"deleted":true`},
		{"rerun_job", map[string]any{"cluster_id": "c1", "namespace": "default", "name": "j1"}, "j1-rerun"},
		{"cleanup_jobs", map[string]any{"cluster_id": "c1", "namespace": "default"}, `"deleted_count":3`},
		{"rollback_workload", map[string]any{"cluster_id": "c1", "namespace": "default", "kind": "statefulsets", "name": "db", "revision": 1}, "statefulsets"},
		{"list_pvs", map[string]any{"cluster_id": "c1"}, "pv-1"},
		{"get_pv", map[string]any{"cluster_id": "c1", "name": "pv-1"}, "pv-1"},
		{"list_volumesnapshots", map[string]any{"cluster_id": "c1", "namespace": "default"}, "snap-1"},
		{"get_volumesnapshot", map[string]any{"cluster_id": "c1", "namespace": "default", "name": "snap-1"}, "snap-1"},
		{"list_csidrivers", map[string]any{"cluster_id": "c1"}, "ebs.csi.aws.com"},
		{"list_hpas", map[string]any{"cluster_id": "c1", "namespace": "default"}, "web-hpa"},
		{"get_hpa", map[string]any{"cluster_id": "c1", "namespace": "default", "name": "web-hpa"}, "web-hpa"},
		{"list_pdbs", map[string]any{"cluster_id": "c1", "namespace": "default"}, "web-pdb"},
		{"get_pdb", map[string]any{"cluster_id": "c1", "namespace": "default", "name": "web-pdb"}, "web-pdb"},
		{"list_k8s_rbac", map[string]any{"cluster_id": "c1", "kind": "clusterroles"}, "view"},
		{"get_k8s_rbac", map[string]any{"cluster_id": "c1", "kind": "clusterroles", "name": "view"}, "view"},
		{"list_governance_resources", map[string]any{"cluster_id": "c1", "kind": "priorityclasses"}, "high"},
		{"list_resources", map[string]any{"cluster_id": "c1", "namespace": "default", "kind": "grpcroute"}, "grpc-1"},
		{"list_resources", map[string]any{"cluster_id": "c1", "namespace": "default", "kind": "endpointslice"}, "es-1"},
		{"delete_resource", map[string]any{"cluster_id": "c1", "namespace": "default", "kind": "networkpolicy", "name": "np-1"}, `"deleted":true`},
	}

	for _, tc := range calls {
		text, isErr, err := srv.CallTool(context.Background(), tc.name, tc.args)
		if err != nil || isErr || !strings.Contains(text, tc.want) {
			t.Fatalf("CallTool(%s) failed: text=%q isErr=%v err=%v want=%q", tc.name, text, isErr, err, tc.want)
		}
	}

	// Read-only EndpointSlice cannot be deleted via delete_resource
	_, isErr, _ := srv.CallTool(context.Background(), "delete_resource", map[string]any{
		"cluster_id": "c1", "namespace": "default", "kind": "endpointslices", "name": "es-1",
	})
	if !isErr {
		t.Fatalf("expected delete_resource on endpointslices to fail as read-only")
	}

	// apply_cluster_yaml supports optional dry_run=true
	_, isErr, err := srv.CallTool(context.Background(), "apply_cluster_yaml", map[string]any{
		"cluster_id": "c1", "yaml": "kind: ConfigMap", "dry_run": true,
	})
	if err != nil || isErr || !clusters.lastApply.DryRun {
		t.Fatalf("expected apply_cluster_yaml dry_run=true forwarded, got isErr=%v err=%v dryRun=%v", isErr, err, clusters.lastApply.DryRun)
	}

	// Per-kind RBAC inside list_resources/delete_resource denies resources.read-only user from reading PVs or deleting Secrets
	resOnlySrv := New(stubAuth{perms: []string{"resources.read", "resources.write"}}, clusters)
	_, isErr, _ = resOnlySrv.CallTool(context.Background(), "list_resources", map[string]any{
		"cluster_id": "c1", "kind": "pvs",
	})
	if !isErr {
		t.Fatalf("expected resources.read-only user to be denied list_resources(kind=pvs) needing clusters.read")
	}
	_, isErr, _ = resOnlySrv.CallTool(context.Background(), "delete_resource", map[string]any{
		"cluster_id": "c1", "namespace": "default", "kind": "secrets", "name": "s1",
	})
	if !isErr {
		t.Fatalf("expected resources.write-only user to be denied delete_resource(kind=secrets) needing resources.secrets.write")
	}

	// list_crds forwards optional group and scope filters
	text, isErr, err := srv.CallTool(context.Background(), "list_crds", map[string]any{
		"cluster_id": "c1", "search": "app", "group": "example.io", "scope": "Namespaced",
	})
	if err != nil || isErr || !strings.Contains(text, "apps.example.io") ||
		clusters.lastCRDQuery.Group != "example.io" || clusters.lastCRDQuery.Scope != "Namespaced" {
		t.Fatalf("unexpected list_crds result or forwarded query: text=%q isErr=%v err=%v q=%+v", text, isErr, err, clusters.lastCRDQuery)
	}
}

func TestMCPMultiPermissionResourceToolsAndConfigMapPerm(t *testing.T) {
	hasTool := func(tools []ToolDescriptor, name string) bool {
		for _, td := range tools {
			if td.Name == name {
				return true
			}
		}
		return false
	}

	clusters := &stubClusters{}

	// 1. rbac.users.read-only sees none of list_resources / get_resource / delete_resource
	rbacOnlySrv := New(stubAuth{perms: []string{"rbac.users.read"}}, clusters)
	rbacTools, err := rbacOnlySrv.ListTools(context.Background())
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	for _, toolName := range []string{"list_resources", "get_resource", "delete_resource"} {
		if hasTool(rbacTools, toolName) {
			t.Fatalf("rbac.users.read-only user must not see %s", toolName)
		}
	}

	// 2. workloads.*-only sees list_resources/get_resource/delete_resource, succeeds on HPAs, denied on Services/PVs and update_configmap_data
	wkOnlySrv := New(stubAuth{perms: []string{"workloads.read", "workloads.write"}}, clusters)
	wkTools, _ := wkOnlySrv.ListTools(context.Background())
	for _, toolName := range []string{"list_resources", "get_resource", "delete_resource"} {
		if !hasTool(wkTools, toolName) {
			t.Fatalf("workloads.* user must see %s", toolName)
		}
	}
	if hasTool(wkTools, "update_configmap_data") {
		t.Fatalf("workloads.write-only user must not see update_configmap_data (requires resources.write)")
	}
	if text, isErr, err := wkOnlySrv.CallTool(context.Background(), "list_resources", map[string]any{
		"cluster_id": "c1", "namespace": "default", "kind": "hpas",
	}); err != nil || isErr || !strings.Contains(text, "web-hpa") {
		t.Fatalf("expected workloads.read user to list HPAs via list_resources, got text=%q isErr=%v err=%v", text, isErr, err)
	}
	if text, isErr, err := wkOnlySrv.CallTool(context.Background(), "get_resource", map[string]any{
		"cluster_id": "c1", "namespace": "default", "kind": "hpas", "name": "web-hpa",
	}); err != nil || isErr || !strings.Contains(text, "web-hpa") {
		t.Fatalf("expected workloads.read user to get HPA via get_resource, got text=%q isErr=%v err=%v", text, isErr, err)
	}
	if _, isErr, err := wkOnlySrv.CallTool(context.Background(), "delete_resource", map[string]any{
		"cluster_id": "c1", "namespace": "default", "kind": "hpas", "name": "web-hpa",
	}); err != nil || isErr {
		t.Fatalf("expected workloads.write user to delete HPA via delete_resource, got isErr=%v err=%v", isErr, err)
	}
	if _, isErr, _ := wkOnlySrv.CallTool(context.Background(), "list_resources", map[string]any{
		"cluster_id": "c1", "namespace": "default", "kind": "services",
	}); !isErr {
		t.Fatalf("expected workloads.read-only user to be denied list_resources(kind=services)")
	}
	if _, isErr, _ := wkOnlySrv.CallTool(context.Background(), "update_configmap_data", map[string]any{
		"cluster_id": "c1", "namespace": "default", "name": "cm1", "data": map[string]any{"k": "v"},
	}); !isErr {
		t.Fatalf("expected workloads.write-only user to be denied update_configmap_data")
	}

	// 3. clusters.*-only sees list_resources/get_resource/delete_resource, succeeds on PVs, denied on HPAs
	clsOnlySrv := New(stubAuth{perms: []string{"clusters.read", "clusters.write"}}, clusters)
	clsTools, _ := clsOnlySrv.ListTools(context.Background())
	for _, toolName := range []string{"list_resources", "get_resource", "delete_resource"} {
		if !hasTool(clsTools, toolName) {
			t.Fatalf("clusters.* user must see %s", toolName)
		}
	}
	if text, isErr, err := clsOnlySrv.CallTool(context.Background(), "list_resources", map[string]any{
		"cluster_id": "c1", "kind": "pvs",
	}); err != nil || isErr || !strings.Contains(text, "pv-1") {
		t.Fatalf("expected clusters.read user to list PVs via list_resources, got text=%q isErr=%v err=%v", text, isErr, err)
	}
	if _, isErr, err := clsOnlySrv.CallTool(context.Background(), "delete_resource", map[string]any{
		"cluster_id": "c1", "kind": "pvs", "name": "pv-1",
	}); err != nil || isErr {
		t.Fatalf("expected clusters.write user to delete PV via delete_resource, got isErr=%v err=%v", isErr, err)
	}
	if _, isErr, _ := clsOnlySrv.CallTool(context.Background(), "list_resources", map[string]any{
		"cluster_id": "c1", "namespace": "default", "kind": "hpas",
	}); !isErr {
		t.Fatalf("expected clusters.read-only user to be denied list_resources(kind=hpas)")
	}

	// 4. resources.secrets.write-only sees delete_resource (not list_resources), deletes secrets, denied on services
	secWriteOnlySrv := New(stubAuth{perms: []string{"resources.secrets.write"}}, clusters)
	secTools, _ := secWriteOnlySrv.ListTools(context.Background())
	if !hasTool(secTools, "delete_resource") || hasTool(secTools, "list_resources") {
		t.Fatalf("unexpected tools for resources.secrets.write-only user: %+v", secTools)
	}
	if _, isErr, err := secWriteOnlySrv.CallTool(context.Background(), "delete_resource", map[string]any{
		"cluster_id": "c1", "namespace": "default", "kind": "secrets", "name": "sec-1",
	}); err != nil || isErr {
		t.Fatalf("expected resources.secrets.write user to delete Secret via delete_resource, got isErr=%v err=%v", isErr, err)
	}
	if _, isErr, _ := secWriteOnlySrv.CallTool(context.Background(), "delete_resource", map[string]any{
		"cluster_id": "c1", "namespace": "default", "kind": "services", "name": "svc-1",
	}); !isErr {
		t.Fatalf("expected resources.secrets.write-only user to be denied delete_resource(kind=services)")
	}

	// 5. resources.write user succeeds on update_configmap_data
	resWriteSrv := New(stubAuth{perms: []string{"resources.write"}}, clusters)
	if text, isErr, err := resWriteSrv.CallTool(context.Background(), "update_configmap_data", map[string]any{
		"cluster_id": "c1", "namespace": "default", "name": "cm1", "data": map[string]any{"k": "v"},
	}); err != nil || isErr || !strings.Contains(text, "cm1") {
		t.Fatalf("expected resources.write user to update ConfigMap data, got text=%q isErr=%v err=%v", text, isErr, err)
	}
}
