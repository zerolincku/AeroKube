package policy

import (
	"testing"

	"aero-kube/ai-agent/internal/store"
)

func TestPolicyEvaluate(t *testing.T) {
	basePolicy := store.PolicyConfig{
		DefaultMode:                   store.ModeApproval,
		MaxAllowedMode:                store.ModeFull,
		ProdMaxMode:                   store.ModeApproval,
		RequireApprovalForDestructive: true,
		MaxStepsPerRun:                15,
		MaxWritesPerRun:               3,
	}

	tests := []struct {
		name string
		in   EvalInput
		want Decision
	}{
		{
			name: "read tool always allowed in read_only",
			in:   EvalInput{SessionMode: store.ModeReadOnly, Policy: basePolicy, RiskLevel: store.RiskRead},
			want: DecisionAllow,
		},
		{
			name: "write tool denied in read_only",
			in:   EvalInput{SessionMode: store.ModeReadOnly, Policy: basePolicy, RiskLevel: store.RiskWrite},
			want: DecisionDenyReadOnly,
		},
		{
			name: "write tool requires approval in approval mode",
			in:   EvalInput{SessionMode: store.ModeApproval, Policy: basePolicy, RiskLevel: store.RiskWrite},
			want: DecisionRequireApproval,
		},
		{
			name: "write tool allowed in full mode on non-prod",
			in:   EvalInput{SessionMode: store.ModeFull, ClusterEnv: "dev", Policy: basePolicy, RiskLevel: store.RiskWrite},
			want: DecisionAllow,
		},
		{
			name: "write tool capped to approval on prod even in full mode",
			in:   EvalInput{SessionMode: store.ModeFull, ClusterEnv: "prod", Policy: basePolicy, RiskLevel: store.RiskWrite},
			want: DecisionRequireApproval,
		},
		{
			name: "destructive tool requires approval in full mode when policy enforces it",
			in:   EvalInput{SessionMode: store.ModeFull, ClusterEnv: "dev", Policy: basePolicy, RiskLevel: store.RiskDestructive},
			want: DecisionRequireApproval,
		},
		{
			name: "write limit circuit breaker triggers",
			in:   EvalInput{SessionMode: store.ModeFull, ClusterEnv: "dev", Policy: basePolicy, RiskLevel: store.RiskWrite, CurrentWriteUsed: 3},
			want: DecisionDenyLimit,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := Evaluate(tc.in)
			if got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}
