package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"aero-kube/internal/model"

	"github.com/gin-gonic/gin"
)

func TestAuthMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("validates bearer token with token validator", func(t *testing.T) {
		validator := func(_ context.Context, token string) (model.UserContext, error) {
			if token == "valid-secret-token" {
				return model.UserContext{
					UserID:   "usr-100",
					Username: "alice",
					Role:     "admin",
				}, nil
			}
			return model.UserContext{}, errors.New("invalid token")
		}

		r := gin.New()
		r.Use(Auth(WithTokenValidator(validator), WithRequiredAuth(true)))
		var capturedUser model.UserContext
		r.GET("/test", func(c *gin.Context) {
			u, _ := model.UserFromContext(c.Request.Context())
			capturedUser = u
			c.Status(http.StatusOK)
		})

		// Valid token
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/test", nil)
		req.Header.Set("Authorization", "Bearer valid-secret-token")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		if capturedUser.UserID != "usr-100" || capturedUser.Username != "alice" || capturedUser.Role != "admin" {
			t.Fatalf("unexpected user: %+v", capturedUser)
		}

		// Invalid token
		reqBad := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/test", nil)
		reqBad.Header.Set("Authorization", "Bearer forged-token")
		wBad := httptest.NewRecorder()
		r.ServeHTTP(wBad, reqBad)

		if wBad.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for bad token, got %d", wBad.Code)
		}
	})

	t.Run("rejects forged bearer token without validator when required", func(t *testing.T) {
		r := gin.New()
		r.Use(Auth(WithRequiredAuth(true)))
		r.GET("/test", func(c *gin.Context) {
			c.Status(http.StatusOK)
		})

		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/test", nil)
		req.Header.Set("Authorization", "Bearer random-unvalidated-token")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", w.Code)
		}
	})

	t.Run("does not trust gateway headers by default", func(t *testing.T) {
		r := gin.New()
		r.Use(Auth())
		var capturedUser model.UserContext
		r.GET("/test", func(c *gin.Context) {
			u, _ := model.UserFromContext(c.Request.Context())
			capturedUser = u
			c.Status(http.StatusOK)
		})

		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/test", nil)
		req.Header.Set("X-User-ID", "attacker-admin")
		req.Header.Set("X-Username", "admin")
		req.Header.Set("X-Role", "superadmin")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		if capturedUser.UserID != "" {
			t.Fatalf("expected empty user context when gateway is not trusted, got: %+v", capturedUser)
		}
	})

	t.Run("extracts gateway headers when trustGateway enabled", func(t *testing.T) {
		r := gin.New()
		r.Use(Auth(WithTrustGateway(true)))
		var capturedUser model.UserContext
		r.GET("/test", func(c *gin.Context) {
			u, _ := model.UserFromContext(c.Request.Context())
			capturedUser = u
			c.Status(http.StatusOK)
		})

		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/test", nil)
		req.Header.Set("X-User-ID", "gw-user-2")
		req.Header.Set("X-Username", "bob")
		req.Header.Set("X-Role", "admin")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		if capturedUser.UserID != "gw-user-2" || capturedUser.Username != "bob" || capturedUser.Role != "admin" {
			t.Fatalf("user context mismatch: %+v", capturedUser)
		}
	})

	t.Run("rejects when required and missing", func(t *testing.T) {
		r := gin.New()
		r.Use(Auth(WithRequiredAuth(true)))
		r.GET("/test", func(c *gin.Context) {
			c.Status(http.StatusOK)
		})

		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", w.Code)
		}
	})
}
