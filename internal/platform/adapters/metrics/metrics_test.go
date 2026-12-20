package metrics_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	"github.com/Morraban-Grid/aion-grid/internal/platform/adapters/metrics"
)

func scrape(m *metrics.Metrics) string {
	answer := httptest.NewRecorder()
	m.Handler().ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	return answer.Body.String()
}

func TestAC_051_01_TheGoProcessAndTheTasks(t *testing.T) {
	m := metrics.New()
	m.Submitted("chaos.run", "high")
	m.Ended("chaos.run", "succeeded", 2*time.Second)
	text := scrape(m)
	for _, line := range []string{
		"go_goroutines ",
		"process_cpu_seconds_total ",
		`aion_tasks_submitted_total{priority="high",type="chaos.run"} 1`,
		`aion_tasks_completed_total{outcome="succeeded",type="chaos.run"} 1`,
		`aion_task_duration_seconds_sum{type="chaos.run"} 2`,
	} {
		assert.Contains(t, text, line)
	}
}

func TestAC_051_05_06_TheRouteIsAPatternAndTheLimitIsCounted(t *testing.T) {
	gin.SetMode(gin.TestMode)
	m := metrics.New()
	router := gin.New()
	router.Use(m.Middleware())
	router.GET("/api/v1/tasks/:id", func(c *gin.Context) { c.Status(http.StatusOK) })
	router.GET("/api/v1/queues", func(c *gin.Context) { c.Status(http.StatusTooManyRequests) })
	router.GET("/api/v1/events", func(c *gin.Context) { c.Status(http.StatusOK) })
	router.GET("/readyz", func(c *gin.Context) { c.Status(http.StatusOK) })
	for _, path := range []string{"/api/v1/tasks/secret-id", "/api/v1/queues", "/nothing/secret-id", "/api/v1/events", "/readyz"} {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}
	text := scrape(m)
	for _, line := range []string{
		`aion_http_request_duration_seconds_count{method="GET",route="/api/v1/tasks/:id",status="200"} 1`,
		`aion_http_request_duration_seconds_count{method="GET",route="/api/v1/queues",status="429"} 1`,
		`aion_http_request_duration_seconds_count{method="GET",route="unmatched",status="404"} 1`,
		"aion_rate_limited_total 1",
	} {
		assert.Contains(t, text, line)
	}
	assert.NotContains(t, text, "secret-id")
	assert.NotContains(t, text, `route="/api/v1/events"`, "a stream never ends, so it has no duration")
	assert.NotContains(t, text, `route="/readyz"`, "the checks of the machine are not requests of the API")
}

func TestAC_051_04_AGaugeWhoseSourceFailsIsLeftOut(t *testing.T) {
	var log strings.Builder
	m := metrics.New()
	m.Gauges(slog.New(slog.NewTextHandler(&log, nil)), metrics.Sources{
		QueueDepth: func(context.Context) ([]metrics.Reading, error) {
			return []metrics.Reading{{Labels: []string{"go.default", "pending"}, Value: 4}}, nil
		},
		Workers: func(context.Context) ([]metrics.Reading, error) { return nil, errors.New("database down") },
		Outbox:  func(context.Context) (int, time.Duration, error) { return 3, 2 * time.Second, nil },
	})
	text := scrape(m)
	scrape(m)
	assert.Contains(t, text, `aion_queue_depth{queue="go.default",state="pending"} 4`)
	assert.Contains(t, text, "aion_outbox_pending 3")
	assert.Contains(t, text, "aion_outbox_lag_seconds 2")
	assert.NotContains(t, text, "aion_workers{")
	assert.Equal(t, 1, strings.Count(log.String(), "database down"), "logged once")
}
