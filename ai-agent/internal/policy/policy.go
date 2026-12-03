// Package policy 实现 AI 助手的三档执行模式（read_only / approval / full）策略判定与熔断护栏。
package policy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"aero-kube/ai-agent/internal/store"
)

// Decision 表示策略引擎对单次工具调用的判定动作。
type Decision string

const (
	DecisionAllow           Decision = "allow"
	DecisionDenyReadOnly    Decision = "deny_read_only"
	DecisionRequireApproval Decision = "require_approval"
	DecisionDenyLimit       Decision = "deny_limit"
)

// EvalInput 封装策略评估上下文。
type EvalInput struct {
	SessionMode      string
	ClusterEnv       string
	Policy           store.PolicyConfig
	RiskLevel        string // read / write / destructive
	CurrentWriteUsed int
}

// IsValidMode 判断执行模式是否为合法取值（read_only / approval / full）。
func IsValidMode(m string) bool {
	switch strings.TrimSpace(m) {
	case store.ModeReadOnly, store.ModeApproval, store.ModeFull:
		return true
	default:
		return false
	}
}

// EffectiveMode 计算「平台上限 ∩ 环境上限 ∩ 会话选择」三者取最严格后的最终执行模式。
func EffectiveMode(sessionMode string, policy store.PolicyConfig, clusterEnv string) string {
	eff := minMode(normalizeMode(sessionMode, policy.DefaultMode), normalizeMode(policy.MaxAllowedMode, store.ModeFull))
	if strings.EqualFold(strings.TrimSpace(clusterEnv), "prod") {
		eff = minMode(eff, normalizeMode(policy.ProdMaxMode, store.ModeApproval))
	}
	return eff
}

// Evaluate 根据最终生效模式、风险等级与熔断计数判定是否允许、拒绝或挂起人工审批。
func Evaluate(in EvalInput) (Decision, string) {
	if in.RiskLevel == store.RiskRead {
		return DecisionAllow, ""
	}

	eff := EffectiveMode(in.SessionMode, in.Policy, in.ClusterEnv)
	if eff == store.ModeReadOnly {
		return DecisionDenyReadOnly, "当前处于只读模式（read_only），禁止执行任何写操作或高危运维动作"
	}

	if in.Policy.MaxWritesPerRun > 0 && in.CurrentWriteUsed >= in.Policy.MaxWritesPerRun {
		return DecisionDenyLimit, fmt.Sprintf("已达到单次任务最大写操作熔断上限（%d 次）", in.Policy.MaxWritesPerRun)
	}

	if eff == store.ModeApproval {
		return DecisionRequireApproval, "当前处于审核模式（approval），该变更操作需经人工确认后方可执行"
	}

	// eff == full
	if in.RiskLevel == store.RiskDestructive && in.Policy.RequireApprovalForDestructive {
		return DecisionRequireApproval, "平台策略要求高危/破坏性操作必须经过人工审批确认"
	}

	return DecisionAllow, ""
}

// HashArgs 计算规范化参数 JSON 的 SHA-256 摘要，防审批参数被篡改。
func HashArgs(args map[string]any) string {
	if args == nil {
		args = map[string]any{}
	}
	raw, _ := json.Marshal(args)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func modeRank(m string) int {
	switch m {
	case store.ModeReadOnly:
		return 0
	case store.ModeApproval:
		return 1
	case store.ModeFull:
		return 2
	default:
		return 1
	}
}

func minMode(a, b string) string {
	if modeRank(a) <= modeRank(b) {
		return a
	}
	return b
}

func normalizeMode(m, fallback string) string {
	switch strings.TrimSpace(m) {
	case store.ModeReadOnly, store.ModeApproval, store.ModeFull:
		return strings.TrimSpace(m)
	default:
		if fallback != "" {
			return fallback
		}
		return store.ModeApproval
	}
}
