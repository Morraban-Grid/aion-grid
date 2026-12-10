//go:build integration

package main

import (
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// quickWorker starts a worker with the real handlers and short delays.
func quickWorker(t *testing.T, rig relayRig, overrides map[string]string) *syncBuffer {
	t.Helper()
	before := worker
	t.Cleanup(func() { worker = before })
	worker.retryDelay, worker.waitDelay = 100*time.Millisecond, 100*time.Millisecond
	worker.taskCheck, worker.delayedCheck = 50*time.Millisecond, 100*time.Millisecond
	logs, _ := startRole(t, "worker", rig.values(overrides))
	return logs
}

// chaosJob stores and publishes a queued chaos.run task with a payload, a timeout and retries.
func (r relayRig) chaosJob(t *testing.T, payload string, timeout, maxRetries int) kernel.ID {
	t.Helper()
	return r.queued(t, "default", func(s *relaySeed) { s.Payload, s.Timeout, s.MaxRetries = payload, timeout, maxRetries })
}

func (r relayRig) lastError(t *testing.T, id kernel.ID) string {
	t.Helper()
	return r.text(t, `select coalesce(last_error, '') from tasks where id = $1`, id)
}

func (r relayRig) result(t *testing.T, id kernel.ID) string {
	t.Helper()
	return r.text(t, `select coalesce(result::text, '') from tasks where id = $1`, id)
}

// AC-021-01, AC-021-02, AC-021-04, AC-021-05, AC-021-07
func TestAC_021_ChaosInTheWorker(t *testing.T) {
	rig := newRelayRig(t)
	quickWorker(t, rig, nil)

	plain := rig.chaosJob(t, `{}`, 30, 0)
	slept := rig.chaosJob(t, `{"sleep_ms":300}`, 30, 0)
	flaky := rig.chaosJob(t, `{"fail_times":2}`, 30, 5)
	doomed := rig.chaosJob(t, `{"fail_times":3}`, 30, 1)
	permanent := rig.chaosJob(t, `{"fail_permanently":true}`, 30, 5)
	panics := rig.chaosJob(t, `{"panic":true}`, 30, 1)

	for id, status := range map[kernel.ID]string{
		plain: "succeeded", slept: "succeeded", flaky: "succeeded", doomed: "dead", permanent: "failed", panics: "dead",
	} {
		rig.waitFor(t, id, status)
		rig.gone(t, "go.default", id)
	}
	assert.JSONEq(t, `{"slept_ms":0,"attempt":1}`, rig.result(t, plain))
	assert.JSONEq(t, `{"slept_ms":300,"attempt":1}`, rig.result(t, slept))
	assert.GreaterOrEqual(t, rig.count(t, `select (extract(epoch from finished_at - started_at) * 1000)::int
		from executions where task_id = $1`, slept), 300)
	assert.JSONEq(t, `{"slept_ms":0,"attempt":3}`, rig.result(t, flaky))
	assert.Equal(t, "1:retryable_error 2:retryable_error 3:succeeded", rig.executions(t, flaky))
	assert.Equal(t, "1:retryable_error 2:retryable_error", rig.executions(t, doomed))
	assert.Equal(t, "1:permanent_error", rig.executions(t, permanent))
	assert.Contains(t, rig.lastError(t, panics), "panic")
	assert.Equal(t, "1:retryable_error 2:retryable_error", rig.executions(t, panics))
}

// AC-021-03, AC-021-08
func TestAC_021_03_08_LongerThanTheTimeout(t *testing.T) {
	rig := newRelayRig(t)
	quickWorker(t, rig, map[string]string{"AION_WORKER_CONCURRENCY": "1", "AION_SHUTDOWN_GRACE": "2s"})
	for _, payload := range []string{`{"sleep_ms":60000}`, `{"sleep_ms":8000,"ignore_cancellation":true}`} {
		id := rig.chaosJob(t, payload, 1, 0)
		rig.waitFor(t, id, "dead")
		assert.Contains(t, rig.lastError(t, id), "timeout", payload)
		assert.Equal(t, "1:retryable_error", rig.executions(t, id), payload)
	}
	next := rig.chaosJob(t, `{}`, 30, 0)
	began := time.Now()
	rig.waitFor(t, next, "succeeded")
	assert.Less(t, time.Since(began), 5*time.Second, "the worker is free while the abandoned handler still sleeps")
}

// AC-021-09
func TestAC_021_09_SubmittedTaskRunsToItsEnd(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	startRole(t, "scheduler", rig.values(nil))
	quickWorker(t, rig, nil)

	status, body := submit(t, api, chaosTask, "chaos-end-to-end")
	require.Equal(t, 202, status, body)
	id := decode(t, body).ID
	taskID, err := uuid.Parse(id)
	require.NoError(t, err)
	rig.waitFor(t, taskID, "succeeded")

	status, body = fetch(t, api, "/api/v1/tasks/"+id)
	require.Equal(t, 200, status, body)
	assert.Contains(t, body, `"status":"succeeded"`)
	assert.Contains(t, body, `"slept_ms":1`)
	status, body = fetch(t, api, "/api/v1/tasks/"+id+"/executions")
	require.Equal(t, 200, status, body)
	assert.Contains(t, body, `"outcome":"succeeded"`)
}
