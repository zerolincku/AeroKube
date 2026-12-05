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

// TaskRepository 提供 async_tasks 表的持久化访问。
type TaskRepository struct {
	pool *pgxpool.Pool
}

// NewTaskRepository 创建异步任务仓储实例。
func NewTaskRepository(pool *pgxpool.Pool) *TaskRepository {
	return &TaskRepository{pool: pool}
}

// Create 插入一条待执行的异步任务记录。
func (r *TaskRepository) Create(ctx context.Context, task model.AsyncTask) (model.AsyncTask, error) {
	if r == nil || r.pool == nil {
		return model.AsyncTask{}, errors.New("database pool is nil")
	}
	payload := task.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	var clusterID any
	if strings.TrimSpace(task.ClusterID) != "" {
		clusterID = strings.TrimSpace(task.ClusterID)
	}
	var createdBy any
	if strings.TrimSpace(task.CreatedBy) != "" {
		createdBy = strings.TrimSpace(task.CreatedBy)
	}
	status := task.Status
	if status == "" {
		status = model.TaskStatusPending
	}

	row := r.pool.QueryRow(ctx, `
		INSERT INTO async_tasks (
			type, status, cluster_id, target, payload, progress, created_by, created_by_name
		) VALUES (
			$1, $2, $3::uuid, $4, $5::jsonb, $6, $7::uuid, $8
		)
		RETURNING id::text, type, status, COALESCE(cluster_id::text, ''), target,
		          payload, result, error_message, progress,
		          COALESCE(created_by::text, ''), created_by_name,
		          started_at, finished_at, created_at, updated_at
	`, task.Type, status, clusterID, task.Target, []byte(payload), task.Progress, createdBy, task.CreatedByName)

	return scanAsyncTask(row)
}

// GetByID 按任务 ID 查询异步任务详情。
func (r *TaskRepository) GetByID(ctx context.Context, id string) (model.AsyncTask, error) {
	if r == nil || r.pool == nil {
		return model.AsyncTask{}, errors.New("database pool is nil")
	}
	row := r.pool.QueryRow(ctx, `
		SELECT id::text, type, status, COALESCE(cluster_id::text, ''), target,
		       payload, result, error_message, progress,
		       COALESCE(created_by::text, ''), created_by_name,
		       started_at, finished_at, created_at, updated_at
		FROM async_tasks
		WHERE id = $1::uuid
	`, id)
	t, err := scanAsyncTask(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.AsyncTask{}, ErrAsyncTaskNotFound
		}
		return model.AsyncTask{}, err
	}
	return t, nil
}

// SupportsScopedList 表明 TaskRepository 支持在 SQL 层直接下推数据范围过滤与分页。
func (*TaskRepository) SupportsScopedList() bool {
	return true
}

// List 按条件分页查询异步任务列表。
func (r *TaskRepository) List(ctx context.Context, query model.AsyncTaskQuery) (model.RBACPage[model.AsyncTask], error) {
	if r == nil || r.pool == nil {
		return model.RBACPage[model.AsyncTask]{Items: []model.AsyncTask{}}, nil
	}
	page := query.Page
	if page <= 0 {
		page = 1
	}
	pageSize := query.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	conds := []string{"1=1"}
	args := make([]any, 0, 10)
	argIdx := 1

	if query.FilterScope {
		var scopeParts []string
		if uid := strings.TrimSpace(query.ViewerUserID); uid != "" {
			args = append(args, uid)
			uidArg := fmt.Sprintf("$%d::uuid", argIdx)
			argIdx++
			scopeParts = append(scopeParts, fmt.Sprintf("(cluster_id IS NULL AND created_by = %s)", uidArg))
			if len(query.AllowedClusterIDs) > 0 {
				args = append(args, query.AllowedClusterIDs)
				allowedArg := fmt.Sprintf("$%d::text[]::uuid[]", argIdx)
				argIdx++
				scopeParts = append(scopeParts, fmt.Sprintf("(cluster_id = ANY(%s) AND created_by = %s)", allowedArg, uidArg))
			}
		}
		if len(query.AllowedAllNSClusterIDs) > 0 {
			args = append(args, query.AllowedAllNSClusterIDs)
			allNSArg := fmt.Sprintf("$%d::text[]::uuid[]", argIdx)
			argIdx++
			scopeParts = append(scopeParts, fmt.Sprintf("cluster_id = ANY(%s)", allNSArg))
		}
		if len(scopeParts) == 0 {
			return model.RBACPage[model.AsyncTask]{
				Items:    []model.AsyncTask{},
				Page:     page,
				PageSize: pageSize,
				Total:    0,
			}, nil
		}
		conds = append(conds, "("+strings.Join(scopeParts, " OR ")+")")
	}

	if v := strings.TrimSpace(query.Status); v != "" {
		conds = append(conds, fmt.Sprintf("status = $%d", argIdx))
		args = append(args, v)
		argIdx++
	}
	if v := strings.TrimSpace(query.Type); v != "" {
		conds = append(conds, fmt.Sprintf("type = $%d", argIdx))
		args = append(args, v)
		argIdx++
	}
	if v := strings.TrimSpace(query.ClusterID); v != "" {
		conds = append(conds, fmt.Sprintf("cluster_id = $%d::uuid", argIdx))
		args = append(args, v)
		argIdx++
	}
	if v := strings.TrimSpace(query.Search); v != "" {
		conds = append(conds, fmt.Sprintf("(target ILIKE $%d OR type ILIKE $%d OR created_by_name ILIKE $%d)", argIdx, argIdx, argIdx))
		args = append(args, "%"+v+"%")
		argIdx++
	}

	whereClause := strings.Join(conds, " AND ")
	var total int64
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM async_tasks WHERE %s", whereClause)
	if err := r.pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return model.RBACPage[model.AsyncTask]{}, err
	}

	offset := (page - 1) * pageSize
	listArgs := append(append([]any{}, args...), pageSize, offset)
	listSQL := fmt.Sprintf(`
		SELECT id::text, type, status, COALESCE(cluster_id::text, ''), target,
		       payload, result, error_message, progress,
		       COALESCE(created_by::text, ''), created_by_name,
		       started_at, finished_at, created_at, updated_at
		FROM async_tasks
		WHERE %s
		ORDER BY created_at DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, argIdx, argIdx+1)

	rows, err := r.pool.Query(ctx, listSQL, listArgs...)
	if err != nil {
		return model.RBACPage[model.AsyncTask]{}, err
	}
	defer rows.Close()

	items := make([]model.AsyncTask, 0, pageSize)
	for rows.Next() {
		item, scanErr := scanAsyncTask(rows)
		if scanErr != nil {
			return model.RBACPage[model.AsyncTask]{}, scanErr
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return model.RBACPage[model.AsyncTask]{}, err
	}

	return model.RBACPage[model.AsyncTask]{
		Items:    items,
		Page:     page,
		PageSize: pageSize,
		Total:    total,
	}, nil
}

// MarkRunning 原子地将待执行任务状态更新为运行中；若任务已非 pending 状态则返回 false。
func (r *TaskRepository) MarkRunning(ctx context.Context, id string, progress int) (bool, error) {
	if r == nil || r.pool == nil {
		return false, errors.New("database pool is nil")
	}
	tag, err := r.pool.Exec(ctx, `
		UPDATE async_tasks
		SET status = $2,
		    progress = $3,
		    started_at = COALESCE(started_at, NOW()),
		    updated_at = NOW()
		WHERE id = $1::uuid AND status = $4
	`, id, model.TaskStatusRunning, progress, model.TaskStatusPending)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// TouchHeartbeat 刷新运行中异步任务的心跳时间戳，标识执行节点仍存活。
func (r *TaskRepository) TouchHeartbeat(ctx context.Context, id string) error {
	if r == nil || r.pool == nil {
		return errors.New("database pool is nil")
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE async_tasks
		SET updated_at = NOW()
		WHERE id = $1::uuid AND status = $2
	`, id, model.TaskStatusRunning)
	return err
}

// ReclaimStaleRunning 原子接管心跳已过期的运行中任务（用于幂等任务崩溃恢复）。
func (r *TaskRepository) ReclaimStaleRunning(ctx context.Context, id string, staleBefore time.Time, progress int) (bool, error) {
	if r == nil || r.pool == nil {
		return false, errors.New("database pool is nil")
	}
	tag, err := r.pool.Exec(ctx, `
		UPDATE async_tasks
		SET progress = $3,
		    started_at = NOW(),
		    updated_at = NOW()
		WHERE id = $1::uuid AND status = $2 AND updated_at < $4
	`, id, model.TaskStatusRunning, progress, staleBefore)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// FailStaleRunning 原子终结心跳已过期的运行中非幂等任务，避免旧 Worker 崩溃后永久卡死在 running 态。
func (r *TaskRepository) FailStaleRunning(ctx context.Context, id string, staleBefore time.Time, errMsg string) (bool, error) {
	if r == nil || r.pool == nil {
		return false, errors.New("database pool is nil")
	}
	tag, err := r.pool.Exec(ctx, `
		UPDATE async_tasks
		SET status = $2,
		    error_message = $3,
		    finished_at = NOW(),
		    updated_at = NOW()
		WHERE id = $1::uuid AND status = $4 AND updated_at < $5
	`, id, model.TaskStatusFailed, errMsg, model.TaskStatusRunning, staleBefore)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// MarkSucceeded 将任务状态标记为成功并保存执行结果。
func (r *TaskRepository) MarkSucceeded(ctx context.Context, id string, result json.RawMessage) error {
	if r == nil || r.pool == nil {
		return errors.New("database pool is nil")
	}
	var resArg any
	if len(result) > 0 {
		resArg = []byte(result)
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE async_tasks
		SET status = $2,
		    progress = 100,
		    result = $3::jsonb,
		    error_message = '',
		    finished_at = NOW(),
		    updated_at = NOW()
		WHERE id = $1::uuid
	`, id, model.TaskStatusSucceeded, resArg)
	return err
}

// MarkFailed 将任务状态标记为失败并记录错误原因。
func (r *TaskRepository) MarkFailed(ctx context.Context, id string, errMsg string) error {
	if r == nil || r.pool == nil {
		return errors.New("database pool is nil")
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE async_tasks
		SET status = $2,
		    error_message = $3,
		    finished_at = NOW(),
		    updated_at = NOW()
		WHERE id = $1::uuid
	`, id, model.TaskStatusFailed, errMsg)
	return err
}

type taskScanner interface {
	Scan(dest ...any) error
}

func scanAsyncTask(row taskScanner) (model.AsyncTask, error) {
	var (
		t       model.AsyncTask
		payload []byte
		result  []byte
	)
	err := row.Scan(
		&t.ID,
		&t.Type,
		&t.Status,
		&t.ClusterID,
		&t.Target,
		&payload,
		&result,
		&t.ErrorMessage,
		&t.Progress,
		&t.CreatedBy,
		&t.CreatedByName,
		&t.StartedAt,
		&t.FinishedAt,
		&t.CreatedAt,
		&t.UpdatedAt,
	)
	if err != nil {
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
