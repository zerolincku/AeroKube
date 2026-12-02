// Package response 提供统一 HTTP 响应和错误结构。
package response

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)

const requestIDKey = "request_id"

// AppError 表示可映射到 HTTP 响应的应用错误。
type AppError struct {
	HTTPStatus int
	Code       string
	Message    string
	Cause      error
}

func (e *AppError) Error() string {
	if e.Cause != nil {
		return e.Message + ": " + e.Cause.Error()
	}
	return e.Message
}

// Unwrap 返回底层技术错误，供 errors.Is/As 检查错误链。
func (e *AppError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// New 创建应用错误。
func New(status int, code string, message string, cause error) *AppError {
	return &AppError{HTTPStatus: status, Code: code, Message: message, Cause: cause}
}

// BadRequest 创建参数错误。
func BadRequest(message string, cause error) *AppError {
	return New(http.StatusBadRequest, "INVALID_ARGUMENT", message, cause)
}

// Forbidden 创建无权限错误。
func Forbidden(message string) *AppError {
	return New(http.StatusForbidden, "FORBIDDEN", message, nil)
}

// NotFound 创建资源不存在错误。
func NotFound(message string) *AppError {
	return New(http.StatusNotFound, "NOT_FOUND", message, nil)
}

// Internal 创建内部错误。
func Internal(message string, cause error) *AppError {
	return New(http.StatusInternalServerError, "INTERNAL", message, cause)
}

// ErrorBody 表示统一错误响应体。
type ErrorBody struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

// Success 返回成功响应。
func Success(c *gin.Context, data any) {
	c.JSON(http.StatusOK, data)
}

// Error 返回统一错误响应。
func Error(c *gin.Context, err error) {
	appErr, ok := errors.AsType[*AppError](err)
	if !ok {
		appErr = Internal("服务器内部错误", err)
	}
	if appErr.HTTPStatus >= http.StatusInternalServerError {
		slog.Error("request failed",
			"request_id", c.GetString(requestIDKey),
			"path", c.Request.URL.Path,
			"err", err,
		)
	}
	c.JSON(appErr.HTTPStatus, ErrorBody{
		Code:      appErr.Code,
		Message:   appErr.Message,
		RequestID: c.GetString(requestIDKey),
	})
}
