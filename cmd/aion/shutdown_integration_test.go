//go:build integration

package main

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// stopSettings are the settings of the workers of this file: a grace of 6 s gives the handlers 3 s.
func stopSettings() map[string]string {
	values := map[string]string{"AION_SHUTDOWN_GRACE": "6s"}
	for name, value := range heartbeats {
		values[name] = value
	}
	return values
}

// untilStopped is the handler of a task that works until the worker stops it.
func untilStopped(started *atomic.Int32) testHandler {
	return func(ctx context.Context, _ execution.Input) (execution.Result, error) {
		started.Add(1)
		<-ctx.Done()
		return execution.Result{}, ctx.Err()
	}
}

func (r relayRig) auditCount(t *testing.T, id kernel.ID, action string) int {
	t.Helper()
	return r.count(t, `select count(*) from audit_log where entity = 'task' and entity_id = $1 and action = $2 and actor = 'worker'`,
		id.String(), action)
}

// AC-030-01
func TestAC_030_01_TheStopWaitsForWhatFinishes(t *testing.T) {
	rig := newRelayRig(t)
	var started atomic.Int32
	useHandler(t, func(context.Context, execution.Input) (execution.Result, error) {
		started.Add(1)
		time.Sleep(800 * time.Millisecond)
		return execution.Result{}, nil
	})
	_, stop := startRole(t, "worker", rig.values(stopSettings()))
	first, second := rig.queued(t, "default", nil), rig.queued(t, "high", nil)
	eventually(t, func() bool { return started.Load() == 2 })

	assert.Equal(t, 0, stop())
	assert.Equal(t, "succeeded", rig.status(t, first))
	assert.Equal(t, "succeeded", rig.status(t, second))
	w := rig.onlyWorker(t)
	assert.Equal(t, "stopped", w.Status)
	assert.Zero(t, w.Running)
}

// AC-030-02, AC-030-06
func TestAC_030_02_06_UnfinishedTasksGoBackWithoutSpendingARetry(t *testing.T) {
	rig := newRelayRig(t)
	var started atomic.Int32
	useHandler(t, untilStopped(&started))
	_, stop := startRole(t, "worker", rig.values(stopSettings()))
	id := rig.queued(t, "default", func(s *relaySeed) { s.MaxRetries = 0 })
	eventually(t, func() bool { return started.Load() == 1 })

	require.Equal(t, 0, stop())
	assert.Equal(t, "queued", rig.status(t, id))
	assert.Equal(t, "1:requeued", rig.executions(t, id))
	assert.Zero(t, rig.attemptCount(t, id), "no retry was spent, though the task had none left")
	assert.Equal(t, 1, rig.auditCount(t, id, "requeue"))

	useHandler(t, succeed)
	startRole(t, "worker", rig.values(stopSettings()))
	rig.waitFor(t, id, "succeeded")
	assert.Equal(t, "1:requeued 2:succeeded", rig.executions(t, id))
}

// AC-030-03, AC-030-04
func TestAC_030_03_04_AHandlerThatNeverReturnsDoesNotHoldTheStop(t *testing.T) {
	rig := newRelayRig(t)
	var started atomic.Int32
	forever := make(chan struct{})
	t.Cleanup(func() { close(forever) })
	useHandler(t, func(context.Context, execution.Input) (execution.Result, error) {
		started.Add(1)
		<-forever // ignores its context
		return execution.Result{JSON: []byte(`{"late":true}`)}, nil
	})
	values := stopSettings()
	values["AION_SHUTDOWN_GRACE"] = "4s"
	_, stop := startRole(t, "worker", rig.values(values))
	id := rig.queued(t, "default", nil)
	eventually(t, func() bool { return started.Load() == 1 })

	began := time.Now()
	require.Equal(t, 0, stop())
	assert.Less(t, time.Since(began), 4*time.Second, "the stop ends inside the grace period")
	assert.Equal(t, "queued", rig.status(t, id))
	assert.Equal(t, "1:requeued", rig.executions(t, id))
	assert.Equal(t, "stopped", rig.onlyWorker(t).Status)
}

// AC-030-05
func TestAC_030_05_ADrainingWorkerTakesNoMoreJobs(t *testing.T) {
	rig := newRelayRig(t)
	var started atomic.Int32
	useHandler(t, untilStopped(&started))
	logs, stop := startRole(t, "worker", rig.values(stopSettings()))
	running := rig.queued(t, "default", nil)
	eventually(t, func() bool { return started.Load() == 1 })

	done := make(chan int, 1)
	go func() { done <- stop() }()
	eventually(t, func() bool { return strings.Contains(logs.String(), "worker draining") })
	late := rig.queued(t, "critical", nil)
	require.Equal(t, 0, <-done)
	assert.Equal(t, "queued", rig.status(t, late))
	assert.Empty(t, rig.executions(t, late), "no attempt started")
	assert.Equal(t, "queued", rig.status(t, running))

	useHandler(t, succeed)
	startRole(t, "worker", rig.values(stopSettings()))
	rig.waitFor(t, late, "succeeded")
	rig.waitFor(t, running, "succeeded")
}

// AC-030-07
func TestAC_030_07_ADatabaseThatFailsDoesNotHoldTheStop(t *testing.T) {
	rig := newRelayRig(t)
	var started atomic.Int32
	useHandler(t, untilStopped(&started))
	logs, stop := startRole(t, "worker", rig.values(stopSettings()))
	id := rig.queued(t, "default", nil)
	eventually(t, func() bool { return started.Load() == 1 })
	_, err := rig.pool.Exec(context.Background(), `alter table tasks add constraint refuse check (status <> 'queued') not valid`)
	require.NoError(t, err)

	began := time.Now()
	require.Equal(t, 0, stop())
	assert.Less(t, time.Since(began), 6*time.Second)
	assert.Equal(t, "running", rig.status(t, id), "nothing was half saved")
	assert.Equal(t, "1:open", rig.executions(t, id))
	assert.Contains(t, logs.String(), "attempt could not be saved")
	assert.Equal(t, "stopped", rig.onlyWorker(t).Status)
}

// AC-030-08
func TestAC_030_08_ACancelledTaskIsNotRequeuedByAStop(t *testing.T) {
	rig := newRelayRig(t)
	var started atomic.Int32
	useHandler(t, untilStopped(&started))
	_, stop := startRole(t, "worker", rig.values(stopSettings()))
	id := rig.queued(t, "default", nil)
	eventually(t, func() bool { return started.Load() == 1 })
	_, err := rig.pool.Exec(context.Background(), `update tasks set cancel_requested_at = now() where id = $1`, id)
	require.NoError(t, err)

	require.Equal(t, 0, stop())
	assert.Equal(t, "cancelled", rig.status(t, id))
	assert.Equal(t, "1:cancelled", rig.executions(t, id))
	assert.Equal(t, 1, rig.attemptCount(t, id))
}

// AC-030-09
func TestAC_030_09_TheStopIsLoggedAndTheWorkerIsNotReady(t *testing.T) {
	rig := newRelayRig(t)
	var started atomic.Int32
	useHandler(t, untilStopped(&started))
	logs, stop := startRole(t, "worker", rig.values(stopSettings()))
	id := rig.queued(t, "default", func(s *relaySeed) { s.Payload = `{"secret":"hush"}` })
	eventually(t, func() bool { return started.Load() == 1 })
	address := address(t, logs)

	done := make(chan int, 1)
	go func() { done <- stop() }()
	var seen atomic.Bool
	client := http.Client{Timeout: time.Second}
	eventually(t, func() bool {
		response, err := client.Get("http://" + address + "/readyz")
		if err != nil {
			return false
		}
		_ = response.Body.Close()
		seen.Store(response.StatusCode == http.StatusServiceUnavailable)
		return seen.Load()
	})
	require.Equal(t, 0, <-done)

	text := logs.String()
	assert.Contains(t, text, "worker draining")
	assert.Contains(t, text, "attempt interrupted")
	assert.Contains(t, text, id.String())
	assert.Contains(t, text, "worker stopped")
	assert.NotContains(t, text, "hush", "never the payload")
}
