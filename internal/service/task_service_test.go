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
	mu      sync.Mutex
	tasks   map[string]model.AsyncTask
	nextSeq int
}

func newMemTaskStore() *memTaskStore {
	return &memTaskStore{tasks: make(map[string]model.AsyncTask)}
}

func (s *memTaskStore) Create(_ context.Context, task model.AsyncTask) (model.AsyncTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextSeq++
	if task.ID == "" {
		task.ID = "11111111-1111-1111-1111-11111111111" + string(rune('0'+(s.nextSeq%10)))
	}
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

func (s *memTaskStore) MarkRunning(_ context.Context, id string, progress int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok || t.Status != model.TaskStatusPending {
		return false, nil
	}
	t.Status = model.TaskStatusRunning
	t.Progress = progress
	s.tasks[id] = t
	return true, nil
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
	syncErr   error
	drainRes  *model.NodeDrainResult
	scopeFunc func(ctx context.Context) (UserDataScope, error)
}

func (e stubClusterExecutor) ResolveUserDataScope(ctx context.Context) (UserDataScope, error) {
	if e.scopeFunc != nil {
		return e.scopeFunc(ctx)
	}
	return UserDataScope{Unrestricted: true}, nil
}

func (e stubClusterExecutor) DrainNode(_ context.Context, _, nodeName string, _ model.NodeDrainInput) (model.NodeDrainResult, error) {
	if e.drainRes != nil {
		return *e.drainRes, nil
	}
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
	_ = failSvc.ExecuteTask(context.Background(), model.AsyncTaskQueueMessage{
		TaskID:   failedTask.ID,
		Operator: model.UserContext{UserID: "u-1", Username: "admin"},
	})
	gotFail, _ := failSvc.GetTask(context.Background(), failedTask.ID)
	if gotFail.Status != model.TaskStatusFailed || gotFail.ErrorMessage == "" {
		t.Fatalf("expected failed task with error message, got %+v", gotFail)
	}
}

func TestTaskServiceHardening_ScopeRedactionDrainFailureAndAtomicClaim(t *testing.T) {
	clusterA := "22222222-2222-2222-2222-222222222222"
	clusterB := "33333333-3333-3333-3333-333333333333"

	scopeByUser := map[string]UserDataScope{
		"admin":     BuildUserDataScope(true, nil),
		"cluster-r": BuildUserDataScope(false, []model.RoleClusterScope{{ClusterID: clusterA, Namespace: "*", AccessLevel: "read"}}),
		"ns-only":   BuildUserDataScope(false, []model.RoleClusterScope{{ClusterID: clusterA, Namespace: "dev", AccessLevel: "write"}}),
	}

	store := newMemTaskStore()
	exec := stubClusterExecutor{
		scopeFunc: func(ctx context.Context) (UserDataScope, error) {
			u, ok := model.UserFromContext(ctx)
			if !ok {
				return UserDataScope{Unrestricted: true}, nil
			}
			return scopeByUser[u.UserID], nil
		},
	}
	svc := NewTaskService(store, &stubTaskQueue{}, DefaultAsyncTaskQueue, exec)

	adminCtx := model.WithUser(context.Background(), model.UserContext{UserID: "admin", Username: "admin"})
	clusterReadCtx := model.WithUser(context.Background(), model.UserContext{UserID: "cluster-r", Username: "cluster-r"})
	nsOnlyCtx := model.WithUser(context.Background(), model.UserContext{UserID: "ns-only", Username: "ns-only"})

	// 1. Upfront scope check rejects unauthorized submits before inserting DB rows.
	if _, err := svc.SubmitNodeDrain(nsOnlyCtx, model.AsyncNodeDrainRequest{ClusterID: clusterA, NodeName: "n1"}); err == nil {
		t.Fatalf("expected namespace-restricted user to be rejected on SubmitNodeDrain")
	}
	if _, err := svc.SubmitClusterSync(clusterReadCtx, model.AsyncClusterSyncRequest{ClusterID: clusterB}); err == nil {
		t.Fatalf("expected unauthorized cluster to be rejected on SubmitClusterSync")
	}
	if _, err := svc.SubmitApplyYAML(clusterReadCtx, model.AsyncApplyYAMLRequest{ClusterID: clusterB, YAML: "kind: ConfigMap"}); err == nil {
		t.Fatalf("expected unauthorized cluster to be rejected on SubmitApplyYAML")
	}
	if len(store.tasks) != 0 {
		t.Fatalf("expected 0 DB rows after rejected submits, got %d", len(store.tasks))
	}

	// 2. Payload redaction & namespace-restricted visibility.
	yamlTask, err := svc.SubmitApplyYAML(adminCtx, model.AsyncApplyYAMLRequest{
		ClusterID: clusterA,
		YAML:      "apiVersion: v1\nkind: Secret\nmetadata:\n  name: top-secret",
	})
	if err != nil {
		t.Fatalf("admin SubmitApplyYAML failed: %v", err)
	}
	// Namespace-restricted user cannot view tasks created by others.
	if _, err := svc.GetTask(nsOnlyCtx, yamlTask.ID); err == nil {
		t.Fatalf("expected namespace-restricted user to be denied viewing another user's task")
	}
	// Cluster-wide reader can view task metadata, but apply-yaml payload must be redacted.
	gotByReader, err := svc.GetTask(clusterReadCtx, yamlTask.ID)
	if err != nil {
		t.Fatalf("cluster-wide reader GetTask failed: %v", err)
	}
	if len(gotByReader.Payload) != 0 {
		t.Fatalf("expected apply-yaml payload to be redacted for non-creator restricted viewer, got %s", string(gotByReader.Payload))
	}
	listByReader, err := svc.ListTasks(clusterReadCtx, model.AsyncTaskQuery{})
	if err != nil || len(listByReader.Items) != 1 || len(listByReader.Items[0].Payload) != 0 {
		t.Fatalf("expected redacted payload in ListTasks, err=%v items=%+v", err, listByReader.Items)
	}

	// 3. Fail closed when Operator.UserID is missing.
	syncTask, err := svc.SubmitClusterSync(adminCtx, model.AsyncClusterSyncRequest{ClusterID: clusterA})
	if err != nil {
		t.Fatalf("SubmitClusterSync failed: %v", err)
	}
	if err := svc.ExecuteTask(context.Background(), model.AsyncTaskQueueMessage{TaskID: syncTask.ID}); err != nil {
		t.Fatalf("ExecuteTask returned error: %v", err)
	}
	gotMissingOp, _ := svc.GetTask(adminCtx, syncTask.ID)
	if gotMissingOp.Status != model.TaskStatusFailed {
		t.Fatalf("expected failed status when operator missing, got %+v", gotMissingOp)
	}

	// 4. Partial NodeDrain failure marks task failed with details.
	drainStore := newMemTaskStore()
	drainSvc := NewTaskService(drainStore, &stubTaskQueue{}, DefaultAsyncTaskQueue, stubClusterExecutor{
		drainRes: &model.NodeDrainResult{
			Node:        "worker-2",
			EvictedPods: []string{"default/ok-pod"},
			FailedPods:  []model.NodeDrainPodFailure{{Namespace: "prod", Name: "pdb-pod", Reason: "PDB violation"}},
		},
	})
	drainTask, err := drainSvc.SubmitNodeDrain(adminCtx, model.AsyncNodeDrainRequest{ClusterID: clusterA, NodeName: "worker-2"})
	if err != nil {
		t.Fatalf("SubmitNodeDrain failed: %v", err)
	}
	if err := drainSvc.ExecuteTask(context.Background(), model.AsyncTaskQueueMessage{
		TaskID:   drainTask.ID,
		Operator: model.UserContext{UserID: "admin", Username: "admin"},
	}); err != nil {
		t.Fatalf("ExecuteTask failed: %v", err)
	}
	gotDrain, _ := drainSvc.GetTask(adminCtx, drainTask.ID)
	if gotDrain.Status != model.TaskStatusFailed || gotDrain.ErrorMessage == "" {
		t.Fatalf("expected failed status for partial drain failure, got %+v", gotDrain)
	}

	// 5. Atomic MarkRunning prevents duplicate execution of already-running task.
	dupStore := newMemTaskStore()
	dupSvc := NewTaskService(dupStore, &stubTaskQueue{}, DefaultAsyncTaskQueue, stubClusterExecutor{})
	dupTask, _ := dupSvc.SubmitClusterSync(adminCtx, model.AsyncClusterSyncRequest{ClusterID: clusterA})
	claimed1, _ := dupStore.MarkRunning(context.Background(), dupTask.ID, 20)
	claimed2, _ := dupStore.MarkRunning(context.Background(), dupTask.ID, 20)
	if !claimed1 || claimed2 {
		t.Fatalf("expected atomic MarkRunning to succeed once and fail second time: first=%v second=%v", claimed1, claimed2)
	}
}
