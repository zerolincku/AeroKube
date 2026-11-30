package response

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAppErrorUnwrap(t *testing.T) {
	cause := errors.New("database unavailable")
	err := Internal("服务器内部错误", cause)

	if !errors.Is(err, cause) {
		t.Fatal("AppError does not preserve its cause")
	}
}

func TestErrorResponse(t *testing.T) {
	tests := []struct {
		name        string
		err         error
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{
			name:        "wrapped app error",
			err:         fmt.Errorf("service boundary: %w", BadRequest("参数非法", errors.New("invalid input"))),
			wantStatus:  http.StatusBadRequest,
			wantCode:    "INVALID_ARGUMENT",
			wantMessage: "参数非法",
		},
		{
			name:        "technical error",
			err:         errors.New("database password leaked in cause"),
			wantStatus:  http.StatusInternalServerError,
			wantCode:    "INTERNAL",
			wantMessage: "服务器内部错误",
		},
	}

	gin.SetMode(gin.TestMode)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/event-items/id", nil)
			ctx.Set(requestIDKey, "request-123")

			Error(ctx, tt.err)

			if recorder.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", recorder.Code, tt.wantStatus)
			}
			var body ErrorBody
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if body.Code != tt.wantCode || body.Message != tt.wantMessage || body.RequestID != "request-123" {
				t.Fatalf("response body = %+v", body)
			}
			if body.Message == tt.err.Error() && tt.wantStatus == http.StatusInternalServerError {
				t.Fatal("technical error was exposed to the client")
			}
		})
	}
}

func TestSuccessResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/health", nil)

	Success(ctx, gin.H{"status": "ok"})

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got := recorder.Body.String(); got != `{"status":"ok"}` {
		t.Fatalf("body = %s", got)
	}
}
