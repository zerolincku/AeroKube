package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"aero-kube/internal/model"

	"github.com/gin-gonic/gin"
)

func TestAISignatureMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const secret = "test-shared-secret-32-bytes-minimum!!"

	newRouter := func(defaultSource string) *gin.Engine {
		r := gin.New()
		r.Use(AISignature(secret, defaultSource))
		r.GET("/probe", func(c *gin.Context) {
			meta, ok := model.AIContextFromContext(c.Request.Context())
			c.JSON(http.StatusOK, gin.H{
				"source": model.ExecutionSourceFromContext(c.Request.Context()),
				"has":    ok,
				"meta":   meta,
			})
		})
		return r
	}

	t.Run("human request without AI headers passes", func(t *testing.T) {
		r := newRouter(model.ExecutionSourceHuman)
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/probe", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
	})

	t.Run("mcp route without AI headers marks source as mcp", func(t *testing.T) {
		r := newRouter(model.ExecutionSourceMCP)
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/probe", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		if body := w.Body.String(); body == "" || !containsSubstr(body, `"source":"mcp"`) {
			t.Fatalf("expected mcp source, got %s", body)
		}
	})

	t.Run("valid AI HMAC signature injects AIContext", func(t *testing.T) {
		r := newRouter(model.ExecutionSourceMCP)
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		token := "user-session-token-abc"
		sig := ComputeAISignature(secret, ts, token, "sess-1", "run-1", "appr-1", "approval", "scale_workload")

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/probe", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(HeaderAISession, "sess-1")
		req.Header.Set(HeaderAIRun, "run-1")
		req.Header.Set(HeaderAIApproval, "appr-1")
		req.Header.Set(HeaderAIMode, "approval")
		req.Header.Set(HeaderAITool, "scale_workload")
		req.Header.Set(HeaderAITimestamp, ts)
		req.Header.Set(HeaderAISignature, sig)

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d (%s)", w.Code, w.Body.String())
		}
		if body := w.Body.String(); !containsSubstr(body, `"source":"ai"`) || !containsSubstr(body, `"tool":"scale_workload"`) {
			t.Fatalf("unexpected body: %s", body)
		}
	})

	t.Run("forged AI signature is rejected with 403", func(t *testing.T) {
		r := newRouter(model.ExecutionSourceHuman)
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/probe", nil)
		req.Header.Set("Authorization", "Bearer tok")
		req.Header.Set(HeaderAISession, "sess-1")
		req.Header.Set(HeaderAITimestamp, strconv.FormatInt(time.Now().Unix(), 10))
		req.Header.Set(HeaderAISignature, "deadbeef")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", w.Code)
		}
	})

	t.Run("unsigned AI mode or tool header alone is rejected with 403", func(t *testing.T) {
		for _, hdr := range []struct {
			key string
			val string
		}{
			{HeaderAIMode, "full"},
			{HeaderAITool, "delete_pod"},
		} {
			r := newRouter(model.ExecutionSourceMCP)
			req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/probe", nil)
			req.Header.Set(hdr.key, hdr.val)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatalf("header %s=%s: expected 403, got %d", hdr.key, hdr.val, w.Code)
			}
		}
	})

	t.Run("expired AI signature is rejected with 403", func(t *testing.T) {
		r := newRouter(model.ExecutionSourceMCP)
		ts := strconv.FormatInt(time.Now().Add(-5*time.Minute).Unix(), 10)
		sig := ComputeAISignature(secret, ts, "tok", "sess-1", "", "", "read_only", "list_pods")

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/probe", nil)
		req.Header.Set("Authorization", "Bearer tok")
		req.Header.Set(HeaderAISession, "sess-1")
		req.Header.Set(HeaderAIMode, "read_only")
		req.Header.Set(HeaderAITool, "list_pods")
		req.Header.Set(HeaderAITimestamp, ts)
		req.Header.Set(HeaderAISignature, sig)

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", w.Code)
		}
	})
}

func containsSubstr(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
