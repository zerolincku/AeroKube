package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/response"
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
	t.UpdatedAt = time.Now()
	s.tasks[id] = t
	return true, nil
}

func (s *memTaskStore) TouchHeartbeat(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok || t.Status != model.TaskStatusRunning {
		return nil
	}
	t.UpdatedAt = time.Now()
	s.tasks[id] = t
	return nil
}

func (s *memTaskStore) ReclaimStaleRunning(_ context.Context, id string, staleBefore time.Time, progress int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok || t.Status != model.TaskStatusRunning || !t.UpdatedAt.Before(staleBefore) {
		return false, nil
	}
	t.Progress = progress
	t.UpdatedAt = time.Now()
	s.tasks[id] = t
	return true, nil
}

func (s *memTaskStore) FailStaleRunning(_ context.Context, id string, staleBefore time.Time, errMsg string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok || t.Status != model.TaskStatusRunning || !t.UpdatedAt.Before(staleBefore) {
		return false, nil
	}
	t.Status = model.TaskStatusFailed
	t.ErrorMessage = errMsg
	t.UpdatedAt = time.Now()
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

type pagedTaskStore struct {
	TaskStore
	items     []model.AsyncTask
	scoped    bool
	lastQuery model.AsyncTaskQuery
}

func (s *pagedTaskStore) SupportsScopedList() bool {
	return s.scoped
}

func (s *pagedTaskStore) List(_ context.Context, query model.AsyncTaskQuery) (model.RBACPage[model.AsyncTask], error) {
	s.lastQuery = query
	page := max(query.Page, 1)
	pageSize := query.PageSize
	if pageSize <= 0 {
		pageSize = 20
	} else if pageSize > 100 {
		pageSize = 100
	}
	start := (page - 1) * pageSize
	var out []model.AsyncTask
	if start < len(s.items) {
		end := min(start+pageSize, len(s.items))
		out = append(out, s.items[start:end]...)
	}
	return model.RBACPage[model.AsyncTask]{
		Items:    out,
		Page:     page,
		PageSize: pageSize,
		Total:    int64(len(s.items)),
	}, nil
}

func TestListTasks_RestrictedOver500TasksAndScopedPushdown(t *testing.T) {
	clusterA := "22222222-2222-2222-2222-222222222222"
	items := make([]model.AsyncTask, 0, 560)
	for i := range 560 {
		creator := "other-user"
		if i == 555 {
			creator = "ns-user"
		}
		items = append(items, model.AsyncTask{
			ID:        fmt.Sprintf("task-%03d", i),
			Type:      model.TaskTypeApplyYAML,
			ClusterID: clusterA,
			CreatedBy: creator,
			Payload:   json.RawMessage(`{"yaml":"secret"}`),
		})
	}
	exec := stubClusterExecutor{
		scopeFunc: func(_ context.Context) (UserDataScope, error) {
			return BuildUserDataScope(false, []model.RoleClusterScope{
				{ClusterID: clusterA, Namespace: "dev", AccessLevel: "write"},
			}), nil
		},
	}
	nsCtx := model.WithUser(context.Background(), model.UserContext{UserID: "ns-user", Username: "ns-user"})

	// 1. Non-scoped fallback scans past 500 tasks to find task #555.
	svcFallback := NewTaskService(&pagedTaskStore{items: items, scoped: false}, nil, "", exec)
	res, err := svcFallback.ListTasks(nsCtx, model.AsyncTaskQuery{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListTasks fallback failed: %v", err)
	}
	if res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != "task-555" {
		t.Fatalf("expected task-555 past 500 tasks without truncation, got %+v", res)
	}

	// 2. Scoped store receives pushdown scope parameters and redacts non-creator YAML payloads.
	clusterReaderExec := stubClusterExecutor{
		scopeFunc: func(_ context.Context) (UserDataScope, error) {
			return BuildUserDataScope(false, []model.RoleClusterScope{
				{ClusterID: clusterA, Namespace: "*", AccessLevel: "read"},
			}), nil
		},
	}
	scopedStore := &pagedTaskStore{items: items[:1], scoped: true}
	svcScoped := NewTaskService(scopedStore, nil, "", clusterReaderExec)
	scopedRes, err := svcScoped.ListTasks(nsCtx, model.AsyncTaskQuery{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListTasks scoped pushdown failed: %v", err)
	}
	if !scopedStore.lastQuery.FilterScope || scopedStore.lastQuery.ViewerUserID != "ns-user" ||
		!slices.Contains(scopedStore.lastQuery.AllowedClusterIDs, clusterA) ||
		!slices.Contains(scopedStore.lastQuery.AllowedAllNSClusterIDs, clusterA) {
		t.Fatalf("unexpected scoped query pushdown: %+v", scopedStore.lastQuery)
	}
	if len(scopedRes.Items) != 1 || len(scopedRes.Items[0].Payload) != 0 {
		t.Fatalf("expected apply-yaml payload redacted for non-creator even in scoped pushdown")
	}
}

func TestExecuteTask_ActiveRunningVsStaleCrashRecovery(t *testing.T) {
	clusterA := "22222222-2222-2222-2222-222222222222"
	store := newMemTaskStore()
	svc := NewTaskService(store, &stubTaskQueue{}, DefaultAsyncTaskQueue, stubClusterExecutor{})
	adminCtx := model.WithUser(context.Background(), model.UserContext{UserID: "admin", Username: "admin"})
	op := model.UserContext{UserID: "admin", Username: "admin"}

	// 1. Fresh running task (heartbeat alive) returns ErrTaskStillRunning so worker will NOT Ack/drop message.
	liveSync, _ := svc.SubmitClusterSync(adminCtx, model.AsyncClusterSyncRequest{ClusterID: clusterA})
	_, _ = store.MarkRunning(context.Background(), liveSync.ID, 20)
	if err := svc.ExecuteTask(context.Background(), model.AsyncTaskQueueMessage{TaskID: liveSync.ID, Operator: op}); !errors.Is(err, ErrTaskStillRunning) {
		t.Fatalf("expected ErrTaskStillRunning for active running task, got %v", err)
	}

	// 2. Stale running idempotent sync task is reclaimed and succeeds.
	store.mu.Lock()
	st := store.tasks[liveSync.ID]
	st.UpdatedAt = time.Now().Add(-5 * time.Minute)
	store.tasks[liveSync.ID] = st
	store.mu.Unlock()
	if err := svc.ExecuteTask(context.Background(), model.AsyncTaskQueueMessage{TaskID: liveSync.ID, Operator: op}); err != nil {
		t.Fatalf("expected stale cluster sync to reclaim & succeed, got %v", err)
	}
	gotSync, _ := svc.GetTask(adminCtx, liveSync.ID)
	if gotSync.Status != model.TaskStatusSucceeded {
		t.Fatalf("expected succeeded after reclaim, got %+v", gotSync)
	}

	// 3. Stale running non-idempotent node_drain is safely marked failed without re-draining.
	staleDrain, _ := svc.SubmitNodeDrain(adminCtx, model.AsyncNodeDrainRequest{ClusterID: clusterA, NodeName: "n1"})
	_, _ = store.MarkRunning(context.Background(), staleDrain.ID, 20)
	store.mu.Lock()
	sd := store.tasks[staleDrain.ID]
	sd.UpdatedAt = time.Now().Add(-5 * time.Minute)
	store.tasks[staleDrain.ID] = sd
	store.mu.Unlock()
	if err := svc.ExecuteTask(context.Background(), model.AsyncTaskQueueMessage{TaskID: staleDrain.ID, Operator: op}); err != nil {
		t.Fatalf("expected stale node_drain recovery to return nil (Ack safely), got %v", err)
	}
	gotDrain, _ := svc.GetTask(adminCtx, staleDrain.ID)
	if gotDrain.Status != model.TaskStatusFailed || gotDrain.ErrorMessage == "" {
		t.Fatalf("expected stale node_drain marked failed, got %+v", gotDrain)
	}
}

type stubTaskAuth struct {
	perms map[string][]string
}

func (a stubTaskAuth) Authorize(ctx context.Context, permission string) error {
	u, _ := model.UserFromContext(ctx)
	if slices.Contains(a.perms[u.UserID], permission) {
		return nil
	}
	return response.Forbidden("missing permission: " + permission)
}

func TestTaskService_SubmitApplyYAMLPerGVKAuth(t *testing.T) {
	clusterA := "22222222-2222-2222-2222-222222222222"
	store := newMemTaskStore()
	tq := &stubTaskQueue{}
	exec := stubClusterExecutor{
		scopeFunc: func(ctx context.Context) (UserDataScope, error) {
			u, _ := model.UserFromContext(ctx)
			if u.UserID == "ns-res-writer" {
				return BuildUserDataScope(false, []model.RoleClusterScope{
					{ClusterID: clusterA, Namespace: "dev", AccessLevel: "write"},
				}), nil
			}
			return UserDataScope{Unrestricted: true}, nil
		},
	}
	auth := stubTaskAuth{
		perms: map[string][]string{
			"ns-res-writer":   {"resources.write"},
			"workloads-only":  {"workloads.write"},
			"cluster-readers": {"clusters.read"},
		},
	}
	svc := NewTaskService(store, tq, DefaultAsyncTaskQueue, exec).WithAuthorizer(auth)

	nsResCtx := model.WithUser(context.Background(), model.UserContext{UserID: "ns-res-writer", Username: "ns-res-writer"})
	wkCtx := model.WithUser(context.Background(), model.UserContext{UserID: "workloads-only", Username: "workloads-only"})
	roCtx := model.WithUser(context.Background(), model.UserContext{UserID: "cluster-readers", Username: "cluster-readers"})

	svcYAML := "apiVersion: v1\nkind: Service\nmetadata:\n  name: web\n  namespace: dev\n"
	secretYAML := "apiVersion: v1\nkind: Secret\nmetadata:\n  name: sec\n  namespace: dev\n"
	deployYAML := "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: web\n  namespace: dev\n"

	// 1. Namespace-scoped resources.write-only user can submit Service YAML (requireWrite stays false).
	if task, err := svc.SubmitApplyYAML(nsResCtx, model.AsyncApplyYAMLRequest{ClusterID: clusterA, YAML: svcYAML, DefaultNamespace: "dev"}); err != nil || task.ID == "" {
		t.Fatalf("expected namespace-scoped resources.write user to submit Service YAML, got err=%v task=%+v", err, task)
	}

	// 2. resources.write-only user is rejected on Secret YAML.
	if _, err := svc.SubmitApplyYAML(nsResCtx, model.AsyncApplyYAMLRequest{ClusterID: clusterA, YAML: secretYAML}); err == nil {
		t.Fatalf("expected resources.write-only user to be forbidden from Secret YAML")
	}

	// 3. Multi-doc Service + Secret is rejected if Secret perm is missing.
	if _, err := svc.SubmitApplyYAML(nsResCtx, model.AsyncApplyYAMLRequest{ClusterID: clusterA, YAML: svcYAML + "---\n" + secretYAML}); err == nil {
		t.Fatalf("expected multi-doc Service+Secret to be forbidden for resources.write-only user")
	}

	// 4. workloads.write-only user can submit Deployment YAML, rejected on Service YAML; read-only user rejected on valid YAML.
	if _, err := svc.SubmitApplyYAML(wkCtx, model.AsyncApplyYAMLRequest{ClusterID: clusterA, YAML: deployYAML}); err != nil {
		t.Fatalf("expected workloads.write user to submit Deployment YAML, got %v", err)
	}
	if _, err := svc.SubmitApplyYAML(wkCtx, model.AsyncApplyYAMLRequest{ClusterID: clusterA, YAML: svcYAML}); err == nil {
		t.Fatalf("expected workloads.write-only user to be forbidden from Service YAML")
	}
	if _, err := svc.SubmitApplyYAML(roCtx, model.AsyncApplyYAMLRequest{ClusterID: clusterA, YAML: svcYAML}); err == nil {
		t.Fatalf("expected read-only user to be forbidden from Service YAML")
	}

	// 5. Invalid/malformed or kindless YAML must fail fast with 400 BadRequest (never fall back to anyWritePerm).
	if _, err := svc.SubmitApplyYAML(nsResCtx, model.AsyncApplyYAMLRequest{ClusterID: clusterA, YAML: "{{ .InvalidTemplate }}"}); err == nil {
		t.Fatalf("expected invalid YAML template to fail fast with 400")
	}
	if _, err := svc.SubmitApplyYAML(nsResCtx, model.AsyncApplyYAMLRequest{ClusterID: clusterA, YAML: "foo: bar\n"}); err == nil {
		t.Fatalf("expected kindless YAML to be rejected with 400")
	}
	mixedBroken := svcYAML + "---\nkind: [invalid\n---\n" + secretYAML
	if _, err := svc.SubmitApplyYAML(nsResCtx, model.AsyncApplyYAMLRequest{ClusterID: clusterA, YAML: mixedBroken}); err == nil {
		t.Fatalf("expected mixed valid+invalid+secret YAML to fail fast instead of bypassing perm check")
	}

	// 6. Namespace-scoped user is rejected upfront when targeting an out-of-scope namespace or default.
	outOfScopeYAML := "apiVersion: v1\nkind: Service\nmetadata:\n  name: web\n  namespace: kube-system\n"
	if _, err := svc.SubmitApplyYAML(nsResCtx, model.AsyncApplyYAMLRequest{ClusterID: clusterA, YAML: outOfScopeYAML}); err == nil {
		t.Fatalf("expected out-of-scope namespace YAML to be rejected upfront")
	}
	noNsYAML := "apiVersion: v1\nkind: Service\nmetadata:\n  name: web\n"
	if _, err := svc.SubmitApplyYAML(nsResCtx, model.AsyncApplyYAMLRequest{ClusterID: clusterA, YAML: noNsYAML}); err == nil {
		t.Fatalf("expected Service defaulting to 'default' to be rejected for dev-only user")
	}
}
