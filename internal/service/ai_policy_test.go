package service

import (
	"testing"

	"aero-kube/internal/model"
)

func TestAIEvaluatePolicy(t *testing.T) {
	basePolicy := model.AIPolicyConfig{
		DefaultMode:                   model.AIModeApproval,
		MaxAllowedMode:                model.AIModeFull,
		ProdMaxMode:                   model.AIModeApproval,
		RequireApprovalForDestructive: true,
		MaxStepsPerRun:                15,
		MaxWritesPerRun:               3,
	}

	tests := []struct {
		name string
		in   AIPolicyEvalInput
		want AIPolicyDecision
	}{
		{
			name: "read tool always allowed in read_only",
			in:   AIPolicyEvalInput{SessionMode: model.AIModeReadOnly, Policy: basePolicy, RiskLevel: model.AIRiskRead},
			want: AIPolicyAllow,
		},
		{
			name: "write tool denied in read_only",
			in:   AIPolicyEvalInput{SessionMode: model.AIModeReadOnly, Policy: basePolicy, RiskLevel: model.AIRiskWrite},
			want: AIPolicyDenyReadOnly,
		},
		{
			name: "write tool requires approval in approval mode",
			in:   AIPolicyEvalInput{SessionMode: model.AIModeApproval, Policy: basePolicy, RiskLevel: model.AIRiskWrite},
			want: AIPolicyRequireApproval,
		},
		{
			name: "write tool allowed in full mode on non-prod",
			in:   AIPolicyEvalInput{SessionMode: model.AIModeFull, ClusterEnv: "dev", Policy: basePolicy, RiskLevel: model.AIRiskWrite},
			want: AIPolicyAllow,
		},
		{
			name: "write tool capped to approval on prod even in full mode",
			in:   AIPolicyEvalInput{SessionMode: model.AIModeFull, ClusterEnv: "prod", Policy: basePolicy, RiskLevel: model.AIRiskWrite},
			want: AIPolicyRequireApproval,
		},
		{
			name: "destructive tool requires approval in full mode when policy enforces it",
			in:   AIPolicyEvalInput{SessionMode: model.AIModeFull, ClusterEnv: "dev", Policy: basePolicy, RiskLevel: model.AIRiskDestructive},
			want: AIPolicyRequireApproval,
		},
		{
			name: "write limit circuit breaker triggers",
			in:   AIPolicyEvalInput{SessionMode: model.AIModeFull, ClusterEnv: "dev", Policy: basePolicy, RiskLevel: model.AIRiskWrite, CurrentWriteUsed: 3},
			want: AIPolicyDenyLimit,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := AIEvaluatePolicy(tc.in)
			if got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}
