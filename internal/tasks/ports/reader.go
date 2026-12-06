package ports

import (
	"context"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

// Position is where a list continues: after the task with this creation time and identifier.
type Position struct {
	CreatedAt time.Time
	ID        kernel.ID
}

// TaskFilter selects tasks. A nil field does not filter. CreatedFrom is included, CreatedTo is not.
type TaskFilter struct {
	Status      *domain.Status
	Type        *string
	Priority    *domain.Priority
	CreatedFrom *time.Time
	CreatedTo   *time.Time
	After       *Position
	Limit       int
}

// TaskReader reads tasks.
type TaskReader interface {
	Get(ctx context.Context, id kernel.ID) (domain.Snapshot, bool, error)
	Exists(ctx context.Context, id kernel.ID) (bool, error)
	// List returns at most filter.Limit tasks, from the newest to the oldest.
	List(ctx context.Context, filter TaskFilter) ([]domain.Summary, error)
}
