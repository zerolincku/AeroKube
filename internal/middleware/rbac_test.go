package middleware

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

type rbacAuthorizerStub struct {
	authErr       error
	permissionErr error
}

func (stub rbacAuthorizerStub) Authenticate(_ context.Context, token string) (model.UserContext, error) {
	if token != "valid" {
		return model.UserContext{}, response.New(401, "UNAUTHORIZED", "invalid", nil)
	}
	return model.UserContext{UserID: "user-id", Username: "user"}, stub.authErr
}

func (stub rbacAuthorizerStub) Authorize(ctx context.Context, permission string) error {
	user, ok := model.UserFromContext(ctx)
	if !ok || user.UserID != "user-id" || permission != "test.read" {
		return errors.New("missing identity or permission")
	}
	return stub.permissionErr
}

func TestRBACMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		name, header string
		stub         rbacAuthorizerStub
		status       int
	}{
		{name: "missing", status: 401},
		{name: "malformed", header: "Bearer", status: 401},
		{name: "wrong scheme", header: "Basic valid", status: 401},
		{name: "extra fields", header: "Bearer valid extra", status: 401},
		{name: "invalid", header: "Bearer invalid", status: 401},
		{name: "success", header: "bEaReR valid", status: 200},
		{name: "permission denied", header: "Bearer valid", stub: rbacAuthorizerStub{permissionErr: response.New(403, "FORBIDDEN", "denied", nil)}, status: 403},
		{name: "database unavailable", header: "Bearer valid", stub: rbacAuthorizerStub{authErr: errors.New("database unavailable")}, status: 500},
	} {
		t.Run(test.name, func(t *testing.T) {
			router := gin.New()
			router.GET("/protected", RBACAuth(test.stub), RBACPermission(test.stub, "test.read"), func(ctx *gin.Context) { ctx.Status(200) })
			request := httptest.NewRequestWithContext(t.Context(), "GET", "/protected", nil)
			request.Header.Set("Authorization", test.header)
			request.Header.Set("X-User-ID", "forged")
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			if recorder.Code != test.status {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body)
			}
			if recorder.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing no-store")
			}
		})
	}
}
