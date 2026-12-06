package ports

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/audit/domain"
)

// Repository stores audit entries. It joins the transaction of the context (ADR-0091).
type Repository interface {
	Append(ctx context.Context, entry domain.Entry) error
}
