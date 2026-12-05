// Package worker 承载后台异步任务队列消费者。
package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"aero-kube/internal/model"
	"aero-kube/pkg/queue"
)

// TaskProcessor 定义异步任务执行处理器接口。
type TaskProcessor interface {
	ExecuteTask(ctx context.Context, msg model.AsyncTaskQueueMessage) error
}

type taskFailureMarker interface {
	FailTask(ctx context.Context, taskID string, errMsg string) error
}

// TaskWorker 消费 PGMQ/RabbitMQ 队列中的平台异步运维任务。
type TaskWorker struct {
	worker *queue.Worker
}

// NewTaskWorker 创建并配置异步任务队列消费者。
func NewTaskWorker(taskQueue queue.TaskQueue, queueName string, processor TaskProcessor) (*TaskWorker, error) {
	if taskQueue == nil {
		return nil, errors.New("task queue is required")
	}
	if processor == nil {
		return nil, errors.New("task processor is required")
	}

	w, err := queue.NewQueueWorker(
		taskQueue,
		queueName,
		func(ctx context.Context, msg queue.Message) (retErr error) {
			var payload model.AsyncTaskQueueMessage
			if err := json.Unmarshal(msg.Payload, &payload); err != nil {
				slog.Error("invalid async task queue payload, dropping message", "msg_id", msg.ID, "err", err)
				return nil
			}
			if payload.TaskID == "" {
				return nil
			}
			defer func() {
				if r := recover(); r != nil {
					slog.Error("async task execution panicked",
						"task_id", payload.TaskID,
						"msg_id", msg.ID,
						"panic", r,
						"stack", string(debug.Stack()),
					)
					if marker, ok := processor.(taskFailureMarker); ok {
						failCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						if err := marker.FailTask(failCtx, payload.TaskID, fmt.Sprintf("任务执行发生内部异常: %v", r)); err != nil {
							slog.Error("mark panicked async task failed error", "task_id", payload.TaskID, "err", err)
						}
					}
					retErr = nil
				}
			}()
			return processor.ExecuteTask(ctx, payload)
		},
		queue.WithConcurrency(2),
		queue.WithBatchSize(5),
		queue.WithWorkerVisibilityTimeout(6*time.Minute),
		queue.WithPollInterval(time.Second),
	)
	if err != nil {
		return nil, err
	}
	return &TaskWorker{worker: w}, nil
}

// Start 启动后台队列消费循环。
func (w *TaskWorker) Start(ctx context.Context) error {
	if w == nil || w.worker == nil {
		return nil
	}
	return w.worker.Start(ctx)
}

// Close 优雅停止后台队列消费者。
func (w *TaskWorker) Close() {
	if w == nil || w.worker == nil {
		return
	}
	w.worker.Close()
}
