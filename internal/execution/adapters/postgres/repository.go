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

// Register inserts the worker, or replaces its row when the id exists.
func (r *Repository) Register(ctx context.Context, worker domain.Worker) error {
	if worker.Concurrency > math.MaxInt32 || worker.RunningCount > math.MaxInt32 {
		return errors.New("register worker: a number does not fit")
	}
	err := r.queries(ctx).UpsertWorker(ctx, sqlcgen.UpsertWorkerParams{
		ID: worker.ID, Runtime: worker.Runtime, Hostname: worker.Host, Queues: worker.Queues,
		Concurrency:     int32(worker.Concurrency), //nolint:gosec // checked above
		Status:          string(worker.Status),
		LastHeartbeatAt: pgtype.Timestamptz{Time: worker.LastHeartbeatAt, Valid: true},
		RunningCount:    int32(worker.RunningCount), //nolint:gosec // checked above
		StartedAt:       pgtype.Timestamptz{Time: worker.StartedAt, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("register worker: %w", err)
	}
	return nil
}

// Beat stores a heartbeat and returns the status that the worker had.
func (r *Repository) Beat(ctx context.Context, id kernel.ID, status domain.WorkerStatus, at time.Time,
	running int) (domain.WorkerStatus, bool, error) {
	if running > math.MaxInt32 {
		return "", false, errors.New("heartbeat: the running count does not fit")
	}
	previous, err := r.queries(ctx).BeatWorker(ctx, sqlcgen.BeatWorkerParams{
		ID: id, Status: string(status), LastHeartbeatAt: pgtype.Timestamptz{Time: at, Valid: true},
		RunningCount: int32(running), //nolint:gosec // checked above
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("heartbeat: %w", err)
	}
	return domain.WorkerStatus(previous), true, nil
}

// SetStatus stores a status of a worker.
func (r *Repository) SetStatus(ctx context.Context, id kernel.ID, status domain.WorkerStatus, at time.Time, running int) error {
	if running > math.MaxInt32 {
		return errors.New("set worker status: the running count does not fit")
	}
	err := r.queries(ctx).SetWorkerStatus(ctx, sqlcgen.SetWorkerStatusParams{
		ID: id, Status: string(status), LastHeartbeatAt: pgtype.Timestamptz{Time: at, Valid: true},
		RunningCount: int32(running), //nolint:gosec // checked above
	})
	if err != nil {
		return fmt.Errorf("set worker status: %w", err)
	}
	return nil
}

// MarkLost makes lost the workers whose last heartbeat is too old.
func (r *Repository) MarkLost(ctx context.Context, before time.Time) ([]domain.LostWorker, error) {
	rows, err := r.queries(ctx).MarkWorkersLost(ctx, pgtype.Timestamptz{Time: before, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("mark lost workers: %w", err)
	}
	lost := make([]domain.LostWorker, len(rows))
	for i, row := range rows {
		lost[i] = domain.LostWorker{ID: row.ID, LastHeartbeatAt: row.LastHeartbeatAt.Time.UTC()}
	}
	return lost, nil
}

// DeleteOlder deletes the lost and stopped workers that were last heard before the instant.
func (r *Repository) DeleteOlder(ctx context.Context, before time.Time) (int, error) {
	n, err := r.queries(ctx).DeleteOldWorkers(ctx, pgtype.Timestamptz{Time: before, Valid: true})
	if err != nil {
		return 0, fmt.Errorf("delete old workers: %w", err)
	}
	return int(n), nil
}
