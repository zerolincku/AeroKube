package handler

import (
	"net/http/httptest"
	"strings"
	"testing"

	"aero-kube/internal/model"

	"github.com/gin-gonic/gin"
)

func TestRBACStrictJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		name, body string
		want       int
	}{
		{"valid", `{"username":"reader","password":"secret"}`, 200},
		{"unknown field", `{"username":"reader","is_admin":true}`, 400},
		{"trailing object", `{} {}`, 400},
		{"malformed", `{`, 400},
		{"array", `[]`, 400},
		{"null", `null`, 400},
		{"null field", `{"username":null}`, 400},
		{"duplicate field", `{"username":"first","username":"second"}`, 400},
		{"wrong case", `{"Username":"first"}`, 400},
		{"invalid UTF8", "{\"username\":\"\xff\"}", 400},
		{"oversized", `{"password":"` + strings.Repeat("a", 70000) + `"}`, 400},
	} {
		t.Run(test.name, func(t *testing.T) {
			router := gin.New()
			router.POST("/", func(ctx *gin.Context) {
				if _, ok := rbacJSON[model.RBACLogin](ctx); ok {
					ctx.Status(200)
				}
			})
			recorder := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(t.Context(), "POST", "/", strings.NewReader(test.body))
			router.ServeHTTP(recorder, request)
			if recorder.Code != test.want {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body)
			}
		})
	}
}
