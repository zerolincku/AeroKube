package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/response"
)

type stubAIToolCaller struct {
	text       string
	isErr      bool
	err        error
	seenUserID string
	seenSource string
	seenTool   string
}

func (s *stubAIToolCaller) CallTool(ctx context.Context, name string, _ map[string]any) (string, bool, error) {
	if u, ok := model.UserFromContext(ctx); ok {
		s.seenUserID = u.UserID
	}
	if aiCtx, ok := model.AIContextFromContext(ctx); ok {
		s.seenSource = aiCtx.Source
		s.seenTool = aiCtx.Tool
	}
	if s.seenTool == "" {
		s.seenTool = name
	}
	return s.text, s.isErr, s.err
}

func TestResolveAIClusterEnvFailsClosedAndPropagatesContext(t *testing.T) {
	user := model.UserContext{UserID: "u-1", Username: "alice", SessionHash: "hash-1"}
	meta := model.AIContext{SessionID: "s-1", RunID: "r-1", Mode: model.AIModeApproval}

	if got := resolveAIClusterEnv(context.Background(), &stubAIToolCaller{err: errors.New("boom")}, user, meta, "c-1"); got != "prod" {
		t.Fatalf("expected fail-closed prod on error, got %q", got)
	}
	if got := resolveAIClusterEnv(context.Background(), &stubAIToolCaller{isErr: true, text: "forbidden"}, user, meta, "c-1"); got != "prod" {
		t.Fatalf("expected fail-closed prod on isErr, got %q", got)
	}
	if got := resolveAIClusterEnv(context.Background(), &stubAIToolCaller{text: "not-json"}, user, meta, "c-1"); got != "prod" {
		t.Fatalf("expected fail-closed prod on invalid json, got %q", got)
	}
	if got := resolveAIClusterEnv(context.Background(), &stubAIToolCaller{text: `{"environment":""}`}, user, meta, "c-1"); got != "prod" {
		t.Fatalf("expected fail-closed prod on empty env, got %q", got)
	}

	caller := &stubAIToolCaller{text: `{"environment":"dev"}`}
	if got := resolveAIClusterEnv(context.Background(), caller, user, meta, "c-1"); got != "dev" {
		t.Fatalf("expected dev, got %q", got)
	}
	if caller.seenUserID != "u-1" || caller.seenSource != model.ExecutionSourceAI || caller.seenTool != "get_cluster" {
		t.Fatalf("expected user & AI context propagated, got user=%q source=%q tool=%q", caller.seenUserID, caller.seenSource, caller.seenTool)
	}
}

func TestValidateAIApprovedAction(t *testing.T) {
	args := map[string]any{"cluster_id": "c-1", "namespace": "default", "replicas": float64(3)}
	validHash := AIHashArgs(args)
	basePolicy := model.AIPolicyConfig{
		DefaultMode:    model.AIModeApproval,
		MaxAllowedMode: model.AIModeFull,
		ProdMaxMode:    model.AIModeApproval,
	}
	user := model.UserContext{UserID: "u-1", SessionHash: "h-1"}
	meta := model.AIContext{SessionID: "s-1", RunID: "r-1", ApprovalID: "a-1"}

	t.Run("rejects tampered args hash", func(t *testing.T) {
		appr := &model.AIApproval{ClusterID: "c-1", ArgsHash: "bad-hash"}
		if err := validateAIApprovedAction(context.Background(), &stubAIToolCaller{text: `{"environment":"dev"}`}, user, meta, appr, args, model.AIModeApproval, basePolicy); err == nil {
			t.Fatalf("expected error on tampered args hash")
		}
	})

	t.Run("rejects read_only global policy", func(t *testing.T) {
		appr := &model.AIApproval{ClusterID: "c-1", ArgsHash: validHash}
		roPolicy := basePolicy
		roPolicy.MaxAllowedMode = model.AIModeReadOnly
		if err := validateAIApprovedAction(context.Background(), &stubAIToolCaller{text: `{"environment":"dev"}`}, user, meta, appr, args, model.AIModeFull, roPolicy); err == nil {
			t.Fatalf("expected error when effective mode is read_only")
		}
	})

	t.Run("rejects when prod_max_mode is read_only and get_cluster fails closed", func(t *testing.T) {
		appr := &model.AIApproval{ClusterID: "c-1", ArgsHash: validHash}
		prodROPolicy := basePolicy
		prodROPolicy.ProdMaxMode = model.AIModeReadOnly
		if err := validateAIApprovedAction(context.Background(), &stubAIToolCaller{err: errors.New("network")}, user, meta, appr, args, model.AIModeFull, prodROPolicy); err == nil {
			t.Fatalf("expected error when get_cluster fails closed to prod with prod_max_mode=read_only")
		}
	})

	t.Run("allows valid hash and non-readonly mode", func(t *testing.T) {
		appr := &model.AIApproval{ClusterID: "c-1", ArgsHash: validHash}
		if err := validateAIApprovedAction(context.Background(), &stubAIToolCaller{text: `{"environment":"dev"}`}, user, meta, appr, args, model.AIModeApproval, basePolicy); err != nil {
			t.Fatalf("expected approval to be valid, got: %v", err)
		}
	})
}

func TestAIServiceNextEventSeqMonotonic(t *testing.T) {
	svc, err := NewAIService(nil, nil, AIOptions{})
	if err != nil {
		t.Fatalf("NewAIService: %v", err)
	}
	seq := &atomic.Int64{}
	seq.Store(5)
	if got := svc.nextEventSeq(context.Background(), "run-1", seq); got != 6 {
		t.Fatalf("expected next seq 6, got %d", got)
	}
	if got := svc.nextEventSeq(context.Background(), "run-1", seq); got != 7 {
		t.Fatalf("expected next seq 7, got %d", got)
	}
	if got := svc.nextEventSeq(context.Background(), "run-2", nil); got != 1 {
		t.Fatalf("expected fallback seq 1, got %d", got)
	}
}

func TestFormatAIPromptWithHistory(t *testing.T) {
	msgs := []model.AIMessage{
		{Role: "user", Content: "查一下 Pod"},
		{Role: "assistant", Content: "发现 1 个异常 Pod"},
		{Role: "tool", Content: "已批准并执行 restart_pod：ok"},
	}

	resumed := formatAIPromptWithHistory(msgs, "请基于该结果向用户汇报", false)
	if !strings.Contains(resumed, "已批准并执行 restart_pod：ok") || !strings.Contains(resumed, "请基于该结果向用户汇报") {
		t.Fatalf("expected approval resume history to preserve trailing tool message, got:\n%s", resumed)
	}

	withNewPrompt := append(msgs, model.AIMessage{Role: "user", Content: "再看看日志"})
	normal := formatAIPromptWithHistory(withNewPrompt, "再看看日志", true)
	if strings.Contains(normal, "- user: 再看看日志") || !strings.Contains(normal, "已批准并执行 restart_pod：ok") {
		t.Fatalf("expected normal prompt history to exclude only trailing current prompt, got:\n%s", normal)
	}
}

func TestAIServiceStartRunRejectsConcurrentSessionRun(t *testing.T) {
	svc, err := NewAIService(nil, nil, AIOptions{})
	if err != nil {
		t.Fatalf("NewAIService: %v", err)
	}
	if !svc.reserveSession("sess-1") {
		t.Fatal("expected initial reserveSession to succeed")
	}
	defer svc.releaseSession("sess-1")

	ctx := model.WithUser(context.Background(), model.UserContext{UserID: "u-1", Username: "alice"})
	_, err = svc.StartRun(ctx, "sess-1", model.AIStartRunInput{Message: "hi"})
	if !errors.Is(err, repository.ErrAIConflict) {
		t.Fatalf("expected ErrAIConflict for active session run, got %v", err)
	}
	var appErr *response.AppError
	if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusConflict {
		t.Fatalf("expected 409 Conflict AppError, got %v", err)
	}

	if !svc.reserveSession("sess-2") {
		t.Fatal("expected independent session sess-2 reserveSession to succeed")
	}
	svc.releaseSession("sess-2")
}

type stubDeleteSessionStore struct {
	AIStore
	deletedSession string
	appendedEvents []model.AIRunEvent
}

func (s *stubDeleteSessionStore) DeleteSession(_ context.Context, sessionID, _ string) error {
	s.deletedSession = sessionID
	return nil
}

func (s *stubDeleteSessionStore) AppendRunEvent(_ context.Context, runID string, seq int, eventType string, payload any) (model.AIRunEvent, error) {
	raw, _ := json.Marshal(payload)
	ev := model.AIRunEvent{RunID: runID, Seq: seq, EventType: eventType, Payload: raw}
	s.appendedEvents = append(s.appendedEvents, ev)
	return ev, nil
}

func TestAIServiceDeleteSessionCancelsActiveRun(t *testing.T) {
	store := &stubDeleteSessionStore{}
	svc, err := NewAIService(store, nil, AIOptions{})
	if err != nil {
		t.Fatalf("NewAIService: %v", err)
	}

	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	seq := &atomic.Int64{}
	svc.mu.Lock()
	svc.cancels["run-1"] = runCancel
	svc.runSessions["run-1"] = "sess-1"
	svc.seqs["run-1"] = seq
	svc.activeSessions["sess-1"] = struct{}{}
	svc.mu.Unlock()

	ch, unsub := svc.SubscribeRunEvents("run-1")
	defer unsub()

	ctx := model.WithUser(context.Background(), model.UserContext{UserID: "u-1", Username: "alice"})
	if err := svc.DeleteSession(ctx, "sess-1"); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if store.deletedSession != "sess-1" {
		t.Fatalf("expected sess-1 deleted, got %q", store.deletedSession)
	}
	select {
	case <-runCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("expected active run context to be cancelled on DeleteSession")
	}
	select {
	case ev := <-ch:
		if ev.EventType != "run_cancelled" {
			t.Fatalf("expected run_cancelled event, got %q", ev.EventType)
		}
	case <-time.After(time.Second):
		t.Fatal("expected run_cancelled event broadcast on DeleteSession")
	}
	if !svc.reserveSession("sess-1") {
		t.Fatal("expected activeSessions entry released after DeleteSession")
	}
	svc.releaseSession("sess-1")
}

func TestAIServiceBroadcastClosesSlowSubscriber(t *testing.T) {
	svc, err := NewAIService(nil, nil, AIOptions{})
	if err != nil {
		t.Fatalf("NewAIService: %v", err)
	}
	ch, unsub := svc.SubscribeRunEvents("run-overflow")
	for i := 1; i <= aiRunEventBufferSize; i++ {
		svc.broadcast("run-overflow", model.AIRunEvent{RunID: "run-overflow", Seq: i, EventType: "text_delta"})
	}
	// Overflow must evict and close the slow subscriber so SSE clients reconnect via after_seq.
	svc.broadcast("run-overflow", model.AIRunEvent{RunID: "run-overflow", Seq: aiRunEventBufferSize + 1, EventType: "text_delta"})
	for i := 0; i < aiRunEventBufferSize; i++ {
		if _, ok := <-ch; !ok {
			t.Fatalf("channel closed early at item %d", i)
		}
	}
	if _, ok := <-ch; ok {
		t.Fatal("expected slow subscriber channel to be closed after overflow")
	}
	// Calling unsub after eviction must be a safe no-op.
	unsub()
}

func TestCollapseAIBlankLines(t *testing.T) {
	in := "line 1\r\n\r\n\r\n\r\nline 2\n\n\nline 3\n\nline 4"
	want := "line 1\n\nline 2\n\nline 3\n\nline 4"
	if got := collapseAIBlankLines(in); got != want {
		t.Fatalf("collapseAIBlankLines = %q, want %q", got, want)
	}
}
