package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

type stubResourceRouterService struct {
	stubClusterService
	userPerms         map[string]bool
	lastRevisionsKind string
	lastRollbackKind  string
	forceDeleted      bool
	softDeleted       bool
	lastDryRun        bool
}

func (s *stubResourceRouterService) ApplyClusterYAML(_ context.Context, _ string, input model.ApplyYAMLInput) (model.ApplyYAMLResult, error) {
	if strings.Contains(input.YAML, "kind: Secret") && !s.userPerms["resources.secrets.write"] {
		return model.ApplyYAMLResult{}, response.Forbidden("应用资源 Secret 缺少所需权限 resources.secrets.write")
	}
	if strings.Contains(input.YAML, "kind: Service") && !s.userPerms["resources.write"] {
		return model.ApplyYAMLResult{}, response.Forbidden("应用资源 Service 缺少所需权限 resources.write")
	}
	return model.ApplyYAMLResult{
		DryRun: input.DryRun,
		Items:  []model.ApplyYAMLItemResult{{Kind: "Service", Name: "web", Action: "applied"}},
	}, nil
}

func (s *stubResourceRouterService) ListWorkloadRevisions(_ context.Context, _, _, kind, _ string) ([]model.DeploymentRevisionItem, error) {
	s.lastRevisionsKind = kind
	return []model.DeploymentRevisionItem{{Revision: 2, Kind: kind}}, nil
}

func (s *stubResourceRouterService) RollbackWorkload(_ context.Context, _, _, kind, name string, _ model.WorkloadRollbackInput) (model.WorkloadItem, error) {
	s.lastRollbackKind = kind
	return model.WorkloadItem{Kind: kind, Name: name}, nil
}

func (s *stubResourceRouterService) DeletePod(context.Context, string, string, string) error {
	s.softDeleted = true
	return nil
}

func (s *stubResourceRouterService) ForceDeletePod(context.Context, string, string, string) error {
	s.forceDeleted = true
	return nil
}

func (s *stubResourceRouterService) ApplyWorkloadYAML(_ context.Context, _, _, kind, name string, in model.ResourceYAMLInput) (model.WorkloadDetail, error) {
	s.lastDryRun = in.DryRun
	return model.WorkloadDetail{WorkloadItem: model.WorkloadItem{Kind: kind, Name: name}}, nil
}

func (s *stubResourceRouterService) ApplyServiceYAML(_ context.Context, _, _, name string, in model.ResourceYAMLInput) (model.ServiceDetail, error) {
	s.lastDryRun = in.DryRun
	return model.ServiceDetail{ServiceItem: model.ServiceItem{Name: name}}, nil
}

func (s *stubResourceRouterService) ApplyStorageClassYAML(_ context.Context, _, name string, in model.ResourceYAMLInput) (model.StorageClassDetail, error) {
	s.lastDryRun = in.DryRun
	return model.StorageClassDetail{StorageClassItem: model.StorageClassItem{Name: name}}, nil
}

func (s *stubResourceRouterService) ApplyCustomObjectYAML(_ context.Context, _, _, _, _, name string, in model.ResourceYAMLInput) (model.CustomObjectDetail, error) {
	s.lastDryRun = in.DryRun
	return model.CustomObjectDetail{CustomObjectItem: model.CustomObjectItem{Name: name}}, nil
}

func TestClusterResourcesRoutes_M8Integration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cid := "bd80bd99-2ddf-4046-9011-ea58fdfa15d6"
	ctx := context.Background()

	// 1. R1.2a: resources.write-only user can apply Service YAML while workloads.write-only gets 403 on Secret YAML.
	t.Run("apply-yaml per-GVK RBAC without hardcoded workloads.write", func(t *testing.T) {
		svc := &stubResourceRouterService{userPerms: map[string]bool{"resources.write": true}}
		r := gin.New()
		api := r.Group("/api/v1")
		noop := func(c *gin.Context) { c.Next() }
		perm := func(code string) gin.HandlerFunc {
			return func(c *gin.Context) {
				if !svc.userPerms[code] {
					c.AbortWithStatus(http.StatusForbidden)
					return
				}
				c.Next()
			}
		}
		NewClusterHandler(svc).Register(api, noop, perm)

		// resources.write-only applies Service YAML -> 200 OK
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/clusters/"+cid+"/apply-yaml",
			strings.NewReader(`{"yaml":"apiVersion: v1\nkind: Service\nmetadata:\n  name: web\n"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for resources.write-only user applying Service YAML, got %d: %s", rec.Code, rec.Body.String())
		}

		// workloads.write-only attempts Secret YAML -> 403 Forbidden
		svc.userPerms = map[string]bool{"workloads.write": true}
		req = httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/clusters/"+cid+"/apply-yaml",
			strings.NewReader(`{"yaml":"apiVersion: v1\nkind: Secret\nmetadata:\n  name: sec\n"}`))
		req.Header.Set("Content-Type", "application/json")
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for workloads.write-only user applying Secret YAML, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	// 2. R3.4 revisions/rollback for deployments/statefulsets/daemonsets + R3.5 force delete + R4.8 dry_run.
	svc := &stubResourceRouterService{}
	router := setupClusterTestRouter(svc)

	for _, kind := range []string{"deployments", "statefulsets", "daemonsets"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet,
			"/api/v1/clusters/"+cid+"/namespaces/default/workloads/"+kind+"/web/revisions", nil))
		if rec.Code != http.StatusOK || svc.lastRevisionsKind != kind {
			t.Fatalf("revisions for %s failed: code=%d kind=%q body=%s", kind, rec.Code, svc.lastRevisionsKind, rec.Body.String())
		}

		rec = httptest.NewRecorder()
		req := httptest.NewRequestWithContext(ctx, http.MethodPost,
			"/api/v1/clusters/"+cid+"/namespaces/default/workloads/"+kind+"/web/rollback",
			strings.NewReader(`{"revision":1}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || svc.lastRollbackKind != kind {
			t.Fatalf("rollback for %s failed: code=%d kind=%q body=%s", kind, rec.Code, svc.lastRollbackKind, rec.Body.String())
		}
	}

	// Unsupported kind for revisions returns 400
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet,
		"/api/v1/clusters/"+cid+"/namespaces/default/workloads/jobs/j1/revisions", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for jobs revisions, got %d", rec.Code)
	}

	// Pod DELETE ?force=true vs normal delete
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodDelete,
		"/api/v1/clusters/"+cid+"/namespaces/default/pods/p1?force=true", nil))
	if rec.Code != http.StatusOK || !svc.forceDeleted || svc.softDeleted {
		t.Fatalf("expected ForceDeletePod called on ?force=true, code=%d force=%v soft=%v", rec.Code, svc.forceDeleted, svc.softDeleted)
	}
	svc.forceDeleted = false
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodDelete,
		"/api/v1/clusters/"+cid+"/namespaces/default/pods/p1", nil))
	if rec.Code != http.StatusOK || !svc.softDeleted || svc.forceDeleted {
		t.Fatalf("expected DeletePod called without force=true, code=%d force=%v soft=%v", rec.Code, svc.forceDeleted, svc.softDeleted)
	}

	// Dry-run query param & JSON body across existing PUT .../yaml handlers
	dryRunPaths := []struct {
		path string
		body string
	}{
		{"/api/v1/clusters/" + cid + "/namespaces/default/workloads/deployments/web/yaml?dry_run=true", `{"yaml":"kind: Deployment"}`},
		{"/api/v1/clusters/" + cid + "/namespaces/default/services/web/yaml?dry_run=true", `{"yaml":"kind: Service"}`},
		{"/api/v1/clusters/" + cid + "/namespaces/default/services/web/yaml", `{"yaml":"kind: Service","dry_run":true}`},
		{"/api/v1/clusters/" + cid + "/storageclasses/fast/yaml?dry_run=1", `{"yaml":"kind: StorageClass"}`},
		{"/api/v1/clusters/" + cid + "/crds/certs.cert-manager.io/objects/c1/yaml?dry_run=true", `{"yaml":"kind: Certificate"}`},
	}
	for _, tc := range dryRunPaths {
		svc.lastDryRun = false
		rec = httptest.NewRecorder()
		req := httptest.NewRequestWithContext(ctx, http.MethodPut, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !svc.lastDryRun {
			t.Fatalf("PUT %s expected 200 and DryRun=true, got code=%d dryRun=%v body=%s", tc.path, rec.Code, svc.lastDryRun, rec.Body.String())
		}
	}
}
