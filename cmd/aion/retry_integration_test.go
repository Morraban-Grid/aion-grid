//go:build integration

package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// retryWorker starts a worker that uses the backoff of the settings, not a fixed delay.
func retryWorker(t *testing.T, rig relayRig, base, limit string) *syncBuffer {
	t.Helper()
	before := worker
	t.Cleanup(func() { worker = before })
	worker.retryDelay, worker.waitDelay = 0, 100*time.Millisecond
	worker.taskCheck, worker.delayedCheck = 50*time.Millisecond, 100*time.Millisecond
	logs, _ := startRole(t, "worker", rig.values(map[string]string{"AION_RETRY_BASE": base, "AION_RETRY_CAP": limit}))
	return logs
}

// retrying counts the times a task entered the state retrying.
func retrying(t *testing.T, rig relayRig, id kernel.ID) int {
	t.Helper()
	return rig.count(t, `select count(*) from audit_log where entity = 'task' and entity_id = $1 and to_state = 'retrying'`, id.String())
}

// AC-025-04
func TestAC_025_04_TheWorkerRetriesWithTheConfiguredBackoff(t *testing.T) {
	rig := newRelayRig(t)
	logs := retryWorker(t, rig, "200ms", "400ms")

	started := time.Now()
	id := rig.chaosJob(t, `{"fail_times":3}`, 30, 5)
	rig.waitFor(t, id, "succeeded")

	assert.Equal(t, "1:retryable_error 2:retryable_error 3:retryable_error 4:succeeded", rig.executions(t, id))
	assert.Equal(t, 3, retrying(t, rig, id))
	// with the cap of 400 ms, three waits cannot take more than 1.2 s, plus the checks of the broker
	assert.Less(t, time.Since(started), 20*time.Second)
	assert.Contains(t, logs.String(), "retry scheduled")
	assert.Contains(t, logs.String(), id.String())
	assert.NotContains(t, logs.String(), "fail_times", "the payload is not logged")
}

// AC-025-06
func TestAC_025_06_APermanentErrorIsNotRetried(t *testing.T) {
	rig := newRelayRig(t)
	retryWorker(t, rig, "100ms", "200ms")

	id := rig.chaosJob(t, `{"fail_permanently":true}`, 30, 5)
	rig.waitFor(t, id, "failed")
	rig.gone(t, "go.default", id)

	assert.Equal(t, "1:permanent_error", rig.executions(t, id))
	assert.Equal(t, 1, rig.attemptCount(t, id))
	assert.Zero(t, retrying(t, rig, id))
}

// AC-025-07, AC-025-08
func TestAC_025_07_08_TheNumberOfAttemptsIsMaxRetriesPlusOne(t *testing.T) {
	rig := newRelayRig(t)
	retryWorker(t, rig, "50ms", "100ms")

	none := rig.chaosJob(t, `{"fail_times":100}`, 30, 0)
	two := rig.chaosJob(t, `{"fail_times":100}`, 30, 2)
	rig.waitFor(t, none, "dead")
	rig.waitFor(t, two, "dead")
	rig.gone(t, "go.default", none)
	rig.gone(t, "go.default", two)

	assert.Equal(t, "1:retryable_error", rig.executions(t, none))
	assert.Equal(t, 1, rig.attemptCount(t, none))
	assert.Equal(t, "1:retryable_error 2:retryable_error 3:retryable_error", rig.executions(t, two))
	assert.Equal(t, 3, rig.attemptCount(t, two))
	require.Equal(t, 2, retrying(t, rig, two))
}
