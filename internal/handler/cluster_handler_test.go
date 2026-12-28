package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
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
	nodeDetail     model.ClusterNodeDetail
	topologyResult model.WorkloadTopology
	metricsResult  model.NodeMetricsSnapshot
	crdResult      model.RBACPage[model.CRDItem]
	scopesResult   []model.RoleClusterScope
}

func (s *stubClusterService) List(context.Context, model.ClusterQuery) (model.ClusterListResult, error) {
	return s.listResult, nil
}

func (s *stubClusterService) GetNode(context.Context, string, string) (model.ClusterNodeDetail, error) {
	return s.nodeDetail, nil
}

func (s *stubClusterService) GetWorkloadTopology(context.Context, string, string, string, string) (model.WorkloadTopology, error) {
	return s.topologyResult, nil
}

func (s *stubClusterService) GetPodTopology(context.Context, string, string, string) (model.WorkloadTopology, error) {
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

func (s *stubClusterService) ListNodeSSHFiles(_ context.Context, _, _, dirPath string) (model.RemoteFileListResult, error) {
	return model.RemoteFileListResult{
		Path: dirPath,
		Items: []model.RemoteFileEntry{
			{Name: "hosts", Path: "/etc/hosts", Mode: "-rw-r--r--", Size: 128},
		},
	}, nil
}

func (s *stubClusterService) UploadNodeSSHFile(_ context.Context, _, _, destDir, fileName string, reader io.Reader, _ int64) (model.RemoteFileUploadResult, error) {
	n, err := io.Copy(io.Discard, reader)
	return model.RemoteFileUploadResult{Path: destDir + "/" + fileName, Size: n}, err
}

func (s *stubClusterService) DownloadNodeSSHFile(_ context.Context, _, _, _ string, writer io.Writer) (string, error) {
	_, err := writer.Write([]byte("node-file-data"))
	return "hosts", err
}

func (s *stubClusterService) ListPodFiles(_ context.Context, _, _, _, _, dirPath string) (model.RemoteFileListResult, error) {
	return model.RemoteFileListResult{
		Path: dirPath,
		Items: []model.RemoteFileEntry{
			{Name: "app.log", Path: "/var/log/app.log", Mode: "-rw-r--r--", Size: 64},
		},
	}, nil
}

func (s *stubClusterService) UploadPodFile(_ context.Context, _, _, _, _, destDir, fileName string, reader io.Reader, _ int64) (model.RemoteFileUploadResult, error) {
	n, err := io.Copy(io.Discard, reader)
	return model.RemoteFileUploadResult{Path: destDir + "/" + fileName, Size: n}, err
}

func (s *stubClusterService) DownloadPodFile(_ context.Context, _, _, _, _, _ string, writer io.Writer) (string, error) {
	_, err := writer.Write([]byte("pod-file-data"))
	return "app.log", err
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
			Items: []model.Cluster{{ID: clusterID, Code: "demo-cluster", Name: "Dev Cluster"}},
			Total: 1,
		},
		nodeDetail: model.ClusterNodeDetail{
			ClusterNode: model.ClusterNode{
				Name:             "k3s-master",
				Roles:            []string{"control-plane"},
				Status:           "Ready",
				InternalIP:       "10.0.0.10",
				OSImage:          "Ubuntu 24.04 LTS",
				OperatingSystem:  "linux",
				KernelVersion:    "6.8.0",
				ContainerRuntime: "containerd://1.7.20",
				KubeletVersion:   "v1.31.2",
				KubeProxyVersion: "v1.31.2",
				Architecture:     "amd64",
			},
			YAML: "apiVersion: v1\nkind: Node\n",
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

	ctx := context.Background()

	// 1. Invalid cluster UUID rejected with 400
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/clusters/not-a-uuid/metrics/nodes", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid UUID, got %d", rec.Code)
	}

	// 2. List clusters
	rec = httptest.NewRecorder()
	req = httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/clusters?page=1&page_size=20", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "demo-cluster") {
		t.Fatalf("expected 200 with demo-cluster, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Workload topology endpoint
	rec = httptest.NewRecorder()
	req = httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/clusters/"+clusterID+"/namespaces/default/workloads/deployments/demo-app/topology", nil)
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

	// 3b. Pod topology endpoint
	rec = httptest.NewRecorder()
	req = httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/clusters/"+clusterID+"/namespaces/default/pods/demo-pod/topology", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for pod topology, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Node metrics endpoint
	rec = httptest.NewRecorder()
	req = httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/clusters/"+clusterID+"/metrics/nodes", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "k3s-master") {
		t.Fatalf("expected 200 with k3s-master metric, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4b. Node detail endpoint
	rec = httptest.NewRecorder()
	req = httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/clusters/"+clusterID+"/nodes/k3s-master", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"operating_system":"linux"`) || !strings.Contains(rec.Body.String(), `"kube_proxy_version":"v1.31.2"`) {
		t.Fatalf("expected 200 with node detail payload, got %d: %s", rec.Code, rec.Body.String())
	}

	// 5. CRDs endpoint
	rec = httptest.NewRecorder()
	req = httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/clusters/"+clusterID+"/crds?page=1&page_size=20", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "HelmChart") {
		t.Fatalf("expected 200 with HelmChart CRD, got %d: %s", rec.Code, rec.Body.String())
	}

	// 6. Role cluster scopes GET / PUT endpoints
	roleID := "11111111-2222-4333-8444-555555555555"
	putBody := `{"items":[{"cluster_id":"` + clusterID + `","namespace":"default","access_level":"write"}]}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequestWithContext(ctx, http.MethodPut, "/api/v1/rbac/roles/"+roleID+"/cluster-scopes", strings.NewReader(putBody))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"access_level":"write"`) {
		t.Fatalf("expected 200 on PUT role cluster-scopes, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/rbac/roles/"+roleID+"/cluster-scopes", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"namespace":"default"`) {
		t.Fatalf("expected 200 on GET role cluster-scopes, got %d: %s", rec.Code, rec.Body.String())
	}

	// 7. Node SSH & Pod file transfer endpoints (list, upload, download)
	rec = httptest.NewRecorder()
	req = httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/clusters/"+clusterID+"/nodes/k3s-master/ssh/files?path=/etc", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"hosts"`) {
		t.Fatalf("expected 200 on node ssh files list, got %d: %s", rec.Code, rec.Body.String())
	}

	var uploadBuf bytes.Buffer
	mw := multipart.NewWriter(&uploadBuf)
	_ = mw.WriteField("path", "/tmp")
	fw, _ := mw.CreateFormFile("file", "demo.txt")
	_, _ = fw.Write([]byte("hello-k8s"))
	_ = mw.Close()

	rec = httptest.NewRecorder()
	req = httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/clusters/"+clusterID+"/namespaces/default/pods/demo-pod/files/upload", &uploadBuf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"size":9`) {
		t.Fatalf("expected 200 on pod file upload, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/clusters/"+clusterID+"/namespaces/default/pods/demo-pod/files/download?path=/var/log/app.log", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "pod-file-data" {
		t.Fatalf("expected 200 with pod-file-data on download, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options: nosniff, got %q", rec.Header().Get("X-Content-Type-Options"))
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("expected attachment Content-Disposition, got %q", rec.Header().Get("Content-Disposition"))
	}
}
