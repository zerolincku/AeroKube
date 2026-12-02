package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/response"
	"aero-kube/pkg/queue"
)

const DefaultAsyncTaskQueue = "async_tasks"

// TaskStore 定义异步任务持久化接口。
type TaskStore interface {
	Create(ctx context.Context, task model.AsyncTask) (model.AsyncTask, error)
	GetByID(ctx context.Context, id string) (model.AsyncTask, error)
	List(ctx context.Context, query model.AsyncTaskQuery) (model.RBACPage[model.AsyncTask], error)
	MarkRunning(ctx context.Context, id string, progress int) error
	MarkSucceeded(ctx context.Context, id string, result json.RawMessage) error
	MarkFailed(ctx context.Context, id string, errMsg string) error
}

// TaskClusterExecutor 定义异步任务依赖的集群执行器能力。
type TaskClusterExecutor interface {
	DrainNode(ctx context.Context, clusterID, nodeName string, input model.NodeDrainInput) (model.NodeDrainResult, error)
	ApplyClusterYAML(ctx context.Context, clusterID string, input model.ApplyYAMLInput) (model.ApplyYAMLResult, error)
	Sync(ctx context.Context, id string) (model.Cluster, error)
}

// TaskService 提供异步运维任务的提交、查询与后台执行编排。
type TaskService struct {
	store     TaskStore
	queue     queue.TaskQueue
	queueName string
	executor  TaskClusterExecutor
}

// NewTaskService 创建异步任务编排服务。
func NewTaskService(store TaskStore, taskQueue queue.TaskQueue, queueName string, executor TaskClusterExecutor) *TaskService {
	if strings.TrimSpace(queueName) == "" {
		queueName = DefaultAsyncTaskQueue
	}
	return &TaskService{
		store:     store,
		queue:     taskQueue,
		queueName: strings.TrimSpace(queueName),
		executor:  executor,
	}
}

// QueueName 返回当前异步任务使用的队列名。
func (s *TaskService) QueueName() string {
	if s == nil || s.queueName == "" {
		return DefaultAsyncTaskQueue
	}
	return s.queueName
}

// ListTasks 分页查询异步任务列表。
func (s *TaskService) ListTasks(ctx context.Context, query model.AsyncTaskQuery) (model.RBACPage[model.AsyncTask], error) {
	if s == nil || s.store == nil {
		return model.RBACPage[model.AsyncTask]{Items: []model.AsyncTask{}}, nil
	}
	return s.store.List(ctx, query)
}

// GetTask 查询单条异步任务详情。
func (s *TaskService) GetTask(ctx context.Context, taskID string) (model.AsyncTask, error) {
	if s == nil || s.store == nil {
		return model.AsyncTask{}, response.NotFound("异步任务不存在")
	}
	task, err := s.store.GetByID(ctx, taskID)
	if err != nil {
		if errors.Is(err, repository.ErrAsyncTaskNotFound) {
			return model.AsyncTask{}, response.NotFound("异步任务不存在")
		}
		return model.AsyncTask{}, response.Internal("查询异步任务失败", err)
	}
	return task, nil
}

// SubmitNodeDrain 提交异步节点驱逐任务。
func (s *TaskService) SubmitNodeDrain(ctx context.Context, req model.AsyncNodeDrainRequest) (model.AsyncTask, error) {
	if strings.TrimSpace(req.ClusterID) == "" || strings.TrimSpace(req.NodeName) == "" {
		return model.AsyncTask{}, response.BadRequest("集群 ID 与节点名称不能为空", nil)
	}
	rawPayload, err := json.Marshal(req)
	if err != nil {
		return model.AsyncTask{}, response.Internal("序列化任务参数失败", err)
	}
	return s.submitTask(ctx, model.TaskTypeNodeDrain, req.ClusterID, req.NodeName, rawPayload)
}

// SubmitApplyYAML 提交异步多文档 YAML 应用任务。
func (s *TaskService) SubmitApplyYAML(ctx context.Context, req model.AsyncApplyYAMLRequest) (model.AsyncTask, error) {
	if strings.TrimSpace(req.ClusterID) == "" || strings.TrimSpace(req.YAML) == "" {
		return model.AsyncTask{}, response.BadRequest("集群 ID 与 YAML 内容不能为空", nil)
	}
	rawPayload, err := json.Marshal(req)
	if err != nil {
		return model.AsyncTask{}, response.Internal("序列化任务参数失败", err)
	}
	target := strings.TrimSpace(req.DefaultNamespace)
	if target == "" {
		target = "cluster-wide"
	}
	return s.submitTask(ctx, model.TaskTypeApplyYAML, req.ClusterID, target, rawPayload)
}

// SubmitClusterSync 提交异步集群状态同步任务。
func (s *TaskService) SubmitClusterSync(ctx context.Context, req model.AsyncClusterSyncRequest) (model.AsyncTask, error) {
	if strings.TrimSpace(req.ClusterID) == "" {
		return model.AsyncTask{}, response.BadRequest("集群 ID 不能为空", nil)
	}
	rawPayload, err := json.Marshal(req)
	if err != nil {
		return model.AsyncTask{}, response.Internal("序列化任务参数失败", err)
	}
	return s.submitTask(ctx, model.TaskTypeClusterSync, req.ClusterID, req.ClusterID, rawPayload)
}

func (s *TaskService) submitTask(ctx context.Context, taskType, clusterID, target string, payload json.RawMessage) (model.AsyncTask, error) {
	if s == nil || s.store == nil {
		return model.AsyncTask{}, response.Internal("任务存储未初始化", nil)
	}
	var operator model.UserContext
	if u, ok := model.UserFromContext(ctx); ok {
		operator = u
	}

	created, err := s.store.Create(ctx, model.AsyncTask{
		Type:          taskType,
		Status:        model.TaskStatusPending,
		ClusterID:     clusterID,
		Target:        target,
		Payload:       payload,
		Progress:      0,
		CreatedBy:     operator.UserID,
		CreatedByName: operator.Username,
	})
	if err != nil {
		return model.AsyncTask{}, response.Internal("创建异步任务失败", err)
	}

	msg := model.AsyncTaskQueueMessage{
		TaskID:   created.ID,
		Operator: operator,
	}
	if s.queue != nil {
		if _, err := s.queue.Enqueue(ctx, s.QueueName(), msg); err != nil {
			_ = s.store.MarkFailed(ctx, created.ID, fmt.Sprintf("任务入队失败: %v", err))
			return model.AsyncTask{}, response.Internal("异步任务入队失败", err)
		}
	} else {
		// 无外部队列时在后台协程执行，确保单测与轻量环境也能闭环
		go func(m model.AsyncTaskQueueMessage) {
			if execErr := s.ExecuteTask(context.Background(), m); execErr != nil {
				slog.Warn("async task fallback execution failed", "task_id", m.TaskID, "err", execErr)
			}
		}(msg)
	}
	return created, nil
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

	if err := s.store.MarkRunning(ctx, task.ID, 20); err != nil {
		return err
	}
	if s.executor == nil {
		_ = s.store.MarkFailed(ctx, task.ID, "任务执行器未配置")
		return nil
	}

	execCtx := ctx
	if msg.Operator.UserID != "" {
		execCtx = model.WithUser(ctx, msg.Operator)
	}

	var (
		resObj  any
		execErr error
	)

	switch task.Type {
	case model.TaskTypeNodeDrain:
		var req model.AsyncNodeDrainRequest
		if err := json.Unmarshal(task.Payload, &req); err != nil {
			execErr = fmt.Errorf("解析节点驱逐参数失败: %w", err)
		} else {
			resObj, execErr = s.executor.DrainNode(execCtx, req.ClusterID, req.NodeName, model.NodeDrainInput{
				IgnoreDaemonSets:   req.IgnoreDaemonSets,
				DeleteEmptyDirData: req.DeleteEmptyDirData,
				Force:              req.Force,
				GracePeriodSeconds: req.GracePeriodSeconds,
				TimeoutSeconds:     req.TimeoutSeconds,
			})
		}
	case model.TaskTypeApplyYAML:
		var req model.AsyncApplyYAMLRequest
		if err := json.Unmarshal(task.Payload, &req); err != nil {
			execErr = fmt.Errorf("解析 Apply YAML 参数失败: %w", err)
		} else {
			resObj, execErr = s.executor.ApplyClusterYAML(execCtx, req.ClusterID, model.ApplyYAMLInput{
				YAML:             req.YAML,
				DefaultNamespace: req.DefaultNamespace,
				DryRun:           req.DryRun,
			})
		}
	case model.TaskTypeClusterSync:
		var req model.AsyncClusterSyncRequest
		if err := json.Unmarshal(task.Payload, &req); err != nil {
			execErr = fmt.Errorf("解析集群同步参数失败: %w", err)
		} else {
			resObj, execErr = s.executor.Sync(execCtx, req.ClusterID)
		}
	default:
		execErr = fmt.Errorf("不支持的任务类型: %s", task.Type)
	}

	if execErr != nil {
		_ = s.store.MarkFailed(ctx, task.ID, execErr.Error())
		return nil
	}

	rawResult, marshalErr := json.Marshal(resObj)
	if marshalErr != nil {
		_ = s.store.MarkFailed(ctx, task.ID, fmt.Sprintf("序列化任务结果失败: %v", marshalErr))
		return nil
	}
	return s.store.MarkSucceeded(ctx, task.ID, rawResult)
}
