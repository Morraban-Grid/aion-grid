package app_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"uuid"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel/kerneltest"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

// cancelStore is an in-memory task store, outbox, audit log and transactor for the cancellations.
type cancelStore struct {
	tasks     map[kernel.ID]domain.Snapshot
	events    []domain.OutboxEvent
	entries   []audit.Entry
	failAudit error
}

func (s *cancelStore) GetForUpdate(_ context.Context, id kernel.ID) (domain.Snapshot, bool, error) {
	task, ok := s.tasks[id]
	return task, ok, nil
}

func (s *cancelStore) UpdateStatus(_ context.Context, task domain.Snapshot) error {
	stored := s.tasks[task.ID]
	stored.Status, stored.UpdatedAt, stored.FinishedAt = task.Status, task.UpdatedAt, task.FinishedAt
	s.tasks[task.ID] = stored
	return nil
}

func (s *cancelStore) UpdateCancelRequested(_ context.Context, task domain.Snapshot) error {
	stored := s.tasks[task.ID]
	stored.CancelRequestedAt, stored.UpdatedAt = task.CancelRequestedAt, task.UpdatedAt
	s.tasks[task.ID] = stored
	return nil
}

func (s *cancelStore) Add(_ context.Context, event domain.OutboxEvent) error {
	s.events = append(s.events, event)
	return nil
}

func (s *cancelStore) Record(_ context.Context, entry audit.Entry) error {
	if s.failAudit != nil {
		return s.failAudit
	}
	s.entries = append(s.entries, entry)
	return nil
}

func (s *cancelStore) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	tasks, events, entries := maps.Clone(s.tasks), slices.Clone(s.events), slices.Clone(s.entries)
	if err := fn(ctx); err != nil {
		s.tasks, s.events, s.entries = tasks, events, entries
		return err
	}
	return nil
}

type cancelFixture struct {
	store     *cancelStore
	canceller *app.Canceller
	logs      *bytes.Buffer
}

func newCanceller() cancelFixture {
	store, logs := &cancelStore{tasks: map[kernel.ID]domain.Snapshot{}}, &bytes.Buffer{}
	return cancelFixture{store: store, logs: logs, canceller: app.NewCanceller(app.CancellerConfig{
		Repository: store, Outbox: store, Transactor: store, Audit: store,
		Clock: kerneltest.NewClock(now), IDs: kernel.UUIDv7Generator{}, Logger: slog.New(slog.NewJSONHandler(logs, nil)),
	})}
}

func (f cancelFixture) add(status domain.Status, mutate func(*domain.Snapshot)) kernel.ID {
	task := domain.Snapshot{
		ID: kernel.UUIDv7Generator{}.NewID(), Type: "chaos.run", Status: status, Priority: domain.PriorityDefault,
		Payload: []byte(`{"secret":1}`), Timeout: time.Minute, MaxRetries: 3, ClientID: "client-a",
		CreatedAt: dlqEpoch, UpdatedAt: dlqEpoch,
	}
	if status == domain.StatusSucceeded || status == domain.StatusFailed || status == domain.StatusDead || status == domain.StatusCancelled {
		finished := dlqEpoch
		task.FinishedAt = &finished
	}
	if mutate != nil {
		mutate(&task)
	}
	f.store.tasks[task.ID] = task
	return task.ID
}

// AC-028-01, AC-028-02
func TestAC_028_01_02_CancelATaskThatWaits(t *testing.T) {
	for _, status := range []domain.Status{domain.StatusPending, domain.StatusScheduled, domain.StatusQueued, domain.StatusRetrying} {
		f := newCanceller()
		id := f.add(status, nil)

		result, err := f.canceller.Cancel(context.Background(), id, "client-b")
		require.NoError(t, err, status)
		assert.False(t, result.Requested, status)
		assert.Equal(t, domain.StatusCancelled, result.Task.Status, status)
		assert.Equal(t, id, result.Task.ID)

		stored := f.store.tasks[id]
		assert.Equal(t, domain.StatusCancelled, stored.Status, status)
		require.NotNil(t, stored.FinishedAt, status)
		assert.Equal(t, now, *stored.FinishedAt, status)
		assert.Nil(t, stored.CancelRequestedAt, status)
		assert.Equal(t, []audit.Entry{{
			Entity: "task", EntityID: id.String(), Action: "cancel", FromState: string(status), ToState: "cancelled",
			Actor: "client-b", At: now,
		}}, f.store.entries, status)
		require.Len(t, f.store.events, 1, status)
		assert.Equal(t, domain.OutboxCancel, f.store.events[0].Kind)
		assert.Equal(t, id, f.store.events[0].TaskID)
		assert.NotContains(t, f.logs.String(), "secret", status)
	}
}

// AC-028-04
func TestAC_028_04_CancelARunningTaskStoresTheRequest(t *testing.T) {
	f := newCanceller()
	id := f.add(domain.StatusRunning, func(s *domain.Snapshot) { s.AttemptCount = 1 })

	result, err := f.canceller.Cancel(context.Background(), id, "client-b")
	require.NoError(t, err)
	assert.True(t, result.Requested)
	assert.Equal(t, domain.StatusRunning, result.Task.Status)
	require.NotNil(t, result.Task.CancelRequestedAt)

	stored := f.store.tasks[id]
	assert.Equal(t, domain.StatusRunning, stored.Status)
	require.NotNil(t, stored.CancelRequestedAt)
	assert.Equal(t, now, *stored.CancelRequestedAt)
	assert.Nil(t, stored.FinishedAt)
	assert.Equal(t, []audit.Entry{{
		Entity: "task", EntityID: id.String(), Action: "cancel_request", FromState: "running", ToState: "running",
		Actor: "client-b", At: now,
	}}, f.store.entries)
	require.Len(t, f.store.events, 1)
	assert.Equal(t, domain.OutboxCancel, f.store.events[0].Kind)

	again, err := f.canceller.Cancel(context.Background(), id, "client-c")
	require.NoError(t, err)
	assert.True(t, again.Requested, "a repeated request is accepted again")
	assert.Len(t, f.store.entries, 1, "without a new audit entry")
	assert.Len(t, f.store.events, 1, "and without a new event")
	assert.Equal(t, now, *f.store.tasks[id].CancelRequestedAt, "the first request is kept")
}

// AC-028-10
func TestAC_028_10_CancelWhatEndedOrDoesNotExist(t *testing.T) {
	f := newCanceller()
	for _, status := range []domain.Status{domain.StatusSucceeded, domain.StatusFailed, domain.StatusDead, domain.StatusCancelled} {
		id := f.add(status, nil)
		before := f.store.tasks[id]
		_, err := f.canceller.Cancel(context.Background(), id, "client-b")
		require.Error(t, err, status)
		assert.Equal(t, kernel.KindConflict, kernel.KindOf(err), status)
		assert.Equal(t, before, f.store.tasks[id], status)
	}
	_, err := f.canceller.Cancel(context.Background(), uuid.New(), "client-b")
	require.Error(t, err)
	assert.Equal(t, kernel.KindNotFound, kernel.KindOf(err))
	assert.Empty(t, f.store.entries)
	assert.Empty(t, f.store.events)
}

// AC-028-13
func TestAC_028_13_ACancellationIsAllOrNothing(t *testing.T) {
	f := newCanceller()
	id := f.add(domain.StatusQueued, nil)
	f.store.failAudit = errors.New("the audit log is down")

	_, err := f.canceller.Cancel(context.Background(), id, "client-b")
	require.Error(t, err)
	assert.Equal(t, domain.StatusQueued, f.store.tasks[id].Status, "nothing is half saved")
	assert.Empty(t, f.store.events)

	running := f.add(domain.StatusRunning, nil)
	_, err = f.canceller.Cancel(context.Background(), running, "client-b")
	require.Error(t, err)
	assert.Nil(t, f.store.tasks[running].CancelRequestedAt)
	assert.Empty(t, f.store.events)
}
