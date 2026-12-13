//go:build integration

package main

import (
	"context"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

func cancelCall(t testing.TB, base string, id kernel.ID) (int, string) {
	t.Helper()
	return dlqCall(t, http.MethodPost, base, "/tasks/"+id.String()+"/cancel", "tasks:write", "")
}

func (r relayRig) auditActions(t *testing.T, id kernel.ID) string {
	t.Helper()
	return r.text(t, `select coalesce(string_agg(action || ' ' || actor || ' ' || from_state || '>' || to_state, ', '
		order by at, action), '') from audit_log where entity = 'task' and entity_id = $1`, id.String())
}

// stored seeds a task without outbox event, and publishes its job when it is meant to wait in the broker.
func (r relayRig) stored(t *testing.T, status string, inBroker bool, mutate func(*relaySeed)) kernel.ID {
	t.Helper()
	task := relaySeed{}
	id := r.seed(t, func(s *relaySeed) {
		s.Status, s.NoEvent = status, true
		if mutate != nil {
			mutate(s)
		}
		task = *s
	})
	if inBroker {
		r.publish(t, id, "go", "default", task)
	}
	return id
}

// AC-028-01, AC-028-02, AC-028-03
func TestAC_028_01_02_CancelATaskThatWaits(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	ids := map[string]kernel.ID{}
	for _, status := range []string{"pending", "scheduled", "queued", "retrying"} {
		ids[status] = rig.stored(t, status, status != "pending", nil)
	}

	for status, id := range ids {
		code, body := cancelCall(t, api, id)
		require.Equal(t, 200, code, status+" "+body)
		assert.Contains(t, body, `"status":"cancelled"`, status)
		assert.Contains(t, body, id.String(), status)
		assert.Equal(t, "cancelled", rig.status(t, id), status)
		assert.NotEmpty(t, rig.text(t, `select finished_at::text from tasks where id = $1`, id), status)
		assert.Equal(t, "cancel "+testClient+" "+status+">cancelled", rig.auditActions(t, id), status)
		assert.Equal(t, 1, rig.count(t, `select count(*) from outbox_events where task_id = $1 and kind = 'cancel'
			and published_at is null`, id), status)
	}
	for _, status := range []string{"scheduled", "queued", "retrying"} {
		_, err := rig.inspector.GetTaskInfo("go.default", ids[status].String())
		require.NoError(t, err, status+": the job is still there before the relay runs")
	}

	startRole(t, "scheduler", rig.values(nil))
	for status, id := range ids {
		rig.gone(t, "go.default", id)
		require.Eventually(t, func() bool {
			return rig.count(t, `select count(*) from outbox_events where task_id = $1 and kind = 'cancel'
				and published_at is not null`, id) == 1
		}, 20*time.Second, 50*time.Millisecond, status)
	}
}

// AC-028-03
func TestAC_028_03_AJobTakenBeforeTheRemovalDoesNothing(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	id := rig.stored(t, "queued", true, nil)
	code, body := cancelCall(t, api, id)
	require.Equal(t, 200, code, body)

	quickWorker(t, rig, nil)
	rig.gone(t, "go.default", id)
	time.Sleep(500 * time.Millisecond)
	assert.Equal(t, "cancelled", rig.status(t, id))
	assert.Empty(t, rig.executions(t, id), "nothing ran")
	assert.Equal(t, 0, rig.attemptCount(t, id))
}

// running starts the roles that run a task and waits until a task of the given payload is running.
func runningTask(t *testing.T, rig relayRig, payload string, timeout, retries int) (string, kernel.ID) {
	t.Helper()
	api, _ := startAPI(t, rig.values(nil))
	startRole(t, "scheduler", rig.values(nil))
	quickWorker(t, rig, nil)
	id := rig.chaosJob(t, payload, timeout, retries)
	rig.waitFor(t, id, "running")
	return api, id
}

// AC-028-04, AC-028-05, AC-028-06
func TestAC_028_04_05_06_CancelARunningTask(t *testing.T) {
	rig := newRelayRig(t)
	api, id := runningTask(t, rig, `{"sleep_ms":60000}`, 120, 3)

	code, body := cancelCall(t, api, id)
	require.Equal(t, 202, code, body)
	assert.Contains(t, body, `"status":"running"`)
	assert.Equal(t, 1, rig.count(t, `select count(*) from tasks where id = $1 and cancel_requested_at is not null`, id))

	rig.waitFor(t, id, "cancelled")
	assert.Equal(t, "1:cancelled", rig.executions(t, id))
	assert.Equal(t, 1, rig.attemptCount(t, id), "no retry was spent")
	rig.gone(t, "go.default", id)
	audited := rig.auditActions(t, id)
	assert.Contains(t, audited, "cancel_request "+testClient+" running>running")
	assert.Contains(t, audited, "cancel worker running>cancelled")

	code, body = cancelCall(t, api, id)
	assert.Equal(t, 409, code, body, "it ended")
}

// AC-028-07
func TestAC_028_07_AResultWinsOverTheCancellation(t *testing.T) {
	rig := newRelayRig(t)
	api, id := runningTask(t, rig, `{"sleep_ms":2500,"ignore_cancellation":true}`, 60, 3)

	code, body := cancelCall(t, api, id)
	require.Equal(t, 202, code, body)
	rig.waitFor(t, id, "succeeded")
	assert.Equal(t, "1:succeeded", rig.executions(t, id))
}

// AC-028-08
func TestAC_028_08_AHandlerThatDoesNotStopEndsCancelled(t *testing.T) {
	rig := newRelayRig(t)
	api, id := runningTask(t, rig, `{"sleep_ms":8000,"ignore_cancellation":true}`, 1, 3)

	code, body := cancelCall(t, api, id)
	require.Equal(t, 202, code, body)
	rig.waitFor(t, id, "cancelled")
	assert.Equal(t, "1:cancelled", rig.executions(t, id), "its time ran out, and no retry follows")
	assert.Equal(t, 1, rig.attemptCount(t, id))
	assert.Contains(t, rig.text(t, `select coalesce(error, '') from executions where task_id = $1`, id), "timeout")
}

// AC-028-09
func TestAC_028_09_ALostWorkerDoesNotRunACancelledTask(t *testing.T) {
	rig := newRelayRig(t)
	id := rig.stored(t, "running", true, nil)
	_, err := rig.pool.Exec(context.Background(), `update tasks set attempt_count = 1, cancel_requested_at = now() where id = $1`, id)
	require.NoError(t, err)
	_, err = rig.pool.Exec(context.Background(), `insert into executions (id, task_id, attempt_number, worker_id, started_at)
		values ($1, $2, 1, $3, now())`, kernel.UUIDv7Generator{}.NewID(), id, kernel.UUIDv7Generator{}.NewID())
	require.NoError(t, err)

	quickWorker(t, rig, nil)
	rig.waitFor(t, id, "cancelled")
	assert.Equal(t, "1:lost", rig.executions(t, id))
	rig.gone(t, "go.default", id)
	assert.Equal(t, 1, rig.attemptCount(t, id))
}

// AC-028-10
func TestAC_028_10_CancelWhatEndedOrDoesNotExist(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	for _, status := range []string{"succeeded", "failed", "dead", "cancelled"} {
		id := rig.stored(t, status, false, nil)
		code, body := cancelCall(t, api, id)
		assert.Equal(t, 409, code, status+" "+body)
		assert.Contains(t, body, "urn:aion:problem:conflict", status)
		assert.Equal(t, status, rig.status(t, id), status)
		assert.Empty(t, rig.auditActions(t, id), status)
	}
	code, body := cancelCall(t, api, uuid.New())
	assert.Equal(t, 404, code, body)
	code, body = dlqCall(t, http.MethodPost, api, "/tasks/not-an-id/cancel", "tasks:write", "")
	assert.Equal(t, 404, code, body)
	assert.Zero(t, rig.count(t, `select count(*) from outbox_events where kind = 'cancel'`))
}

// AC-028-11
func TestAC_028_11_TheTaskRowDecidesTheRace(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	startRole(t, "scheduler", rig.values(nil))
	quickWorker(t, rig, nil)

	for range 6 {
		id := rig.chaosJob(t, `{"sleep_ms":150}`, 60, 3)
		time.Sleep(time.Duration(50+int(id[15])%150) * time.Millisecond)
		code, body := cancelCall(t, api, id)

		switch code {
		case 409:
			rig.waitFor(t, id, "succeeded")
		case 200, 202:
			require.Eventually(t, func() bool {
				status := rig.status(t, id)
				return status == "cancelled" || status == "succeeded"
			}, 20*time.Second, 50*time.Millisecond, body)
			if rig.status(t, id) == "succeeded" {
				assert.Equal(t, "1:succeeded", rig.executions(t, id), "a result wins over the request")
			}
		default:
			require.Failf(t, "unexpected answer", "%d %s", code, body)
		}
	}
}
