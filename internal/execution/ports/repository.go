package ports

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Repository reads the executions.
type Repository interface {
	// ListByTask returns the executions of a task, from the first attempt to the last.
	ListByTask(ctx context.Context, taskID kernel.ID) ([]domain.Execution, error)
}
