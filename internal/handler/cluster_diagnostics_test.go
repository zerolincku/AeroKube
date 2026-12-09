package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"aero-kube/internal/model"

	"github.com/gin-gonic/gin"
)

type stubDiagnosticsService struct {
	lastDryRun     bool
	lastPSA        model.NamespacePSAInput
	lastNodeEvent  string
	lastClusterEvQ model.ClusterEventQuery
}

func (s *stubDiagnosticsService) GetClusterDiagnostics(_ context.Context, clusterID string) (model.ClusterDiagnostics, error) {
	return model.ClusterDiagnostics{ClusterID: clusterID, OverallStatus: "healthy"}, nil
}

func (s *stubDiagnosticsService) ListClusterEvents(_ context.Context, _ string, q model.ClusterEventQuery) (model.ClusterEventList, error) {
	s.lastClusterEvQ = q
	return model.ClusterEventList{
		Items:    []model.K8sEventItem{{Name: "ev-1", Namespace: "default", InvolvedKind: "Pod", InvolvedName: "web-0"}},
		Total:    1,
		Page:     1,
		PageSize: 50,
	}, nil
}

func (s *stubDiagnosticsService) ListNodeEvents(_ context.Context, _, nodeName string, _ model.EventQuery) (model.ClusterEventList, error) {
	s.lastNodeEvent = nodeName
	return model.ClusterEventList{
		Items:    []model.K8sEventItem{{Name: "ev-node", InvolvedKind: "Node", InvolvedName: nodeName}},
		Total:    1,
		Page:     1,
		PageSize: 50,
	}, nil
}

func (s *stubDiagnosticsService) ApplyNodeYAML(_ context.Context, _, nodeName string, in model.ResourceYAMLInput) (model.ClusterNodeDetail, error) {
	s.lastDryRun = in.DryRun
	return model.ClusterNodeDetail{ClusterNode: model.ClusterNode{Name: nodeName}, YAML: in.YAML}, nil
}

func (s *stubDiagnosticsService) PreviewNodeDrain(_ context.Context, _, nodeName string) (model.NodeDrainPreview, error) {
	return model.NodeDrainPreview{Node: nodeName, TotalPods: 2, EvictablePods: 1}, nil
}

func (s *stubDiagnosticsService) ResetNodeSSHHostKey(_ context.Context, _, _ string) (model.NodeSSHProfile, error) {
	return model.NodeSSHProfile{Saved: true, Host: "10.0.0.2", Port: 22, Username: "root", HasSecret: true}, nil
}

func (s *stubDiagnosticsService) GetNamespaceSummary(_ context.Context, _, _ string) (model.NamespaceResourceSummary, error) {
	return model.NamespaceResourceSummary{Pods: model.NamespaceResourceCount{Total: 5, Abnormal: 1}}, nil
}

func (s *stubDiagnosticsService) ApplyNamespaceYAML(_ context.Context, _, name string, in model.ResourceYAMLInput) (model.ClusterNamespaceDetail, error) {
	s.lastDryRun = in.DryRun
	return model.ClusterNamespaceDetail{ClusterNamespace: model.ClusterNamespace{Name: name}, YAML: in.YAML}, nil
}

func (s *stubDiagnosticsService) UpdateNamespacePSA(_ context.Context, _, name string, in model.NamespacePSAInput) (model.ClusterNamespaceDetail, error) {
	s.lastPSA = in
	return model.ClusterNamespaceDetail{ClusterNamespace: model.ClusterNamespace{Name: name, PSALabels: map[string]string{"pod-security.kubernetes.io/enforce": "restricted"}}}, nil
}

func TestRegisterDiagnosticsRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	clusters := r.Group("/api/v1/clusters")
	svc := &stubDiagnosticsService{}

	seenPerms := make(map[string]string)
	perm := func(code string) gin.HandlerFunc {
		return func(c *gin.Context) {
			seenPerms[c.Request.Method+" "+c.FullPath()] = code
			c.Next()
		}
	}
	RegisterDiagnosticsRoutes(clusters, perm, svc)

	cid := "bd80bd99-2ddf-4046-9011-ea58fdfa15d6"
	ctx := context.Background()

	cases := []struct {
		method   string
		path     string
		body     string
		wantPerm string
		check    func(t *testing.T, body string)
	}{
		{
			method: http.MethodGet, path: "/api/v1/clusters/" + cid + "/diagnostics",
			wantPerm: "clusters.read",
			check: func(t *testing.T, body string) {
				if !strings.Contains(body, `"overall_status":"healthy"`) {
					t.Fatalf("unexpected diagnostics body: %s", body)
				}
			},
		},
		{
			method: http.MethodGet, path: "/api/v1/clusters/" + cid + "/events?namespace=default&involved_kind=Pod",
			wantPerm: "clusters.read",
			check: func(t *testing.T, body string) {
				if svc.lastClusterEvQ.Namespace != "default" || svc.lastClusterEvQ.InvolvedKind != "Pod" || !strings.Contains(body, `"ev-1"`) {
					t.Fatalf("unexpected cluster events: q=%+v body=%s", svc.lastClusterEvQ, body)
				}
			},
		},
		{
			method: http.MethodGet, path: "/api/v1/clusters/" + cid + "/nodes/worker-1/events",
			wantPerm: "clusters.read",
			check: func(t *testing.T, body string) {
				if svc.lastNodeEvent != "worker-1" || !strings.Contains(body, `"ev-node"`) {
					t.Fatalf("unexpected node events: node=%q body=%s", svc.lastNodeEvent, body)
				}
			},
		},
		{
			method: http.MethodPut, path: "/api/v1/clusters/" + cid + "/nodes/worker-1/yaml?dry_run=true",
			body:     `{"yaml":"kind: Node\n"}`,
			wantPerm: "clusters.write",
			check: func(t *testing.T, body string) {
				if !svc.lastDryRun || !strings.Contains(body, `"worker-1"`) {
					t.Fatalf("expected dryRun=true on node yaml, got dryRun=%v body=%s", svc.lastDryRun, body)
				}
			},
		},
		{
			method: http.MethodGet, path: "/api/v1/clusters/" + cid + "/nodes/worker-1/drain-preview",
			wantPerm: "clusters.read",
			check: func(t *testing.T, body string) {
				if !strings.Contains(body, `"evictable_pods":1`) {
					t.Fatalf("unexpected drain preview body: %s", body)
				}
			},
		},
		{
			method: http.MethodPost, path: "/api/v1/clusters/" + cid + "/nodes/worker-1/ssh/reset-host-key",
			wantPerm: "nodes.ssh",
			check: func(t *testing.T, body string) {
				if !strings.Contains(body, `"saved":true`) {
					t.Fatalf("unexpected reset host key body: %s", body)
				}
			},
		},
		{
			method: http.MethodGet, path: "/api/v1/clusters/" + cid + "/namespaces/default/summary",
			wantPerm: "namespaces.read",
			check: func(t *testing.T, body string) {
				var sum model.NamespaceResourceSummary
				if err := json.Unmarshal([]byte(body), &sum); err != nil || sum.Pods.Total != 5 || sum.Pods.Abnormal != 1 {
					t.Fatalf("unexpected summary body: err=%v body=%s", err, body)
				}
			},
		},
		{
			method: http.MethodPut, path: "/api/v1/clusters/" + cid + "/namespaces/default/yaml?dry_run=1",
			body:     `{"yaml":"kind: Namespace\n"}`,
			wantPerm: "namespaces.write",
			check: func(t *testing.T, body string) {
				if !svc.lastDryRun || !strings.Contains(body, `"default"`) {
					t.Fatalf("expected dryRun=true on namespace yaml, got dryRun=%v body=%s", svc.lastDryRun, body)
				}
			},
		},
		{
			method: http.MethodPut, path: "/api/v1/clusters/" + cid + "/namespaces/default/psa",
			body:     `{"enforce":"restricted"}`,
			wantPerm: "namespaces.write",
			check: func(t *testing.T, body string) {
				if svc.lastPSA.Enforce == nil || *svc.lastPSA.Enforce != "restricted" || !strings.Contains(body, "pod-security.kubernetes.io/enforce") {
					t.Fatalf("unexpected PSA response: psa=%+v body=%s", svc.lastPSA, body)
				}
			},
		},
	}

	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(ctx, tc.method, tc.path, strings.NewReader(tc.body))
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s returned %d: %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
		tc.check(t, rec.Body.String())
	}

	if len(seenPerms) != 9 {
		t.Fatalf("expected 9 route permissions recorded, got %d: %+v", len(seenPerms), seenPerms)
	}
	expectedPerms := map[string]string{
		"GET /api/v1/clusters/:clusterId/diagnostics":                         "clusters.read",
		"GET /api/v1/clusters/:clusterId/events":                              "clusters.read",
		"GET /api/v1/clusters/:clusterId/nodes/:nodeName/events":              "clusters.read",
		"PUT /api/v1/clusters/:clusterId/nodes/:nodeName/yaml":                "clusters.write",
		"GET /api/v1/clusters/:clusterId/nodes/:nodeName/drain-preview":       "clusters.read",
		"POST /api/v1/clusters/:clusterId/nodes/:nodeName/ssh/reset-host-key": "nodes.ssh",
		"GET /api/v1/clusters/:clusterId/namespaces/:name/summary":            "namespaces.read",
		"PUT /api/v1/clusters/:clusterId/namespaces/:name/yaml":               "namespaces.write",
		"PUT /api/v1/clusters/:clusterId/namespaces/:name/psa":                "namespaces.write",
	}
	for route, want := range expectedPerms {
		if got := seenPerms[route]; got != want {
			t.Fatalf("route %s permission = %q, want %q", route, got, want)
		}
	}
}
