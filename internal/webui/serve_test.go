package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

func TestNormalizeAssetPath(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "root", in: "/", want: "index.html"},
		{name: "empty", in: "", want: "index.html"},
		{name: "asset", in: "/assets/app.js", want: "assets/app.js"},
		{name: "clean", in: "/a/../b.txt", want: "b.txt"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeAssetPath(tc.in)
			if got != tc.want {
				t.Fatalf("normalizeAssetPath(%q)=%q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestIsRegularFile(t *testing.T) {
	mfs := fstest.MapFS{
		"index.html": {Data: []byte("ok")},
	}

	if !isRegularFile(mfs, "index.html") {
		t.Fatalf("expected index.html as regular file")
	}
	if isRegularFile(mfs, "missing.txt") {
		t.Fatalf("expected missing file to return false")
	}
}

func TestRegisterRoutes_NoEmbeddedAssets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	enabled, err := RegisterRoutes(r)
	if err != nil {
		t.Fatalf("RegisterRoutes failed: %v", err)
	}
	if enabled {
		t.Fatalf("expected embedded web ui disabled in default build")
	}
}

func TestShouldSPAFallback(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{name: "spa route", in: "clusters/list", want: true},
		{name: "nested spa route", in: "rbac/users", want: true},
		{name: "js asset", in: "assets/index.js", want: false},
		{name: "css asset", in: "assets/index.css", want: false},
		{name: "favicon", in: "favicon.ico", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := shouldSPAFallback(tc.in)
			if got != tc.want {
				t.Fatalf("shouldSPAFallback(%q)=%v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestServeEmbeddedFile(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mfs := fstest.MapFS{
		"index.html": {Data: []byte("<html>ok</html>")},
	}

	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)

	serveEmbeddedFile(ctx, mfs, "index.html")

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "<html>ok</html>") {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
}
