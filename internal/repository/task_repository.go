package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"aero-kube/internal/model"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrAsyncTaskNotFound 表示指定异步任务不存在。
var ErrAsyncTaskNotFound = errors.New("async task not found")

const asyncTaskCols = `id::text, type, status, COALESCE(cluster_id::text, ''), target, payload, result, error_message, progress, COALESCE(created_by::text, ''), created_by_name, started_at, finished_at, created_at, updated_at`

// TaskRepository 提供 async_tasks 表的持久化访问。
type TaskRepository struct{ pool *pgxpool.Pool }

// NewTaskRepository 创建异步任务仓储实例。
func NewTaskRepository(pool *pgxpool.Pool) *TaskRepository { return &TaskRepository{pool: pool} }

// SupportsScopedList 表明 TaskRepository 支持在 SQL 层直接下推数据范围过滤与分页。
func (*TaskRepository) SupportsScopedList() bool { return true }

func (r *TaskRepository) ready() bool { return r != nil && r.pool != nil }

// Create 插入一条待执行的异步任务记录。
func (r *TaskRepository) Create(ctx context.Context, task model.AsyncTask) (model.AsyncTask, error) {
	if !r.ready() {
		return model.AsyncTask{}, errNilPool
	}
	payload, status := task.Payload, task.Status
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	if status == "" {
		status = model.TaskStatusPending
	}
	return scanAsyncTask(r.pool.QueryRow(ctx, `INSERT INTO async_tasks (type, status, cluster_id, target, payload, progress, created_by, created_by_name) VALUES ($1,$2,$3::uuid,$4,$5::jsonb,$6,$7::uuid,$8) RETURNING `+asyncTaskCols,
		task.Type, status, trimNullArg(task.ClusterID), task.Target, []byte(payload), task.Progress, trimNullArg(task.CreatedBy), task.CreatedByName))
}

// GetByID 按任务 ID 查询异步任务详情。
func (r *TaskRepository) GetByID(ctx context.Context, id string) (model.AsyncTask, error) {
	if !r.ready() {
		return model.AsyncTask{}, errNilPool
	}
	return queryOne(ctx, r.pool, "SELECT "+asyncTaskCols+" FROM async_tasks WHERE id = $1::uuid", scanAsyncTask, ErrAsyncTaskNotFound, id)
}

// List 按条件分页查询异步任务列表。
func (r *TaskRepository) List(ctx context.Context, q model.AsyncTaskQuery) (model.RBACPage[model.AsyncTask], error) {
	if !r.ready() {
		return model.RBACPage[model.AsyncTask]{Items: []model.AsyncTask{}}, nil
	}
	page, pageSize := clampPage(q.Page, q.PageSize)
	conds, args := []string{"1=1"}, make([]any, 0, 10)
	addArg := func(v any) int { args = append(args, v); return len(args) }
	if q.FilterScope {
		var scopeParts []string
		if uid := strings.TrimSpace(q.ViewerUserID); uid != "" {
			uidArg := fmt.Sprintf("$%d::uuid", addArg(uid))
			scopeParts = append(scopeParts, fmt.Sprintf("(cluster_id IS NULL AND created_by = %s)", uidArg))
			if len(q.AllowedClusterIDs) > 0 {
				scopeParts = append(scopeParts, fmt.Sprintf("(cluster_id = ANY($%d::text[]::uuid[]) AND created_by = %s)", addArg(q.AllowedClusterIDs), uidArg))
			}
		}
		if len(q.AllowedAllNSClusterIDs) > 0 {
			scopeParts = append(scopeParts, fmt.Sprintf("cluster_id = ANY($%d::text[]::uuid[])", addArg(q.AllowedAllNSClusterIDs)))
		}
		if len(scopeParts) == 0 {
			return model.RBACPage[model.AsyncTask]{Items: []model.AsyncTask{}, Page: page, PageSize: pageSize}, nil
		}
		conds = append(conds, "("+strings.Join(scopeParts, " OR ")+")")
	}
	if v := strings.TrimSpace(q.Status); v != "" {
		conds = append(conds, fmt.Sprintf("status = $%d", addArg(v)))
	}
	if v := strings.TrimSpace(q.Type); v != "" {
		conds = append(conds, fmt.Sprintf("type = $%d", addArg(v)))
	}
	if v := strings.TrimSpace(q.ClusterID); v != "" {
		conds = append(conds, fmt.Sprintf("cluster_id = $%d::uuid", addArg(v)))
	}
	if v := strings.TrimSpace(q.Search); v != "" {
		i := addArg("%" + v + "%")
		conds = append(conds, fmt.Sprintf("(target ILIKE $%d OR type ILIKE $%d OR created_by_name ILIKE $%d)", i, i, i))
	}
	return queryPage(ctx, r.pool, asyncTaskCols, " FROM async_tasks WHERE "+strings.Join(conds, " AND "), "created_at DESC", page, pageSize, scanAsyncTask, args...)
}

func (r *TaskRepository) execChangedIfReady(ctx context.Context, sql string, args ...any) (bool, error) {
	if !r.ready() {
		return false, errNilPool
	}
	return execChanged(ctx, r.pool, sql, args...)
}

func (r *TaskRepository) execIfReady(ctx context.Context, sql string, args ...any) error {
	if !r.ready() {
		return errNilPool
	}
	_, err := r.pool.Exec(ctx, sql, args...)
	return err
}

// MarkRunning 原子地将待执行任务状态更新为运行中；若任务已非 pending 状态则返回 false。
func (r *TaskRepository) MarkRunning(ctx context.Context, id string, progress int) (bool, error) {
	return r.execChangedIfReady(ctx, `UPDATE async_tasks SET status=$2, progress=$3, started_at=COALESCE(started_at,NOW()), updated_at=NOW() WHERE id=$1::uuid AND status=$4`, id, model.TaskStatusRunning, progress, model.TaskStatusPending)
}

// TouchHeartbeat 刷新运行中异步任务的心跳时间戳，标识执行节点仍存活。
func (r *TaskRepository) TouchHeartbeat(ctx context.Context, id string) error {
	return r.execIfReady(ctx, `UPDATE async_tasks SET updated_at=NOW() WHERE id=$1::uuid AND status=$2`, id, model.TaskStatusRunning)
}

// ReclaimStaleRunning 原子接管心跳已过期的运行中任务（用于幂等任务崩溃恢复）。
func (r *TaskRepository) ReclaimStaleRunning(ctx context.Context, id string, staleBefore time.Time, progress int) (bool, error) {
	return r.execChangedIfReady(ctx, `UPDATE async_tasks SET progress=$3, started_at=NOW(), updated_at=NOW() WHERE id=$1::uuid AND status=$2 AND updated_at<$4`, id, model.TaskStatusRunning, progress, staleBefore)
}

// FailStaleRunning 原子终结心跳已过期的运行中非幂等任务，避免旧 Worker 崩溃后永久卡死在 running 态。
func (r *TaskRepository) FailStaleRunning(ctx context.Context, id string, staleBefore time.Time, errMsg string) (bool, error) {
	return r.execChangedIfReady(ctx, `UPDATE async_tasks SET status=$2, error_message=$3, finished_at=NOW(), updated_at=NOW() WHERE id=$1::uuid AND status=$4 AND updated_at<$5`, id, model.TaskStatusFailed, errMsg, model.TaskStatusRunning, staleBefore)
}

// MarkSucceeded 将任务状态标记为成功并保存执行结果。
func (r *TaskRepository) MarkSucceeded(ctx context.Context, id string, result json.RawMessage) error {
	var resArg any
	if len(result) > 0 {
		resArg = []byte(result)
	}
	return r.execIfReady(ctx, `UPDATE async_tasks SET status=$2, progress=100, result=$3::jsonb, error_message='', finished_at=NOW(), updated_at=NOW() WHERE id=$1::uuid`, id, model.TaskStatusSucceeded, resArg)
}

// MarkFailed 将任务状态标记为失败并记录错误原因。
func (r *TaskRepository) MarkFailed(ctx context.Context, id, errMsg string) error {
	return r.execIfReady(ctx, `UPDATE async_tasks SET status=$2, error_message=$3, finished_at=NOW(), updated_at=NOW() WHERE id=$1::uuid`, id, model.TaskStatusFailed, errMsg)
}

func scanAsyncTask(row pgx.Row) (model.AsyncTask, error) {
	var (
		t               model.AsyncTask
		payload, result []byte
	)
	if err := row.Scan(&t.ID, &t.Type, &t.Status, &t.ClusterID, &t.Target, &payload, &result, &t.ErrorMessage, &t.Progress, &t.CreatedBy, &t.CreatedByName, &t.StartedAt, &t.FinishedAt, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return model.AsyncTask{}, err
	}
	t.TaskID = t.ID
	if len(payload) > 0 {
		t.Payload = json.RawMessage(payload)
	}
	if len(result) > 0 {
		t.Result = json.RawMessage(result)
	}
	return t, nil
}
