package postgres

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/postgres/sqlcgen"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// ListDLQ returns the failed and dead tasks that fit the filter, newest first.
func (r *Repository) ListDLQ(ctx context.Context, filter ports.TaskFilter) ([]domain.Summary, error) {
	params := sqlcgen.ListDLQParams{
		Status:      optionalText(string(valueOr(filter.Status, ""))),
		Type:        optionalText(valueOr(filter.Type, "")),
		CreatedFrom: optionalTime(filter.CreatedFrom),
		CreatedTo:   optionalTime(filter.CreatedTo),
		PageSize:    int32(min(filter.Limit, math.MaxInt32)), //nolint:gosec // limited above
	}
	if filter.After != nil {
		params.AfterCreatedAt = timestamp(filter.After.CreatedAt)
		params.AfterID = pgtype.UUID{Bytes: filter.After.ID, Valid: true}
	}
	rows, err := r.queries(ctx).ListDLQ(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list the dead letter queue: %w", err)
	}
	items := make([]domain.Summary, len(rows))
	for i, row := range rows {
		items[i] = domain.Summary{
			ID:           row.ID,
			Type:         row.Type,
			Status:       domain.Status(row.Status),
			Priority:     domain.Priority(row.Priority),
			AttemptCount: int(row.AttemptCount),
			LastError:    row.LastError.String,
			ProcessAt:    utc(row.ProcessAt),
			CreatedAt:    row.CreatedAt.Time.UTC(),
			UpdatedAt:    row.UpdatedAt.Time.UTC(),
			FinishedAt:   utc(row.FinishedAt),
		}
	}
	return items, nil
}

// ClaimDLQ returns the tasks of the dead letter queue among the identifiers, locked.
func (r *Repository) ClaimDLQ(ctx context.Context, ids []kernel.ID) ([]domain.Snapshot, error) {
	rows, err := r.queries(ctx).ClaimDLQByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("claim dead letter queue tasks: %w", err)
	}
	return snapshotsOf(rows)
}

// ClaimDLQByFilter returns up to limit tasks of the dead letter queue that fit the filter, locked.
func (r *Repository) ClaimDLQByFilter(ctx context.Context, filter ports.TaskFilter, limit int) ([]domain.Snapshot, error) {
	if limit < 1 || limit > math.MaxInt32 {
		return nil, errors.New("claim dead letter queue tasks: the limit does not fit")
	}
	rows, err := r.queries(ctx).ClaimDLQByFilter(ctx, sqlcgen.ClaimDLQByFilterParams{
		Status:      optionalText(string(valueOr(filter.Status, ""))),
		Type:        optionalText(valueOr(filter.Type, "")),
		CreatedFrom: optionalTime(filter.CreatedFrom),
		CreatedTo:   optionalTime(filter.CreatedTo),
		ClaimSize:   int32(limit), //nolint:gosec // checked above
	})
	if err != nil {
		return nil, fmt.Errorf("claim dead letter queue tasks: %w", err)
	}
	return snapshotsOf(rows)
}

// CountDLQ returns how many tasks of the dead letter queue fit the filter.
func (r *Repository) CountDLQ(ctx context.Context, filter ports.TaskFilter) (int, error) {
	count, err := r.queries(ctx).CountDLQ(ctx, sqlcgen.CountDLQParams{
		Status:      optionalText(string(valueOr(filter.Status, ""))),
		Type:        optionalText(valueOr(filter.Type, "")),
		CreatedFrom: optionalTime(filter.CreatedFrom),
		CreatedTo:   optionalTime(filter.CreatedTo),
	})
	if err != nil {
		return 0, fmt.Errorf("count dead letter queue tasks: %w", err)
	}
	return int(count), nil
}

// UpdateRetried stores a task that was retried from the dead letter queue.
func (r *Repository) UpdateRetried(ctx context.Context, task domain.Snapshot) error {
	if task.AttemptCount > math.MaxInt32 {
		return errors.New("update task: the attempt count does not fit")
	}
	err := r.queries(ctx).UpdateTaskRetried(ctx, sqlcgen.UpdateTaskRetriedParams{
		ID: task.ID, Status: string(task.Status),
		AttemptCount: int32(task.AttemptCount), //nolint:gosec // checked above
		UpdatedAt:    timestamp(task.UpdatedAt), FinishedAt: optionalTime(task.FinishedAt),
	})
	if err != nil {
		return fmt.Errorf("update retried task: %w", err)
	}
	return nil
}

func snapshotsOf(rows []sqlcgen.Task) ([]domain.Snapshot, error) {
	tasks := make([]domain.Snapshot, len(rows))
	for i, row := range rows {
		task, err := snapshotOf(row)
		if err != nil {
			return nil, err
		}
		tasks[i] = task
	}
	return tasks, nil
}
