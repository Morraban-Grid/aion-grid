package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// fakeLister serves workers that are already sorted newest first, and remembers what it was asked.
type fakeLister struct {
	workers []domain.Worker
	filter  domain.WorkerFilter
	after   *ports.WorkerPosition
	limit   int
	err     error
}

func (f *fakeLister) List(_ context.Context, filter domain.WorkerFilter, after *ports.WorkerPosition, limit int) ([]domain.Worker, error) {
	f.filter, f.after, f.limit = filter, after, limit
	if f.err != nil {
		return nil, f.err
	}
	var out []domain.Worker
	for _, worker := range f.workers {
		older := after == nil || worker.StartedAt.Before(after.StartedAt) ||
			worker.StartedAt.Equal(after.StartedAt) && worker.ID.String() < after.ID.String()
		if !older {
			continue
		}
		out = append(out, worker)
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func workersAt(n int) []domain.Worker {
	base := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	ids := kernel.UUIDv7Generator{}
	var workers []domain.Worker
	for i := range n {
		workers = append(workers, domain.Worker{ID: ids.NewID(), Runtime: "go", StartedAt: base.Add(-time.Duration(i) * time.Minute)})
	}
	return workers
}

func text(value string) *string { return &value }

// AC-033-09, AC-033-10
func TestAC_033_10_PagesFollowEachOther(t *testing.T) {
	lister := &fakeLister{workers: workersAt(5)}
	workers := app.NewWorkers(lister)
	first, err := workers.List(context.Background(), app.WorkersRequest{Limit: 2})
	require.NoError(t, err)
	require.Len(t, first.Items, 2)
	assert.Equal(t, 3, lister.limit, "asks for one more to know if there is a next page")
	require.NotEmpty(t, first.NextCursor)

	second, err := workers.List(context.Background(), app.WorkersRequest{Limit: 2, Cursor: first.NextCursor})
	require.NoError(t, err)
	require.Len(t, second.Items, 2)
	assert.NotEqual(t, first.Items[1].ID, second.Items[0].ID)

	third, err := workers.List(context.Background(), app.WorkersRequest{Limit: 2, Cursor: second.NextCursor})
	require.NoError(t, err)
	assert.Len(t, third.Items, 1)
	assert.Empty(t, third.NextCursor)
}

// AC-033-10
func TestAC_033_10_DefaultLimitAndFilters(t *testing.T) {
	lister := &fakeLister{workers: workersAt(1)}
	workers := app.NewWorkers(lister)
	_, err := workers.List(context.Background(), app.WorkersRequest{Status: text("lost"), Runtime: text("python")})
	require.NoError(t, err)
	assert.Equal(t, 51, lister.limit, "the default is 50")
	assert.Equal(t, domain.WorkerFilter{Status: text("lost"), Runtime: text("python")}, lister.filter)
	assert.Nil(t, lister.after)
}

// AC-033-10: every wrong field is named.
func TestAC_033_10_InvalidRequests(t *testing.T) {
	workers := app.NewWorkers(&fakeLister{})
	for name, request := range map[string]struct {
		request app.WorkersRequest
		fields  []string
	}{
		"status":     {app.WorkersRequest{Status: text("sleeping")}, []string{"status"}},
		"runtime":    {app.WorkersRequest{Runtime: text("rust")}, []string{"runtime"}},
		"empty":      {app.WorkersRequest{Status: text(""), Runtime: text("")}, []string{"status", "runtime"}},
		"low limit":  {app.WorkersRequest{Limit: -1}, []string{"limit"}},
		"high limit": {app.WorkersRequest{Limit: 201}, []string{"limit"}},
		"cursor":     {app.WorkersRequest{Cursor: "not-a-cursor"}, []string{"cursor"}},
		"all":        {app.WorkersRequest{Status: text("x"), Runtime: text("y"), Limit: 999}, []string{"status", "runtime", "limit"}},
	} {
		_, err := workers.List(context.Background(), request.request)
		require.Error(t, err, name)
		assert.Equal(t, kernel.KindInvalidInput, kernel.KindOf(err), name)
		var got []string
		var problem *kernel.Error
		require.ErrorAs(t, err, &problem, name)
		for _, field := range problem.Fields {
			got = append(got, field.Field)
		}
		assert.ElementsMatch(t, request.fields, got, name)
	}
}

// AC-033-12: a database error is not hidden.
func TestAC_033_12_ListerErrors(t *testing.T) {
	_, err := app.NewWorkers(&fakeLister{err: context.DeadlineExceeded}).List(context.Background(), app.WorkersRequest{})
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
