//go:build integration

package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution"
	asynqadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/asynq"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

type testHandler func(context.Context, execution.Input) (execution.Result, error)

func (f testHandler) Handle(ctx context.Context, input execution.Input) (execution.Result, error) {
	return f(ctx, input)
}

// useHandler makes the workers of the test run handle for chaos.run, with short delays. A nil
// handle leaves the worker without handlers.
func useHandler(t *testing.T, handle testHandler) {
	t.Helper()
	before := worker
	t.Cleanup(func() { worker = before })
	handlers := execution.Handlers{}
	if handle != nil {
		handlers["chaos.run"] = handle
	}
	worker = workerSetup{
		handlers: handlers, retryDelay: 100 * time.Millisecond, waitDelay: 100 * time.Millisecond,
		taskCheck: 50 * time.Millisecond, delayedCheck: 100 * time.Millisecond,
	}
}

func succeed(context.Context, execution.Input) (execution.Result, error) {
	return execution.Result{}, nil
}

// queued stores a queued task and publishes its job, as the relay does.
func (r relayRig) queued(t *testing.T, priority string, mutate func(*relaySeed)) kernel.ID {
	t.Helper()
	task := relaySeed{}
	id := r.seed(t, func(s *relaySeed) {
		s.Status, s.Priority = "queued", priority
		if mutate != nil {
			mutate(s)
		}
		task = *s
	})
	r.publish(t, id, "go", priority, task)
	return id
}

func (r relayRig) publish(t *testing.T, id kernel.ID, runtime, priority string, task relaySeed) {
	t.Helper()
	queue, err := execution.NewQueue(runtime, priority)
	require.NoError(t, err)
	require.NoError(t, asynqadapter.NewBroker(r.redis).Enqueue(context.Background(), execution.Job{
		TaskID: id.String(), Type: "chaos.run", Queue: queue, Payload: []byte(`{"sleep_ms":1}`), Trace: task.Trace,
		Timeout: time.Duration(max(task.Timeout, 1)) * time.Second, MaxRetry: task.MaxRetries,
	}))
}

// text returns one value of the database as text.
func (r relayRig) text(t *testing.T, query string, args ...any) string {
	t.Helper()
	var value string
	require.NoError(t, r.pool.QueryRow(context.Background(), query, args...).Scan(&value))
	return value
}

func (r relayRig) executions(t *testing.T, id kernel.ID) string {
	t.Helper()
	return r.text(t, `select coalesce(string_agg(attempt_number || ':' || coalesce(outcome, 'open'), ' '
		order by attempt_number), '') from executions where task_id = $1`, id)
}

func (r relayRig) attemptCount(t *testing.T, id kernel.ID) int {
	t.Helper()
	return r.count(t, `select attempt_count from tasks where id = $1`, id)
}

func (r relayRig) gone(t *testing.T, queue string, id kernel.ID) {
	t.Helper()
	require.Eventually(t, func() bool {
		_, err := r.inspector.GetTaskInfo(queue, id.String())
		return errors.Is(err, asynq.ErrTaskNotFound)
	}, 20*time.Second, 50*time.Millisecond, "the job leaves the broker")
}

func eventually(t *testing.T, check func() bool) {
	t.Helper()
	require.Eventually(t, check, 20*time.Second, 50*time.Millisecond)
}

// AC-019-01, AC-019-02, AC-019-08
func TestAC_019_01_02_RunsAndStoresTheResult(t *testing.T) {
	rig := newRelayRig(t)
	release := make(chan struct{})
	var seen atomic.Value
	useHandler(t, func(_ context.Context, input execution.Input) (execution.Result, error) {
		seen.Store(input)
		<-release
		return execution.Result{JSON: []byte(`{"answer": 42}`), Refs: []string{"reports/a.pdf"}}, nil
	})
	logs, _ := startRole(t, "worker", rig.values(nil))
	id := rig.queued(t, "default", nil)

	rig.waitFor(t, id, "running")
	assert.Equal(t, 1, rig.attemptCount(t, id))
	assert.Equal(t, "1:open", rig.executions(t, id))
	assert.NotEmpty(t, rig.text(t, `select worker_id::text from executions where task_id = $1 and started_at is not null`, id))
	close(release)

	rig.waitFor(t, id, "succeeded")
	input := seen.Load().(execution.Input)
	assert.Equal(t, id, input.TaskID)
	assert.Equal(t, "chaos.run", input.Type)
	assert.JSONEq(t, `{"sleep_ms":1}`, string(input.Payload))
	assert.Equal(t, "1:succeeded", rig.executions(t, id))
	assert.JSONEq(t, `{"answer":42}`, rig.text(t, `select result::text from tasks where id = $1`, id))
	assert.JSONEq(t, `["reports/a.pdf"]`, rig.text(t, `select result_refs::text from tasks where id = $1`, id))
	assert.NotEmpty(t, rig.text(t, `select finished_at::text from tasks where id = $1`, id))
	rig.gone(t, "go.default", id)
	assert.Equal(t, "queued>running worker,running>succeeded worker", rig.text(t,
		`select string_agg(from_state || '>' || to_state || ' ' || actor, ',' order by at) from audit_log where entity_id = $1`, id.String()))
	assert.Contains(t, logs.String(), id.String())
	assert.Contains(t, logs.String(), "0af7651916cd43dd8448eb211c80319c")
	assert.NotContains(t, logs.String(), "sleep_ms")
	assert.NotContains(t, logs.String(), "answer")
}

// AC-019-03, AC-019-04
func TestAC_019_03_04_RetriesAfterErrorsAndPanics(t *testing.T) {
	rig := newRelayRig(t)
	var calls atomic.Int32
	third := make(chan struct{})
	useHandler(t, func(context.Context, execution.Input) (execution.Result, error) {
		switch calls.Add(1) {
		case 1:
			return execution.Result{}, errors.New("boom")
		case 2:
			panic("kaboom")
		}
		<-third
		return execution.Result{}, nil
	})
	startRole(t, "worker", rig.values(nil))
	id := rig.queued(t, "default", nil)

	eventually(t, func() bool { return calls.Load() == 3 })
	assert.Equal(t, "1:retryable_error 2:retryable_error 3:open", rig.executions(t, id))
	assert.Equal(t, "panic: kaboom", rig.text(t, `select last_error from tasks where id = $1`, id))
	assert.Equal(t, 1, rig.count(t, `select count(*) from executions where task_id = $1 and error = 'boom'`, id))
	assert.Equal(t, 2, rig.count(t, `select count(*) from audit_log where entity_id = $1 and from_state = 'retrying' and to_state = 'queued'`, id.String()))
	close(third)
	rig.waitFor(t, id, "succeeded")
}

// AC-019-05
func TestAC_019_05_Dead(t *testing.T) {
	rig := newRelayRig(t)
	var calls atomic.Int32
	useHandler(t, func(context.Context, execution.Input) (execution.Result, error) {
		calls.Add(1)
		return execution.Result{}, errors.New("boom")
	})
	startRole(t, "worker", rig.values(nil))
	id := rig.queued(t, "default", func(s *relaySeed) { s.MaxRetries = 1 })

	rig.waitFor(t, id, "dead")
	rig.gone(t, "go.default", id)
	time.Sleep(time.Second)
	assert.Equal(t, int32(2), calls.Load())
	assert.Equal(t, "1:retryable_error 2:retryable_error", rig.executions(t, id))
}

// AC-019-06
func TestAC_019_06_Timeout(t *testing.T) {
	rig := newRelayRig(t)
	cancelled := make(chan struct{})
	var once sync.Once
	useHandler(t, func(ctx context.Context, _ execution.Input) (execution.Result, error) {
		<-ctx.Done()
		once.Do(func() { close(cancelled) })
		return execution.Result{}, ctx.Err()
	})
	startRole(t, "worker", rig.values(nil))
	id := rig.queued(t, "default", func(s *relaySeed) { s.Timeout, s.MaxRetries = 1, 0 })

	rig.waitFor(t, id, "dead")
	<-cancelled
	assert.Equal(t, "1:timeout", rig.executions(t, id))
	assert.Contains(t, rig.text(t, `select last_error from tasks where id = $1`, id), "timeout")
}

// AC-019-07
func TestAC_019_07_InvalidResult(t *testing.T) {
	for name, result := range map[string]string{
		"not JSON": "{", "too big": `"` + strings.Repeat("x", 70*1024) + `"`, "cannot be stored": `"\u0000"`,
	} {
		t.Run(name, func(t *testing.T) {
			rig := newRelayRig(t)
			useHandler(t, func(context.Context, execution.Input) (execution.Result, error) {
				return execution.Result{JSON: []byte(result)}, nil
			})
			startRole(t, "worker", rig.values(nil))
			id := rig.queued(t, "default", nil)
			rig.waitFor(t, id, "failed")
			assert.Equal(t, "1:permanent_error", rig.executions(t, id))
			rig.gone(t, "go.default", id)
		})
	}
}

// AC-019-09
func TestAC_019_09_LeftRunningByADeadWorker(t *testing.T) {
	rig := newRelayRig(t)
	id := rig.seed(t, func(s *relaySeed) { s.Status = "running" })
	_, err := rig.pool.Exec(context.Background(), `update tasks set attempt_count = 1 where id = $1`, id)
	require.NoError(t, err)
	_, err = rig.pool.Exec(context.Background(), `insert into executions (id, task_id, attempt_number, worker_id, started_at)
		values ($1, $2, 1, $3, now())`, kernel.UUIDv7Generator{}.NewID(), id, kernel.UUIDv7Generator{}.NewID())
	require.NoError(t, err)
	useHandler(t, succeed)
	startRole(t, "worker", rig.values(nil))
	rig.publish(t, id, "go", "default", relaySeed{Timeout: 60, MaxRetries: 5})

	rig.waitFor(t, id, "succeeded")
	assert.Equal(t, "1:lost 2:succeeded", rig.executions(t, id))
	assert.Equal(t, 1, rig.attemptCount(t, id), "no retry is spent")
}

// AC-019-10
func TestAC_019_10_JobsOfFinishedTasks(t *testing.T) {
	rig := newRelayRig(t)
	var calls atomic.Int32
	useHandler(t, func(context.Context, execution.Input) (execution.Result, error) {
		calls.Add(1)
		return execution.Result{}, nil
	})
	startRole(t, "worker", rig.values(nil))
	var ids []kernel.ID
	for _, status := range []string{"succeeded", "failed", "dead", "cancelled"} {
		id := rig.seed(t, func(s *relaySeed) { s.Status = status })
		rig.publish(t, id, "go", "default", relaySeed{})
		ids = append(ids, id)
	}
	ids = append(ids, kernel.UUIDv7Generator{}.NewID()) // there is no such task
	rig.publish(t, ids[len(ids)-1], "go", "default", relaySeed{})

	for _, id := range ids {
		rig.gone(t, "go.default", id)
	}
	assert.Zero(t, calls.Load())
	assert.Zero(t, rig.count(t, `select count(*) from executions`))
	assert.Zero(t, rig.count(t, `select count(*) from audit_log`))
}

// AC-019-11
func TestAC_019_11_WaitsWithoutSpendingRetries(t *testing.T) {
	rig := newRelayRig(t)
	useHandler(t, nil)
	logs, stop := startRole(t, "worker", rig.values(nil))
	id := rig.queued(t, "default", func(s *relaySeed) { s.MaxRetries = 0 })
	later := rig.seed(t, func(s *relaySeed) { s.Status = "scheduled" })
	rig.publish(t, later, "go", "default", relaySeed{})
	time.Sleep(1500 * time.Millisecond)

	assert.Equal(t, "queued", rig.status(t, id))
	assert.Equal(t, "scheduled", rig.status(t, later))
	assert.Zero(t, rig.count(t, `select count(*) from executions`))
	for _, job := range []kernel.ID{id, later} {
		info, err := rig.inspector.GetTaskInfo("go.default", job.String())
		require.NoError(t, err)
		assert.NotEqual(t, asynq.TaskStateArchived, info.State)
		assert.Zero(t, info.Retried)
	}
	assert.Contains(t, logs.String(), "no handler")
	require.Equal(t, 0, stop())

	useHandler(t, succeed)
	startRole(t, "worker", rig.values(nil))
	rig.waitFor(t, id, "succeeded")
}

// AC-019-12
func TestAC_019_12_ConcurrencyAndQueues(t *testing.T) {
	rig := newRelayRig(t)
	var mu sync.Mutex
	var now, most int
	useHandler(t, func(context.Context, execution.Input) (execution.Result, error) {
		mu.Lock()
		now++
		most = max(most, now)
		mu.Unlock()
		time.Sleep(150 * time.Millisecond)
		mu.Lock()
		now--
		mu.Unlock()
		return execution.Result{}, nil
	})
	var ids []kernel.ID
	for range 3 {
		for _, priority := range []string{"critical", "high", "default", "low"} {
			ids = append(ids, rig.queued(t, priority, nil))
		}
	}
	startRole(t, "worker", rig.values(map[string]string{"AION_WORKER_CONCURRENCY": "2"}))
	for _, id := range ids {
		rig.waitFor(t, id, "succeeded")
	}
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, 2, most)
}

// AC-019-13
func TestAC_019_13_StopFinishesWhatItCan(t *testing.T) {
	rig := newRelayRig(t)
	var started atomic.Int32
	quick := rig.seed(t, func(s *relaySeed) { s.Status = "queued" })
	useHandler(t, func(ctx context.Context, input execution.Input) (execution.Result, error) {
		started.Add(1)
		if input.TaskID == quick {
			time.Sleep(500 * time.Millisecond)
			return execution.Result{}, nil
		}
		<-ctx.Done()
		return execution.Result{}, ctx.Err()
	})
	_, stop := startRole(t, "worker", rig.values(nil))
	slow := rig.queued(t, "default", func(s *relaySeed) { s.MaxRetries = 0 })
	rig.publish(t, quick, "go", "default", relaySeed{Timeout: 60})
	eventually(t, func() bool { return started.Load() == 2 })

	began := time.Now()
	require.Equal(t, 0, stop())
	assert.Less(t, time.Since(began), 10*time.Second)
	assert.Equal(t, "succeeded", rig.status(t, quick))
	assert.Equal(t, "queued", rig.status(t, slow))
	assert.Equal(t, "1:requeued", rig.executions(t, slow))
	assert.Zero(t, rig.attemptCount(t, slow))

	useHandler(t, succeed)
	startRole(t, "worker", rig.values(nil))
	rig.waitFor(t, slow, "succeeded")
}

// AC-019-14
func TestAC_019_14_DatabaseFailureLeavesNothingHalfSaved(t *testing.T) {
	for _, status := range []string{"running", "succeeded"} {
		t.Run(status, func(t *testing.T) {
			rig := newRelayRig(t)
			_, err := rig.pool.Exec(context.Background(),
				`alter table tasks add constraint refuse check (status <> '`+status+`') not valid`)
			require.NoError(t, err)
			var calls atomic.Int32
			useHandler(t, func(context.Context, execution.Input) (execution.Result, error) {
				calls.Add(1)
				return execution.Result{}, nil
			})
			logs, _ := startRole(t, "worker", rig.values(nil))
			id := rig.queued(t, "default", nil)
			eventually(t, func() bool { return strings.Contains(logs.String(), `"level":"ERROR"`) })
			if status == "running" {
				assert.Zero(t, calls.Load())
				assert.Equal(t, "queued", rig.status(t, id))
				assert.Empty(t, rig.executions(t, id))
			} else {
				assert.Equal(t, "running", rig.status(t, id))
			}

			_, err = rig.pool.Exec(context.Background(), `alter table tasks drop constraint refuse`)
			require.NoError(t, err)
			rig.waitFor(t, id, "succeeded")
			assert.Equal(t, 1, rig.attemptCount(t, id))
		})
	}
}

// AC-019-15
func TestAC_019_15_OnlyTheWorkerRunsGoQueues(t *testing.T) {
	rig := newRelayRig(t)
	var calls atomic.Int32
	useHandler(t, func(context.Context, execution.Input) (execution.Result, error) {
		calls.Add(1)
		return execution.Result{}, nil
	})
	var stops []func() int
	for _, role := range []string{"api", "scheduler", "gateway"} {
		_, stop := startRole(t, role, rig.values(nil))
		stops = append(stops, stop)
	}
	id := rig.queued(t, "default", nil)
	python := rig.seed(t, func(s *relaySeed) { s.Status, s.NoEvent = "queued", true })
	rig.publish(t, python, "python", "default", relaySeed{})
	time.Sleep(1500 * time.Millisecond)
	assert.Equal(t, "queued", rig.status(t, id))
	assert.Zero(t, calls.Load())

	startRole(t, "worker", rig.values(nil))
	rig.waitFor(t, id, "succeeded")
	time.Sleep(time.Second)
	assert.Equal(t, "queued", rig.status(t, python))
	info, err := rig.inspector.GetTaskInfo("py.default", python.String())
	require.NoError(t, err)
	// The gateway holds it for a Python worker that is not there (spec 036): no attempt, no retry spent.
	assert.Contains(t, []asynq.TaskState{asynq.TaskStatePending, asynq.TaskStateRetry, asynq.TaskStateScheduled, asynq.TaskStateActive}, info.State)
	assert.Empty(t, rig.executions(t, python))
	assert.Zero(t, rig.attemptCount(t, python))
	for _, stop := range slices.Backward(stops) {
		assert.Equal(t, 0, stop())
	}
}
