package middleware

import (
	"crypto/subtle"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type metricKey struct {
	tier   string
	route  string
	status int
}

type routeLat struct {
	count uint64
	sumS  float64
}

type MetricsRegistry struct {
	mu        sync.RWMutex
	startedAt time.Time
	requests  map[metricKey]uint64
	latency   map[string]*routeLat
}

var defaultMetrics = NewMetricsRegistry()

func NewMetricsRegistry() *MetricsRegistry {
	return &MetricsRegistry{
		startedAt: time.Now(),
		requests:  make(map[metricKey]uint64),
		latency:   make(map[string]*routeLat),
	}
}

func DefaultMetrics() *MetricsRegistry { return defaultMetrics }

func (m *MetricsRegistry) Record(tier, route string, status int, d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests[metricKey{tier: tier, route: route, status: status}]++
	latKey := tier + "|" + route
	entry, ok := m.latency[latKey]
	if !ok {
		entry = &routeLat{}
		m.latency[latKey] = entry
	}
	entry.count++
	entry.sumS += d.Seconds()
}

func escProm(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `"`, `\"`)
	v = strings.ReplaceAll(v, "\n", `\n`)
	return v
}

// Handler exposes a Prometheus text-format /metrics endpoint.
// If token is non-empty, requires matching X-Metrics-Token or Authorization: Bearer <token>.
func (m *MetricsRegistry) Handler(token string) gin.HandlerFunc {
	return m.HandlerWithEnv(token, false)
}

// HandlerWithEnv fails closed (403) in production if METRICS_TOKEN is empty.
func (m *MetricsRegistry) HandlerWithEnv(token string, failClosedIfEmpty bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if failClosedIfEmpty && strings.TrimSpace(token) == "" {
			c.String(http.StatusForbidden, "forbidden\n")
			return
		}
		if token != "" {
			got := strings.TrimSpace(c.GetHeader("X-Metrics-Token"))
			if got == "" {
				auth := strings.TrimSpace(c.GetHeader("Authorization"))
				if strings.HasPrefix(auth, "Bearer ") {
					got = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
				}
			}
			if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
				c.String(http.StatusForbidden, "forbidden\n")
				return
			}
		}

		m.mu.RLock()
		reqKeys := make([]metricKey, 0, len(m.requests))
		for k := range m.requests {
			reqKeys = append(reqKeys, k)
		}
		sort.Slice(reqKeys, func(i, j int) bool {
			if reqKeys[i].tier != reqKeys[j].tier {
				return reqKeys[i].tier < reqKeys[j].tier
			}
			if reqKeys[i].route != reqKeys[j].route {
				return reqKeys[i].route < reqKeys[j].route
			}
			return reqKeys[i].status < reqKeys[j].status
		})

		latKeys := make([]string, 0, len(m.latency))
		for k := range m.latency {
			latKeys = append(latKeys, k)
		}
		sort.Strings(latKeys)

		var b strings.Builder
		b.WriteString("# HELP bsip_process_uptime_seconds Process uptime in seconds.\n")
		b.WriteString("# TYPE bsip_process_uptime_seconds gauge\n")
		fmt.Fprintf(&b, "bsip_process_uptime_seconds %.3f\n", time.Since(m.startedAt).Seconds())

		b.WriteString("# HELP bsip_http_requests_total Total HTTP requests handled by BSIP Go-Gin server.\n")
		b.WriteString("# TYPE bsip_http_requests_total counter\n")
		for _, k := range reqKeys {
			fmt.Fprintf(&b, "bsip_http_requests_total{tier=\"%s\",route=\"%s\",status=\"%d\"} %d\n",
				escProm(k.tier), escProm(k.route), k.status, m.requests[k])
		}

		b.WriteString("# HELP bsip_http_request_duration_seconds_sum Total HTTP request duration in seconds.\n")
		b.WriteString("# TYPE bsip_http_request_duration_seconds_sum counter\n")
		for _, lk := range latKeys {
			parts := strings.SplitN(lk, "|", 2)
			entry := m.latency[lk]
			fmt.Fprintf(&b, "bsip_http_request_duration_seconds_sum{tier=\"%s\",route=\"%s\"} %.6f\n",
				escProm(parts[0]), escProm(parts[1]), entry.sumS)
		}

		b.WriteString("# HELP bsip_http_request_duration_seconds_count Total HTTP request count per route.\n")
		b.WriteString("# TYPE bsip_http_request_duration_seconds_count counter\n")
		for _, lk := range latKeys {
			parts := strings.SplitN(lk, "|", 2)
			entry := m.latency[lk]
			fmt.Fprintf(&b, "bsip_http_request_duration_seconds_count{tier=\"%s\",route=\"%s\"} %d\n",
				escProm(parts[0]), escProm(parts[1]), entry.count)
		}
		m.mu.RUnlock()

		c.Header("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		c.Header("Cache-Control", "no-store")
		c.String(http.StatusOK, b.String())
	}
}

// Observability attaches route & tier metadata (api vs web), updates Prometheus metrics,
// and emits structured JSON logs while excluding /healthz, /healthz/deep, and /metrics.
func Observability() gin.HandlerFunc {
	return ObservabilityWithMetrics(defaultMetrics)
}

func ObservabilityWithMetrics(reg *MetricsRegistry) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if path == "/healthz" || path == "/healthz/deep" || path == "/metrics" {
			c.Next()
			return
		}

		start := time.Now()
		tier := "web"
		if strings.HasPrefix(path, "/api/") || path == "/api" {
			tier = "api"
		}
		c.Set("etos.tier", tier)

		c.Next()

		elapsed := time.Since(start)
		route := c.FullPath()
		if route == "" {
			route = path
		}
		routeLabel := c.Request.Method + " " + route
		status := c.Writer.Status()

		if reg != nil {
			reg.Record(tier, routeLabel, status, elapsed)
		}

		attrs := []any{
			"etos.tier", tier,
			"etos.route", routeLabel,
			"status", status,
			"duration_ms", float64(elapsed.Microseconds()) / 1000.0,
			"ip", c.ClientIP(),
		}
		if uid, ok := c.Get("enduser.id"); ok {
			attrs = append(attrs, "enduser.id", uid)
		}
		if authFail, ok := c.Get("etos.authFailure"); ok {
			attrs = append(attrs, "etos.authFailure", authFail)
		}
		slog.Info("http_request", attrs...)
	}
}
