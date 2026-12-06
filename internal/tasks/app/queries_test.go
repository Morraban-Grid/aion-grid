package app_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// reader returns tasks newest first and records the filter it was given.
type reader struct {
	tasks  []domain.Summary
	filter ports.TaskFilter
	err    error
}

func (r *reader) Get(_ context.Context, id kernel.ID) (domain.Snapshot, bool, error) {
	for _, task := range r.tasks {
		if task.ID == id {
			return domain.Snapshot{ID: id}, true, r.err
		}
	}
	return domain.Snapshot{}, false, r.err
}

func (r *reader) Exists(_ context.Context, id kernel.ID) (bool, error) {
	_, found, err := r.Get(context.Background(), id)
	return found, err
}

func (r *reader) List(_ context.Context, filter ports.TaskFilter) ([]domain.Summary, error) {
	r.filter = filter
	if r.err != nil {
		return nil, r.err
	}
	items := r.tasks
	if filter.After != nil {
		items = slices.DeleteFunc(slices.Clone(items), func(task domain.Summary) bool {
			earlier := task.CreatedAt.Before(filter.After.CreatedAt)
			tied := task.CreatedAt.Equal(filter.After.CreatedAt) && task.ID.String() < filter.After.ID.String()
			return !earlier && !tied
		})
	}
	return items[:min(len(items), filter.Limit)], nil
}

type executions struct {
	list []execution.Execution
	err  error
}

func (e executions) ListByTask(context.Context, kernel.ID) ([]execution.Execution, error) {
	return e.list, e.err
}

func newQueries(r *reader, e executions) *app.Queries { return app.NewQueries(r, e) }

// summaries makes n tasks, newest first, one second apart.
func summaries(n int) []domain.Summary {
	list := make([]domain.Summary, n)
	for i := range list {
		list[i] = domain.Summary{ID: uuid.NewV7(), Type: "chaos.run", CreatedAt: now.Add(-time.Duration(i) * time.Second)}
	}
	return list
}

func text(value string) *string { return &value }

// AC-013-06
func TestAC_013_06_InvalidQuery(t *testing.T) {
	queries := newQueries(&reader{}, executions{})
	zero, big := 0, 201
	for name, tt := range map[string]struct {
		request app.ListRequest
		want    []string
	}{
		"status":        {app.ListRequest{Status: text("done")}, []string{"status"}},
		"empty status":  {app.ListRequest{Status: text("")}, []string{"status"}},
		"priority":      {app.ListRequest{Priority: text("urgent")}, []string{"priority"}},
		"empty type":    {app.ListRequest{Type: text("")}, []string{"type"}},
		"NUL in type":   {app.ListRequest{Type: text("a\x00b")}, []string{"type"}},
		"bad UTF-8":     {app.ListRequest{Type: text("a\xffb")}, []string{"type"}},
		"from":          {app.ListRequest{CreatedFrom: text("yesterday")}, []string{"created_from"}},
		"to":            {app.ListRequest{CreatedTo: text("2026-13-01T00:00:00Z")}, []string{"created_to"}},
		"limit zero":    {app.ListRequest{Limit: &zero}, []string{"limit"}},
		"limit big":     {app.ListRequest{Limit: &big}, []string{"limit"}},
		"cursor":        {app.ListRequest{Cursor: text("s3cr3t")}, []string{"cursor"}},
		"empty cursor":  {app.ListRequest{Cursor: text("")}, []string{"cursor"}},
		"from after to": {app.ListRequest{CreatedFrom: text("2026-12-02T00:00:00Z"), CreatedTo: text("2026-12-01T00:00:00Z")}, []string{"created_from"}},
		"everything": {app.ListRequest{
			Status: text("x"), Priority: text("x"), CreatedFrom: text("x"), CreatedTo: text("x"), Limit: &zero, Cursor: text("x"),
		}, []string{"status", "priority", "created_from", "created_to", "limit", "cursor"}},
	} {
		_, err := queries.List(context.Background(), tt.request)
		assert.Equal(t, tt.want, fields(t, err), name)
	}
}

func TestListAcceptsEveryFilter(t *testing.T) {
	r := &reader{}
	from, to := "2026-12-01T00:00:00+02:00", "2026-12-02T00:00:00z"
	_, err := newQueries(r, executions{}).List(context.Background(), app.ListRequest{
		Status: text("queued"), Type: text("chaos.run"), Priority: text("low"), CreatedFrom: &from, CreatedTo: &to,
	})
	require.NoError(t, err)
	assert.Equal(t, domain.StatusQueued, *r.filter.Status)
	assert.Equal(t, "chaos.run", *r.filter.Type)
	assert.Equal(t, domain.PriorityLow, *r.filter.Priority)
	assert.Equal(t, time.Date(2026, 11, 30, 22, 0, 0, 0, time.UTC), *r.filter.CreatedFrom)
	assert.Equal(t, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), *r.filter.CreatedTo)
	assert.Equal(t, 51, r.filter.Limit, "one more than the default page, to know if there is a next one")
}

// AC-013-04
func TestListPageLogic(t *testing.T) {
	r := &reader{tasks: summaries(7)}
	queries := newQueries(r, executions{})
	limit := 3

	var seen []kernel.ID
	var cursor *string
	for pages := 1; ; pages++ {
		require.LessOrEqual(t, pages, 3)
		page, err := queries.List(context.Background(), app.ListRequest{Limit: &limit, Cursor: cursor})
		require.NoError(t, err)
		for _, item := range page.Items {
			seen = append(seen, item.ID)
		}
		if page.NextCursor == nil {
			assert.Len(t, page.Items, 1, "last page")
			break
		}
		require.Len(t, page.Items, 3)
		cursor = page.NextCursor
	}
	var want []kernel.ID
	for _, task := range r.tasks {
		want = append(want, task.ID)
	}
	assert.Equal(t, want, seen)

	// A page that ends exactly with the list has no next page.
	r.tasks = summaries(3)
	page, err := queries.List(context.Background(), app.ListRequest{Limit: &limit})
	require.NoError(t, err)
	assert.Len(t, page.Items, 3)
	assert.Nil(t, page.NextCursor)

	r.tasks = nil
	page, err = queries.List(context.Background(), app.ListRequest{})
	require.NoError(t, err)
	assert.Empty(t, page.Items)
	assert.NotNil(t, page.Items, "an empty list is [], not null")
	assert.Nil(t, page.NextCursor)
}

func TestQueriesPassFailures(t *testing.T) {
	boom := errors.New("boom")
	queries := newQueries(&reader{err: boom}, executions{})
	_, err := queries.List(context.Background(), app.ListRequest{})
	assert.ErrorIs(t, err, boom)
	_, err = queries.Get(context.Background(), uuid.NewV7())
	assert.ErrorIs(t, err, boom)
	_, err = queries.Executions(context.Background(), uuid.NewV7())
	assert.ErrorIs(t, err, boom)
}

// AC-013-02, AC-013-08
func TestQueriesNotFound(t *testing.T) {
	r := &reader{tasks: summaries(1)}
	queries := newQueries(r, executions{list: []execution.Execution{{AttemptNumber: 1}}})

	_, err := queries.Get(context.Background(), uuid.NewV7())
	assert.Equal(t, kernel.KindNotFound, kernel.KindOf(err))
	_, err = queries.Executions(context.Background(), uuid.NewV7())
	assert.Equal(t, kernel.KindNotFound, kernel.KindOf(err))

	task, err := queries.Get(context.Background(), r.tasks[0].ID)
	require.NoError(t, err)
	assert.Equal(t, r.tasks[0].ID, task.ID)
	list, err := queries.Executions(context.Background(), r.tasks[0].ID)
	require.NoError(t, err)
	assert.Len(t, list, 1)
}
