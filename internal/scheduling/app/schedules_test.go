package app_test

import (
	"io"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/scheduling/app"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

type rig struct {
	*app.Schedules
	store *memory
	clock *clock
	tasks *tasks
}

func newRig() rig {
	store, c, tk := newMemory(), &clock{now: start}, &tasks{}
	return rig{
		Schedules: app.NewSchedules(app.SchedulesConfig{
			Repository: store, Transactor: store, Calendar: calendar{}, Tasks: tk, Audit: store, Clock: c, IDs: ids{},
			MaxPayload: 100, Logger: newLogger(io.Discard),
		}),
		store: store, clock: c, tasks: tk,
	}
}

func valid() app.CreateInput {
	return app.CreateInput{Name: "nightly", CronExpr: "* * * * *", TaskType: "email.send", Actor: "client-a"}
}

func fieldsOf(t *testing.T, err error) []string {
	t.Helper()
	var invalid *kernel.Error
	require.ErrorAs(t, err, &invalid)
	require.Equal(t, kernel.KindInvalidInput, invalid.Kind)
	var names []string
	for _, f := range invalid.Fields {
		names = append(names, f.Field)
	}
	return names
}

func TestAC_031_01_CreateTakesDefaults(t *testing.T) {
	r := newRig()
	s, err := r.Create(t.Context(), valid())
	require.NoError(t, err)
	assert.Equal(t, "UTC", s.Timezone)
	assert.Equal(t, "default", s.Priority)
	assert.JSONEq(t, `{}`, string(s.Payload))
	assert.False(t, s.Paused)
	assert.Nil(t, s.LastFiredAt)
	assert.Equal(t, time.Date(2026, 12, 13, 10, 1, 0, 0, time.UTC), *s.NextFireAt)
	assert.Equal(t, s, r.store.schedules[s.ID])
	require.Len(t, r.store.audits, 1)
	assert.Equal(t, "create", r.store.audits[0].Action)
	assert.Equal(t, "client-a", r.store.audits[0].Actor)
	assert.Equal(t, "schedule", r.store.audits[0].Entity)
	assert.Equal(t, s.ID.String(), r.store.audits[0].EntityID)
}

func TestAC_031_01_CreatePaused(t *testing.T) {
	r := newRig()
	in := valid()
	in.Paused = true
	s, err := r.Create(t.Context(), in)
	require.NoError(t, err)
	assert.True(t, s.Paused)
	assert.Nil(t, s.NextFireAt)
}

func TestAC_031_02_CreateNamesEveryWrongField(t *testing.T) {
	r := newRig()
	_, err := r.Create(t.Context(), app.CreateInput{
		Name: "system.retention", CronExpr: "@every 1h", Timezone: "Mars", TaskType: "nope", Priority: "urgent",
		Payload: []byte(`{"padding":"` + strings.Repeat("x", 120) + `"}`),
	})
	assert.ElementsMatch(t, []string{"name", "priority", "cron_expr", "timezone", "payload", "task_type"}, fieldsOf(t, err))
	assert.Empty(t, r.store.schedules)
	assert.Empty(t, r.store.audits)

	in := valid()
	in.Payload = []byte(`{"bad":true}`)
	_, err = r.Create(t.Context(), in)
	assert.Equal(t, []string{"payload.to"}, fieldsOf(t, err))
}

func TestAC_031_03_NameInUse(t *testing.T) {
	r := newRig()
	_, err := r.Create(t.Context(), valid())
	require.NoError(t, err)
	_, err = r.Create(t.Context(), valid())
	assert.Equal(t, kernel.KindConflict, kernel.KindOf(err))
	assert.Len(t, r.store.schedules, 1)
	assert.Len(t, r.store.audits, 1)
}

func TestAC_031_04_ListByNameWithCursor(t *testing.T) {
	r := newRig()
	for _, name := range []string{"c", "a", "e", "b", "d"} {
		in := valid()
		in.Name = name
		_, err := r.Create(t.Context(), in)
		require.NoError(t, err)
	}
	var names []string
	cursor := ""
	for pages := 0; ; pages++ {
		page, err := r.List(t.Context(), 2, cursor)
		require.NoError(t, err)
		for _, s := range page.Items {
			names = append(names, s.Name)
		}
		if page.NextCursor == "" {
			assert.Equal(t, 2, pages)
			break
		}
		assert.Len(t, page.Items, 2)
		cursor = page.NextCursor
	}
	assert.Equal(t, []string{"a", "b", "c", "d", "e"}, names)

	page, err := r.List(t.Context(), 0, "")
	require.NoError(t, err)
	assert.Len(t, page.Items, 5)
	for _, limit := range []int{-1, 201} {
		_, err = r.List(t.Context(), limit, "")
		assert.Equal(t, []string{"limit"}, fieldsOf(t, err))
	}
	for _, cursor := range []string{"-", "%%%", "bm9wZQ"} {
		_, err = r.List(t.Context(), 10, cursor)
		assert.Equal(t, []string{"cursor"}, fieldsOf(t, err), cursor)
	}
}

func TestAC_031_04_GetUnknown(t *testing.T) {
	r := newRig()
	_, err := r.Get(t.Context(), uuid.New())
	assert.Equal(t, kernel.KindNotFound, kernel.KindOf(err))
}

func ptr[T any](v T) *T { return &v }

func TestAC_031_05_PatchChangesOnlyWhatIsSent(t *testing.T) {
	r := newRig()
	created, err := r.Create(t.Context(), valid())
	require.NoError(t, err)

	r.clock.now = start.Add(10 * time.Minute)
	patched, err := r.Patch(t.Context(), created.ID, app.PatchInput{Priority: ptr("high"), Actor: "client-b"})
	require.NoError(t, err)
	assert.Equal(t, "high", patched.Priority)
	assert.Equal(t, created.Name, patched.Name)
	assert.Equal(t, created.NextFireAt, patched.NextFireAt, "the same expression keeps its tick")
	assert.Equal(t, []string{"create", "update"}, r.store.actions())
	assert.Equal(t, "client-b", r.store.audits[1].Actor)

	// The same expression written again does not move the tick; another one does.
	patched, err = r.Patch(t.Context(), created.ID, app.PatchInput{CronExpr: ptr("* * * * *"), Timezone: ptr("UTC")})
	require.NoError(t, err)
	assert.Equal(t, created.NextFireAt, patched.NextFireAt)
	r.store.schedules[created.ID] = patched
}

func TestAC_031_05_PatchRecalculatesTheTickWhenTheTimeZoneChanges(t *testing.T) {
	// The fake calendar knows one zone, so a change of zone is a change that fails to read.
	r := newRig()
	created, err := r.Create(t.Context(), valid())
	require.NoError(t, err)
	_, err = r.Patch(t.Context(), created.ID, app.PatchInput{Timezone: ptr("Mars")})
	assert.Equal(t, []string{"timezone"}, fieldsOf(t, err))
	assert.Equal(t, created, r.store.schedules[created.ID])
}

func TestAC_031_05_PatchIsCheckedAsTheScheduleWouldBe(t *testing.T) {
	r := newRig()
	created, err := r.Create(t.Context(), valid())
	require.NoError(t, err)
	_, err = r.Patch(t.Context(), created.ID, app.PatchInput{TaskType: ptr("nope")})
	assert.Equal(t, []string{"task_type"}, fieldsOf(t, err))
	_, err = r.Patch(t.Context(), created.ID, app.PatchInput{Payload: []byte(`{"bad":true}`)})
	assert.Equal(t, []string{"payload.to"}, fieldsOf(t, err))
	_, err = r.Patch(t.Context(), created.ID, app.PatchInput{Name: ptr("system.x")})
	assert.Equal(t, []string{"name"}, fieldsOf(t, err))
	assert.Equal(t, created, r.store.schedules[created.ID])
	assert.Equal(t, []string{"create"}, r.store.actions())
}

func TestAC_031_05_PatchUnknownAndNameInUse(t *testing.T) {
	r := newRig()
	_, err := r.Patch(t.Context(), uuid.New(), app.PatchInput{Priority: ptr("low")})
	assert.Equal(t, kernel.KindNotFound, kernel.KindOf(err))
	first, err := r.Create(t.Context(), valid())
	require.NoError(t, err)
	other := valid()
	other.Name = "other"
	second, err := r.Create(t.Context(), other)
	require.NoError(t, err)
	_, err = r.Patch(t.Context(), second.ID, app.PatchInput{Name: ptr(first.Name)})
	assert.Equal(t, kernel.KindConflict, kernel.KindOf(err))
	assert.Equal(t, "other", r.store.schedules[second.ID].Name)
}

func TestAC_031_05_PatchOfAPausedScheduleKeepsNoTick(t *testing.T) {
	r := newRig()
	in := valid()
	in.Paused = true
	created, err := r.Create(t.Context(), in)
	require.NoError(t, err)
	patched, err := r.Patch(t.Context(), created.ID, app.PatchInput{CronExpr: ptr("* * * * *"), Timezone: ptr("UTC")})
	require.NoError(t, err)
	assert.Nil(t, patched.NextFireAt)
}

func TestAC_031_06_PauseAndResume(t *testing.T) {
	r := newRig()
	created, err := r.Create(t.Context(), valid())
	require.NoError(t, err)

	paused, err := r.Pause(t.Context(), created.ID, "client-a")
	require.NoError(t, err)
	assert.True(t, paused.Paused)
	assert.Nil(t, paused.NextFireAt)
	_, err = r.Pause(t.Context(), created.ID, "client-a")
	require.NoError(t, err)
	assert.Equal(t, []string{"create", "pause"}, r.store.actions(), "a second pause changes nothing")

	// The time paused is not made up for: the tick is the next one after now.
	r.clock.now = start.Add(time.Hour)
	resumed, err := r.Resume(t.Context(), created.ID, "client-a")
	require.NoError(t, err)
	assert.False(t, resumed.Paused)
	assert.Equal(t, time.Date(2026, 12, 13, 11, 1, 0, 0, time.UTC), *resumed.NextFireAt)
	_, err = r.Resume(t.Context(), created.ID, "client-a")
	require.NoError(t, err)
	assert.Equal(t, []string{"create", "pause", "resume"}, r.store.actions())

	_, err = r.Pause(t.Context(), uuid.New(), "x")
	assert.Equal(t, kernel.KindNotFound, kernel.KindOf(err))
	_, err = r.Resume(t.Context(), uuid.New(), "x")
	assert.Equal(t, kernel.KindNotFound, kernel.KindOf(err))
}

func TestAC_031_07_Delete(t *testing.T) {
	r := newRig()
	created, err := r.Create(t.Context(), valid())
	require.NoError(t, err)
	require.NoError(t, r.Delete(t.Context(), created.ID, "client-a"))
	assert.Empty(t, r.store.schedules)
	assert.Equal(t, []string{"create", "delete"}, r.store.actions())
	err = r.Delete(t.Context(), created.ID, "client-a")
	assert.Equal(t, kernel.KindNotFound, kernel.KindOf(err))
	assert.Len(t, r.store.audits, 2)
}

func TestAC_031_16_DatabaseErrorsAreNotHidden(t *testing.T) {
	r := newRig()
	r.store.failWith = assert.AnError
	_, err := r.Create(t.Context(), valid())
	assert.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, r.store.audits)
}

func seedSystem(r rig) kernel.ID {
	tick := start.Add(time.Hour)
	s := domain.Schedule{
		ID: uuid.New(), Name: "system.retention", CronExpr: "* * * * *", Timezone: "UTC", TaskType: "email.send",
		Payload: []byte(`{}`), Priority: "low", NextFireAt: &tick,
	}
	r.store.schedules[s.ID] = s
	return s.ID
}

func TestAC_032_08_ASystemScheduleCannotBeDeletedOrChangedInWhatItIs(t *testing.T) {
	r := newRig()
	id := seedSystem(r)
	before := r.store.schedules[id]

	err := r.Delete(t.Context(), id, "client-a")
	assert.Equal(t, kernel.KindConflict, kernel.KindOf(err))
	for name, patch := range map[string]app.PatchInput{
		"name":     {Name: ptr("renamed")},
		"type":     {TaskType: ptr("other")},
		"priority": {Priority: ptr("high")},
		"payload":  {Payload: []byte(`{"a":1}`)},
	} {
		_, err = r.Patch(t.Context(), id, patch)
		assert.Equal(t, kernel.KindConflict, kernel.KindOf(err), name)
	}
	assert.Equal(t, before, r.store.schedules[id])
	assert.Empty(t, r.store.audits)
}

func TestAC_032_08_ASystemScheduleCanBePausedAndMoved(t *testing.T) {
	r := newRig()
	id := seedSystem(r)
	// The same values are not a change.
	_, err := r.Patch(t.Context(), id, app.PatchInput{Name: ptr("system.retention"), Priority: ptr("low"), Payload: []byte(`{ }`)})
	require.NoError(t, err)

	paused, err := r.Pause(t.Context(), id, "client-a")
	require.NoError(t, err)
	assert.True(t, paused.Paused)
	resumed, err := r.Resume(t.Context(), id, "client-a")
	require.NoError(t, err)
	assert.False(t, resumed.Paused)
	moved, err := r.Patch(t.Context(), id, app.PatchInput{CronExpr: ptr("* * * * *"), Timezone: ptr("UTC")})
	require.NoError(t, err)
	assert.Equal(t, "system.retention", moved.Name)
}
