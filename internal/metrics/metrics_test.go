package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestMetricsEndpointAndMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Middleware())
	r.GET("/ping", func(c *gin.Context) {
		c.String(http.StatusOK, "pong")
	})
	r.GET("/metrics", Handler())

	reqPing := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ping", nil)
	wPing := httptest.NewRecorder()
	r.ServeHTTP(wPing, reqPing)
	if wPing.Code != http.StatusOK {
		t.Fatalf("expected ping 200, got %d", wPing.Code)
	}

	reqMetrics := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil)
	wMetrics := httptest.NewRecorder()
	r.ServeHTTP(wMetrics, reqMetrics)
	if wMetrics.Code != http.StatusOK {
		t.Fatalf("expected metrics 200, got %d", wMetrics.Code)
	}
	body := wMetrics.Body.String()
	if !strings.Contains(body, "app_http_requests_total") {
		t.Fatalf("expected app_http_requests_total in metrics output")
	}
}

type mockPoolStats struct {
	acquired int32
	idle     int32
	total    int32
	maxConns int32
}

func (m mockPoolStats) PoolStats() (acquired, idle, total, maxConns int32) {
	return m.acquired, m.idle, m.total, m.maxConns
}

func TestRegisterPoolCollectorMultiplePools(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mainPool := mockPoolStats{acquired: 3, idle: 7, total: 10, maxConns: 20}
	bgPool := mockPoolStats{acquired: 1, idle: 4, total: 5, maxConns: 10}

	if err := RegisterPoolCollector("main", mainPool); err != nil {
		t.Fatalf("register main pool failed: %v", err)
	}
	if err := RegisterPoolCollector("background", bgPool); err != nil {
		t.Fatalf("register background pool failed: %v", err)
	}

	r := gin.New()
	r.GET("/metrics", Handler())

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	body := w.Body.String()
	if !strings.Contains(body, `app_db_pool_acquired_conns{pool="main"} 3`) {
		t.Fatalf("expected main pool acquired conns in metrics, got:\n%s", body)
	}
	if !strings.Contains(body, `app_db_pool_acquired_conns{pool="background"} 1`) {
		t.Fatalf("expected background pool acquired conns in metrics, got:\n%s", body)
	}
}
