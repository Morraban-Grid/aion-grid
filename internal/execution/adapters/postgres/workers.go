package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Morraban-Grid/aion-grid/internal/execution/adapters/postgres/sqlcgen"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
)

// List returns the workers that match the filter, newest start first.
func (r *Repository) List(ctx context.Context, filter domain.WorkerFilter, after *ports.WorkerPosition, limit int) ([]domain.Worker, error) {
	text := func(value *string) pgtype.Text {
		if value == nil {
			return pgtype.Text{}
		}
		return pgtype.Text{String: *value, Valid: true}
	}
	params := sqlcgen.ListWorkersParams{Status: text(filter.Status), Runtime: text(filter.Runtime), PageSize: int32(min(limit, 1000))} //nolint:gosec // bounded by min
	if after != nil {
		params.HasAfter, params.AfterAt, params.AfterID = true, pgtype.Timestamptz{Time: after.StartedAt, Valid: true}, after.ID
	}
	rows, err := r.queries(ctx).ListWorkers(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list workers: %w", err)
	}
	workers := make([]domain.Worker, len(rows))
	for i, row := range rows {
		workers[i] = domain.Worker{
			ID: row.ID, Runtime: row.Runtime, Host: row.Hostname, Queues: row.Queues, Concurrency: int(row.Concurrency),
			Status: domain.WorkerStatus(row.Status), LastHeartbeatAt: row.LastHeartbeatAt.Time.UTC(),
			RunningCount: int(row.RunningCount), StartedAt: row.StartedAt.Time.UTC(),
		}
	}
	return workers, nil
}

// CountWorkers returns how many workers there are of each runtime and status.
func (r *Repository) CountWorkers(ctx context.Context) (map[[2]string]int, error) {
	rows, err := r.queries(ctx).CountWorkers(ctx)
	if err != nil {
		return nil, err
	}
	counts := make(map[[2]string]int, len(rows))
	for _, row := range rows {
		counts[[2]string{row.Runtime, row.Status}] = int(row.Workers)
	}
	return counts, nil
}
