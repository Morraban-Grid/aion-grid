// Package metrics keeps the measures of a role and serves them in the format of Prometheus
// (ADR-0144). No label has an identifier, a payload or a secret.
package metrics

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// sourceTimeout is how long a gauge may take to be read.
const sourceTimeout = 2 * time.Second

// The routes without a duration: the stream of events never ends by itself, and the health and the
// measures are asked every few seconds by the machine itself.
var unmeasuredRoutes = map[string]bool{"/api/v1/events": true, "/metrics": true, "/healthz": true, "/readyz": true}

// Metrics are the measures of one role.
type Metrics struct {
	registry  *prometheus.Registry
	submitted *prometheus.CounterVec
	completed *prometheus.CounterVec
	duration  *prometheus.HistogramVec
	requests  *prometheus.HistogramVec
	limited   prometheus.Counter
}

// New returns the measures, with those of the Go process.
func New() *Metrics {
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		submitted: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "aion_tasks_submitted_total", Help: "Tasks accepted.",
		}, []string{"type", "priority"}),
		completed: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "aion_tasks_completed_total", Help: "Attempts that ended.",
		}, []string{"type", "outcome"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "aion_task_duration_seconds", Help: "How long an attempt took.",
			Buckets: []float64{.01, .05, .1, .5, 1, 5, 10, 30, 60, 300, 900, 3600},
		}, []string{"type"}),
		requests: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "aion_http_request_duration_seconds", Help: "How long the API took to answer.",
			Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5},
		}, []string{"route", "method", "status"}),
		limited: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "aion_rate_limited_total", Help: "Requests refused because of a limit.",
		}),
	}
	m.registry.MustRegister(collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.submitted, m.completed, m.duration, m.requests, m.limited)
	return m
}

// Handler serves GET /metrics.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

// Submitted counts an accepted task.
func (m *Metrics) Submitted(taskType, priority string) {
	m.submitted.WithLabelValues(taskType, priority).Inc()
}

// Ended counts an attempt that ended.
func (m *Metrics) Ended(taskType, outcome string, took time.Duration) {
	m.completed.WithLabelValues(taskType, outcome).Inc()
	m.duration.WithLabelValues(taskType).Observe(took.Seconds())
}

// Middleware measures the requests of a router, by the pattern of their route.
func (m *Metrics) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		route, status := c.FullPath(), c.Writer.Status()
		if status == http.StatusTooManyRequests {
			m.limited.Inc()
		}
		if unmeasuredRoutes[route] {
			return
		}
		if route == "" {
			route = "unmatched"
		}
		m.requests.WithLabelValues(route, method(c.Request.Method), strconv.Itoa(status)).
			Observe(time.Since(start).Seconds())
	}
}

// method keeps the labels few: a client can send any word as a method.
func method(name string) string {
	switch name {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions:
		return name
	}
	return "other"
}

// Reading is one value of a gauge with the values of its labels.
type Reading struct {
	Labels []string
	Value  float64
}

// Sources read what the whole system has now. Each one may be left out.
type Sources struct {
	QueueDepth func(context.Context) ([]Reading, error) // queue, state
	Workers    func(context.Context) ([]Reading, error) // runtime, status
	Outbox     func(context.Context) (pending int, lag time.Duration, err error)
}

// Gauges adds the measures of the whole system, read when they are asked for. Only one role gives
// them, so that they are counted once.
func (m *Metrics) Gauges(logger *slog.Logger, sources Sources) {
	m.registry.MustRegister(&gauges{logger: logger, sources: sources, failing: map[string]bool{}})
}

var (
	queueDepth    = prometheus.NewDesc("aion_queue_depth", "Jobs of a queue.", []string{"queue", "state"}, nil)
	workers       = prometheus.NewDesc("aion_workers", "Workers of the registry.", []string{"runtime", "status"}, nil)
	outboxPending = prometheus.NewDesc("aion_outbox_pending", "Messages of the outbox not published.", nil, nil)
	outboxLag     = prometheus.NewDesc("aion_outbox_lag_seconds", "Age of the oldest message not published.", nil, nil)
)

type gauges struct {
	logger  *slog.Logger
	sources Sources
	mu      sync.Mutex
	failing map[string]bool
}

func (g *gauges) Describe(out chan<- *prometheus.Desc) {
	for _, desc := range []*prometheus.Desc{queueDepth, workers, outboxPending, outboxLag} {
		out <- desc
	}
}

func (g *gauges) Collect(out chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), sourceTimeout)
	defer cancel()
	give := func(desc *prometheus.Desc, value float64, labels ...string) {
		out <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, value, labels...)
	}
	for name, source := range map[string]struct {
		desc *prometheus.Desc
		read func(context.Context) ([]Reading, error)
	}{"queues": {queueDepth, g.sources.QueueDepth}, "workers": {workers, g.sources.Workers}} {
		if source.read == nil {
			continue
		}
		readings, err := source.read(ctx)
		if g.failed(name, err) {
			continue
		}
		for _, reading := range readings {
			give(source.desc, reading.Value, reading.Labels...)
		}
	}
	if g.sources.Outbox != nil {
		if pending, lag, err := g.sources.Outbox(ctx); !g.failed("outbox", err) {
			give(outboxPending, float64(pending))
			give(outboxLag, lag.Seconds())
		}
	}
}

// failed logs the first failure of a source, until it answers again.
func (g *gauges) failed(source string, err error) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err != nil && !g.failing[source] {
		g.logger.Warn("metrics not read", "source", source, "reason", err.Error())
	}
	g.failing[source] = err != nil
	return err != nil
}
