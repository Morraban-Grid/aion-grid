package app_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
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
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// outbox is an in-memory outbox, task store, audit log and transactor for the dispatcher.
type outbox struct {
	tasks     map[kernel.ID]domain.Snapshot
	events    []domain.OutboxEvent
	published map[kernel.ID]time.Time
	entries   []audit.Entry
	claimed   []int // the limit of each claim

	updateErr error
}

func newOutbox() *outbox {
	return &outbox{tasks: map[kernel.ID]domain.Snapshot{}, published: map[kernel.ID]time.Time{}}
}

// add stores a task with an enqueue event.
func (o *outbox) add(t *testing.T, mutate func(*domain.Snapshot)) domain.Snapshot {
	t.Helper()
	task, err := domain.NewTask(domain.NewTaskParams{
		Type: "chaos.run", ClientID: "client-a", Priority: domain.PriorityDefault,
		Payload: []byte(`{"sleep_ms":7}`), Timeout: 5 * time.Minute, MaxRetries: 5, TraceID: "00-trace-01",
	}, kernel.UUIDv7Generator{}, kerneltest.NewClock(now))
	require.NoError(t, err)
	snapshot := task.Snapshot()
	if mutate != nil {
		mutate(&snapshot)
	}
	o.tasks[snapshot.ID] = snapshot
	o.events = append(o.events, domain.OutboxEvent{
		ID: kernel.UUIDv7Generator{}.NewID(), TaskID: snapshot.ID, Kind: domain.OutboxEnqueue, CreatedAt: snapshot.CreatedAt,
	})
	return snapshot
}

func (o *outbox) ClaimEvents(_ context.Context, limit int) ([]ports.ClaimedEvent, error) {
	o.claimed = append(o.claimed, limit)
	var claimed []ports.ClaimedEvent
	for _, event := range o.events {
		if _, done := o.published[event.ID]; done || len(claimed) == limit {
			continue
		}
		claimed = append(claimed, ports.ClaimedEvent{Event: event, Task: o.tasks[event.TaskID]})
	}
	return claimed, nil
}

func (o *outbox) MarkPublished(_ context.Context, id kernel.ID, at time.Time) error {
	o.published[id] = at
	return nil
}

func (o *outbox) UpdateStatus(_ context.Context, task domain.Snapshot) error {
	if o.updateErr != nil {
		return o.updateErr
	}
	o.tasks[task.ID] = task
	return nil
}

func (o *outbox) Record(_ context.Context, entry audit.Entry) error {
	o.entries = append(o.entries, entry)
	return nil
}

func (*outbox) Insert(context.Context, domain.Snapshot) error { panic("not used") }
func (*outbox) FindKey(context.Context, string, string, time.Time) (ports.ExistingKey, bool, error) {
	panic("not used")
}
func (*outbox) ClaimKey(context.Context, ports.KeyRecord, time.Time) (bool, error) { panic("not used") }

// WithinTransaction undoes what fn saved when it fails.
func (o *outbox) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	tasks := make(map[kernel.ID]domain.Snapshot, len(o.tasks))
	for id, task := range o.tasks {
		tasks[id] = task
	}
	published := make(map[kernel.ID]time.Time, len(o.published))
	for id, at := range o.published {
		published[id] = at
	}
	entries := slices.Clone(o.entries)
	if err := fn(ctx); err != nil {
		o.tasks, o.published, o.entries = tasks, published, entries
		return err
	}
	return nil
}

// broker is a Broker that remembers the jobs and can fail.
type broker struct {
	jobs []execution.Job
	// fail returns the error for a job, or nil.
	fail func(execution.Job) error

	removed, cancelled   []string
	removeErr, cancelErr error
}

func (b *broker) Enqueue(_ context.Context, job execution.Job) error {
	if b.fail != nil {
		if err := b.fail(job); err != nil {
			return err
		}
	}
	b.jobs = append(b.jobs, job)
	return nil
}

func (b *broker) Remove(_ context.Context, queue execution.Queue, id string) error {
	b.removed = append(b.removed, queue.String()+" "+id)
	return b.removeErr
}

func (b *broker) Cancel(_ context.Context, id string) error {
	b.cancelled = append(b.cancelled, id)
	return b.cancelErr
}

type dispatch struct {
	outbox     *outbox
	broker     *broker
	clock      *kerneltest.Clock
	dispatcher *app.Dispatcher
	logs       *bytes.Buffer
}

func newDispatch(t *testing.T) dispatch {
	t.Helper()
	o, b := newOutbox(), &broker{}
	clock := kerneltest.NewClock(now)
	logs := &bytes.Buffer{}
	return dispatch{outbox: o, broker: b, clock: clock, logs: logs, dispatcher: app.NewDispatcher(app.DispatcherConfig{
		Claims: o, Tasks: o, Broker: b, Transactor: o, Audit: o, Registry: registry(t), Clock: clock,
		Logger: slog.New(slog.NewJSONHandler(logs, nil)),
	})}
}

func (d dispatch) round(t *testing.T) int {
	t.Helper()
	taken, err := d.dispatcher.DispatchBatch(context.Background(), 100)
	require.NoError(t, err)
	return taken
}

// AC-018-01
func TestDispatchPublishesTheJob(t *testing.T) {
	d := newDispatch(t)
	task := d.outbox.add(t, nil)
	d.clock.Advance(time.Second)

	assert.Equal(t, 1, d.round(t))

	require.Len(t, d.broker.jobs, 1)
	job := d.broker.jobs[0]
	assert.Equal(t, task.ID.String(), job.TaskID)
	assert.Equal(t, "chaos.run", job.Type)
	assert.Equal(t, "go.default", job.Queue.String())
	assert.JSONEq(t, `{"sleep_ms":7}`, string(job.Payload))
	assert.Equal(t, "00-trace-01", job.Trace)
	assert.Equal(t, 5*time.Minute, job.Timeout)
	assert.Equal(t, 5, job.MaxRetry)
	assert.True(t, job.ProcessAt.IsZero())

	saved := d.outbox.tasks[task.ID]
	assert.Equal(t, domain.StatusQueued, saved.Status)
	assert.Equal(t, now.Add(time.Second), saved.UpdatedAt)
	assert.Equal(t, now.Add(time.Second), d.outbox.published[d.outbox.events[0].ID])
	assert.Equal(t, []audit.Entry{{
		Entity: "task", EntityID: task.ID.String(), Action: "publish", FromState: "pending", ToState: "queued",
		Actor: "scheduler", At: now.Add(time.Second),
	}}, d.outbox.entries)

	assert.Contains(t, d.logs.String(), task.ID.String())
	assert.Contains(t, d.logs.String(), "go.default")
	assert.NotContains(t, d.logs.String(), "sleep_ms")
}

// AC-018-02
func TestDispatchQueues(t *testing.T) {
	d := newDispatch(t)
	for _, priority := range []domain.Priority{domain.PriorityCritical, domain.PriorityHigh, domain.PriorityDefault, domain.PriorityLow} {
		d.outbox.add(t, func(s *domain.Snapshot) { s.Priority = priority })
	}
	assert.Equal(t, 4, d.round(t))
	var queues []string
	for _, job := range d.broker.jobs {
		queues = append(queues, job.Queue.String())
	}
	assert.Equal(t, []string{"go.critical", "go.high", "go.default", "go.low"}, queues)
}

// AC-018-03
func TestDispatchScheduledTask(t *testing.T) {
	d := newDispatch(t)
	later := now.Add(time.Hour)
	task := d.outbox.add(t, func(s *domain.Snapshot) { s.ProcessAt = &later })
	d.round(t)

	require.Len(t, d.broker.jobs, 1)
	assert.Equal(t, later, d.broker.jobs[0].ProcessAt)
	assert.Equal(t, domain.StatusScheduled, d.outbox.tasks[task.ID].Status)
	assert.Equal(t, "scheduled", d.outbox.entries[0].ToState)
	assert.NotZero(t, d.outbox.published[d.outbox.events[0].ID])
}

// AC-018-04
func TestDispatchCountsAJobThatIsAlreadyThereAsPublished(t *testing.T) {
	d := newDispatch(t)
	task := d.outbox.add(t, nil)
	d.broker.fail = func(execution.Job) error { return execution.ErrAlreadyEnqueued }
	d.round(t)

	assert.Empty(t, d.broker.jobs)
	assert.Equal(t, domain.StatusQueued, d.outbox.tasks[task.ID].Status)
	assert.NotZero(t, d.outbox.published[d.outbox.events[0].ID])
	assert.Len(t, d.outbox.entries, 1)
}

// AC-018-06
func TestDispatchStopsWhenTheBrokerIsDown(t *testing.T) {
	d := newDispatch(t)
	first := d.outbox.add(t, nil)
	second := d.outbox.add(t, nil)
	third := d.outbox.add(t, nil)
	d.broker.fail = func(job execution.Job) error {
		if job.TaskID == second.ID.String() {
			return kernel.WrapError(kernel.KindUnavailable, "the broker is not available", errors.New("connection refused"))
		}
		return nil
	}

	taken, err := d.dispatcher.DispatchBatch(context.Background(), 100)

	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err))
	assert.Equal(t, 3, taken)
	assert.Equal(t, domain.StatusQueued, d.outbox.tasks[first.ID].Status, "what was published before is saved")
	assert.NotZero(t, d.outbox.published[d.outbox.events[0].ID])
	assert.Equal(t, domain.StatusPending, d.outbox.tasks[second.ID].Status)
	assert.Equal(t, domain.StatusPending, d.outbox.tasks[third.ID].Status)
	assert.Len(t, d.outbox.published, 1)
	assert.Len(t, d.broker.jobs, 1, "the third was not tried")
}

// AC-018-07
func TestDispatchSkipsATaskThatIsNoLongerPending(t *testing.T) {
	d := newDispatch(t)
	task := d.outbox.add(t, func(s *domain.Snapshot) { s.Status = domain.StatusCancelled })
	d.round(t)

	assert.Empty(t, d.broker.jobs)
	assert.Equal(t, domain.StatusCancelled, d.outbox.tasks[task.ID].Status)
	assert.NotZero(t, d.outbox.published[d.outbox.events[0].ID])
	assert.Empty(t, d.outbox.entries)
}

// AC-018-08
func TestDispatchAsksForAtMostTheLimit(t *testing.T) {
	d := newDispatch(t)
	for range 5 {
		d.outbox.add(t, nil)
	}
	taken, err := d.dispatcher.DispatchBatch(context.Background(), 3)
	require.NoError(t, err)
	assert.Equal(t, 3, taken)
	assert.Equal(t, []int{3}, d.outbox.claimed)
	assert.Len(t, d.broker.jobs, 3)

	taken, err = d.dispatcher.DispatchBatch(context.Background(), 3)
	require.NoError(t, err)
	assert.Equal(t, 2, taken, "the rest")
}

// AC-018-10
func TestDispatchSavesNothingHalfWay(t *testing.T) {
	d := newDispatch(t)
	task := d.outbox.add(t, nil)
	d.outbox.updateErr = errors.New("disk full")

	_, err := d.dispatcher.DispatchBatch(context.Background(), 100)

	require.Error(t, err)
	assert.Equal(t, kernel.KindInternal, kernel.KindOf(err))
	assert.Equal(t, domain.StatusPending, d.outbox.tasks[task.ID].Status)
	assert.Empty(t, d.outbox.published)
	assert.Empty(t, d.outbox.entries)

	d.outbox.updateErr = nil
	d.broker.fail = func(execution.Job) error { return execution.ErrAlreadyEnqueued } // it was sent before
	d.round(t)
	assert.Equal(t, domain.StatusQueued, d.outbox.tasks[task.ID].Status, "the next round publishes it")
}

// A job that cannot be built or published leaves its event, and the others go on.
func TestDispatchLeavesWhatCannotBePublished(t *testing.T) {
	d := newDispatch(t)
	unknown := d.outbox.add(t, func(s *domain.Snapshot) { s.Type = "no.such.type" })
	invalid := d.outbox.add(t, nil)
	good := d.outbox.add(t, nil)
	d.broker.fail = func(job execution.Job) error {
		if job.TaskID == invalid.ID.String() {
			return kernel.InvalidInput("the job cannot be published")
		}
		return nil
	}

	taken, err := d.dispatcher.DispatchBatch(context.Background(), 100)

	require.NoError(t, err)
	assert.Equal(t, 3, taken)
	assert.Equal(t, domain.StatusPending, d.outbox.tasks[unknown.ID].Status)
	assert.Equal(t, domain.StatusPending, d.outbox.tasks[invalid.ID].Status)
	assert.Equal(t, domain.StatusQueued, d.outbox.tasks[good.ID].Status)
	assert.Len(t, d.outbox.published, 1)
	assert.Contains(t, d.logs.String(), "task cannot be published")
	assert.Contains(t, d.logs.String(), unknown.ID.String())
	assert.NotContains(t, d.logs.String(), "sleep_ms")
}

// AC-027-03
func TestAC_027_03_DispatchPublishesATaskRetriedFromTheDLQ(t *testing.T) {
	d := newDispatch(t)
	task := d.outbox.add(t, func(s *domain.Snapshot) {
		s.Status, s.AttemptCount, s.LastError = domain.StatusQueued, 0, "boom"
	})
	d.clock.Advance(time.Minute)
	assert.Equal(t, 1, d.round(t))

	require.Len(t, d.broker.jobs, 1)
	assert.Equal(t, task.ID.String(), d.broker.jobs[0].TaskID)
	assert.Equal(t, "go.default", d.broker.jobs[0].Queue.String())
	assert.Equal(t, domain.StatusQueued, d.outbox.tasks[task.ID].Status)
	assert.Equal(t, task.UpdatedAt, d.outbox.tasks[task.ID].UpdatedAt, "the task is not changed again")
	assert.NotZero(t, d.outbox.published[d.outbox.events[0].ID])
	assert.Empty(t, d.outbox.entries, "the retry was audited when it was made")
}

// AC-018-07
func TestDispatchDropsTheEventsOfTasksThatAreNotWaiting(t *testing.T) {
	for _, status := range []domain.Status{domain.StatusRunning, domain.StatusSucceeded, domain.StatusDead, domain.StatusRetrying} {
		d := newDispatch(t)
		task := d.outbox.add(t, func(s *domain.Snapshot) { s.Status = status })
		d.round(t)
		assert.Empty(t, d.broker.jobs, status)
		assert.Equal(t, status, d.outbox.tasks[task.ID].Status, status)
		assert.NotZero(t, d.outbox.published[d.outbox.events[0].ID], status)
	}
}

// addCancel stores a task with a cancel event, as the cancellation of the tasks module leaves them.
func (o *outbox) addCancel(t *testing.T, status domain.Status, mutate func(*domain.Snapshot)) domain.Snapshot {
	t.Helper()
	task := o.add(t, func(s *domain.Snapshot) {
		s.Status = status
		if mutate != nil {
			mutate(s)
		}
	})
	o.events[len(o.events)-1].Kind = domain.OutboxCancel
	return task
}

// AC-028-02
func TestAC_028_02_DispatchRemovesTheJobOfACancelledTask(t *testing.T) {
	for _, priority := range []domain.Priority{domain.PriorityCritical, domain.PriorityLow} {
		d := newDispatch(t)
		task := d.outbox.addCancel(t, domain.StatusCancelled, func(s *domain.Snapshot) { s.Priority = priority })
		assert.Equal(t, 1, d.round(t))

		assert.Equal(t, []string{"go." + string(priority) + " " + task.ID.String()}, d.broker.removed)
		assert.Empty(t, d.broker.cancelled)
		assert.Empty(t, d.broker.jobs, "nothing is published")
		assert.NotZero(t, d.outbox.published[d.outbox.events[0].ID])
		assert.Empty(t, d.outbox.entries)
		assert.Equal(t, domain.StatusCancelled, d.outbox.tasks[task.ID].Status)
	}
}

// AC-028-02
func TestDispatchIgnoresAJobThatIsRunning(t *testing.T) {
	d := newDispatch(t)
	d.outbox.addCancel(t, domain.StatusCancelled, nil)
	d.broker.removeErr = execution.ErrActive
	assert.Equal(t, 1, d.round(t))
	assert.NotZero(t, d.outbox.published[d.outbox.events[0].ID], "the stored state wins over the job")
}

// AC-028-05
func TestAC_028_05_DispatchAsksTheWorkerToCancel(t *testing.T) {
	d := newDispatch(t)
	requested := now
	task := d.outbox.addCancel(t, domain.StatusRunning, func(s *domain.Snapshot) { s.CancelRequestedAt = &requested })
	assert.Equal(t, 1, d.round(t))

	assert.Equal(t, []string{task.ID.String()}, d.broker.cancelled)
	assert.Empty(t, d.broker.removed)
	assert.NotZero(t, d.outbox.published[d.outbox.events[0].ID])
	assert.Equal(t, domain.StatusRunning, d.outbox.tasks[task.ID].Status)
}

// AC-028-02
func TestDispatchHasNothingToDoForATaskThatEnded(t *testing.T) {
	for _, status := range []domain.Status{domain.StatusSucceeded, domain.StatusDead, domain.StatusQueued} {
		d := newDispatch(t)
		d.outbox.addCancel(t, status, nil)
		assert.Equal(t, 1, d.round(t), status)
		assert.Empty(t, d.broker.removed, status)
		assert.Empty(t, d.broker.cancelled, status)
		assert.Empty(t, d.broker.jobs, status)
		assert.NotZero(t, d.outbox.published[d.outbox.events[0].ID], status)
	}
}

// AC-028-13
func TestAC_028_13_DispatchWaitsForTheBrokerToCancel(t *testing.T) {
	down := kernel.WrapError(kernel.KindUnavailable, "the broker is not available", errors.New("connection refused"))
	for name, prepare := range map[string]func(*outbox, *broker){
		"remove": func(o *outbox, b *broker) {
			o.addCancel(t, domain.StatusCancelled, nil)
			b.removeErr = down
		},
		"cancel": func(o *outbox, b *broker) {
			requested := now
			o.addCancel(t, domain.StatusRunning, func(s *domain.Snapshot) { s.CancelRequestedAt = &requested })
			b.cancelErr = down
		},
	} {
		d := newDispatch(t)
		prepare(d.outbox, d.broker)
		_, err := d.dispatcher.DispatchBatch(context.Background(), 100)
		assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err), name)
		assert.Empty(t, d.outbox.published, name+": the event waits for the broker")

		d.broker.removeErr, d.broker.cancelErr = nil, nil
		assert.Equal(t, 1, d.round(t), name)
		assert.NotZero(t, d.outbox.published[d.outbox.events[0].ID], name)
	}
}
