// Package postgres stores the audit log in PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Morraban-Grid/aion-grid/internal/audit/adapters/postgres/sqlcgen"
	"github.com/Morraban-Grid/aion-grid/internal/audit/domain"
	"github.com/Morraban-Grid/aion-grid/internal/audit/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/database"
)

// Repository is the PostgreSQL audit log.
type Repository struct{ pool *pgxpool.Pool }

// NewRepository returns a repository on the pool.
func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// Append stores one entry.
func (r *Repository) Append(ctx context.Context, entry domain.Entry) error {
	text := func(value string) pgtype.Text { return pgtype.Text{String: value, Valid: value != ""} }
	err := sqlcgen.New(database.Conn(ctx, r.pool)).InsertAuditEntry(ctx, sqlcgen.InsertAuditEntryParams{
		ID:        entry.ID,
		Entity:    entry.Entity,
		EntityID:  entry.EntityID,
		Action:    entry.Action,
		FromState: text(entry.FromState),
		ToState:   text(entry.ToState),
		Actor:     entry.Actor,
		Reason:    text(entry.Reason),
		At:        pgtype.Timestamptz{Time: entry.At, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("insert audit entry: %w", err)
	}
	return nil
}

// List returns the entries that match the filter, newest first.
func (r *Repository) List(ctx context.Context, filter domain.Filter, after *ports.Position, limit int) ([]domain.Entry, error) {
	text := func(value *string) pgtype.Text {
		if value == nil {
			return pgtype.Text{}
		}
		return pgtype.Text{String: *value, Valid: true}
	}
	instant := func(value *time.Time) pgtype.Timestamptz {
		if value == nil {
			return pgtype.Timestamptz{}
		}
		return pgtype.Timestamptz{Time: *value, Valid: true}
	}
	params := sqlcgen.ListAuditEntriesParams{
		Entity: text(filter.Entity), EntityID: text(filter.EntityID), Action: text(filter.Action), Actor: text(filter.Actor),
		FromAt: instant(filter.From), ToAt: instant(filter.To), PageSize: int32(min(limit, 1000)), //nolint:gosec // bounded by min
	}
	if after != nil {
		params.HasAfter, params.AfterAt, params.AfterID = true, pgtype.Timestamptz{Time: after.At, Valid: true}, after.ID
	}
	rows, err := sqlcgen.New(database.Conn(ctx, r.pool)).ListAuditEntries(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list audit entries: %w", err)
	}
	entries := make([]domain.Entry, len(rows))
	for i, row := range rows {
		entries[i] = domain.Entry{
			ID: row.ID, Entity: row.Entity, EntityID: row.EntityID, Action: row.Action,
			FromState: row.FromState.String, ToState: row.ToState.String, Actor: row.Actor,
			Reason: row.Reason.String, At: row.At.Time.UTC(),
		}
	}
	return entries, nil
}

// DeleteBefore deletes up to limit entries older than the time.
func (r *Repository) DeleteBefore(ctx context.Context, before time.Time, limit int) (int, error) {
	n, err := sqlcgen.New(database.Conn(ctx, r.pool)).DeleteAuditBefore(ctx, sqlcgen.DeleteAuditBeforeParams{
		At: pgtype.Timestamptz{Time: before, Valid: true}, Limit: int32(min(limit, 100000)), //nolint:gosec // bounded by min
	})
	if err != nil {
		return 0, fmt.Errorf("delete audit entries: %w", err)
	}
	return int(n), nil
}
