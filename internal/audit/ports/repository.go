package ports

import (
	"context"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/audit/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Repository stores audit entries. It joins the transaction of the context (ADR-0091).
type Repository interface {
	Append(ctx context.Context, entry domain.Entry) error
}

// Position is where a page of entries starts: after the entry with this time and ID.
type Position struct {
	At time.Time
	ID kernel.ID
}

// Reader lists audit entries.
type Reader interface {
	// List returns up to limit entries, newest first, that match the filter and come after the position.
	List(ctx context.Context, filter domain.Filter, after *Position, limit int) ([]domain.Entry, error)
}

// Purger deletes old audit entries (ADR-0118).
type Purger interface {
	// DeleteBefore deletes up to limit entries older than the time and returns how many.
	DeleteBefore(ctx context.Context, before time.Time, limit int) (int, error)
}
