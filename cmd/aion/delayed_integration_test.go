//go:build integration

package main

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	auditpg "github.com/Morraban-Grid/aion-grid/internal/audit/adapters/postgres"
	"github.com/Morraban-Grid/aion-grid/internal/execution"
	asynqadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/asynq"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks"
	taskspg "github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/postgres"
)

// delayed stores a scheduled task whose event is already published, and publishes its job to the
// broker for brokerAt, as the relay did when it scheduled it.
func (r relayRig) delayed(t *testing.T, processAt, brokerAt time.Time) kernel.ID {
	t.Helper()
	id := r.seed(t, func(s *relaySeed) { s.Status, s.ProcessAt = "scheduled", &processAt })
	_, err := r.pool.Exec(context.Background(), `update outbox_events set published_at = now() where task_id = $1`, id)
	require.NoError(t, err)
	queue, err := execution.NewQueue("go", "default")
	require.NoError(t, err)
	require.NoError(t, asynqadapter.NewBroker(r.redis).Enqueue(context.Background(), execution.Job{
		TaskID: id.String(), Type: "chaos.run", Queue: queue, Payload: []byte(`{"sleep_ms":1}`),
		Timeout: 5 * time.Minute, MaxRetry: 5, ProcessAt: brokerAt,
	}))
	return id
}

// audited returns "action actor from>to" of each audit entry of a task, oldest first (equal times by action).
func (r relayRig) audited(t *testing.T, id kernel.ID) string {
	t.Helper()
	return r.text(t, `select coalesce(string_agg(action || ' ' || actor || ' ' || from_state || '>' || to_state, ', '
		order by at, action), '') from audit_log where entity = 'task' and entity_id = $1`, id.String())
}

// AC-024-01, AC-024-02
func TestAC_024_01_02_SchedulerReleasesTheDueTasks(t *testing.T) {
	rig := newRelayRig(t)
	due := rig.delayed(t, time.Now().Add(time.Second), time.Now().Add(time.Second))
	later := rig.delayed(t, time.Now().Add(time.Hour), time.Now().Add(time.Hour))
	logs, _ := startRole(t, "scheduler", rig.values(nil))

	rig.waitFor(t, due, "queued")
	assert.Equal(t, "release scheduler scheduled>queued", rig.audited(t, due))
	assert.Contains(t, logs.String(), due.String())
	info, err := rig.inspector.GetTaskInfo("go.default", due.String())
	require.NoError(t, err, "the job published before is still the only one")
	assert.NotEqual(t, asynq.TaskStateArchived, info.State)
	assert.Equal(t, 2, rig.count(t, `select count(*) from outbox_events`), "nothing new was published")

	time.Sleep(500 * time.Millisecond)
	assert.Equal(t, "scheduled", rig.status(t, later))
	assert.Empty(t, rig.audited(t, later))
}

// AC-024-03, AC-024-04
func TestAC_024_03_04_WorkerReleasesWithoutTheScheduler(t *testing.T) {
	rig := newRelayRig(t)
	useHandler(t, succeed)
	logs, _ := startRole(t, "worker", rig.values(nil))

	due := rig.delayed(t, time.Now().Add(-time.Second), time.Now().Add(-time.Second))
	rig.waitFor(t, due, "succeeded")
	// Both changes carry the same time, so they come in the order of their names.
	assert.Equal(t, "release worker scheduled>queued, start worker queued>running, complete worker running>succeeded",
		rig.audited(t, due))
	assert.Equal(t, "1:succeeded", rig.executions(t, due))

	// The job reaches the worker before the time of the task: it waits and no retry is spent.
	early := rig.delayed(t, time.Now().Add(time.Hour), time.Now().Add(-time.Second))
	time.Sleep(1500 * time.Millisecond)
	assert.Equal(t, "scheduled", rig.status(t, early))
	assert.Zero(t, rig.count(t, `select count(*) from executions where task_id = $1`, early))
	info, err := rig.inspector.GetTaskInfo("go.default", early.String())
	require.NoError(t, err)
	assert.NotEqual(t, asynq.TaskStateArchived, info.State)
	assert.Zero(t, info.Retried)
	assert.NotContains(t, logs.String(), "panic")
}

// AC-024-05
func TestAC_024_05_EachTaskIsReleasedOnce(t *testing.T) {
	rig := newRelayRig(t)
	repository := taskspg.NewRepository(rig.pool)
	releaser := func() execution.Dispatcher {
		return tasks.NewReleaser(tasks.ReleaserDependencies{
			Due: repository, Tasks: repository, Transactor: repository,
			Audit: audit.New(auditpg.NewRepository(rig.pool), kernel.SystemClock{}, kernel.UUIDv7Generator{}),
			Clock: kernel.SystemClock{}, Logger: slog.New(slog.DiscardHandler),
		})
	}
	var ids []kernel.ID
	for range 40 {
		ids = append(ids, rig.delayed(t, time.Now().Add(-time.Minute), time.Now().Add(-time.Minute)))
	}
	cancelled := rig.delayed(t, time.Now().Add(-time.Minute), time.Now().Add(-time.Minute))
	_, err := rig.pool.Exec(context.Background(), `update tasks set status = 'cancelled' where id = $1`, cancelled)
	require.NoError(t, err)

	var total atomic.Int64
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				released, err := releaser().DispatchBatch(context.Background(), 7)
				assert.NoError(t, err)
				if released == 0 {
					return
				}
				total.Add(int64(released))
			}
		}()
	}
	wg.Wait()

	assert.Equal(t, int64(len(ids)), total.Load())
	for _, id := range ids {
		assert.Equal(t, "queued", rig.status(t, id))
		assert.Equal(t, 1, rig.count(t, `select count(*) from audit_log where entity_id = $1 and action = 'release'`, id.String()))
	}
	assert.Equal(t, "cancelled", rig.status(t, cancelled))
	assert.Empty(t, rig.audited(t, cancelled))
}

// AC-024-06
func TestAC_024_06_ADelayedTaskRunsAtItsTime(t *testing.T) {
	rig := newRelayRig(t)
	values := rig.values(nil)
	api, _ := startAPI(t, values)
	startRole(t, "scheduler", values)
	quickWorker(t, rig, nil)

	processAt := time.Now().Add(4 * time.Second).UTC().Truncate(time.Millisecond)
	status, body := submit(t, api, fmt.Sprintf(`{"type":"chaos.run","payload":{},"process_at":%q}`,
		processAt.Format(time.RFC3339Nano)), "delayed")
	require.Equal(t, 202, status, body)
	id, err := uuid.Parse(decode(t, body).ID)
	require.NoError(t, err)

	rig.waitFor(t, id, "scheduled")
	time.Sleep(1500 * time.Millisecond)
	assert.Equal(t, "scheduled", rig.status(t, id))
	assert.Zero(t, rig.count(t, `select count(*) from executions where task_id = $1`, id), "it does not run before its time")

	rig.waitFor(t, id, "succeeded")
	assert.Equal(t, "t", rig.text(t, `select (e.started_at >= t.process_at)::text from executions e
		join tasks t on t.id = e.task_id where t.id = $1`, id)[:1])
	assert.Contains(t, rig.audited(t, id), "scheduled>queued")
}
