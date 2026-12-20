package app_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/execution"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel/kerneltest"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

// world is an in-memory task store, execution table, audit log and transactor.
type world struct {
	measures   []string
	tasks      map[kernel.ID]domain.Snapshot
	executions []execution.Execution
	entries    []audit.Entry
	failAudit  error
	rejectOnce error // returned once by UpdateExecution
}

func (w *world) GetForUpdate(_ context.Context, id kernel.ID) (domain.Snapshot, bool, error) {
	task, ok := w.tasks[id]
	return task, ok, nil
}

func (w *world) UpdateExecution(_ context.Context, task domain.Snapshot) error {
	if err := w.rejectOnce; err != nil {
		w.rejectOnce = nil
		return err
	}
	w.tasks[task.ID] = task
	return nil
}

func (w *world) Open(_ context.Context, e execution.Execution) error {
	w.executions = append(w.executions, e)
	return nil
}

func (w *world) Close(_ context.Context, id kernel.ID, outcome, message string, at time.Time) error {
	for i := range w.executions {
		if w.executions[i].ID == id {
			w.executions[i].Outcome, w.executions[i].Error, w.executions[i].FinishedAt = outcome, message, &at
		}
	}
	return nil
}

func (w *world) FindOpen(_ context.Context, taskID kernel.ID) (execution.Execution, bool, error) {
	for _, e := range w.executions {
		if e.TaskID == taskID && e.FinishedAt == nil {
			return e, true, nil
		}
	}
	return execution.Execution{}, false, nil
}

func (w *world) Count(_ context.Context, taskID kernel.ID) (int, error) {
	n := 0
	for _, e := range w.executions {
		if e.TaskID == taskID {
			n++
		}
	}
	return n, nil
}

func (w *world) Record(_ context.Context, entry audit.Entry) error {
	if w.failAudit != nil {
		return w.failAudit
	}
	w.entries = append(w.entries, entry)
	return nil
}

func (w *world) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	tasks, executions, entries := maps.Clone(w.tasks), slices.Clone(w.executions), slices.Clone(w.entries)
	if err := fn(ctx); err != nil {
		w.tasks, w.executions, w.entries = tasks, executions, entries
		return err
	}
	return nil
}

func (w *world) changes() []string {
	var changes []string
	for _, e := range w.entries {
		changes = append(changes, e.Actor+" "+e.FromState+">"+e.ToState)
	}
	return changes
}

type work struct {
	*world
	attempts *app.Attempts
	worker   kernel.ID
}

func newWork() work {
	w := &world{tasks: map[kernel.ID]domain.Snapshot{}}
	return work{world: w, worker: kernel.UUIDv7Generator{}.NewID(), attempts: app.NewAttempts(app.AttemptsConfig{
		Metrics: w,
		Tasks:   w, Executions: w, Transactor: w, Audit: w, Clock: kerneltest.NewClock(now),
		IDs: kernel.UUIDv7Generator{}, Logger: slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)),
	})}
}

func (w work) add(status domain.Status, mutate func(*domain.Snapshot)) kernel.ID {
	task := domain.Snapshot{
		ID: kernel.UUIDv7Generator{}.NewID(), Type: "chaos.run", Status: status, Payload: []byte(`{}`),
		Timeout: time.Minute, MaxRetries: 2,
	}
	if mutate != nil {
		mutate(&task)
	}
	w.tasks[task.ID] = task
	return task.ID
}

func (w work) begin(t *testing.T, id kernel.ID) execution.Start {
	t.Helper()
	start, err := w.attempts.Begin(context.Background(), execution.BeginRequest{TaskID: id, WorkerID: w.worker, Runnable: true})
	require.NoError(t, err)
	return start
}

func (w work) finish(t *testing.T, start execution.Start, ending execution.Ending) execution.Next {
	t.Helper()
	next, err := w.attempts.Finish(context.Background(), start, ending)
	require.NoError(t, err)
	return next
}

// AC-019-01, AC-019-08
func TestAttemptsBeginQueued(t *testing.T) {
	w := newWork()
	id := w.add(domain.StatusQueued, nil)
	start := w.begin(t, id)
	assert.Equal(t, execution.ActionRun, start.Action)
	assert.Equal(t, execution.Input{TaskID: id, Type: "chaos.run", Payload: []byte(`{}`), Attempt: 1}, start.Input)
	assert.Equal(t, time.Minute, start.Timeout)
	assert.Equal(t, domain.StatusRunning, w.tasks[id].Status)
	assert.Equal(t, 1, w.tasks[id].AttemptCount)
	require.Len(t, w.executions, 1)
	assert.Equal(t, execution.Execution{ID: start.ExecutionID, TaskID: id, AttemptNumber: 1, WorkerID: w.worker, StartedAt: now}, w.executions[0])
	assert.Equal(t, []string{"worker queued>running"}, w.changes())
}

// AC-019-02, AC-019-08
func TestAttemptsSucceed(t *testing.T) {
	w := newWork()
	id := w.add(domain.StatusQueued, nil)
	start := w.begin(t, id)
	next := w.finish(t, start, execution.Ending{Kind: execution.EndSucceeded,
		Result: execution.Result{JSON: []byte(`{"a":1}`), Refs: []string{"r"}}})
	assert.Equal(t, execution.NextDone, next)
	task := w.tasks[id]
	assert.Equal(t, domain.StatusSucceeded, task.Status)
	assert.Equal(t, `{"a":1}`, string(task.Result))
	assert.Equal(t, []string{"r"}, task.ResultRefs)
	assert.NotNil(t, task.FinishedAt)
	assert.Equal(t, "succeeded", w.executions[0].Outcome)
	assert.Equal(t, []string{"worker queued>running", "worker running>succeeded"}, w.changes())
}

// AC-019-03, AC-019-04, AC-019-05
func TestAttemptsRetryUntilDead(t *testing.T) {
	w := newWork()
	id := w.add(domain.StatusQueued, nil)
	failure := execution.Ending{Kind: execution.EndFailed, Error: "boom"}
	for attempt := 1; attempt <= 2; attempt++ {
		start := w.begin(t, id)
		assert.Equal(t, attempt, start.Input.Attempt)
		assert.Equal(t, execution.NextRetry, w.finish(t, start, failure))
		assert.Equal(t, domain.StatusRetrying, w.tasks[id].Status)
		assert.Equal(t, "boom", w.tasks[id].LastError)
	}
	start := w.begin(t, id)
	assert.Equal(t, execution.NextDone, w.finish(t, start, failure))
	assert.Equal(t, domain.StatusDead, w.tasks[id].Status)
	require.Len(t, w.executions, 3)
	for i, e := range w.executions {
		assert.Equal(t, i+1, e.AttemptNumber)
		assert.Equal(t, "retryable_error", e.Outcome)
		assert.Equal(t, "boom", e.Error)
	}
	assert.Contains(t, w.changes(), "worker retrying>queued")
}

// AC-019-07
func TestAttemptsInvalidResult(t *testing.T) {
	for name, result := range map[string]string{"not JSON": "{", "too big": `"` + strings.Repeat("x", 70*1024) + `"`, "rejected": `{}`} {
		w := newWork()
		id := w.add(domain.StatusQueued, nil)
		start := w.begin(t, id)
		if name == "rejected" { // PostgreSQL cannot store it, for example a NUL character
			w.rejectOnce = kernel.InvalidInput("cannot be stored")
		}
		next := w.finish(t, start, execution.Ending{Kind: execution.EndSucceeded, Result: execution.Result{JSON: []byte(result)}})
		assert.Equal(t, execution.NextDone, next, name)
		assert.Equal(t, domain.StatusFailed, w.tasks[id].Status, name)
		assert.Nil(t, w.tasks[id].Result, name)
		assert.Equal(t, "permanent_error", w.executions[0].Outcome, name)
		assert.NotEmpty(t, w.tasks[id].LastError, name)
	}
}

// AC-019-09
func TestAttemptsTaskLeftRunning(t *testing.T) {
	w := newWork()
	id := w.add(domain.StatusQueued, nil)
	first := w.begin(t, id)
	second := w.begin(t, id) // the worker of the first attempt died
	assert.Equal(t, execution.ActionRun, second.Action)
	assert.Equal(t, 2, second.Input.Attempt)
	assert.Equal(t, 1, w.tasks[id].AttemptCount, "no retry is spent")
	assert.Equal(t, "lost", w.executions[0].Outcome)
	assert.Equal(t, []string{"worker queued>running", "worker running>queued", "worker queued>running"}, w.changes())

	// The worker taken for dead cannot overwrite the new attempt.
	assert.Equal(t, execution.NextDone, w.finish(t, first, execution.Ending{Kind: execution.EndSucceeded}))
	assert.Equal(t, domain.StatusRunning, w.tasks[id].Status)
	assert.Equal(t, "lost", w.executions[0].Outcome)
	assert.Empty(t, w.executions[1].Outcome)
}

// AC-019-10, AC-019-11
func TestAttemptsThatDoNotRun(t *testing.T) {
	for status, want := range map[domain.Status]execution.Action{
		domain.StatusSucceeded: execution.ActionDrop, domain.StatusFailed: execution.ActionDrop,
		domain.StatusDead: execution.ActionDrop, domain.StatusCancelled: execution.ActionDrop,
		domain.StatusPending: execution.ActionWait,
	} {
		w := newWork()
		id := w.add(status, nil)
		assert.Equal(t, want, w.begin(t, id).Action, status)
		assert.Equal(t, status, w.tasks[id].Status)
		assert.Empty(t, w.executions)
		assert.Empty(t, w.entries)
	}
	w := newWork()
	assert.Equal(t, execution.ActionDrop, w.begin(t, kernel.UUIDv7Generator{}.NewID()).Action)

	id := w.add(domain.StatusQueued, nil)
	start, err := w.attempts.Begin(context.Background(), execution.BeginRequest{TaskID: id, WorkerID: w.worker})
	require.NoError(t, err)
	assert.Equal(t, execution.ActionWait, start.Action, "no handler")
	assert.Equal(t, domain.StatusQueued, w.tasks[id].Status)
	assert.Empty(t, w.executions)
}

// AC-019-13
func TestAttemptsInterrupted(t *testing.T) {
	w := newWork()
	id := w.add(domain.StatusQueued, nil)
	start := w.begin(t, id)
	assert.Equal(t, execution.NextRetry, w.finish(t, start, execution.Ending{Kind: execution.EndInterrupted}))
	assert.Equal(t, domain.StatusQueued, w.tasks[id].Status)
	assert.Equal(t, 0, w.tasks[id].AttemptCount)
	assert.Equal(t, "requeued", w.executions[0].Outcome)
}

// AC-036-11
func TestAC_036_11_ALostAttemptRequeuesWithoutSpendingARetry(t *testing.T) {
	w := newWork()
	id := w.add(domain.StatusQueued, nil)
	start := w.begin(t, id)

	assert.Equal(t, execution.NextRetry, w.finish(t, start, execution.Ending{Kind: execution.EndLost}))

	assert.Equal(t, domain.StatusQueued, w.tasks[id].Status)
	assert.Equal(t, 0, w.tasks[id].AttemptCount)
	assert.Equal(t, "lost", w.executions[0].Outcome)
	assert.Equal(t, "requeue", w.entries[1].Action)
}

// AC-019-14
func TestAttemptsSaveNothingHalfWay(t *testing.T) {
	w := newWork()
	id := w.add(domain.StatusQueued, nil)
	w.failAudit = errors.New("down")
	_, err := w.attempts.Begin(context.Background(), execution.BeginRequest{TaskID: id, WorkerID: w.worker, Runnable: true})
	require.Error(t, err)
	assert.Equal(t, domain.StatusQueued, w.tasks[id].Status)
	assert.Empty(t, w.executions)

	w.failAudit = nil
	start := w.begin(t, id)
	w.failAudit = errors.New("down")
	_, err = w.attempts.Finish(context.Background(), start, execution.Ending{Kind: execution.EndSucceeded})
	require.Error(t, err)
	assert.Equal(t, domain.StatusRunning, w.tasks[id].Status)
	assert.Empty(t, w.executions[0].Outcome)
}

// AC-021-05, AC-021-06
func TestAttemptsPermanentError(t *testing.T) {
	w := newWork()
	id := w.add(domain.StatusQueued, nil)
	start := w.begin(t, id)
	next := w.finish(t, start, execution.Ending{Kind: execution.EndRejected, Error: "no use"})
	assert.Equal(t, execution.NextDone, next)
	assert.Equal(t, domain.StatusFailed, w.tasks[id].Status, "whatever retries are left")
	assert.Equal(t, "no use", w.tasks[id].LastError)
	assert.Equal(t, "permanent_error", w.executions[0].Outcome)
	assert.Equal(t, "no use", w.executions[0].Error)
	assert.Equal(t, []string{"worker queued>running", "worker running>failed"}, w.changes())
}

// AC-024-03
func TestAttemptsReleaseADueScheduledTask(t *testing.T) {
	w := newWork()
	due := now.Add(-time.Second)
	id := w.add(domain.StatusScheduled, func(s *domain.Snapshot) { s.ProcessAt = &due })
	start := w.begin(t, id)
	assert.Equal(t, execution.ActionRun, start.Action)
	assert.Equal(t, domain.StatusRunning, w.tasks[id].Status)
	assert.Equal(t, []string{"worker scheduled>queued", "worker queued>running"}, w.changes())
	assert.Equal(t, "release", w.entries[0].Action)
	require.Len(t, w.executions, 1)

	// A task whose time is exactly now is due too.
	atNow := now
	id = w.add(domain.StatusScheduled, func(s *domain.Snapshot) { s.ProcessAt = &atNow })
	assert.Equal(t, execution.ActionRun, w.begin(t, id).Action)
}

// AC-024-04
func TestAttemptsWaitForAScheduledTaskThatIsNotDue(t *testing.T) {
	w := newWork()
	later := now.Add(time.Minute)
	id := w.add(domain.StatusScheduled, func(s *domain.Snapshot) { s.ProcessAt = &later })
	assert.Equal(t, execution.ActionWait, w.begin(t, id).Action)
	assert.Equal(t, domain.StatusScheduled, w.tasks[id].Status)
	assert.Empty(t, w.executions)
	assert.Empty(t, w.entries)

	// A due task that the worker has no handler for is not released either.
	due := now.Add(-time.Minute)
	id = w.add(domain.StatusScheduled, func(s *domain.Snapshot) { s.ProcessAt = &due })
	start, err := w.attempts.Begin(context.Background(), execution.BeginRequest{TaskID: id, WorkerID: w.worker})
	require.NoError(t, err)
	assert.Equal(t, execution.ActionWait, start.Action)
	assert.Equal(t, domain.StatusScheduled, w.tasks[id].Status)
	assert.Empty(t, w.entries)
}

// AC-026-01, AC-026-02
func TestAC_026_01_02_AttemptsTimeouts(t *testing.T) {
	w := newWork()
	id := w.add(domain.StatusQueued, func(s *domain.Snapshot) { s.MaxRetries = 1 })
	timeout := execution.Ending{Kind: execution.EndTimedOut, Error: "the attempt exceeded its timeout of 1m0s"}

	assert.Equal(t, execution.NextRetry, w.finish(t, w.begin(t, id), timeout))
	assert.Equal(t, domain.StatusRetrying, w.tasks[id].Status)
	assert.Equal(t, timeout.Error, w.tasks[id].LastError)

	assert.Equal(t, execution.NextDone, w.finish(t, w.begin(t, id), timeout))
	assert.Equal(t, domain.StatusDead, w.tasks[id].Status)
	assert.Equal(t, 2, w.tasks[id].AttemptCount, "a timeout spends a retry")

	require.Len(t, w.executions, 2)
	for _, e := range w.executions {
		assert.Equal(t, "timeout", e.Outcome)
		assert.Equal(t, timeout.Error, e.Error)
	}
}

// request stores the cancellation request of a running task, as the API does.
func (w work) request(id kernel.ID) {
	task := w.tasks[id]
	at := now
	task.CancelRequestedAt = &at
	w.tasks[id] = task
}

// AC-028-06, AC-028-08
func TestAC_028_06_08_AttemptsOfACancelledTask(t *testing.T) {
	for name, ending := range map[string]execution.Ending{
		"error":     {Kind: execution.EndFailed, Error: "context canceled"},
		"timeout":   {Kind: execution.EndTimedOut, Error: "the attempt exceeded its timeout of 1m0s"},
		"permanent": {Kind: execution.EndRejected, Error: "invalid"},
		"stop":      {Kind: execution.EndInterrupted},
		"invalid":   {Kind: execution.EndSucceeded, Result: execution.Result{JSON: []byte(`{`)}},
	} {
		w := newWork()
		id := w.add(domain.StatusQueued, nil)
		start := w.begin(t, id)
		w.request(id)

		assert.Equal(t, execution.NextDone, w.finish(t, start, ending), name+": the job leaves the broker")
		task := w.tasks[id]
		assert.Equal(t, domain.StatusCancelled, task.Status, name)
		assert.NotNil(t, task.FinishedAt, name)
		assert.Equal(t, 1, task.AttemptCount, name+": no retry is spent")
		require.Len(t, w.executions, 1, name)
		assert.Equal(t, "cancelled", w.executions[0].Outcome, name)
		assert.Equal(t, []string{"worker queued>running", "worker running>cancelled"}, w.changes(), name)
		assert.Equal(t, "cancel", w.entries[1].Action, name)
	}
}

// AC-028-07
func TestAC_028_07_AResultWinsOverACancellation(t *testing.T) {
	w := newWork()
	id := w.add(domain.StatusQueued, nil)
	start := w.begin(t, id)
	w.request(id)

	next := w.finish(t, start, execution.Ending{Kind: execution.EndSucceeded, Result: execution.Result{JSON: []byte(`{"a":1}`)}})
	assert.Equal(t, execution.NextDone, next)
	assert.Equal(t, domain.StatusSucceeded, w.tasks[id].Status)
	assert.Equal(t, "succeeded", w.executions[0].Outcome)
	assert.Equal(t, `{"a":1}`, string(w.tasks[id].Result))
}

// AC-028-09
func TestAC_028_09_ACancelledTaskIsNotRunAgain(t *testing.T) {
	// The job was delivered again before the task ran: it was requeued.
	w := newWork()
	id := w.add(domain.StatusQueued, func(s *domain.Snapshot) { at := now; s.CancelRequestedAt = &at })
	assert.Equal(t, execution.ActionDrop, w.begin(t, id).Action)
	assert.Equal(t, domain.StatusCancelled, w.tasks[id].Status)
	assert.Zero(t, w.tasks[id].AttemptCount)
	assert.Empty(t, w.executions, "nothing ran")
	assert.Equal(t, []string{"worker queued>cancelled"}, w.changes())

	// The worker of the attempt died.
	w = newWork()
	id = w.add(domain.StatusQueued, nil)
	w.begin(t, id)
	w.request(id)
	assert.Equal(t, execution.ActionDrop, w.begin(t, id).Action)
	task := w.tasks[id]
	assert.Equal(t, domain.StatusCancelled, task.Status)
	assert.Equal(t, 1, task.AttemptCount)
	require.Len(t, w.executions, 1)
	assert.Equal(t, "lost", w.executions[0].Outcome)
	assert.Equal(t, []string{"worker queued>running", "worker running>cancelled"}, w.changes())
}

// AC-028-03
func TestAC_028_03_ACancelledTaskDoesNotRun(t *testing.T) {
	w := newWork()
	id := w.add(domain.StatusCancelled, nil)
	assert.Equal(t, execution.ActionDrop, w.begin(t, id).Action)
	assert.Empty(t, w.executions)
	assert.Empty(t, w.entries)
}

// Submitted and Ended make the world the measures of the use cases too.
func (w *world) Submitted(taskType, priority string) {
	w.measures = append(w.measures, "submitted "+taskType+" "+priority)
}

func (w *world) Ended(taskType, outcome string, took time.Duration) {
	w.measures = append(w.measures, fmt.Sprintf("ended %s %s %t", taskType, outcome, took >= 0))
}

func TestAC_051_03_AnEndedAttemptIsCountedOnce(t *testing.T) {
	w := newWork()
	id := w.add(domain.StatusQueued, nil)
	start := w.begin(t, id)
	assert.Empty(t, w.measures)
	w.finish(t, start, execution.Ending{Kind: execution.EndSucceeded})
	w.finish(t, start, execution.Ending{Kind: execution.EndSucceeded})
	assert.Equal(t, []string{"ended " + start.Input.Type + " " + execution.OutcomeSucceeded + " true"}, w.measures)
}

func TestAC_051_03_ALostAttemptIsCounted(t *testing.T) {
	w := newWork()
	id := w.add(domain.StatusQueued, nil)
	first := w.begin(t, id)
	w.begin(t, id) // the job comes again while the task says it runs
	assert.Equal(t, []string{"ended " + first.Input.Type + " " + execution.OutcomeLost + " true"}, w.measures)
}
