package service

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/pkg/queue"
)

type memTaskStore struct {
	mu    sync.Mutex
	tasks map[string]model.AsyncTask
}

func newMemTaskStore() *memTaskStore {
	return &memTaskStore{tasks: make(map[string]model.AsyncTask)}
}

func (s *memTaskStore) Create(_ context.Context, task model.AsyncTask) (model.AsyncTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task.ID = "11111111-1111-1111-1111-111111111111"
	task.TaskID = task.ID
	task.CreatedAt = time.Now()
	task.UpdatedAt = task.CreatedAt
	s.tasks[task.ID] = task
	return task, nil
}

func (s *memTaskStore) GetByID(_ context.Context, id string) (model.AsyncTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return model.AsyncTask{}, repository.ErrAsyncTaskNotFound
	}
	return t, nil
}

func (s *memTaskStore) List(_ context.Context, _ model.AsyncTaskQuery) (model.RBACPage[model.AsyncTask], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]model.AsyncTask, 0, len(s.tasks))
	for _, t := range s.tasks {
		items = append(items, t)
	}
	return model.RBACPage[model.AsyncTask]{Items: items, Page: 1, PageSize: 20, Total: int64(len(items))}, nil
}

func (s *memTaskStore) MarkRunning(_ context.Context, id string, progress int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tasks[id]
	t.Status = model.TaskStatusRunning
	t.Progress = progress
	s.tasks[id] = t
	return nil
}

func (s *memTaskStore) MarkSucceeded(_ context.Context, id string, result json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tasks[id]
	t.Status = model.TaskStatusSucceeded
	t.Progress = 100
	t.Result = result
	s.tasks[id] = t
	return nil
}

func (s *memTaskStore) MarkFailed(_ context.Context, id string, errMsg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tasks[id]
	t.Status = model.TaskStatusFailed
	t.ErrorMessage = errMsg
	s.tasks[id] = t
	return nil
}

type stubTaskQueue struct {
	enqueued []any
}

func (q *stubTaskQueue) Enqueue(_ context.Context, _ string, payload any, _ ...queue.EnqueueOption) (string, error) {
	q.enqueued = append(q.enqueued, payload)
	return "msg-1", nil
}

func (q *stubTaskQueue) Receive(_ context.Context, _ string, _ time.Duration, _ int32) ([]queue.Message, error) {
	return nil, nil
}

func (q *stubTaskQueue) Ack(_ context.Context, _ string, _ string) error {
	return nil
}

type stubClusterExecutor struct {
	syncErr error
}

func (e stubClusterExecutor) DrainNode(_ context.Context, _, nodeName string, _ model.NodeDrainInput) (model.NodeDrainResult, error) {
	return model.NodeDrainResult{Node: nodeName, EvictedPods: []string{"pod-a"}}, nil
}

func (e stubClusterExecutor) ApplyClusterYAML(_ context.Context, _ string, _ model.ApplyYAMLInput) (model.ApplyYAMLResult, error) {
	return model.ApplyYAMLResult{Items: []model.ApplyYAMLItemResult{{Kind: "ConfigMap", Name: "demo", Action: "created"}}}, nil
}

func (e stubClusterExecutor) Sync(_ context.Context, id string) (model.Cluster, error) {
	if e.syncErr != nil {
		return model.Cluster{}, e.syncErr
	}
	return model.Cluster{ID: id, Code: "prod"}, nil
}

func TestTaskServiceSubmitAndExecuteSuccessAndFailure(t *testing.T) {
	store := newMemTaskStore()
	tq := &stubTaskQueue{}
	svc := NewTaskService(store, tq, DefaultAsyncTaskQueue, stubClusterExecutor{})

	ctx := model.WithUser(context.Background(), model.UserContext{UserID: "u-1", Username: "admin"})
	created, err := svc.SubmitNodeDrain(ctx, model.AsyncNodeDrainRequest{
		ClusterID:        "22222222-2222-2222-2222-222222222222",
		NodeName:         "worker-1",
		IgnoreDaemonSets: true,
	})
	if err != nil {
		t.Fatalf("SubmitNodeDrain failed: %v", err)
	}
	if created.TaskID == "" || created.Status != model.TaskStatusPending {
		t.Fatalf("unexpected created task: %+v", created)
	}
	if len(tq.enqueued) != 1 {
		t.Fatalf("expected 1 enqueued message, got %d", len(tq.enqueued))
	}

	if err := svc.ExecuteTask(context.Background(), model.AsyncTaskQueueMessage{
		TaskID:   created.ID,
		Operator: model.UserContext{UserID: "u-1", Username: "admin"},
	}); err != nil {
		t.Fatalf("ExecuteTask failed: %v", err)
	}

	got, err := svc.GetTask(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("GetTask failed: %v", err)
	}
	if got.Status != model.TaskStatusSucceeded || got.Progress != 100 {
		t.Fatalf("expected succeeded task with progress 100, got %+v", got)
	}

	// Failure branch
	failStore := newMemTaskStore()
	failSvc := NewTaskService(failStore, &stubTaskQueue{}, DefaultAsyncTaskQueue, stubClusterExecutor{syncErr: errors.New("apiserver unreachable")})
	failedTask, err := failSvc.SubmitClusterSync(ctx, model.AsyncClusterSyncRequest{ClusterID: "22222222-2222-2222-2222-222222222222"})
	if err != nil {
		t.Fatalf("SubmitClusterSync failed: %v", err)
	}
	_ = failSvc.ExecuteTask(context.Background(), model.AsyncTaskQueueMessage{TaskID: failedTask.ID})
	gotFail, _ := failSvc.GetTask(context.Background(), failedTask.ID)
	if gotFail.Status != model.TaskStatusFailed || gotFail.ErrorMessage == "" {
		t.Fatalf("expected failed task with error message, got %+v", gotFail)
	}
}
