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

	"aero-kube/ai-agent/internal/store"

	"github.com/gin-gonic/gin"
)

type failingFlushWriter struct {
	*httptest.ResponseRecorder
	failAfter int
	writes    int
}

func (f *failingFlushWriter) Write(p []byte) (int, error) {
	f.writes++
	if f.writes > f.failAfter {
		return 0, errors.New("broken pipe")
	}
	return f.ResponseRecorder.Write(p)
}

func (f *failingFlushWriter) Flush() {}

func TestStreamSSEExitsOnWaitingApprovalAndWriteError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("exits immediately when run is waiting_approval", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/runs/r1/events", nil)

		ch := make(chan store.RunEvent, 1)
		done := make(chan struct{})
		go func() {
			streamSSE(c, store.RunStatusWaitingApproval, 0, nil, ch)
			close(done)
		}()

		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatalf("streamSSE hung on waiting_approval status")
		}
	})

	t.Run("exits immediately on write error", func(t *testing.T) {
		fw := &failingFlushWriter{ResponseRecorder: httptest.NewRecorder(), failAfter: 0}
		c, _ := gin.CreateTestContext(fw)
		c.Request = httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/runs/r1/events", nil)

		ch := make(chan store.RunEvent, 1)
		ch <- store.RunEvent{Seq: 1, EventType: "text_delta", Payload: json.RawMessage(`{"delta":"hi"}`)}

		done := make(chan struct{})
		go func() {
			streamSSE(c, store.RunStatusRunning, 0, nil, ch)
			close(done)
		}()

		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatalf("streamSSE did not exit on write error")
		}
	})

	t.Run("delivers live terminal event and deduplicates history", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/runs/r1/events", nil)

		history := []store.RunEvent{
			{Seq: 1, EventType: "run_started", Payload: json.RawMessage(`{"run_id":"r1"}`)},
		}
		ch := make(chan store.RunEvent, 2)
		ch <- store.RunEvent{Seq: 1, EventType: "run_started", Payload: json.RawMessage(`{"run_id":"r1"}`)}
		ch <- store.RunEvent{Seq: 2, EventType: "run_completed", Payload: json.RawMessage(`{"run_id":"r1"}`)}

		done := make(chan struct{})
		go func() {
			streamSSE(c, store.RunStatusRunning, 0, history, ch)
			close(done)
		}()

		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatalf("streamSSE did not exit on live terminal event")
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

func TestWriteStartRunError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	wConflict := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(wConflict)
	writeStartRunError(c1, store.ErrConflict)
	if wConflict.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for ErrConflict, got %d", wConflict.Code)
	}

	wNotFound := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(wNotFound)
	writeStartRunError(c2, store.ErrNotFound)
	if wNotFound.Code != http.StatusNotFound {
		t.Fatalf("expected 404 NotFound for ErrNotFound, got %d", wNotFound.Code)
	}

	wBadReq := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(wBadReq)
	writeStartRunError(c3, errors.New("invalid mode"))
	if wBadReq.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 BadRequest, got %d", wBadReq.Code)
	}
}
