package middleware

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

// AI 签名与执行溯源 HTTP 请求头常量。
const (
	HeaderAISession   = "X-Aero-AI-Session"
	HeaderAIRun       = "X-Aero-AI-Run"
	HeaderAIApproval  = "X-Aero-AI-Approval"
	HeaderAIMode      = "X-Aero-AI-Mode"
	HeaderAITool      = "X-Aero-AI-Tool"
	HeaderAITimestamp = "X-Aero-AI-Timestamp"
	HeaderAISignature = "X-Aero-AI-Signature"

	aiSignatureMaxSkew = 60 * time.Second
)

// ComputeAISignature 计算与独立 ai-agent 服务约定的 HMAC-SHA256 签名。
func ComputeAISignature(sharedSecret, timestamp, bearerToken, sessionID, runID, approvalID, mode, toolName string) string {
	tokenSum := sha256.Sum256([]byte(strings.TrimSpace(bearerToken)))
	canonical := strings.Join([]string{
		strings.TrimSpace(timestamp),
		hex.EncodeToString(tokenSum[:]),
		strings.TrimSpace(sessionID),
		strings.TrimSpace(runID),
		strings.TrimSpace(approvalID),
		strings.TrimSpace(mode),
		strings.TrimSpace(toolName),
	}, "\n")
	mac := hmac.New(sha256.New, []byte(sharedSecret))
	_, _ = mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

// AISignature 校验独立 ai-agent 服务透传的 HMAC 签名头，防伪造 AI 审计来源。
// defaultSource 为无 AI 签名头时的默认来源（普通路由为 human，MCP 路由为 mcp）。
func AISignature(sharedSecret string, defaultSource string) gin.HandlerFunc {
	secret := strings.TrimSpace(sharedSecret)
	if defaultSource == "" {
		defaultSource = model.ExecutionSourceHuman
	}
	return func(c *gin.Context) {
		sig := strings.TrimSpace(c.GetHeader(HeaderAISignature))
		tsRaw := strings.TrimSpace(c.GetHeader(HeaderAITimestamp))
		hasAnyAIHeader := sig != "" || tsRaw != "" ||
			strings.TrimSpace(c.GetHeader(HeaderAISession)) != "" ||
			strings.TrimSpace(c.GetHeader(HeaderAIRun)) != "" ||
			strings.TrimSpace(c.GetHeader(HeaderAIApproval)) != "" ||
			strings.TrimSpace(c.GetHeader(HeaderAIMode)) != "" ||
			strings.TrimSpace(c.GetHeader(HeaderAITool)) != ""

		if !hasAnyAIHeader {
			if defaultSource != model.ExecutionSourceHuman {
				ctx := model.WithAIContext(c.Request.Context(), model.AIContext{Source: defaultSource})
				c.Request = c.Request.WithContext(ctx)
			}
			c.Next()
			return
		}

		if secret == "" {
			response.Error(c, response.New(http.StatusForbidden, "AI_SIGNATURE_DISABLED", "未配置 AI 签名共享密钥", nil))
			c.Abort()
			return
		}
		if sig == "" || tsRaw == "" {
			response.Error(c, response.New(http.StatusForbidden, "INVALID_AI_SIGNATURE", "缺少有效的 AI 签名头", nil))
			c.Abort()
			return
		}
		tsSec, err := strconv.ParseInt(tsRaw, 10, 64)
		if err != nil {
			response.Error(c, response.New(http.StatusForbidden, "INVALID_AI_SIGNATURE", "AI 签名时间戳格式非法", nil))
			c.Abort()
			return
		}
		skew := time.Since(time.Unix(tsSec, 0))
		if skew < -aiSignatureMaxSkew || skew > aiSignatureMaxSkew {
			response.Error(c, response.New(http.StatusForbidden, "AI_SIGNATURE_EXPIRED", "AI 签名已过期", nil))
			c.Abort()
			return
		}

		bearer := extractBearerToken(c.GetHeader("Authorization"))
		sessionID := strings.TrimSpace(c.GetHeader(HeaderAISession))
		runID := strings.TrimSpace(c.GetHeader(HeaderAIRun))
		approvalID := strings.TrimSpace(c.GetHeader(HeaderAIApproval))
		mode := strings.TrimSpace(c.GetHeader(HeaderAIMode))
		toolName := strings.TrimSpace(c.GetHeader(HeaderAITool))

		expected := ComputeAISignature(secret, tsRaw, bearer, sessionID, runID, approvalID, mode, toolName)
		if !hmac.Equal([]byte(strings.ToLower(sig)), []byte(expected)) {
			response.Error(c, response.New(http.StatusForbidden, "INVALID_AI_SIGNATURE", "AI 签名校验失败", nil))
			c.Abort()
			return
		}

		ctx := model.WithAIContext(c.Request.Context(), model.AIContext{
			Source:     model.ExecutionSourceAI,
			SessionID:  sessionID,
			RunID:      runID,
			ApprovalID: approvalID,
			Mode:       mode,
			Tool:       toolName,
		})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

func extractBearerToken(authHeader string) string {
	parts := strings.Fields(strings.TrimSpace(authHeader))
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return parts[1]
	}
	return ""
}
