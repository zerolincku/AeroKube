package runner

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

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
