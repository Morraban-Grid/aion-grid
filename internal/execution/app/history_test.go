package app_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

type repository struct {
	taskID kernel.ID
	result []domain.Execution
	err    error
}

func (r *repository) ListByTask(_ context.Context, taskID kernel.ID) ([]domain.Execution, error) {
	r.taskID = taskID
	return r.result, r.err
}

// AC-013-08
func TestHistory(t *testing.T) {
	task := uuid.NewV7()
	want := []domain.Execution{{ID: uuid.NewV7(), TaskID: task, AttemptNumber: 1, StartedAt: time.Now()}}
	repo := &repository{result: want}

	got, err := app.NewHistory(repo).ListByTask(context.Background(), task)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.Equal(t, task, repo.taskID)

	boom := errors.New("boom")
	_, err = app.NewHistory(&repository{err: boom}).ListByTask(context.Background(), task)
	assert.ErrorIs(t, err, boom)
}
