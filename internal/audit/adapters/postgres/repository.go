// Package postgres stores the audit log in PostgreSQL.
package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Morraban-Grid/aion-grid/internal/audit/adapters/postgres/sqlcgen"
	"github.com/Morraban-Grid/aion-grid/internal/audit/domain"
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
