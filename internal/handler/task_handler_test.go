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

type stubAsyncTaskService struct{}

func (stubAsyncTaskService) ListTasks(_ context.Context, _ model.AsyncTaskQuery) (model.RBACPage[model.AsyncTask], error) {
	return model.RBACPage[model.AsyncTask]{
		Items: []model.AsyncTask{{ID: "11111111-1111-1111-1111-111111111111", TaskID: "11111111-1111-1111-1111-111111111111", Type: model.TaskTypeClusterSync, Status: model.TaskStatusSucceeded}},
		Page:  1, PageSize: 20, Total: 1,
	}, nil
}

func (stubAsyncTaskService) GetTask(_ context.Context, id string) (model.AsyncTask, error) {
	return model.AsyncTask{ID: id, TaskID: id, Type: model.TaskTypeNodeDrain, Status: model.TaskStatusRunning}, nil
}

func (stubAsyncTaskService) SubmitNodeDrain(_ context.Context, req model.AsyncNodeDrainRequest) (model.AsyncTask, error) {
	return model.AsyncTask{ID: "11111111-1111-1111-1111-111111111111", TaskID: "11111111-1111-1111-1111-111111111111", Type: model.TaskTypeNodeDrain, Target: req.NodeName, Status: model.TaskStatusPending}, nil
}

func (stubAsyncTaskService) SubmitApplyYAML(_ context.Context, _ model.AsyncApplyYAMLRequest) (model.AsyncTask, error) {
	return model.AsyncTask{ID: "11111111-1111-1111-1111-111111111111", TaskID: "11111111-1111-1111-1111-111111111111", Type: model.TaskTypeApplyYAML, Status: model.TaskStatusPending}, nil
}

func (stubAsyncTaskService) SubmitClusterSync(_ context.Context, req model.AsyncClusterSyncRequest) (model.AsyncTask, error) {
	return model.AsyncTask{ID: "11111111-1111-1111-1111-111111111111", TaskID: "11111111-1111-1111-1111-111111111111", Type: model.TaskTypeClusterSync, ClusterID: req.ClusterID, Status: model.TaskStatusPending}, nil
}

func TestTaskHandlerEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api/v1")
	noop := func(c *gin.Context) { c.Next() }
	h := NewTaskHandler(stubAsyncTaskService{})
	h.Register(api, noop, func(_ string) gin.HandlerFunc { return noop })

	ctx := context.Background()

	// 1. List tasks
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/tasks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on list tasks, got %d", rec.Code)
	}

	// 2. Invalid task UUID
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/tasks/not-a-uuid", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid task uuid, got %d", rec.Code)
	}

	// 3. Submit async node drain (202 Accepted)
	body, _ := json.Marshal(model.AsyncNodeDrainRequest{
		ClusterID: "22222222-2222-2222-2222-222222222222",
		NodeName:  "worker-1",
	})
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/tasks/node-drain", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 on submit node drain, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. POST /api/v1/tasks/apply-yaml does NOT require hardcoded workloads.write at route level
	rPerm := gin.New()
	apiPerm := rPerm.Group("/api/v1")
	strictPerm := func(required string) gin.HandlerFunc {
		return func(c *gin.Context) {
			if required != "resources.write" {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
			c.Next()
		}
	}
	h.Register(apiPerm, noop, strictPerm)

	applyBody, _ := json.Marshal(model.AsyncApplyYAMLRequest{
		ClusterID:        "22222222-2222-2222-2222-222222222222",
		DefaultNamespace: "default",
		YAML:             "apiVersion: v1\nkind: Service\nmetadata:\n  name: web\n",
	})
	req = httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/tasks/apply-yaml", bytes.NewReader(applyBody))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	rPerm.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for resources.write-only user on POST /tasks/apply-yaml, got %d: %s", rec.Code, rec.Body.String())
	}

	// While POST /tasks/node-drain still enforces clusters.write at route level
	req = httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/tasks/node-drain", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	rPerm.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for resources.write-only user on POST /tasks/node-drain, got %d", rec.Code)
	}
}
