//go:build integration

package main

import (
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var listening = regexp.MustCompile(`"msg":"listening".*"addr":"([^"]+)"`)

func metricsOf(t *testing.T, logs *syncBuffer) string {
	t.Helper()
	found := listening.FindStringSubmatch(logs.String())
	require.NotNil(t, found, logs.String())
	response, err := http.Get("http://" + found[1] + "/metrics") //nolint:noctx // a test
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	require.Equal(t, http.StatusOK, response.StatusCode)
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return string(body)
}

// AC-051-01, AC-051-03, AC-051-04, AC-051-06
func TestAC_051_TheRolesPublishTheirMeasures(t *testing.T) {
	rig := newRelayRig(t)
	workerLogs, _ := startRole(t, "worker", rig.values(nil))
	schedulerLogs, _ := startRole(t, "scheduler", rig.values(nil))
	id := rig.seed(t, nil)
	rig.waitFor(t, id, "succeeded")

	require.Eventually(t, func() bool {
		return strings.Contains(metricsOf(t, workerLogs),
			`aion_tasks_completed_total{outcome="succeeded",type="chaos.run"} 1`)
	}, 20*time.Second, 100*time.Millisecond)
	ofWorker := metricsOf(t, workerLogs)
	assert.Contains(t, ofWorker, `aion_task_duration_seconds_count{type="chaos.run"} 1`)
	assert.Contains(t, ofWorker, "go_goroutines ")
	assert.NotContains(t, ofWorker, "aion_queue_depth", "only the scheduler measures the whole system")

	ofScheduler := metricsOf(t, schedulerLogs)
	for _, line := range []string{
		`aion_queue_depth{queue="go.default",state="pending"} 0`,
		`aion_workers{runtime="go",status="active"} 1`,
		`aion_workers{runtime="python",status="active"} 0`,
		"aion_outbox_pending 0",
		"aion_outbox_lag_seconds 0",
	} {
		assert.Contains(t, ofScheduler, line)
	}
	for _, text := range []string{ofWorker, ofScheduler} {
		assert.NotContains(t, text, id.String())
		assert.NotContains(t, text, "client-a")
	}
}

// AC-051-02, AC-051-05
func TestAC_051_TheAPIMeasuresRequestsAndSubmissions(t *testing.T) {
	rig := newRelayRig(t)
	base, logs := startAPI(t, rig.values(nil))
	status, body := submit(t, base, `{"type":"chaos.run","payload":{}}`, "one-key")
	require.Equal(t, http.StatusAccepted, status, body)
	status, body = submit(t, base, `{"type":"chaos.run","payload":{}}`, "one-key")
	require.Equal(t, http.StatusOK, status, body)

	text := metricsOf(t, logs)
	assert.Contains(t, text, `aion_tasks_submitted_total{priority="default",type="chaos.run"} 1`)
	assert.Contains(t, text,
		`aion_http_request_duration_seconds_count{method="POST",route="/api/v1/tasks",status="202"} 1`)
}
