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
	"uuid"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel/kerneltest"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// dlqStore is an in-memory task store, outbox, audit log and transactor for the DLQ.
type dlqStore struct {
	tasks   map[kernel.ID]domain.Snapshot
	events  []domain.OutboxEvent
	entries []audit.Entry

	// failAuditAt makes the n-th audit entry fail (1 is the first); 0 never fails.
	failAuditAt int
	recorded    int
}

func newDLQStore() *dlqStore { return &dlqStore{tasks: map[kernel.ID]domain.Snapshot{}} }

var dlqEpoch = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// add stores a task of the given status; the n-th one is created n seconds after the epoch.
func (s *dlqStore) add(status domain.Status, mutate func(*domain.Snapshot)) kernel.ID {
	task := domain.Snapshot{
		ID: kernel.UUIDv7Generator{}.NewID(), Type: "chaos.run", Status: status, Priority: domain.PriorityDefault,
		Payload: []byte(`{}`), Timeout: time.Minute, MaxRetries: 5, AttemptCount: 6, LastError: "boom", ClientID: "client-a",
		CreatedAt: dlqEpoch.Add(time.Duration(len(s.tasks)) * time.Second), UpdatedAt: dlqEpoch,
	}
	if status == domain.StatusFailed || status == domain.StatusDead || status == domain.StatusSucceeded {
		finished := dlqEpoch
		task.FinishedAt = &finished
	}
	if mutate != nil {
		mutate(&task)
	}
	s.tasks[task.ID] = task
	return task.ID
}

func inDLQ(status domain.Status) bool {
	return status == domain.StatusFailed || status == domain.StatusDead
}

func (s *dlqStore) matches(task domain.Snapshot, filter ports.TaskFilter) bool {
	switch {
	case !inDLQ(task.Status),
		filter.Status != nil && task.Status != *filter.Status,
		filter.Type != nil && task.Type != *filter.Type,
		filter.CreatedFrom != nil && task.CreatedAt.Before(*filter.CreatedFrom),
		filter.CreatedTo != nil && !task.CreatedAt.Before(*filter.CreatedTo):
		return false
	}
	return true
}

func (s *dlqStore) sorted(newestFirst bool) []domain.Snapshot {
	all := make([]domain.Snapshot, 0, len(s.tasks))
	for _, task := range s.tasks {
		all = append(all, task)
	}
	slices.SortFunc(all, func(a, b domain.Snapshot) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return bytes.Compare(a.ID[:], b.ID[:])
	})
	if newestFirst {
		slices.Reverse(all)
	}
	return all
}

func (s *dlqStore) ListDLQ(_ context.Context, filter ports.TaskFilter) ([]domain.Summary, error) {
	var items []domain.Summary
	for _, task := range s.sorted(true) {
		if !s.matches(task, filter) || len(items) == filter.Limit {
			continue
		}
		if p := filter.After; p != nil && (task.CreatedAt.After(p.CreatedAt) ||
			task.CreatedAt.Equal(p.CreatedAt) && bytes.Compare(task.ID[:], p.ID[:]) >= 0) {
			continue
		}
		items = append(items, domain.Summary{
			ID: task.ID, Type: task.Type, Status: task.Status, Priority: task.Priority, AttemptCount: task.AttemptCount,
			LastError: task.LastError, CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt, FinishedAt: task.FinishedAt,
		})
	}
	return items, nil
}

func (s *dlqStore) ClaimDLQ(_ context.Context, ids []kernel.ID) ([]domain.Snapshot, error) {
	var claimed []domain.Snapshot
	for _, id := range ids {
		if task, found := s.tasks[id]; found && inDLQ(task.Status) {
			claimed = append(claimed, task)
		}
	}
	return claimed, nil
}

func (s *dlqStore) ClaimDLQByFilter(_ context.Context, filter ports.TaskFilter, limit int) ([]domain.Snapshot, error) {
	var claimed []domain.Snapshot
	for _, task := range s.sorted(false) {
		if s.matches(task, filter) && len(claimed) < limit {
			claimed = append(claimed, task)
		}
	}
	return claimed, nil
}

func (s *dlqStore) CountDLQ(_ context.Context, filter ports.TaskFilter) (int, error) {
	count := 0
	for _, task := range s.tasks {
		if s.matches(task, filter) {
			count++
		}
	}
	return count, nil
}

func (s *dlqStore) Exists(_ context.Context, id kernel.ID) (bool, error) {
	_, found := s.tasks[id]
	return found, nil
}

func (s *dlqStore) UpdateStatus(_ context.Context, task domain.Snapshot) error {
	stored := s.tasks[task.ID]
	stored.Status, stored.UpdatedAt, stored.FinishedAt = task.Status, task.UpdatedAt, task.FinishedAt
	s.tasks[task.ID] = stored
	return nil
}

func (s *dlqStore) UpdateRetried(_ context.Context, task domain.Snapshot) error {
	stored := s.tasks[task.ID]
	stored.Status, stored.AttemptCount, stored.UpdatedAt, stored.FinishedAt = task.Status, task.AttemptCount, task.UpdatedAt, task.FinishedAt
	s.tasks[task.ID] = stored
	return nil
}

func (s *dlqStore) Add(_ context.Context, event domain.OutboxEvent) error {
	s.events = append(s.events, event)
	return nil
}

func (s *dlqStore) Record(_ context.Context, entry audit.Entry) error {
	s.recorded++
	if s.failAuditAt == s.recorded {
		return errors.New("the audit log is down")
	}
	s.entries = append(s.entries, entry)
	return nil
}

// WithinTransaction undoes what fn saved when it fails.
func (s *dlqStore) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	tasks := make(map[kernel.ID]domain.Snapshot, len(s.tasks))
	for id, task := range s.tasks {
		tasks[id] = task
	}
	events, entries := slices.Clone(s.events), slices.Clone(s.entries)
	if err := fn(ctx); err != nil {
		s.tasks, s.events, s.entries = tasks, events, entries
		return err
	}
	return nil
}

type dlqFixture struct {
	store *dlqStore
	dlq   *app.DLQ
	logs  *bytes.Buffer
}

func newDLQ() dlqFixture {
	store, logs := newDLQStore(), &bytes.Buffer{}
	return dlqFixture{store: store, logs: logs, dlq: app.NewDLQ(app.DLQConfig{
		Repository: store, Outbox: store, Transactor: store, Audit: store,
		Clock: kerneltest.NewClock(now), IDs: kernel.UUIDv7Generator{}, Logger: slog.New(slog.NewJSONHandler(logs, nil)),
	})}
}

func ids(values ...kernel.ID) *[]string {
	list := make([]string, len(values))
	for i, id := range values {
		list[i] = id.String()
	}
	return &list
}

func byIDs(values ...kernel.ID) app.Selection { return app.Selection{IDs: ids(values...)} }

func byFilter(filter app.DLQFilter) app.Selection { return app.Selection{Filter: &filter} }

func (s *dlqStore) status(id kernel.ID) domain.Status { return s.tasks[id].Status }

// AC-027-01, AC-027-02
func TestAC_027_01_02_ListTheDLQ(t *testing.T) {
	f := newDLQ()
	first := f.store.add(domain.StatusDead, nil)
	f.store.add(domain.StatusSucceeded, nil)
	second := f.store.add(domain.StatusFailed, func(s *domain.Snapshot) { s.Type = "email.send" })
	f.store.add(domain.StatusRetrying, nil)
	third := f.store.add(domain.StatusDead, nil)
	f.store.add(domain.StatusCancelled, nil)

	page, err := f.dlq.List(context.Background(), app.ListRequest{})
	require.NoError(t, err)
	var got []kernel.ID
	for _, item := range page.Items {
		got = append(got, item.ID)
	}
	assert.Equal(t, []kernel.ID{third, second, first}, got, "only failed and dead, newest first")
	assert.Nil(t, page.NextCursor)
	assert.Equal(t, "boom", page.Items[0].LastError)

	limit := 2
	page, err = f.dlq.List(context.Background(), app.ListRequest{Limit: &limit})
	require.NoError(t, err)
	require.Len(t, page.Items, 2)
	require.NotNil(t, page.NextCursor, "a third task was found")
	next, err := f.dlq.List(context.Background(), app.ListRequest{Limit: &limit, Cursor: page.NextCursor})
	require.NoError(t, err)
	require.Len(t, next.Items, 1)
	assert.Equal(t, first, next.Items[0].ID)
	assert.Nil(t, next.NextCursor)

	dead, mail := "dead", "email.send"
	page, err = f.dlq.List(context.Background(), app.ListRequest{Status: &dead})
	require.NoError(t, err)
	assert.Len(t, page.Items, 2)
	page, err = f.dlq.List(context.Background(), app.ListRequest{Type: &mail})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	assert.Equal(t, second, page.Items[0].ID)

	from, to := dlqEpoch.Add(time.Second).Format(time.RFC3339), dlqEpoch.Add(3*time.Second).Format(time.RFC3339)
	page, err = f.dlq.List(context.Background(), app.ListRequest{CreatedFrom: &from, CreatedTo: &to})
	require.NoError(t, err)
	require.Len(t, page.Items, 1, "from is included, to is not")
	assert.Equal(t, second, page.Items[0].ID)

	succeeded, bad, zero := "succeeded", "yesterday", 0
	_, err = f.dlq.List(context.Background(), app.ListRequest{Status: &succeeded, CreatedFrom: &bad, Limit: &zero})
	require.Error(t, err)
	assert.Equal(t, kernel.KindInvalidInput, kernel.KindOf(err))
	assert.ElementsMatch(t, []string{"status", "created_from", "limit"}, fieldNames(t, err))
	empty, err := f.dlq.List(context.Background(), app.ListRequest{Type: ptr("none")})
	require.NoError(t, err)
	assert.Empty(t, empty.Items)
	assert.Nil(t, empty.NextCursor)
}

func ptr[T any](value T) *T { return &value }

func fieldNames(t *testing.T, err error) []string {
	t.Helper()
	var invalid *kernel.Error
	require.ErrorAs(t, err, &invalid)
	names := make([]string, len(invalid.Fields))
	for i, field := range invalid.Fields {
		names[i] = field.Field
	}
	return names
}

// AC-027-03, AC-027-10
func TestAC_027_03_RetryPutsTheTasksBackInTheirQueues(t *testing.T) {
	f := newDLQ()
	dead := f.store.add(domain.StatusDead, nil)
	failed := f.store.add(domain.StatusFailed, nil)

	outcome, err := f.dlq.Retry(context.Background(), byIDs(failed, dead), "admin-1")
	require.NoError(t, err)
	assert.Equal(t, []string{failed.String(), dead.String()}, outcome.Done)
	assert.Empty(t, outcome.Skipped)
	assert.Zero(t, outcome.Remaining)

	for _, id := range []kernel.ID{dead, failed} {
		task := f.store.tasks[id]
		assert.Equal(t, domain.StatusQueued, task.Status)
		assert.Zero(t, task.AttemptCount, "all its retries again (ADR-0085)")
		assert.Equal(t, "boom", task.LastError)
		assert.Nil(t, task.FinishedAt)
		assert.Equal(t, now, task.UpdatedAt)
	}
	require.Len(t, f.store.events, 2)
	for i, id := range []kernel.ID{failed, dead} {
		assert.Equal(t, id, f.store.events[i].TaskID)
		assert.Equal(t, domain.OutboxEnqueue, f.store.events[i].Kind)
	}
	assert.Equal(t, []audit.Entry{
		{Entity: "task", EntityID: failed.String(), Action: "dlq_retry", FromState: "failed", ToState: "queued", Actor: "admin-1", At: now},
		{Entity: "task", EntityID: dead.String(), Action: "dlq_retry", FromState: "dead", ToState: "queued", Actor: "admin-1", At: now},
	}, f.store.entries)
	assert.NotContains(t, f.logs.String(), `"payload"`)
}

// AC-027-05, AC-027-10
func TestAC_027_05_DiscardCancelsTheTasks(t *testing.T) {
	f := newDLQ()
	dead := f.store.add(domain.StatusDead, nil)
	failed := f.store.add(domain.StatusFailed, nil)

	outcome, err := f.dlq.Discard(context.Background(), byIDs(dead, failed), "admin-2")
	require.NoError(t, err)
	assert.Equal(t, []string{dead.String(), failed.String()}, outcome.Done)

	for _, id := range []kernel.ID{dead, failed} {
		task := f.store.tasks[id]
		assert.Equal(t, domain.StatusCancelled, task.Status)
		assert.Equal(t, 6, task.AttemptCount, "a discard does not touch the attempts")
		require.NotNil(t, task.FinishedAt)
	}
	assert.Empty(t, f.store.events, "nothing is published")
	assert.Equal(t, []audit.Entry{
		{Entity: "task", EntityID: dead.String(), Action: "dlq_discard", FromState: "dead", ToState: "cancelled", Actor: "admin-2", At: now},
		{Entity: "task", EntityID: failed.String(), Action: "dlq_discard", FromState: "failed", ToState: "cancelled", Actor: "admin-2", At: now},
	}, f.store.entries)
}

// AC-027-06
func TestAC_027_06_AFilterChangesAtMost500Tasks(t *testing.T) {
	f := newDLQ()
	var all []kernel.ID
	for range 520 {
		all = append(all, f.store.add(domain.StatusDead, nil))
	}
	outcome, err := f.dlq.Retry(context.Background(), byFilter(app.DLQFilter{}), "admin")
	require.NoError(t, err)
	assert.Len(t, outcome.Done, 500)
	assert.Equal(t, 20, outcome.Remaining)
	assert.Empty(t, outcome.Skipped)
	assert.Equal(t, all[:500][499].String(), outcome.Done[499], "the oldest first")
	assert.Equal(t, domain.StatusQueued, f.store.status(all[499]))
	assert.Equal(t, domain.StatusDead, f.store.status(all[500]))

	outcome, err = f.dlq.Retry(context.Background(), byFilter(app.DLQFilter{}), "admin")
	require.NoError(t, err)
	assert.Len(t, outcome.Done, 20)
	assert.Zero(t, outcome.Remaining)

	outcome, err = f.dlq.Retry(context.Background(), byFilter(app.DLQFilter{}), "admin")
	require.NoError(t, err)
	assert.Empty(t, outcome.Done, "nothing is left")
	assert.NotNil(t, outcome.Done, "an empty list, not null")
	assert.Len(t, f.store.events, 520, "each task was retried once")
}

// AC-027-06
func TestAFilterChoosesTheTasks(t *testing.T) {
	f := newDLQ()
	oldDead := f.store.add(domain.StatusDead, nil)
	mail := f.store.add(domain.StatusDead, func(s *domain.Snapshot) { s.Type = "email.send" })
	failed := f.store.add(domain.StatusFailed, nil)
	later := f.store.add(domain.StatusDead, nil)

	status, kind := "dead", "chaos.run"
	to := dlqEpoch.Add(3 * time.Second).Format(time.RFC3339)
	outcome, err := f.dlq.Discard(context.Background(), byFilter(app.DLQFilter{Status: &status, Type: &kind, CreatedTo: &to}), "admin")
	require.NoError(t, err)
	assert.Equal(t, []string{oldDead.String()}, outcome.Done)
	assert.Equal(t, domain.StatusCancelled, f.store.status(oldDead))
	assert.Equal(t, domain.StatusDead, f.store.status(mail), "another type")
	assert.Equal(t, domain.StatusFailed, f.store.status(failed), "another status")
	assert.Equal(t, domain.StatusDead, f.store.status(later), "created after the limit")
	assert.Zero(t, outcome.Remaining, "the tasks left do not fit the filter")
}

// AC-027-07, AC-027-10
func TestAC_027_07_WhatIsNotInTheDLQIsSkipped(t *testing.T) {
	f := newDLQ()
	failed := f.store.add(domain.StatusFailed, nil)
	succeeded := f.store.add(domain.StatusSucceeded, nil)
	queued := f.store.add(domain.StatusQueued, nil)
	unknown := uuid.New()
	selection := app.Selection{IDs: &[]string{
		failed.String(), succeeded.String(), unknown.String(), "not-an-id", failed.String(), queued.String(),
	}}

	outcome, err := f.dlq.Retry(context.Background(), selection, "admin")
	require.NoError(t, err)
	assert.Equal(t, []string{failed.String()}, outcome.Done, "a repeated identifier is changed once")
	assert.Equal(t, []app.Skipped{
		{ID: succeeded.String(), Reason: "not_in_dlq"},
		{ID: unknown.String(), Reason: "not_found"},
		{ID: "not-an-id", Reason: "not_found"},
		{ID: queued.String(), Reason: "not_in_dlq"},
	}, outcome.Skipped)
	assert.Len(t, f.store.entries, 1, "a skipped task has no audit entry")
	assert.Len(t, f.store.events, 1)

	again, err := f.dlq.Retry(context.Background(), selection, "admin")
	require.NoError(t, err)
	assert.Empty(t, again.Done, "a repeated call changes nothing")
	assert.Len(t, again.Skipped, 5)
	assert.Len(t, f.store.entries, 1)
}

// AC-027-08
func TestAC_027_08_InvalidSelectionsChangeNothing(t *testing.T) {
	f := newDLQ()
	id := f.store.add(domain.StatusDead, nil)
	tooMany := make([]string, 501)
	for i := range tooMany {
		tooMany[i] = uuid.New().String()
	}
	succeeded, bad := "succeeded", "yesterday"
	cases := map[string]struct {
		selection app.Selection
		fields    []string
	}{
		"both":         {app.Selection{IDs: ids(id), Filter: &app.DLQFilter{}}, []string{"ids", "filter"}},
		"neither":      {app.Selection{}, []string{"ids", "filter"}},
		"no ids":       {app.Selection{IDs: &[]string{}}, []string{"ids"}},
		"too many ids": {app.Selection{IDs: &tooMany}, []string{"ids"}},
		// A null in the JSON array arrives as an empty identifier.
		"empty id":      {app.Selection{IDs: &[]string{id.String(), ""}}, []string{"ids"}},
		"wrong status":  {byFilter(app.DLQFilter{Status: &succeeded}), []string{"filter.status"}},
		"wrong times":   {byFilter(app.DLQFilter{CreatedFrom: &bad, CreatedTo: &bad}), []string{"filter.created_from", "filter.created_to"}},
		"empty type":    {byFilter(app.DLQFilter{Type: ptr("")}), []string{"filter.type"}},
		"inverted time": {byFilter(app.DLQFilter{CreatedFrom: ptr("2026-12-02T00:00:00Z"), CreatedTo: ptr("2026-12-01T00:00:00Z")}), []string{"filter.created_from"}},
	}
	for name, c := range cases {
		for action, call := range map[string]func(context.Context, app.Selection, string) (app.Outcome, error){
			"retry": f.dlq.Retry, "discard": f.dlq.Discard,
		} {
			_, err := call(context.Background(), c.selection, "admin")
			require.Error(t, err, name+" "+action)
			assert.Equal(t, kernel.KindInvalidInput, kernel.KindOf(err), name+" "+action)
			assert.ElementsMatch(t, c.fields, fieldNames(t, err), name+" "+action)
		}
	}
	assert.Equal(t, domain.StatusDead, f.store.status(id))
	assert.Empty(t, f.store.events)
	assert.Empty(t, f.store.entries)

	exactly := tooMany[:500]
	outcome, err := f.dlq.Retry(context.Background(), app.Selection{IDs: &exactly}, "admin")
	require.NoError(t, err, "500 identifiers are allowed")
	assert.Len(t, outcome.Skipped, 500)
}

// AC-027-12
func TestAC_027_12_AFailureLeavesNothingHalfSaved(t *testing.T) {
	f := newDLQ()
	first := f.store.add(domain.StatusDead, nil)
	second := f.store.add(domain.StatusDead, nil)
	f.store.failAuditAt = 2

	_, err := f.dlq.Retry(context.Background(), byIDs(first, second), "admin")
	require.Error(t, err)

	assert.Equal(t, domain.StatusQueued, f.store.status(first), "what was finished stays finished")
	assert.Equal(t, domain.StatusDead, f.store.status(second), "the failed task is untouched")
	assert.Equal(t, 6, f.store.tasks[second].AttemptCount)
	require.Len(t, f.store.events, 1)
	assert.Equal(t, first, f.store.events[0].TaskID)
	assert.Len(t, f.store.entries, 1)

	f.store.failAuditAt = 0
	outcome, err := f.dlq.Retry(context.Background(), byIDs(first, second), "admin")
	require.NoError(t, err)
	assert.Equal(t, []string{second.String()}, outcome.Done)
	assert.Equal(t, []app.Skipped{{ID: first.String(), Reason: "not_in_dlq"}}, outcome.Skipped)
}
