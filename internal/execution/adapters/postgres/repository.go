// Package postgres reads the executions from PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Morraban-Grid/aion-grid/internal/execution/adapters/postgres/sqlcgen"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/database"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Repository is the PostgreSQL execution repository.
type Repository struct{ pool *pgxpool.Pool }

// NewRepository returns a repository on the pool.
func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// ListByTask returns the executions of a task, from the first attempt to the last.
func (r *Repository) ListByTask(ctx context.Context, taskID kernel.ID) ([]domain.Execution, error) {
	rows, err := sqlcgen.New(database.Conn(ctx, r.pool)).ListExecutions(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("list executions: %w", err)
	}
	executions := make([]domain.Execution, len(rows))
	for i, row := range rows {
		executions[i] = domain.Execution{
			ID:            row.ID,
			TaskID:        row.TaskID,
			AttemptNumber: int(row.AttemptNumber),
			WorkerID:      row.WorkerID,
			StartedAt:     row.StartedAt.Time.UTC(),
			FinishedAt:    utc(row.FinishedAt),
			Outcome:       row.Outcome.String,
			Error:         row.Error.String,
		}
	}
	return executions, nil
}

func utc(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	at := value.Time.UTC()
	return &at
}
