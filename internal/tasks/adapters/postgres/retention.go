package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Morraban-Grid/aion-grid/internal/shared/database"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/postgres/sqlcgen"
)

func instant(at time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: at, Valid: true} }

// DeleteEndedTasks deletes up to limit tasks that ended and have not changed since before, with their
// executions, outbox events and idempotency keys (ADR-0118).
func (r *Repository) DeleteEndedTasks(ctx context.Context, before time.Time, limit int) (int, error) {
	n, err := sqlcgen.New(database.Conn(ctx, r.pool)).DeleteEndedTasks(ctx,
		sqlcgen.DeleteEndedTasksParams{UpdatedAt: instant(before), Limit: int32(min(limit, 100000))}) //nolint:gosec // bounded by min
	if err != nil {
		return 0, fmt.Errorf("delete ended tasks: %w", err)
	}
	return int(n), nil
}

// DeletePublishedEvents deletes up to limit outbox events that were published before the time.
func (r *Repository) DeletePublishedEvents(ctx context.Context, before time.Time, limit int) (int, error) {
	n, err := sqlcgen.New(database.Conn(ctx, r.pool)).DeletePublishedEvents(ctx,
		sqlcgen.DeletePublishedEventsParams{PublishedAt: instant(before), Limit: int32(min(limit, 100000))}) //nolint:gosec // bounded by min
	if err != nil {
		return 0, fmt.Errorf("delete published events: %w", err)
	}
	return int(n), nil
}

// DeleteExpiredKeys deletes up to limit idempotency keys that expired before the time.
func (r *Repository) DeleteExpiredKeys(ctx context.Context, now time.Time, limit int) (int, error) {
	n, err := sqlcgen.New(database.Conn(ctx, r.pool)).DeleteExpiredKeys(ctx,
		sqlcgen.DeleteExpiredKeysParams{ExpiresAt: instant(now), Limit: int32(min(limit, 100000))}) //nolint:gosec // bounded by min
	if err != nil {
		return 0, fmt.Errorf("delete expired keys: %w", err)
	}
	return int(n), nil
}
