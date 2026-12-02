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

type stubClusterService struct {
	ClusterPlatformService
	listResult     model.ClusterListResult
	topologyResult model.WorkloadTopology
	metricsResult  model.NodeMetricsSnapshot
	crdResult      model.RBACPage[model.CRDItem]
	scopesResult   []model.RoleClusterScope
}

func (s *stubClusterService) List(context.Context, model.ClusterQuery) (model.ClusterListResult, error) {
	return s.listResult, nil
}

func (s *stubClusterService) GetWorkloadTopology(context.Context, string, string, string, string) (model.WorkloadTopology, error) {
	return s.topologyResult, nil
}

func (s *stubClusterService) GetNodeMetrics(context.Context, string) (model.NodeMetricsSnapshot, error) {
	return s.metricsResult, nil
}

func (s *stubClusterService) ListCRDs(context.Context, string, model.CRDQuery) (model.RBACPage[model.CRDItem], error) {
	return s.crdResult, nil
}

func (s *stubClusterService) ListRoleClusterScopes(context.Context, string) ([]model.RoleClusterScope, error) {
	return s.scopesResult, nil
}

func (s *stubClusterService) ReplaceRoleClusterScopes(_ context.Context, roleID string, input model.RoleClusterScopesUpdateInput) ([]model.RoleClusterScope, error) {
	out := make([]model.RoleClusterScope, 0, len(input.Items))
	for _, item := range input.Items {
		out = append(out, model.RoleClusterScope{
			RoleID:      roleID,
			ClusterID:   item.ClusterID,
			Namespace:   item.Namespace,
			AccessLevel: item.AccessLevel,
		})
	}
	s.scopesResult = out
	return out, nil
}

func setupClusterTestRouter(svc ClusterPlatformService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api/v1")
	noop := func(c *gin.Context) { c.Next() }
	h := NewClusterHandler(svc)
	h.Register(api, noop, func(string) gin.HandlerFunc { return noop })
	return r
}

func TestClusterHandlerCoreEndpoints(t *testing.T) {
	clusterID := "bd80bd99-2ddf-4046-9011-ea58fdfa15d6"
	svc := &stubClusterService{
		listResult: model.ClusterListResult{
			Items: []model.Cluster{{ID: clusterID, Code: "dev-113", Name: "Dev Cluster"}},
			Total: 1,
		},
		topologyResult: model.WorkloadTopology{
			RootID: "Deployment/default/demo-app",
			Nodes:  []model.TopologyNode{{ID: "Deployment/default/demo-app", Kind: "Deployment", Name: "demo-app", Layer: 2}},
			Edges:  []model.TopologyEdge{},
		},
		metricsResult: model.NodeMetricsSnapshot{
			Available: true,
			Items:     map[string]model.NodeUsageMetric{"k3s-master": {Name: "k3s-master", CPUMilli: 500}},
		},
		crdResult: model.RBACPage[model.CRDItem]{
			Items: []model.CRDItem{{Name: "helmcharts.helm.cattle.io", Kind: "HelmChart"}},
			Total: 1,
		},
	}
	router := setupClusterTestRouter(svc)

	// 1. Invalid cluster UUID rejected with 400
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/clusters/not-a-uuid/metrics/nodes", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid UUID, got %d", rec.Code)
	}

	// 2. List clusters
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/clusters?page=1&page_size=20", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "dev-113") {
		t.Fatalf("expected 200 with dev-113, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Workload topology endpoint
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/clusters/"+clusterID+"/namespaces/default/workloads/deployments/demo-app/topology", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for topology, got %d: %s", rec.Code, rec.Body.String())
	}
	var topo model.WorkloadTopology
	if err := json.Unmarshal(rec.Body.Bytes(), &topo); err != nil {
		t.Fatalf("failed to decode topology response: %v", err)
	}
	if topo.RootID != "Deployment/default/demo-app" || len(topo.Nodes) != 1 {
		t.Fatalf("unexpected topology payload: %+v", topo)
	}

	// 4. Node metrics endpoint
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/clusters/"+clusterID+"/metrics/nodes", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "k3s-master") {
		t.Fatalf("expected 200 with k3s-master metric, got %d: %s", rec.Code, rec.Body.String())
	}

	// 5. CRDs endpoint
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/clusters/"+clusterID+"/crds?page=1&page_size=20", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "HelmChart") {
		t.Fatalf("expected 200 with HelmChart CRD, got %d: %s", rec.Code, rec.Body.String())
	}

	// 6. Role cluster scopes GET / PUT endpoints
	roleID := "11111111-2222-4333-8444-555555555555"
	putBody := `{"items":[{"cluster_id":"` + clusterID + `","namespace":"default","access_level":"write"}]}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/v1/rbac/roles/"+roleID+"/cluster-scopes", strings.NewReader(putBody))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"access_level":"write"`) {
		t.Fatalf("expected 200 on PUT role cluster-scopes, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/rbac/roles/"+roleID+"/cluster-scopes", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"namespace":"default"`) {
		t.Fatalf("expected 200 on GET role cluster-scopes, got %d: %s", rec.Code, rec.Body.String())
	}
}
