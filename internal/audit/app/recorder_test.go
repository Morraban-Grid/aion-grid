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
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel/kerneltest"
)

type entries []domain.Entry

func (e *entries) Append(_ context.Context, entry domain.Entry) error {
	*e = append(*e, entry)
	return nil
}

// AC-012-02
func TestRecord(t *testing.T) {
	var stored entries
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	id := uuid.NewV7()
	recorder := app.NewRecorder(&stored, kerneltest.NewClock(now), kerneltest.NewIDs(id, uuid.NewV7()))

	require.NoError(t, recorder.Record(context.Background(), domain.Entry{Action: "submit"}))
	earlier := now.Add(-time.Hour)
	require.NoError(t, recorder.Record(context.Background(), domain.Entry{At: earlier}))

	require.Len(t, stored, 2)
	assert.Equal(t, domain.Entry{ID: id, Action: "submit", At: now}, stored[0])
	assert.Equal(t, earlier, stored[1].At)
}
