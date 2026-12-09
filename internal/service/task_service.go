package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"
	"aero-kube/pkg/queue"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
)

// DefaultAsyncTaskQueue 是平台默认异步运维任务队列名称。
const (
	DefaultAsyncTaskQueue      = "async_tasks"
	taskTerminalPersistTimeout = 5 * time.Second
)

var (
	// ErrTaskStillRunning 表示目标异步任务仍在另一执行节点活跃运行，暂不应确认并删除队列消息。
	ErrTaskStillRunning     = errors.New("async task is still running on another worker")
	taskHeartbeatInterval   = 30 * time.Second
	taskStaleRunningTimeout = 2 * time.Minute
)

// TaskStore 定义异步任务持久化接口。
type TaskStore interface {
	Create(ctx context.Context, task model.AsyncTask) (model.AsyncTask, error)
	GetByID(ctx context.Context, id string) (model.AsyncTask, error)
	List(ctx context.Context, query model.AsyncTaskQuery) (model.RBACPage[model.AsyncTask], error)
	MarkRunning(ctx context.Context, id string, progress int) (bool, error)
	MarkSucceeded(ctx context.Context, id string, result json.RawMessage) error
	MarkFailed(ctx context.Context, id string, errMsg string) error
}

// TaskLifecycleStore 定义可选的运行中心跳保活与失联任务恢复持久化接口。
type TaskLifecycleStore interface {
	TouchHeartbeat(ctx context.Context, id string) error
	ReclaimStaleRunning(ctx context.Context, id string, staleBefore time.Time, progress int) (bool, error)
	FailStaleRunning(ctx context.Context, id string, staleBefore time.Time, errMsg string) (bool, error)
}

// TaskScopeResolver 定义可选的用户数据范围解析能力（由 ClusterService 实现）。
type TaskScopeResolver interface {
	ResolveUserDataScope(ctx context.Context) (UserDataScope, error)
}

// TaskAuthorizer 定义提交异步 YAML 任务时的细粒度 RBAC 权限校验接口（由 RBACService 实现）。
type TaskAuthorizer interface {
	Authorize(ctx context.Context, permission string) error
}

// TaskClusterExecutor 定义异步任务依赖的集群执行器能力。
type TaskClusterExecutor interface {
	DrainNode(ctx context.Context, clusterID, nodeName string, input model.NodeDrainInput) (model.NodeDrainResult, error)
	ApplyClusterYAML(ctx context.Context, clusterID string, input model.ApplyYAMLInput) (model.ApplyYAMLResult, error)
	Sync(ctx context.Context, id string) (model.Cluster, error)
}

// TaskService 提供异步运维任务的提交、查询与后台执行编排。
type TaskService struct {
	store      TaskStore
	queue      queue.TaskQueue
	queueName  string
	executor   TaskClusterExecutor
	authorizer TaskAuthorizer
}

// NewTaskService 创建异步任务编排服务。
func NewTaskService(store TaskStore, taskQueue queue.TaskQueue, queueName string, executor TaskClusterExecutor) *TaskService {
	return &TaskService{store: store, queue: taskQueue, queueName: firstNonEmpty(queueName, DefaultAsyncTaskQueue), executor: executor}
}

// WithAuthorizer 注入 RBAC 权限校验器，用于在入队前对多文档 YAML 执行按 GVK 鉴权。
func (s *TaskService) WithAuthorizer(auth TaskAuthorizer) *TaskService {
	if s != nil {
		s.authorizer = auth
	}
	return s
}

// QueueName 返回当前异步任务使用的队列名。
func (s *TaskService) QueueName() string {
	if s == nil || s.queueName == "" {
		return DefaultAsyncTaskQueue
	}
	return s.queueName
}

func (s *TaskService) resolveScope(ctx context.Context) (UserDataScope, error) {
	if s != nil {
		if r, ok := s.executor.(TaskScopeResolver); ok {
			return r.ResolveUserDataScope(ctx)
		}
	}
	return UserDataScope{Unrestricted: true}, nil
}

func canViewTask(actor model.UserContext, scope UserDataScope, task model.AsyncTask) bool {
	if scope.Unrestricted {
		return true
	}
	isCreator := actor.UserID != "" && task.CreatedBy == actor.UserID
	if task.ClusterID == "" {
		return isCreator
	}
	return scope.CanReadCluster(task.ClusterID) && (scope.CanReadAllNamespaces(task.ClusterID) || isCreator)
}

func sanitizeTaskForViewer(task model.AsyncTask, actor model.UserContext, scope UserDataScope) model.AsyncTask {
	if task.Type == model.TaskTypeApplyYAML && !scope.Unrestricted && (actor.UserID == "" || task.CreatedBy != actor.UserID) {
		task.Payload = nil
	}
	return task
}

// ListTasks 分页查询异步任务列表（按用户集群/命名空间数据范围过滤并对非创建者脱敏 Apply YAML 载荷）。
func (s *TaskService) ListTasks(ctx context.Context, query model.AsyncTaskQuery) (model.RBACPage[model.AsyncTask], error) {
	if s == nil || s.store == nil {
		return model.RBACPage[model.AsyncTask]{Items: []model.AsyncTask{}}, nil
	}
	scope, err := s.resolveScope(ctx)
	if err != nil {
		return model.RBACPage[model.AsyncTask]{}, err
	}
	if scope.Unrestricted {
		return s.store.List(ctx, query)
	}
	if cid := strings.TrimSpace(query.ClusterID); cid != "" && !scope.CanReadCluster(cid) {
		return paginateItems([]model.AsyncTask{}, query.Page, query.PageSize, 20), nil
	}
	actor, _ := model.UserFromContext(ctx)
	if capStore, ok := s.store.(interface{ SupportsScopedList() bool }); ok && capStore.SupportsScopedList() {
		scoped := query
		scoped.FilterScope, scoped.ViewerUserID = true, actor.UserID
		scoped.AllowedClusterIDs, scoped.AllowedAllNSClusterIDs = scope.AllowedReadClusterIDs(), scope.AllowedAllNSClusterIDs()
		page, err := s.store.List(ctx, scoped)
		if err != nil {
			return model.RBACPage[model.AsyncTask]{}, err
		}
		for i := range page.Items {
			page.Items[i] = sanitizeTaskForViewer(page.Items[i], actor, scope)
		}
		return page, nil
	}
	const scanPageSize = 100
	filtered, seen := make([]model.AsyncTask, 0), make(map[string]struct{})
	for p := 1; ; p++ {
		bq := query
		bq.Page, bq.PageSize = p, scanPageSize
		batch, err := s.store.List(ctx, bq)
		if err != nil {
			return model.RBACPage[model.AsyncTask]{}, err
		}
		added := 0
		for _, item := range batch.Items {
			if _, dup := seen[item.ID]; dup {
				continue
			}
			seen[item.ID] = struct{}{}
			added++
			if canViewTask(actor, scope, item) {
				filtered = append(filtered, sanitizeTaskForViewer(item, actor, scope))
			}
		}
		if added == 0 || len(batch.Items) < scanPageSize || int64(p*scanPageSize) >= batch.Total {
			break
		}
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// GetTask 查询单条异步任务详情（按用户数据范围校验权限并对非创建者脱敏 Apply YAML 载荷）。
func (s *TaskService) GetTask(ctx context.Context, taskID string) (model.AsyncTask, error) {
	if s == nil || s.store == nil {
		return model.AsyncTask{}, response.NotFound("异步任务不存在")
	}
	scope, err := s.resolveScope(ctx)
	if err != nil {
		return model.AsyncTask{}, err
	}
	task, err := s.store.GetByID(ctx, taskID)
	if err != nil {
		if errors.Is(err, repository.ErrAsyncTaskNotFound) {
			return model.AsyncTask{}, response.NotFound("异步任务不存在")
		}
		return model.AsyncTask{}, response.Internal("查询异步任务失败", err)
	}
	actor, _ := model.UserFromContext(ctx)
	if !canViewTask(actor, scope, task) {
		return model.AsyncTask{}, response.Forbidden("无权查看该异步任务")
	}
	return sanitizeTaskForViewer(task, actor, scope), nil
}

func (s *TaskService) submitScopedTask(ctx context.Context, taskType, clusterID, target string, requireWrite bool, req any) (model.AsyncTask, error) {
	if s == nil || s.store == nil {
		return model.AsyncTask{}, response.Internal("任务存储未初始化", nil)
	}
	scope, err := s.resolveScope(ctx)
	if err != nil {
		return model.AsyncTask{}, err
	}
	if requireWrite && !scope.CanWriteCluster(clusterID) {
		return model.AsyncTask{}, response.Forbidden("无权对该集群执行集群级写入操作（需具备全命名空间读写数据权限）")
	}
	if !requireWrite && !scope.CanReadCluster(clusterID) {
		return model.AsyncTask{}, response.Forbidden("无权访问该集群的数据范围")
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return model.AsyncTask{}, response.Internal("序列化任务参数失败", err)
	}
	operator, _ := model.UserFromContext(ctx)
	created, err := s.store.Create(ctx, model.AsyncTask{
		Type: taskType, Status: model.TaskStatusPending, ClusterID: clusterID, Target: target,
		Payload: payload, CreatedBy: operator.UserID, CreatedByName: operator.Username,
	})
	if err != nil {
		return model.AsyncTask{}, response.Internal("创建异步任务失败", err)
	}
	msg := model.AsyncTaskQueueMessage{TaskID: created.ID, Operator: operator}
	if s.queue != nil {
		if _, err := s.queue.Enqueue(ctx, s.QueueName(), msg); err != nil {
			_ = s.markDetached(func(c context.Context) error {
				return s.store.MarkFailed(c, created.ID, fmt.Sprintf("任务入队失败: %v", err))
			})
			return model.AsyncTask{}, response.Internal("异步任务入队失败", err)
		}
	} else {
		go func(m model.AsyncTaskQueueMessage) {
			if err := s.ExecuteTask(context.Background(), m); err != nil {
				slog.Warn("async task fallback execution failed", "task_id", m.TaskID, "err", err)
			}
		}(msg)
	}
	return created, nil
}

// SubmitNodeDrain 提交异步节点驱逐任务。
func (s *TaskService) SubmitNodeDrain(ctx context.Context, req model.AsyncNodeDrainRequest) (model.AsyncTask, error) {
	if strings.TrimSpace(req.ClusterID) == "" || strings.TrimSpace(req.NodeName) == "" {
		return model.AsyncTask{}, response.BadRequest("集群 ID 与节点名称不能为空", nil)
	}
	return s.submitScopedTask(ctx, model.TaskTypeNodeDrain, req.ClusterID, req.NodeName, true, req)
}

// SubmitApplyYAML 提交异步多文档 YAML 应用任务（按每个资源 GVK 与命名空间/集群数据范围逐项预检后入队）。
func (s *TaskService) SubmitApplyYAML(ctx context.Context, req model.AsyncApplyYAMLRequest) (model.AsyncTask, error) {
	if strings.TrimSpace(req.ClusterID) == "" || strings.TrimSpace(req.YAML) == "" {
		return model.AsyncTask{}, response.BadRequest("集群 ID 与 YAML 内容不能为空", kubeclient.ErrInvalidYAMLPayload)
	}
	if err := s.authorizeApplyYAML(ctx, req); err != nil {
		return model.AsyncTask{}, err
	}
	return s.submitScopedTask(ctx, model.TaskTypeApplyYAML, req.ClusterID, firstNonEmpty(req.DefaultNamespace, "cluster-wide"), false, req)
}

func (s *TaskService) authorizeApplyYAML(ctx context.Context, req model.AsyncApplyYAMLRequest) error {
	if strings.TrimSpace(req.YAML) == "" {
		return response.BadRequest("YAML 内容不能为空", kubeclient.ErrInvalidYAMLPayload)
	}
	scope, err := s.resolveScope(ctx)
	if err != nil {
		return err
	}

	actor, hasActor := model.UserFromContext(ctx)
	type userPermAuth interface {
		AuthorizeUser(context.Context, string, string) error
	}
	authorizePerm := func(perm string) error {
		if s == nil || s.authorizer == nil {
			return nil
		}
		if hasActor && strings.TrimSpace(actor.SessionHash) == "" && strings.TrimSpace(actor.UserID) != "" {
			if ua, ok := s.authorizer.(userPermAuth); ok {
				return ua.AuthorizeUser(ctx, actor.UserID, perm)
			}
		}
		return s.authorizer.Authorize(ctx, perm)
	}

	dec := k8syaml.NewYAMLOrJSONDecoder(strings.NewReader(req.YAML), 4096)
	checkedPerms := make(map[string]bool)
	parsedKinds := 0
	for {
		var raw map[string]any
		err := dec.Decode(&raw)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return response.BadRequest(fmt.Sprintf("YAML 格式不合法: %v", err), kubeclient.ErrInvalidYAMLPayload)
		}
		if len(raw) == 0 {
			continue
		}
		obj := &unstructured.Unstructured{Object: raw}
		gvk := obj.GroupVersionKind()
		if strings.TrimSpace(gvk.Kind) == "" {
			continue
		}
		parsedKinds++

		clusterScoped := isKnownClusterScopedGVK(gvk)
		if s != nil && s.authorizer != nil {
			perm := requiredApplyPermission(gvk, clusterScoped)
			if !checkedPerms[perm] {
				if err := authorizePerm(perm); err != nil {
					return response.Forbidden(fmt.Sprintf("应用资源 %s 缺少所需权限 %s", gvk.Kind, perm))
				}
				checkedPerms[perm] = true
			}
		}
		if clusterScoped {
			if !scope.CanWriteCluster(req.ClusterID) {
				return response.Forbidden(fmt.Sprintf("无权对集群执行集群级资源 %s 写入操作", gvk.Kind))
			}
		} else {
			ns := firstNonEmpty(obj.GetNamespace(), req.DefaultNamespace, "default")
			if !scope.CanWriteNamespace(req.ClusterID, ns) {
				return response.Forbidden(fmt.Sprintf("无权向命名空间 %s 应用资源 %s", ns, gvk.Kind))
			}
		}
	}
	if parsedKinds == 0 {
		return response.BadRequest("YAML 内容未包含有效的 Kubernetes 资源类型 (kind)", kubeclient.ErrInvalidYAMLPayload)
	}
	return nil
}

func isKnownClusterScopedGVK(gvk schema.GroupVersionKind) bool {
	group := strings.ToLower(strings.TrimSpace(gvk.Group))
	kind := strings.ToLower(strings.TrimSpace(gvk.Kind))
	switch {
	case group == "" && (kind == "node" || kind == "namespace" || kind == "persistentvolume"):
		return true
	case group == "apiextensions.k8s.io" && kind == "customresourcedefinition":
		return true
	case group == "storage.k8s.io" && (kind == "storageclass" || kind == "csidriver" || kind == "volumeattachment"):
		return true
	case group == "networking.k8s.io" && kind == "ingressclass":
		return true
	case group == "snapshot.storage.k8s.io" && kind == "volumesnapshotclass":
		return true
	case group == "gateway.networking.k8s.io" && kind == "gatewayclass":
		return true
	case group == "rbac.authorization.k8s.io" && (kind == "clusterrole" || kind == "clusterrolebinding"):
		return true
	case group == "scheduling.k8s.io" && kind == "priorityclass":
		return true
	case group == "node.k8s.io" && kind == "runtimeclass":
		return true
	case group == "admissionregistration.k8s.io" && (kind == "mutatingwebhookconfiguration" || kind == "validatingwebhookconfiguration"):
		return true
	case group == "certificates.k8s.io" && kind == "certificatesigningrequest":
		return true
	case group == "apiregistration.k8s.io" && kind == "apiservice":
		return true
	default:
		return false
	}
}

// SubmitClusterSync 提交异步集群状态同步任务。
func (s *TaskService) SubmitClusterSync(ctx context.Context, req model.AsyncClusterSyncRequest) (model.AsyncTask, error) {
	if strings.TrimSpace(req.ClusterID) == "" {
		return model.AsyncTask{}, response.BadRequest("集群 ID 不能为空", nil)
	}
	return s.submitScopedTask(ctx, model.TaskTypeClusterSync, req.ClusterID, req.ClusterID, false, req)
}

func (s *TaskService) markDetached(fn func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), taskTerminalPersistTimeout)
	defer cancel()
	return fn(ctx)
}

// FailTask 使用独立短超时上下文将指定任务标记为失败（供 Worker 异常恢复调用）。
func (s *TaskService) FailTask(_ context.Context, taskID, errMsg string) error {
	if s == nil || s.store == nil || strings.TrimSpace(taskID) == "" {
		return nil
	}
	return s.markDetached(func(c context.Context) error { return s.store.MarkFailed(c, taskID, errMsg) })
}

// ExecuteTask 由后台 Worker 消费队列消息后调用，执行具体异步运维任务并更新状态。
func (s *TaskService) ExecuteTask(ctx context.Context, msg model.AsyncTaskQueueMessage) error {
	if s == nil || s.store == nil {
		return errors.New("task service store is nil")
	}
	task, err := s.store.GetByID(ctx, msg.TaskID)
	if err != nil {
		if errors.Is(err, repository.ErrAsyncTaskNotFound) {
			return nil
		}
		return err
	}
	if task.Status == model.TaskStatusSucceeded || task.Status == model.TaskStatusFailed {
		return nil
	}
	claimed, err := s.store.MarkRunning(ctx, task.ID, 20)
	if err != nil {
		return err
	}
	if !claimed {
		reclaimed, handleErr := s.handleUnclaimedTask(ctx, task.ID)
		if handleErr != nil || !reclaimed {
			return handleErr
		}
	}
	fail := func(msg string) error { _ = s.FailTask(ctx, task.ID, msg); return nil }
	if s.executor == nil {
		return fail("任务执行器未配置")
	}
	if strings.TrimSpace(msg.Operator.UserID) == "" {
		return fail("缺少有效的任务执行者身份")
	}
	stopHeartbeat := s.startTaskHeartbeat(ctx, task.ID)
	resObj, execErr := s.dispatchTask(model.WithUser(ctx, msg.Operator), task)
	stopHeartbeat()
	if execErr != nil {
		return fail(execErr.Error())
	}
	rawResult, err := json.Marshal(resObj)
	if err != nil {
		return fail(fmt.Sprintf("序列化任务结果失败: %v", err))
	}
	return s.markDetached(func(c context.Context) error { return s.store.MarkSucceeded(c, task.ID, rawResult) })
}

func decodeTaskPayload[T any](raw json.RawMessage, label string) (T, error) {
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, fmt.Errorf("解析%s参数失败: %w", label, err)
	}
	return v, nil
}

func (s *TaskService) dispatchTask(ctx context.Context, task model.AsyncTask) (any, error) {
	switch task.Type {
	case model.TaskTypeNodeDrain:
		req, err := decodeTaskPayload[model.AsyncNodeDrainRequest](task.Payload, "节点驱逐")
		if err != nil {
			return nil, err
		}
		res, err := s.executor.DrainNode(ctx, req.ClusterID, req.NodeName, model.NodeDrainInput{
			IgnoreDaemonSets: req.IgnoreDaemonSets, DeleteEmptyDirData: req.DeleteEmptyDirData,
			Force: req.Force, GracePeriodSeconds: req.GracePeriodSeconds, TimeoutSeconds: req.TimeoutSeconds,
		})
		if err != nil || len(res.FailedPods) == 0 {
			return res, err
		}
		details := mapSlice(res.FailedPods, func(fp model.NodeDrainPodFailure) string {
			if fp.Namespace != "" {
				return fmt.Sprintf("%s/%s: %s", fp.Namespace, fp.Name, fp.Reason)
			}
			return fmt.Sprintf("%s: %s", fp.Name, fp.Reason)
		})
		return nil, fmt.Errorf("节点驱逐部分 Pod 失败 (%d/%d): %s", len(res.FailedPods), len(res.EvictedPods)+len(res.FailedPods), strings.Join(details, "; "))
	case model.TaskTypeApplyYAML:
		req, err := decodeTaskPayload[model.AsyncApplyYAMLRequest](task.Payload, " Apply YAML ")
		if err != nil {
			return nil, err
		}
		return s.executor.ApplyClusterYAML(ctx, req.ClusterID, model.ApplyYAMLInput{YAML: req.YAML, DefaultNamespace: req.DefaultNamespace, DryRun: req.DryRun})
	case model.TaskTypeClusterSync:
		req, err := decodeTaskPayload[model.AsyncClusterSyncRequest](task.Payload, "集群同步")
		if err != nil {
			return nil, err
		}
		return s.executor.Sync(ctx, req.ClusterID)
	default:
		return nil, fmt.Errorf("不支持的任务类型: %s", task.Type)
	}
}

func (s *TaskService) handleUnclaimedTask(ctx context.Context, taskID string) (bool, error) {
	latest, err := s.store.GetByID(ctx, taskID)
	if err != nil {
		if errors.Is(err, repository.ErrAsyncTaskNotFound) {
			return false, nil
		}
		return false, err
	}
	if latest.Status == model.TaskStatusPending {
		return s.store.MarkRunning(ctx, taskID, 20)
	}
	if latest.Status != model.TaskStatusRunning {
		return false, nil
	}
	staleBefore := time.Now().Add(-taskStaleRunningTimeout)
	if latest.UpdatedAt.IsZero() || latest.UpdatedAt.After(staleBefore) {
		return false, fmt.Errorf("%w: %s", ErrTaskStillRunning, taskID)
	}
	lifecycle, ok := s.store.(TaskLifecycleStore)
	if !ok {
		if latest.Type == model.TaskTypeClusterSync {
			return false, fmt.Errorf("%w: %s", ErrTaskStillRunning, taskID)
		}
		_ = s.FailTask(ctx, latest.ID, "工作节点在任务处理期间异常中断，请核实目标资源状态后按需重试")
		return false, nil
	}
	if latest.Type == model.TaskTypeClusterSync {
		reclaimed, err := lifecycle.ReclaimStaleRunning(ctx, latest.ID, staleBefore, 20)
		if err != nil || reclaimed {
			return reclaimed, err
		}
		return false, fmt.Errorf("%w: %s", ErrTaskStillRunning, taskID)
	}
	_, err = lifecycle.FailStaleRunning(ctx, latest.ID, staleBefore, "工作节点在任务处理期间异常中断，为防止重复变更已中止，请核实目标资源状态后按需重试")
	return false, err
}

func (s *TaskService) startTaskHeartbeat(ctx context.Context, taskID string) func() {
	lifecycle, ok := s.store.(TaskLifecycleStore)
	if !ok || taskHeartbeatInterval <= 0 {
		return func() {}
	}
	hbCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(taskHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-ticker.C:
				beatCtx, beatCancel := context.WithTimeout(hbCtx, min(taskHeartbeatInterval, 5*time.Second))
				_ = lifecycle.TouchHeartbeat(beatCtx, taskID)
				beatCancel()
			}
		}
	}()
	return func() { cancel(); <-done }
}
