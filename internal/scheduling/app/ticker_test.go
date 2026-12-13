package app_test

import (
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/scheduling/app"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

type tickRig struct {
	*app.Ticker
	store *memory
	clock *clock
	tasks *tasks
	lock  *lock
	logs  *logs
}

func newTickRig() tickRig {
	store, c, tk, l, out := newMemory(), &clock{now: start}, &tasks{}, &lock{held: true}, &logs{}
	return tickRig{
		Ticker: app.NewTicker(app.TickerConfig{
			Repository: store, Transactor: store, Calendar: calendar{}, Tasks: tk, Lock: l, Clock: c, Logger: newLogger(out),
		}),
		store: store, clock: c, tasks: tk, lock: l, logs: out,
	}
}

func (r tickRig) add(name string, tick time.Time, mutate func(*domain.Schedule)) domain.Schedule {
	s := domain.Schedule{
		ID: uuid.New(), Name: name, CronExpr: "* * * * *", Timezone: "UTC", TaskType: "email.send",
		Payload: []byte(`{"to":"a"}`), Priority: "high", NextFireAt: &tick,
	}
	if mutate != nil {
		mutate(&s)
	}
	r.store.schedules[s.ID] = s
	return s
}

func TestAC_031_09_FiresADueTick(t *testing.T) {
	r := newTickRig()
	tick := start.Add(-10 * time.Second)
	s := r.add("nightly", tick, nil)

	taken, err := r.DispatchBatch(t.Context(), 10)
	require.NoError(t, err)
	assert.Equal(t, 1, taken)
	require.Len(t, r.tasks.submitted, 1)
	request := r.tasks.submitted[0]
	assert.Equal(t, "cron:nightly", request.ClientID)
	assert.Equal(t, "email.send", request.Type)
	assert.JSONEq(t, `{"to":"a"}`, string(request.Payload))
	assert.Equal(t, "high", request.Priority)
	assert.Equal(t, fmt.Sprintf("cron:%s:%d", s.ID, tick.Unix()), request.Key)
	assert.NotEmpty(t, request.BodyHash)

	after := r.store.schedules[s.ID]
	assert.Equal(t, tick, *after.LastFiredAt)
	assert.Equal(t, time.Date(2026, 12, 13, 10, 1, 0, 0, time.UTC), *after.NextFireAt)
	assert.Contains(t, r.logs.String(), `"msg":"schedule fired"`)
	assert.Contains(t, r.logs.String(), s.ID.String())

	// Nothing is due until the next minute: no second task for the same tick.
	taken, err = r.DispatchBatch(t.Context(), 10)
	require.NoError(t, err)
	assert.Zero(t, taken)
	assert.Len(t, r.tasks.submitted, 1)
}

func TestAC_031_09_TheKeyOfATickDoesNotChangeWithTheBody(t *testing.T) {
	r := newTickRig()
	s := r.add("a", start.Add(-time.Second), nil)
	_, err := r.DispatchBatch(t.Context(), 10)
	require.NoError(t, err)
	r.clock.now = start.Add(time.Minute)
	_, err = r.DispatchBatch(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, r.tasks.submitted, 2)
	assert.NotEqual(t, r.tasks.submitted[0].Key, r.tasks.submitted[1].Key)
	assert.Contains(t, r.tasks.submitted[1].Key, s.ID.String())
}

func TestAC_031_11_ALateTickIsSkipped(t *testing.T) {
	r := newTickRig()
	s := r.add("late", start.Add(-2*time.Hour), nil)
	taken, err := r.DispatchBatch(t.Context(), 10)
	require.NoError(t, err)
	assert.Equal(t, 1, taken)
	assert.Empty(t, r.tasks.submitted)
	after := r.store.schedules[s.ID]
	assert.Nil(t, after.LastFiredAt)
	assert.Equal(t, time.Date(2026, 12, 13, 10, 1, 0, 0, time.UTC), *after.NextFireAt)
	assert.Contains(t, r.logs.String(), `"msg":"schedule ticks skipped"`)
	assert.Contains(t, r.logs.String(), s.ID.String())
}

func TestAC_031_11_ATickExactlyOneMinuteLateStillFires(t *testing.T) {
	r := newTickRig()
	r.add("edge", start.Add(-time.Minute), nil)
	_, err := r.DispatchBatch(t.Context(), 10)
	require.NoError(t, err)
	assert.Len(t, r.tasks.submitted, 1)
}

func TestAC_031_14_PausedAndFutureSchedulesDoNotFire(t *testing.T) {
	r := newTickRig()
	r.add("paused", start.Add(-time.Second), func(s *domain.Schedule) { s.Paused = true })
	r.add("future", start.Add(time.Second), nil)
	r.add("none", start, func(s *domain.Schedule) { s.NextFireAt = nil })
	taken, err := r.DispatchBatch(t.Context(), 10)
	require.NoError(t, err)
	assert.Zero(t, taken)
	assert.Empty(t, r.tasks.submitted)
}

func TestAC_031_12_OnlyTheLeaderFires(t *testing.T) {
	r := newTickRig()
	r.add("a", start.Add(-time.Second), nil)
	r.lock.held = false
	taken, err := r.DispatchBatch(t.Context(), 10)
	require.NoError(t, err)
	assert.Zero(t, taken)
	assert.Empty(t, r.tasks.submitted)
	assert.NotContains(t, r.logs.String(), "cron leader")

	r.lock.held = true
	taken, err = r.DispatchBatch(t.Context(), 10)
	require.NoError(t, err)
	assert.Equal(t, 1, taken)
	assert.Contains(t, r.logs.String(), `"state":"acquired"`)

	r.lock.held = false
	_, err = r.DispatchBatch(t.Context(), 10)
	require.NoError(t, err)
	assert.Contains(t, r.logs.String(), `"state":"lost"`)
}

func TestAC_031_12_ALockThatFailsIsAnErrorAndLeadershipIsLost(t *testing.T) {
	r := newTickRig()
	r.add("a", start.Add(-time.Second), nil)
	_, err := r.DispatchBatch(t.Context(), 10)
	require.NoError(t, err)
	r.lock.err = assert.AnError
	_, err = r.DispatchBatch(t.Context(), 10)
	assert.ErrorIs(t, err, assert.AnError)
	assert.Contains(t, r.logs.String(), `"state":"lost"`)
}

func TestAC_031_13_ATaskThatCannotBeCreatedMovesOn(t *testing.T) {
	r := newTickRig()
	broken := r.add("broken", start.Add(-3*time.Second), func(s *domain.Schedule) { s.TaskType = "removed" })
	invalid := r.add("invalid", start.Add(-2*time.Second), func(s *domain.Schedule) { s.Payload = []byte(`{"bad":true}`) })
	good := r.add("good", start.Add(-time.Second), nil)

	taken, err := r.DispatchBatch(t.Context(), 10)
	require.NoError(t, err)
	assert.Equal(t, 3, taken)
	require.Len(t, r.tasks.submitted, 1)
	assert.Equal(t, "cron:good", r.tasks.submitted[0].ClientID)
	next := time.Date(2026, 12, 13, 10, 1, 0, 0, time.UTC)
	for _, s := range []domain.Schedule{broken, invalid, good} {
		assert.Equal(t, next, *r.store.schedules[s.ID].NextFireAt, s.Name)
	}
	assert.Nil(t, r.store.schedules[broken.ID].LastFiredAt)
	assert.Contains(t, r.logs.String(), `"msg":"schedule tick failed"`)
	assert.Contains(t, r.logs.String(), broken.ID.String())
	assert.NotContains(t, r.logs.String(), `"to":"a"`, "the payload is not logged")
}

func TestAC_031_13_ADatabaseErrorChangesNothingAndIsTriedAgain(t *testing.T) {
	r := newTickRig()
	tick := start.Add(-time.Second)
	s := r.add("a", tick, nil)
	r.tasks.failWith = assert.AnError
	taken, err := r.DispatchBatch(t.Context(), 10)
	assert.ErrorIs(t, err, assert.AnError)
	assert.Zero(t, taken)
	assert.Equal(t, tick, *r.store.schedules[s.ID].NextFireAt)

	r.tasks.failWith = nil
	taken, err = r.DispatchBatch(t.Context(), 10)
	require.NoError(t, err)
	assert.Equal(t, 1, taken)
	assert.Len(t, r.tasks.submitted, 1)
}

func TestAC_031_13_AStoredExpressionThatCannotBeReadPausesTheSchedule(t *testing.T) {
	r := newTickRig()
	s := r.add("odd", start.Add(-time.Second), func(s *domain.Schedule) { s.CronExpr = "garbage" })
	good := r.add("good", start.Add(-time.Second), nil)
	_, err := r.DispatchBatch(t.Context(), 10)
	require.NoError(t, err)
	assert.True(t, r.store.schedules[s.ID].Paused)
	assert.Nil(t, r.store.schedules[s.ID].NextFireAt)
	assert.NotNil(t, r.store.schedules[good.ID].LastFiredAt)
	assert.Len(t, r.tasks.submitted, 1)
}

func TestAC_031_09_TheBatchLimitBoundsARound(t *testing.T) {
	r := newTickRig()
	for i := range 5 {
		r.add(fmt.Sprintf("s%d", i), start.Add(-time.Second), nil)
	}
	taken, err := r.DispatchBatch(t.Context(), 2)
	require.NoError(t, err)
	assert.Equal(t, 2, taken)
	assert.Len(t, r.tasks.submitted, 2)
}

var _ kernel.Clock = (*clock)(nil)
