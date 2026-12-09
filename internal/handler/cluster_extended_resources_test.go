package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"aero-kube/internal/model"

	"github.com/gin-gonic/gin"
)

type stubExtendedResourcesService struct {
	ExtendedResourcesHandlerService
	lastPermChecked string
	lastDryRun      bool
	lastResize      model.PVCResizeInput
	lastRollback    model.HelmReleaseRollbackInput
}

func (s *stubExtendedResourcesService) GetCRD(context.Context, string, string) (model.CRDDetail, error) {
	return model.CRDDetail{CRDItem: model.CRDItem{Name: "certs.cert-manager.io", Kind: "Certificate"}}, nil
}

func (s *stubExtendedResourcesService) DeleteCRD(context.Context, string, string) error {
	return nil
}

func (s *stubExtendedResourcesService) ResizePVC(_ context.Context, _, _, _ string, input model.PVCResizeInput) (model.PVCDetail, error) {
	s.lastResize = input
	return model.PVCDetail{PVCItem: model.PVCItem{Name: "data"}, RequestedStorage: input.Storage}, nil
}

func (s *stubExtendedResourcesService) SetDefaultStorageClass(context.Context, string, string) (model.StorageClassDetail, error) {
	return model.StorageClassDetail{StorageClassItem: model.StorageClassItem{Name: "fast", IsDefault: true}}, nil
}

func (s *stubExtendedResourcesService) GetConfigMapReferences(context.Context, string, string, string) (model.ResourceReferencesResult, error) {
	return model.ResourceReferencesResult{Kind: "ConfigMap", Name: "cfg", Namespace: "default", Items: []model.ResourceReferenceItem{{Kind: "Pod", Name: "web-0"}}}, nil
}

func (s *stubExtendedResourcesService) GetSecretReferences(context.Context, string, string, string) (model.ResourceReferencesResult, error) {
	return model.ResourceReferencesResult{Kind: "Secret", Name: "tls", Namespace: "default", Items: []model.ResourceReferenceItem{{Kind: "Ingress", Name: "web-ing"}}}, nil
}

func (s *stubExtendedResourcesService) GetVolumeSnapshotStatus(context.Context, string) (model.VolumeSnapshotStatus, error) {
	return model.VolumeSnapshotStatus{Installed: true, VolumeSnapshotVersion: "v1"}, nil
}

func (s *stubExtendedResourcesService) ListPVs(context.Context, string, model.ResourceListQuery) (model.RBACPage[model.PVItem], error) {
	return model.RBACPage[model.PVItem]{Items: []model.PVItem{{Name: "pv-1"}}, Total: 1}, nil
}

func (s *stubExtendedResourcesService) ApplyPVYAML(_ context.Context, _, _ string, input model.ResourceYAMLInput) (model.PVDetail, error) {
	s.lastDryRun = input.DryRun
	return model.PVDetail{PVItem: model.PVItem{Name: "pv-1"}}, nil
}

func (s *stubExtendedResourcesService) ListHPAs(context.Context, string, string, model.ResourceListQuery) (model.RBACPage[model.HPAItem], error) {
	return model.RBACPage[model.HPAItem]{Items: []model.HPAItem{{Name: "web-hpa"}}, Total: 1}, nil
}

func (s *stubExtendedResourcesService) ApplyHPAYAML(_ context.Context, _, _, _ string, input model.ResourceYAMLInput) (model.HPADetail, error) {
	s.lastDryRun = input.DryRun
	return model.HPADetail{HPAItem: model.HPAItem{Name: "web-hpa"}}, nil
}

func (s *stubExtendedResourcesService) ListEndpointSlices(context.Context, string, string, model.ResourceListQuery) (model.RBACPage[model.EndpointSliceItem], error) {
	return model.RBACPage[model.EndpointSliceItem]{Items: []model.EndpointSliceItem{{Name: "es-1"}}, Total: 1}, nil
}

func (s *stubExtendedResourcesService) ListGRPCRoutes(context.Context, string, string, model.ResourceListQuery) (model.RBACPage[model.GRPCRouteItem], error) {
	return model.RBACPage[model.GRPCRouteItem]{Items: []model.GRPCRouteItem{{Name: "grpc-1"}}, Total: 1}, nil
}

func (s *stubExtendedResourcesService) ListK8sClusterRoles(context.Context, string, model.ResourceListQuery) (model.RBACPage[model.K8sRoleItem], error) {
	return model.RBACPage[model.K8sRoleItem]{Items: []model.K8sRoleItem{{Name: "cr-1"}}, Total: 1}, nil
}

func (s *stubExtendedResourcesService) DeleteLease(context.Context, string, string, string) error {
	return nil
}

func (s *stubExtendedResourcesService) ListHelmReleases(context.Context, string, string, model.ResourceListQuery) (model.RBACPage[model.HelmReleaseItem], error) {
	return model.RBACPage[model.HelmReleaseItem]{Items: []model.HelmReleaseItem{{Name: "nginx", Revision: 2}}, Total: 1}, nil
}

func (s *stubExtendedResourcesService) GetHelmRelease(context.Context, string, string, string) (model.HelmReleaseDetail, error) {
	return model.HelmReleaseDetail{HelmReleaseItem: model.HelmReleaseItem{Name: "nginx", Revision: 2}}, nil
}

func (s *stubExtendedResourcesService) GetHelmReleaseHistory(context.Context, string, string, string) ([]model.HelmReleaseRevisionItem, error) {
	return []model.HelmReleaseRevisionItem{{Revision: 2}, {Revision: 1}}, nil
}

func (s *stubExtendedResourcesService) RollbackHelmRelease(_ context.Context, _, _, _ string, input model.HelmReleaseRollbackInput) (model.HelmReleaseDetail, error) {
	s.lastRollback = input
	return model.HelmReleaseDetail{HelmReleaseItem: model.HelmReleaseItem{Name: "nginx", Revision: 3}}, nil
}

func (s *stubExtendedResourcesService) UninstallHelmRelease(context.Context, string, string, string) error {
	return nil
}

func TestExtendedResourceRoutesAndPermissions(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	svc := &stubExtendedResourcesService{}
	r := gin.New()
	clusters := r.Group("/api/v1/clusters")
	permRecorder := func(code string) gin.HandlerFunc {
		return func(c *gin.Context) {
			svc.lastPermChecked = code
			c.Next()
		}
	}
	RegisterExtendedResourceRoutes(clusters, permRecorder, svc)

	cid := "bd80bd99-2ddf-4046-9011-ea58fdfa15d6"
	ctx := context.Background()

	cases := []struct {
		method   string
		path     string
		body     string
		wantCode int
		wantPerm string
		wantBody string
	}{
		{http.MethodGet, "/api/v1/clusters/" + cid + "/crds/certs.cert-manager.io", "", http.StatusOK, "resources.read", "Certificate"},
		{http.MethodDelete, "/api/v1/clusters/" + cid + "/crds/certs.cert-manager.io", "", http.StatusOK, "clusters.write", `"deleted":true`},
		{http.MethodPost, "/api/v1/clusters/" + cid + "/namespaces/default/pvcs/data/resize", `{"storage":"20Gi"}`, http.StatusOK, "resources.write", `"requested_storage":"20Gi"`},
		{http.MethodPost, "/api/v1/clusters/" + cid + "/storageclasses/fast/set-default", "", http.StatusOK, "resources.write", `"is_default":true`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/configmaps/cfg/references", "", http.StatusOK, "resources.read", `"kind":"Pod"`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/secrets/tls/references", "", http.StatusOK, "resources.read", `"kind":"Ingress"`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/volumesnapshot/status", "", http.StatusOK, "resources.read", `"installed":true`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/pvs", "", http.StatusOK, "clusters.read", `"pv-1"`},
		{http.MethodPut, "/api/v1/clusters/" + cid + "/pvs/pv-1/yaml?dry_run=true", `{"yaml":"kind: PersistentVolume"}`, http.StatusOK, "clusters.write", `"pv-1"`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/hpas", "", http.StatusOK, "workloads.read", `"web-hpa"`},
		{http.MethodPut, "/api/v1/clusters/" + cid + "/namespaces/default/hpas/web-hpa/yaml", `{"yaml":"kind: HorizontalPodAutoscaler","dry_run":true}`, http.StatusOK, "workloads.write", `"web-hpa"`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/endpointslices", "", http.StatusOK, "resources.read", `"es-1"`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/grpcroutes", "", http.StatusOK, "resources.read", `"grpc-1"`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/clusterroles", "", http.StatusOK, "clusters.read", `"cr-1"`},
		{http.MethodDelete, "/api/v1/clusters/" + cid + "/namespaces/default/leases/l1", "", http.StatusOK, "clusters.write", `"deleted":true`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/helm-releases", "", http.StatusOK, "resources.read", `"nginx"`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/helm-releases/nginx", "", http.StatusOK, "resources.read", `"nginx"`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/helm-releases/nginx/history", "", http.StatusOK, "resources.read", `"items"`},
		{http.MethodPost, "/api/v1/clusters/" + cid + "/namespaces/default/helm-releases/nginx/rollback", `{"revision":1}`, http.StatusOK, "resources.write", `"revision":3`},
		{http.MethodDelete, "/api/v1/clusters/" + cid + "/namespaces/default/helm-releases/nginx", "", http.StatusOK, "resources.write", `"deleted":true`},
	}

	for _, tc := range cases {
		svc.lastPermChecked = ""
		svc.lastDryRun = false
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(ctx, tc.method, tc.path, strings.NewReader(tc.body))
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		r.ServeHTTP(rec, req)
		if rec.Code != tc.wantCode {
			t.Fatalf("%s %s returned %d, want %d: %s", tc.method, tc.path, rec.Code, tc.wantCode, rec.Body.String())
		}
		if svc.lastPermChecked != tc.wantPerm {
			t.Fatalf("%s %s checked perm %q, want %q", tc.method, tc.path, svc.lastPermChecked, tc.wantPerm)
		}
		if !strings.Contains(rec.Body.String(), tc.wantBody) {
			t.Fatalf("%s %s body %s missing %q", tc.method, tc.path, rec.Body.String(), tc.wantBody)
		}
		if tc.method == http.MethodPut && !svc.lastDryRun {
			t.Fatalf("%s %s expected DryRun=true to be forwarded", tc.method, tc.path)
		}
	}

	// Read-only EndpointSlice must not allow DELETE
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, http.MethodDelete, "/api/v1/clusters/"+cid+"/namespaces/default/endpointslices/es-1", nil)
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 404/405 for read-only EndpointSlice DELETE, got %d", rec.Code)
	}
}
