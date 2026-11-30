package middleware

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"aero-kube/internal/model"

	"github.com/gin-gonic/gin"
)

// RequestIDKey 是请求 ID 在 Gin context 中的 key。
const RequestIDKey = "request_id"

// RequestIDHeader 是请求 ID 的 HTTP header 名称。
const RequestIDHeader = "X-Request-ID"

// RequestID 为请求注入或透传请求 ID。
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := c.GetHeader(RequestIDHeader)
		if requestID == "" {
			requestID = generateRequestID()
		}
		c.Set(RequestIDKey, requestID)
		c.Writer.Header().Set(RequestIDHeader, requestID)
		c.Request = c.Request.WithContext(model.WithRequestID(c.Request.Context(), requestID))
		c.Next()
	}
}

func generateRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return time.Now().UTC().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(b[:])
}
