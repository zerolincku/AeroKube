package runner

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"aero-kube/ai-agent/internal/auth"
	"aero-kube/ai-agent/internal/mcpclient"
	"aero-kube/ai-agent/internal/policy"
	"aero-kube/ai-agent/internal/store"
)

type stubMCPCaller struct {
	text  string
	isErr bool
	err   error
}

func (s stubMCPCaller) CallTool(_ context.Context, _ mcpclient.CallMetadata, _ string, _ map[string]any) (string, bool, error) {
	return s.text, s.isErr, s.err
}

func TestResolveClusterEnvFailsClosed(t *testing.T) {
	meta := mcpclient.CallMetadata{}

	if got := resolveClusterEnv(context.Background(), stubMCPCaller{err: errors.New("boom")}, meta, "c-1"); got != "prod" {
		t.Fatalf("expected fail-closed prod on error, got %q", got)
	}
	if got := resolveClusterEnv(context.Background(), stubMCPCaller{isErr: true, text: "forbidden"}, meta, "c-1"); got != "prod" {
		t.Fatalf("expected fail-closed prod on isErr, got %q", got)
	}
	if got := resolveClusterEnv(context.Background(), stubMCPCaller{text: "not-json"}, meta, "c-1"); got != "prod" {
		t.Fatalf("expected fail-closed prod on invalid json, got %q", got)
	}
	if got := resolveClusterEnv(context.Background(), stubMCPCaller{text: `{"environment":""}`}, meta, "c-1"); got != "prod" {
		t.Fatalf("expected fail-closed prod on empty env, got %q", got)
	}
	if got := resolveClusterEnv(context.Background(), stubMCPCaller{text: `{"environment":"dev"}`}, meta, "c-1"); got != "dev" {
		t.Fatalf("expected dev, got %q", got)
	}
}

func TestValidateApprovedAction(t *testing.T) {
	args := map[string]any{"cluster_id": "c-1", "namespace": "default", "replicas": float64(3)}
	validHash := policy.HashArgs(args)
	basePolicy := store.PolicyConfig{
		DefaultMode:    store.ModeApproval,
		MaxAllowedMode: store.ModeFull,
		ProdMaxMode:    store.ModeApproval,
	}

	t.Run("rejects tampered args hash", func(t *testing.T) {
		appr := &store.Approval{ClusterID: "c-1", ArgsHash: "bad-hash"}
		if err := validateApprovedAction(context.Background(), stubMCPCaller{text: `{"environment":"dev"}`}, mcpclient.CallMetadata{}, appr, args, store.ModeApproval, basePolicy); err == nil {
			t.Fatalf("expected error on tampered args hash")
		}
	})

	t.Run("rejects read_only global policy", func(t *testing.T) {
		appr := &store.Approval{ClusterID: "c-1", ArgsHash: validHash}
		roPolicy := basePolicy
		roPolicy.MaxAllowedMode = store.ModeReadOnly
		if err := validateApprovedAction(context.Background(), stubMCPCaller{text: `{"environment":"dev"}`}, mcpclient.CallMetadata{}, appr, args, store.ModeFull, roPolicy); err == nil {
			t.Fatalf("expected error when effective mode is read_only")
		}
	})

	t.Run("rejects when prod_max_mode is read_only and get_cluster fails closed", func(t *testing.T) {
		appr := &store.Approval{ClusterID: "c-1", ArgsHash: validHash}
		prodROPolicy := basePolicy
		prodROPolicy.ProdMaxMode = store.ModeReadOnly
		if err := validateApprovedAction(context.Background(), stubMCPCaller{err: errors.New("network")}, mcpclient.CallMetadata{}, appr, args, store.ModeFull, prodROPolicy); err == nil {
			t.Fatalf("expected error when get_cluster fails closed to prod with prod_max_mode=read_only")
		}
	})

	t.Run("allows valid hash and non-readonly mode", func(t *testing.T) {
		appr := &store.Approval{ClusterID: "c-1", ArgsHash: validHash}
		if err := validateApprovedAction(context.Background(), stubMCPCaller{text: `{"environment":"dev"}`}, mcpclient.CallMetadata{}, appr, args, store.ModeApproval, basePolicy); err != nil {
			t.Fatalf("expected approval to be valid, got: %v", err)
		}
	})
}

func TestNextEventSeqMonotonic(t *testing.T) {
	mgr := NewManager(nil, nil, nil)
	seq := &atomic.Int64{}
	seq.Store(5)
	if got := mgr.nextEventSeq(context.Background(), "run-1", seq); got != 6 {
		t.Fatalf("expected next seq 6, got %d", got)
	}
	if got := mgr.nextEventSeq(context.Background(), "run-1", seq); got != 7 {
		t.Fatalf("expected next seq 7, got %d", got)
	}
	if got := mgr.nextEventSeq(context.Background(), "run-2", nil); got != 1 {
		t.Fatalf("expected fallback seq 1, got %d", got)
	}
}

func TestFormatPromptWithHistory(t *testing.T) {
	msgs := []store.Message{
		{Role: "user", Content: "查一下 Pod"},
		{Role: "assistant", Content: "发现 1 个异常 Pod"},
		{Role: "tool", Content: "已批准并执行 restart_pod：ok"},
	}

	// 审批恢复场景下不应盲目截掉最后的 tool 记录
	resumed := formatPromptWithHistory(msgs, "请基于该结果向用户汇报", false)
	if !strings.Contains(resumed, "已批准并执行 restart_pod：ok") || !strings.Contains(resumed, "请基于该结果向用户汇报") {
		t.Fatalf("expected approval resume history to preserve trailing tool message, got:\n%s", resumed)
	}

	// 普通新指令场景仅剥离末尾重复的当前 user 消息
	withNewPrompt := append(msgs, store.Message{Role: "user", Content: "再看看日志"})
	normal := formatPromptWithHistory(withNewPrompt, "再看看日志", true)
	if strings.Contains(normal, "- user: 再看看日志") || !strings.Contains(normal, "已批准并执行 restart_pod：ok") {
		t.Fatalf("expected normal prompt history to exclude only trailing current prompt, got:\n%s", normal)
	}
}

func TestManagerStartRunRejectsConcurrentSessionRun(t *testing.T) {
	mgr := NewManager(nil, nil, nil)
	if !mgr.reserveSession("sess-1") {
		t.Fatal("expected initial reserveSession to succeed")
	}
	defer mgr.releaseSession("sess-1")

	_, err := mgr.StartRun(context.Background(), auth.Identity{}, "sess-1", "hi", "", "", "")
	if !errors.Is(err, store.ErrConflict) {
		t.Fatalf("expected ErrConflict for active session run, got %v", err)
	}

	// 不同会话之间互相独立，不阻塞并发执行
	if !mgr.reserveSession("sess-2") {
		t.Fatal("expected independent session sess-2 reserveSession to succeed")
	}
	mgr.releaseSession("sess-2")
}
