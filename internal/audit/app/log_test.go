package app_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/audit/app"
	"github.com/Morraban-Grid/aion-grid/internal/audit/domain"
	"github.com/Morraban-Grid/aion-grid/internal/audit/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

type reader struct {
	entries []domain.Entry
	filter  domain.Filter
	after   *ports.Position
	limit   int
	err     error
}

func (r *reader) List(_ context.Context, filter domain.Filter, after *ports.Position, limit int) ([]domain.Entry, error) {
	r.filter, r.after, r.limit = filter, after, limit
	if r.err != nil {
		return nil, r.err
	}
	return r.entries[:min(limit, len(r.entries))], nil
}

func someEntries(n int) []domain.Entry {
	at := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	out := make([]domain.Entry, n)
	for i := range out {
		out[i] = domain.Entry{ID: uuid.New(), Entity: "task", At: at.Add(-time.Duration(i) * time.Second)}
	}
	return out
}

func fields(t *testing.T, err error) []string {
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

func TestAC_032_03_PageAndCursor(t *testing.T) {
	r := &reader{entries: someEntries(5)}
	log := app.NewLog(r)
	page, err := log.List(t.Context(), app.ListRequest{Limit: 2})
	require.NoError(t, err)
	assert.Len(t, page.Items, 2)
	assert.Equal(t, 3, r.limit, "one more row says whether there is a next page")
	require.NotEmpty(t, page.NextCursor)

	_, err = log.List(t.Context(), app.ListRequest{Limit: 2, Cursor: page.NextCursor})
	require.NoError(t, err)
	require.NotNil(t, r.after)
	assert.Equal(t, page.Items[1].ID, r.after.ID)
	assert.Equal(t, page.Items[1].At, r.after.At)

	last, err := log.List(t.Context(), app.ListRequest{Limit: 5})
	require.NoError(t, err)
	assert.Empty(t, last.NextCursor)
	def, err := log.List(t.Context(), app.ListRequest{})
	require.NoError(t, err)
	assert.Len(t, def.Items, 5)
	assert.Equal(t, 51, r.limit)
}

func TestAC_032_03_InvalidPages(t *testing.T) {
	log := app.NewLog(&reader{})
	for _, limit := range []int{-1, 201} {
		_, err := log.List(t.Context(), app.ListRequest{Limit: limit})
		assert.Equal(t, []string{"limit"}, fields(t, err))
	}
	for _, cursor := range []string{"-", "%%%", "bm9wZQ"} {
		_, err := log.List(t.Context(), app.ListRequest{Cursor: cursor})
		assert.Equal(t, []string{"cursor"}, fields(t, err), cursor)
	}
}

func TestAC_032_02_FiltersAreHandedOver(t *testing.T) {
	r := &reader{}
	log := app.NewLog(r)
	entity, from, to := "task", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	_, err := log.List(t.Context(), app.ListRequest{Filter: domain.Filter{Entity: &entity, From: &from, To: &to}})
	require.NoError(t, err)
	assert.Equal(t, &entity, r.filter.Entity)
	assert.Equal(t, &from, r.filter.From)

	empty := ""
	_, err = log.List(t.Context(), app.ListRequest{Filter: domain.Filter{Actor: &empty, From: &to, To: &from}})
	assert.ElementsMatch(t, []string{"actor", "from"}, fields(t, err))
}

func TestAC_032_05_ReaderErrorsAreNotHidden(t *testing.T) {
	_, err := app.NewLog(&reader{err: assert.AnError}).List(t.Context(), app.ListRequest{})
	assert.ErrorIs(t, err, assert.AnError)
}
