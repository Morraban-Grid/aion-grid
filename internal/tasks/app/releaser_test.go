package app_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel/kerneltest"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

// dueStore adds the claim of the due scheduled tasks to the in-memory store.
type dueStore struct {
	*outbox
	limits []int
	// wrong makes ClaimDue return a task that is not due, as a bug of the store would.
	wrong bool
}

func (d *dueStore) ClaimDue(_ context.Context, at time.Time, limit int) ([]domain.Snapshot, error) {
	d.limits = append(d.limits, limit)
	var due []domain.Snapshot
	for _, task := range d.tasks {
		isDue := task.ProcessAt != nil && !task.ProcessAt.After(at)
		if task.Status == domain.StatusScheduled && (isDue || d.wrong) && len(due) < limit {
			due = append(due, task)
		}
	}
	return due, nil
}

type release struct {
	store    *dueStore
	clock    *kerneltest.Clock
	releaser *app.Releaser
	logs     *bytes.Buffer
}

func newRelease() release {
	store := &dueStore{outbox: newOutbox()}
	clock := kerneltest.NewClock(now)
	logs := &bytes.Buffer{}
	return release{store: store, clock: clock, logs: logs, releaser: app.NewReleaser(app.ReleaserConfig{
		Due: store, Tasks: store, Transactor: store, Audit: store, Clock: clock,
		Logger: slog.New(slog.NewJSONHandler(logs, nil)),
	})}
}

func (r release) scheduled(t *testing.T, processAt time.Time) kernel.ID {
	t.Helper()
	return r.store.add(t, func(s *domain.Snapshot) {
		s.Status, s.ProcessAt = domain.StatusScheduled, &processAt
	}).ID
}

// AC-024-01
func TestReleaserQueuesTheDueTasks(t *testing.T) {
	r := newRelease()
	due := r.scheduled(t, now.Add(time.Minute))
	r.clock.Advance(time.Minute)

	released, err := r.releaser.ReleaseBatch(context.Background(), 10)
	require.NoError(t, err)

	assert.Equal(t, 1, released)
	saved := r.store.tasks[due]
	assert.Equal(t, domain.StatusQueued, saved.Status)
	assert.Equal(t, now.Add(time.Minute), saved.UpdatedAt)
	assert.Equal(t, []audit.Entry{{
		Entity: "task", EntityID: due.String(), Action: "release", FromState: "scheduled", ToState: "queued",
		Actor: "scheduler", At: now.Add(time.Minute),
	}}, r.store.entries)
	assert.Equal(t, []int{10}, r.store.limits)
	assert.Contains(t, r.logs.String(), due.String())
	assert.NotContains(t, r.logs.String(), "sleep_ms")
	assert.Empty(t, r.store.published, "the broker already has the job: nothing is published again")
}

// AC-024-02
func TestReleaserLeavesTheTasksThatAreNotDue(t *testing.T) {
	r := newRelease()
	later := r.scheduled(t, now.Add(time.Hour))

	released, err := r.releaser.ReleaseBatch(context.Background(), 10)
	require.NoError(t, err)
	assert.Zero(t, released)
	assert.Equal(t, domain.StatusScheduled, r.store.tasks[later].Status)
	assert.Empty(t, r.store.entries)

	// Even if the store handed one over, the task refuses to be released early and nothing is saved.
	r.store.wrong = true
	_, err = r.releaser.ReleaseBatch(context.Background(), 10)
	require.Error(t, err)
	assert.Equal(t, kernel.KindConflict, kernel.KindOf(err))
	assert.Equal(t, domain.StatusScheduled, r.store.tasks[later].Status)
	assert.Empty(t, r.store.entries)
}

// AC-024-05, AC-024-07: a failed round saves nothing and a later one does the work.
func TestReleaserSavesNothingHalfWay(t *testing.T) {
	r := newRelease()
	first := r.scheduled(t, now)
	second := r.scheduled(t, now)
	r.store.updateErr = errors.New("the database went away")

	_, err := r.releaser.ReleaseBatch(context.Background(), 10)
	require.ErrorIs(t, err, r.store.updateErr)
	assert.Equal(t, domain.StatusScheduled, r.store.tasks[first].Status)
	assert.Equal(t, domain.StatusScheduled, r.store.tasks[second].Status)
	assert.Empty(t, r.store.entries)

	r.store.updateErr = nil
	released, err := r.releaser.ReleaseBatch(context.Background(), 10)
	require.NoError(t, err)
	assert.Equal(t, 2, released)
	assert.Len(t, r.store.entries, 2)
}

// AC-024-05: only the tasks that are scheduled are released.
func TestReleaserSkipsOtherStates(t *testing.T) {
	r := newRelease()
	for _, status := range []domain.Status{domain.StatusCancelled, domain.StatusQueued, domain.StatusRunning, domain.StatusSucceeded} {
		r.store.add(t, func(s *domain.Snapshot) {
			past := now.Add(-time.Hour)
			s.Status, s.ProcessAt = status, &past
		})
	}
	released, err := r.releaser.ReleaseBatch(context.Background(), 10)
	require.NoError(t, err)
	assert.Zero(t, released)
	assert.Empty(t, r.store.entries)
}
