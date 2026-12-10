// Package postgres stores the executions in PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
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

func (r *Repository) queries(ctx context.Context) *sqlcgen.Queries {
	return sqlcgen.New(database.Conn(ctx, r.pool))
}

// Open stores an attempt that is running.
func (r *Repository) Open(ctx context.Context, execution domain.Execution) error {
	if execution.AttemptNumber > math.MaxInt32 {
		return errors.New("open execution: the attempt number does not fit")
	}
	err := r.queries(ctx).OpenExecution(ctx, sqlcgen.OpenExecutionParams{
		ID: execution.ID, TaskID: execution.TaskID,
		AttemptNumber: int32(execution.AttemptNumber), //nolint:gosec // checked above
		WorkerID:      execution.WorkerID,
		StartedAt:     pgtype.Timestamptz{Time: execution.StartedAt, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("open execution: %w", err)
	}
	return nil
}

// Close records how an attempt ended.
func (r *Repository) Close(ctx context.Context, id kernel.ID, outcome, message string, at time.Time) error {
	err := r.queries(ctx).CloseExecution(ctx, sqlcgen.CloseExecutionParams{
		ID: id, Outcome: pgtype.Text{String: outcome, Valid: true}, Error: pgtype.Text{String: message, Valid: message != ""},
		FinishedAt: pgtype.Timestamptz{Time: at, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("close execution: %w", err)
	}
	return nil
}

// FindOpen returns the attempt of a task that has not ended, if there is one.
func (r *Repository) FindOpen(ctx context.Context, taskID kernel.ID) (domain.Execution, bool, error) {
	row, err := r.queries(ctx).FindOpenExecution(ctx, taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Execution{}, false, nil
	}
	if err != nil {
		return domain.Execution{}, false, fmt.Errorf("find the open execution: %w", err)
	}
	return domain.Execution{
		ID: row.ID, TaskID: row.TaskID, AttemptNumber: int(row.AttemptNumber), WorkerID: row.WorkerID,
		StartedAt: row.StartedAt.Time.UTC(),
	}, true, nil
}

// Count returns how many attempts a task has had.
func (r *Repository) Count(ctx context.Context, taskID kernel.ID) (int, error) {
	n, err := r.queries(ctx).CountExecutions(ctx, taskID)
	if err != nil {
		return 0, fmt.Errorf("count executions: %w", err)
	}
	return int(n), nil
}
