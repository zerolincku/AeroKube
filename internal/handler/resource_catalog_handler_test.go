package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"aero-kube/internal/model"

	"github.com/gin-gonic/gin"
)

type stubResourceCatalogService struct {
	items []model.ExtendedResourceDefinition
}

func (s *stubResourceCatalogService) List(_ context.Context, _ model.ExtendedResourceQuery) ([]model.ExtendedResourceDefinition, error) {
	return s.items, nil
}
func (s *stubResourceCatalogService) Get(_ context.Context, id string) (model.ExtendedResourceDefinition, error) {
	return model.ExtendedResourceDefinition{ID: id, ResourceKey: "nvidia.com/gpu"}, nil
}
func (s *stubResourceCatalogService) Create(_ context.Context, in model.CreateExtendedResourceInput) (model.ExtendedResourceDefinition, error) {
	return model.ExtendedResourceDefinition{ID: "custom-1", ResourceKey: in.ResourceKey, DisplayName: in.DisplayName, Category: in.Category, Version: 1}, nil
}
func (s *stubResourceCatalogService) Update(_ context.Context, id string, in model.UpdateExtendedResourceInput) (model.ExtendedResourceDefinition, error) {
	return model.ExtendedResourceDefinition{ID: id, Version: in.Version + 1}, nil
}
func (s *stubResourceCatalogService) Delete(_ context.Context, _ string) error { return nil }
func (s *stubResourceCatalogService) ResetBuiltins(_ context.Context) (model.ExtendedResourceResetResult, error) {
	return model.ExtendedResourceResetResult{RestoredCount: len(s.items), Items: s.items}, nil
}

func TestResourceCatalogHandlerRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	svc := &stubResourceCatalogService{items: []model.ExtendedResourceDefinition{{ID: "builtin-nvidia-gpu", ResourceKey: "nvidia.com/gpu"}}}
	noop := func(c *gin.Context) { c.Next() }
	NewResourceCatalogHandler(svc).Register(r.Group("/api/v1"), noop, func(string) gin.HandlerFunc { return noop })

	// GET list
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/resource-catalog", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /resource-catalog status=%d body=%s", w.Code, w.Body.String())
	}

	// POST create
	body, _ := json.Marshal(map[string]any{
		"resource_key": "custom.io/fpga",
		"display_name": "Custom FPGA",
		"category":     "accelerator",
	})
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/resource-catalog", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("POST /resource-catalog status=%d body=%s", w.Code, w.Body.String())
	}

	// POST reset-builtins
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/resource-catalog/reset-builtins", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /resource-catalog/reset-builtins status=%d body=%s", w.Code, w.Body.String())
	}
}
