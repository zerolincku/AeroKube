package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"aero-kube/internal/model"
)

// AIPolicyDecision 表示 AI 策略引擎对单次工具调用的判定动作。
type AIPolicyDecision string

// AI 策略引擎判定动作常量。
const (
	AIPolicyAllow           AIPolicyDecision = "allow"
	AIPolicyDenyReadOnly    AIPolicyDecision = "deny_read_only"
	AIPolicyRequireApproval AIPolicyDecision = "require_approval"
	AIPolicyDenyLimit       AIPolicyDecision = "deny_limit"
)

// AIPolicyEvalInput 封装 AI 策略评估上下文。
type AIPolicyEvalInput struct {
	SessionMode      string
	ClusterEnv       string
	Policy           model.AIPolicyConfig
	RiskLevel        string // read / write / destructive
	CurrentWriteUsed int
}

// AIIsValidMode 判断执行模式是否为合法取值（read_only / approval / full）。
func AIIsValidMode(m string) bool {
	switch strings.TrimSpace(m) {
	case model.AIModeReadOnly, model.AIModeApproval, model.AIModeFull:
		return true
	default:
		return false
	}
}

// AIEffectiveMode 计算「平台上限 ∩ 环境上限 ∩ 会话选择」三者取最严格后的最终执行模式。
func AIEffectiveMode(sessionMode string, policy model.AIPolicyConfig, clusterEnv string) string {
	eff := aiMinMode(aiNormalizeMode(sessionMode, policy.DefaultMode), aiNormalizeMode(policy.MaxAllowedMode, model.AIModeFull))
	if strings.EqualFold(strings.TrimSpace(clusterEnv), "prod") {
		eff = aiMinMode(eff, aiNormalizeMode(policy.ProdMaxMode, model.AIModeApproval))
	}
	return eff
}

// AIEvaluatePolicy 根据最终生效模式、风险等级与熔断计数判定是否允许、拒绝或挂起人工审批。
func AIEvaluatePolicy(in AIPolicyEvalInput) (AIPolicyDecision, string) {
	if in.RiskLevel == model.AIRiskRead {
		return AIPolicyAllow, ""
	}

	eff := AIEffectiveMode(in.SessionMode, in.Policy, in.ClusterEnv)
	if eff == model.AIModeReadOnly {
		return AIPolicyDenyReadOnly, "当前处于只读模式（read_only），禁止执行任何写操作或高危运维动作"
	}

	if in.Policy.MaxWritesPerRun > 0 && in.CurrentWriteUsed >= in.Policy.MaxWritesPerRun {
		return AIPolicyDenyLimit, fmt.Sprintf("已达到单次任务最大写操作熔断上限（%d 次）", in.Policy.MaxWritesPerRun)
	}

	if eff == model.AIModeApproval {
		return AIPolicyRequireApproval, "当前处于审核模式（approval），该变更操作需经人工确认后方可执行"
	}

	// eff == full
	if in.RiskLevel == model.AIRiskDestructive && in.Policy.RequireApprovalForDestructive {
		return AIPolicyRequireApproval, "平台策略要求高危/破坏性操作必须经过人工审批确认"
	}

	return AIPolicyAllow, ""
}

// AIHashArgs 计算规范化参数 JSON 的 SHA-256 摘要，防审批参数被篡改。
func AIHashArgs(args map[string]any) string {
	if args == nil {
		args = map[string]any{}
	}
	raw, _ := json.Marshal(args)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func aiModeRank(m string) int {
	switch m {
	case model.AIModeReadOnly:
		return 0
	case model.AIModeApproval:
		return 1
	case model.AIModeFull:
		return 2
	default:
		return 1
	}
}

func aiMinMode(a, b string) string {
	if aiModeRank(a) <= aiModeRank(b) {
		return a
	}
	return b
}

func aiNormalizeMode(m, fallback string) string {
	switch strings.TrimSpace(m) {
	case model.AIModeReadOnly, model.AIModeApproval, model.AIModeFull:
		return strings.TrimSpace(m)
	default:
		if fallback != "" {
			return fallback
		}
		return model.AIModeApproval
	}
}
