package middleware

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"

	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

// Recovery 捕获 panic 并返回统一错误响应。
func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if v := recover(); v != nil {
				err := fmt.Errorf("%v", v)
				slog.Error("panic recovered",
					"request_id", c.GetString(RequestIDKey),
					"path", c.Request.URL.Path,
					"err", err,
					"stack", string(debug.Stack()),
				)
				response.Error(c, response.New(http.StatusInternalServerError, "INTERNAL", "服务器内部错误", err))
				c.Abort()
			}
		}()
		c.Next()
	}
}
