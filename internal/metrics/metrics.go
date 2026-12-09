// Package metrics 提供 Prometheus 性能监控指标和连接池观测。
package metrics

import (
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	httpRequestsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "app", Subsystem: "http", Name: "requests_total", Help: "Total number of HTTP requests processed.",
	}, []string{"method", "path", "status"})

	httpRequestDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: "app", Subsystem: "http", Name: "request_duration_seconds", Help: "Histogram of HTTP request latencies in seconds.",
		Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
	}, []string{"method", "path", "status"})
)

func init() { prometheus.MustRegister(httpRequestsTotal, httpRequestDuration) }

// Middleware 收集 HTTP 请求的吞吐量与耗时直方图指标。
func Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		path := c.FullPath()
		if path == "" {
			path = "unmatched"
		}
		status := strconv.Itoa(c.Writer.Status())
		httpRequestsTotal.WithLabelValues(c.Request.Method, path, status).Inc()
		httpRequestDuration.WithLabelValues(c.Request.Method, path, status).Observe(time.Since(start).Seconds())
	}
}

// Handler 返回 Prometheus 指标拉取 HTTP 处理函数。
func Handler() gin.HandlerFunc {
	h := promhttp.Handler()
	return func(c *gin.Context) { h.ServeHTTP(c.Writer, c.Request) }
}

// PoolStatsReporter 抽象连接池状态统计接口，便于单测与扩展。
type PoolStatsReporter interface {
	PoolStats() (acquired, idle, total, maxConns int32)
}

var (
	defaultPoolsCollector = &poolsCollector{
		pools: make(map[string]any),
		descs: [4]*prometheus.Desc{
			prometheus.NewDesc("app_db_pool_acquired_conns", "Current number of acquired connections in the pool.", []string{"pool"}, nil),
			prometheus.NewDesc("app_db_pool_idle_conns", "Current number of idle connections in the pool.", []string{"pool"}, nil),
			prometheus.NewDesc("app_db_pool_total_conns", "Total number of connections in the pool.", []string{"pool"}, nil),
			prometheus.NewDesc("app_db_pool_max_conns", "Maximum configured connections in the pool.", []string{"pool"}, nil),
		},
	}
	registerPoolsOnce sync.Once
	registerPoolsErr  error
)

type poolsCollector struct {
	mu    sync.RWMutex
	pools map[string]any
	descs [4]*prometheus.Desc
}

func (c *poolsCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range c.descs {
		ch <- d
	}
}

func extractPoolStats(p any) ([4]int32, bool) {
	switch v := p.(type) {
	case PoolStatsReporter:
		a, i, t, m := v.PoolStats()
		return [4]int32{a, i, t, m}, true
	case *pgxpool.Pool:
		if v != nil {
			s := v.Stat()
			return [4]int32{s.AcquiredConns(), s.IdleConns(), s.TotalConns(), s.MaxConns()}, true
		}
	}
	return [4]int32{}, false
}

func (c *poolsCollector) Collect(ch chan<- prometheus.Metric) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for name, pool := range c.pools {
		vals, ok := extractPoolStats(pool)
		if !ok {
			continue
		}
		for i, d := range c.descs {
			ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, float64(vals[i]), name)
		}
	}
}

// RegisterPoolCollector 注册 pgxpool 或兼容接口的连接池指标采集源。
func RegisterPoolCollector(poolName string, pool any) error {
	if pool == nil {
		return nil
	}
	registerPoolsOnce.Do(func() { registerPoolsErr = prometheus.Register(defaultPoolsCollector) })
	if registerPoolsErr != nil {
		return registerPoolsErr
	}
	defaultPoolsCollector.mu.Lock()
	defaultPoolsCollector.pools[poolName] = pool
	defaultPoolsCollector.mu.Unlock()
	return nil
}
