package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"aero-kube/internal/model"

	"github.com/gin-gonic/gin"
)

type failingAIFlushWriter struct {
	*httptest.ResponseRecorder
	failAfter int
	writes    int
}

func (f *failingAIFlushWriter) Write(p []byte) (int, error) {
	f.writes++
	if f.writes > f.failAfter {
		return 0, errors.New("broken pipe")
	}
	return f.ResponseRecorder.Write(p)
}

func (f *failingAIFlushWriter) Flush() {}

func TestStreamAISSEExitsOnWaitingApprovalAndWriteError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("exits immediately when run is waiting_approval", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/runs/r1/events", nil)

		ch := make(chan model.AIRunEvent, 1)
		done := make(chan struct{})
		go func() {
			streamAISSE(c, model.AIRunStatusWaitingApproval, 0, nil, ch)
			close(done)
		}()

		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatalf("streamAISSE hung on waiting_approval status")
		}
	})

	t.Run("exits immediately on write error", func(t *testing.T) {
		fw := &failingAIFlushWriter{ResponseRecorder: httptest.NewRecorder(), failAfter: 0}
		c, _ := gin.CreateTestContext(fw)
		c.Request = httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/runs/r1/events", nil)

		ch := make(chan model.AIRunEvent, 1)
		ch <- model.AIRunEvent{Seq: 1, EventType: "text_delta", Payload: json.RawMessage(`{"delta":"hi"}`)}

		done := make(chan struct{})
		go func() {
			streamAISSE(c, model.AIRunStatusRunning, 0, nil, ch)
			close(done)
		}()

		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatalf("streamAISSE did not exit on write error")
		}
	})

	t.Run("delivers live terminal event and deduplicates history", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/runs/r1/events", nil)

		history := []model.AIRunEvent{
			{Seq: 1, EventType: "run_started", Payload: json.RawMessage(`{"run_id":"r1"}`)},
		}
		ch := make(chan model.AIRunEvent, 2)
		ch <- model.AIRunEvent{Seq: 1, EventType: "run_started", Payload: json.RawMessage(`{"run_id":"r1"}`)}
		ch <- model.AIRunEvent{Seq: 2, EventType: "run_completed", Payload: json.RawMessage(`{"run_id":"r1"}`)}

		done := make(chan struct{})
		go func() {
			streamAISSE(c, model.AIRunStatusRunning, 0, history, ch)
			close(done)
		}()

		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatalf("streamAISSE did not exit on live terminal event")
		}
		body := w.Body.String()
		if strings.Count(body, "id: 1\n") != 1 {
			t.Fatalf("expected seq 1 to be emitted once, body=%q", body)
		}
		if !strings.Contains(body, "event: run_completed") {
			t.Fatalf("expected run_completed event, body=%q", body)
		}
	})
}
