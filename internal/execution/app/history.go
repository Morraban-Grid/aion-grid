package app

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// History reads what happened to a task.
type History struct{ repository ports.Repository }

// NewHistory returns a history on the repository.
func NewHistory(repository ports.Repository) *History { return &History{repository: repository} }

// ListByTask returns the executions of a task, from the first attempt to the last.
func (h *History) ListByTask(ctx context.Context, taskID kernel.ID) ([]domain.Execution, error) {
	return h.repository.ListByTask(ctx, taskID)
}
