// Package postgres stores the dashboard users in PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Morraban-Grid/aion-grid/internal/identity/adapters/postgres/sqlcgen"
	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/database"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const uniqueViolation = "23505"

// Repository is the PostgreSQL user repository.
type Repository struct{ pool *pgxpool.Pool }

// NewRepository returns a repository on the pool.
func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// WithinTransaction runs fn in one transaction (ADR-0091).
func (r *Repository) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return database.InTransaction(ctx, r.pool, fn)
}

func (r *Repository) queries(ctx context.Context) *sqlcgen.Queries {
	return sqlcgen.New(database.Conn(ctx, r.pool))
}

// Insert stores a user.
func (r *Repository) Insert(ctx context.Context, u domain.User) error {
	err := r.queries(ctx).InsertUser(ctx, sqlcgen.InsertUserParams{
		ID: u.ID, Email: u.Email, PasswordHash: u.PasswordHash, Role: string(u.Role), Active: u.Active,
		CreatedAt: pgtype.Timestamptz{Time: u.CreatedAt, Valid: true},
		UpdatedAt: pgtype.Timestamptz{Time: u.UpdatedAt, Valid: true},
	})
	var rejected *pgconn.PgError
	switch {
	case errors.As(err, &rejected) && rejected.Code == uniqueViolation:
		return kernel.NewError(kernel.KindConflict, "A user with this email already exists.")
	case err != nil:
		return unavailable("insert user", err)
	}
	return nil
}

// ByID returns a user.
func (r *Repository) ByID(ctx context.Context, id kernel.ID) (domain.User, error) {
	row, err := r.queries(ctx).GetUser(ctx, id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return domain.User{}, kernel.NewError(kernel.KindNotFound, "The user does not exist.")
	case err != nil:
		return domain.User{}, unavailable("get user", err)
	}
	return user(row), nil
}

// ByEmail returns the user with the email; the column ignores the case.
func (r *Repository) ByEmail(ctx context.Context, email string) (domain.User, error) {
	row, err := r.queries(ctx).GetUserByEmail(ctx, email)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return domain.User{}, kernel.NewError(kernel.KindNotFound, "The user does not exist.")
	case err != nil:
		return domain.User{}, unavailable("get user by email", err)
	}
	return user(row), nil
}

// List returns users newest first.
func (r *Repository) List(ctx context.Context, after *kernel.ID, limit int) ([]domain.User, error) {
	params := sqlcgen.ListUsersParams{PageSize: int32(min(limit, 1000))} //nolint:gosec // bounded by min
	if after != nil {
		params.HasAfter, params.AfterID = true, *after
	}
	rows, err := r.queries(ctx).ListUsers(ctx, params)
	if err != nil {
		return nil, unavailable("list users", err)
	}
	users := make([]domain.User, len(rows))
	for i, row := range rows {
		users[i] = user(row)
	}
	return users, nil
}

// LockActiveAdmins returns the active admins and locks them.
func (r *Repository) LockActiveAdmins(ctx context.Context) ([]kernel.ID, error) {
	ids, err := r.queries(ctx).LockActiveAdmins(ctx)
	if err != nil {
		return nil, unavailable("lock admins", err)
	}
	return ids, nil
}

// Update stores the role, the active flag and the time of a change.
func (r *Repository) Update(ctx context.Context, u domain.User) error {
	err := r.queries(ctx).UpdateUser(ctx, sqlcgen.UpdateUserParams{
		ID: u.ID, Role: string(u.Role), Active: u.Active,
		UpdatedAt: pgtype.Timestamptz{Time: u.UpdatedAt, Valid: true},
	})
	if err != nil {
		return unavailable("update user", err)
	}
	return nil
}

// unavailable keeps the cause for the logs only.
func unavailable(what string, cause error) error {
	return kernel.WrapError(kernel.KindUnavailable, "The database is not available.", fmt.Errorf("%s: %w", what, cause))
}

func user(row sqlcgen.User) domain.User {
	return domain.User{
		ID: row.ID, Email: row.Email, PasswordHash: row.PasswordHash, Role: domain.Role(row.Role), Active: row.Active,
		CreatedAt: row.CreatedAt.Time.UTC(), UpdatedAt: row.UpdatedAt.Time.UTC(),
	}
}
