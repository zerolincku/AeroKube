package worker

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"aero-kube/internal/model"
	"aero-kube/pkg/queue"
)

type panicTaskProcessor struct {
	mu           sync.Mutex
	failedTaskID string
	failedMsg    string
	failedCh     chan struct{}
}

func (p *panicTaskProcessor) ExecuteTask(_ context.Context, _ model.AsyncTaskQueueMessage) error {
	panic("simulated worker boom")
}

func (p *panicTaskProcessor) FailTask(_ context.Context, taskID string, errMsg string) error {
	p.mu.Lock()
	p.failedTaskID = taskID
	p.failedMsg = errMsg
	p.mu.Unlock()
	select {
	case p.failedCh <- struct{}{}:
	default:
	}
	return nil
}

type singleMsgQueue struct {
	mu       sync.Mutex
	sent     bool
	acked    bool
	ackedCh  chan struct{}
	msgBytes []byte
}

func (q *singleMsgQueue) Enqueue(_ context.Context, _ string, _ any, _ ...queue.EnqueueOption) (string, error) {
	return "1", nil
}

func (q *singleMsgQueue) Receive(_ context.Context, _ string, _ time.Duration, _ int32) ([]queue.Message, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.sent {
		return nil, nil
	}
	q.sent = true
	return []queue.Message{{ID: "msg-1", Payload: q.msgBytes}}, nil
}

func (q *singleMsgQueue) Ack(_ context.Context, _ string, _ string) error {
	q.mu.Lock()
	q.acked = true
	q.mu.Unlock()
	select {
	case q.ackedCh <- struct{}{}:
	default:
	}
	return nil
}

func TestTaskWorkerRecoversPanicMarksFailedAndAcksMessage(t *testing.T) {
	payload, _ := json.Marshal(model.AsyncTaskQueueMessage{
		TaskID:   "task-panic-1",
		Operator: model.UserContext{UserID: "u-1"},
	})
	q := &singleMsgQueue{
		msgBytes: payload,
		ackedCh:  make(chan struct{}, 1),
	}
	proc := &panicTaskProcessor{failedCh: make(chan struct{}, 1)}

	w, err := NewTaskWorker(q, "async_tasks", proc)
	if err != nil {
		t.Fatalf("NewTaskWorker failed: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := w.Start(ctx); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer w.Close()

	select {
	case <-proc.failedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for panicked task to be marked failed")
	}
	select {
	case <-q.ackedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for panicked message to be acked")
	}

	proc.mu.Lock()
	defer proc.mu.Unlock()
	if proc.failedTaskID != "task-panic-1" || proc.failedMsg == "" {
		t.Fatalf("unexpected failed task info: id=%q msg=%q", proc.failedTaskID, proc.failedMsg)
	}
}
