// Package postgres stores the cron schedules in PostgreSQL and elects the leader with an advisory lock.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Morraban-Grid/aion-grid/internal/scheduling/adapters/postgres/sqlcgen"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling/domain"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/database"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const uniqueViolation = "23505"

// Repository is the PostgreSQL schedule repository.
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

// Insert stores a schedule.
func (r *Repository) Insert(ctx context.Context, s domain.Schedule) error {
	err := r.queries(ctx).InsertSchedule(ctx, sqlcgen.InsertScheduleParams{
		ID: s.ID, Name: s.Name, CronExpr: s.CronExpr, Timezone: s.Timezone, TaskType: s.TaskType,
		Payload: s.Payload, Priority: s.Priority, Paused: s.Paused, LastFiredAt: timestamp(s.LastFiredAt), NextFireAt: timestamp(s.NextFireAt),
	})
	return mapError("insert schedule", err)
}

// Get returns a schedule.
func (r *Repository) Get(ctx context.Context, id kernel.ID) (domain.Schedule, error) {
	row, err := r.queries(ctx).GetSchedule(ctx, id)
	if err != nil {
		return domain.Schedule{}, mapError("get schedule", err)
	}
	return schedule(row), nil
}

// GetForUpdate returns a schedule and locks it.
func (r *Repository) GetForUpdate(ctx context.Context, id kernel.ID) (domain.Schedule, error) {
	row, err := r.queries(ctx).GetScheduleForUpdate(ctx, id)
	if err != nil {
		return domain.Schedule{}, mapError("get schedule", err)
	}
	return schedule(row), nil
}

// List returns schedules by name and ID.
func (r *Repository) List(ctx context.Context, after *ports.Position, limit int) ([]domain.Schedule, error) {
	params := sqlcgen.ListSchedulesParams{PageSize: int32(min(limit, 1000))} //nolint:gosec // bounded by min
	if after != nil {
		params.HasAfter, params.AfterName, params.AfterID = true, after.Name, after.ID
	}
	rows, err := r.queries(ctx).ListSchedules(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list schedules: %w", err)
	}
	return schedules(rows), nil
}

// Update stores a changed schedule.
func (r *Repository) Update(ctx context.Context, s domain.Schedule) error {
	err := r.queries(ctx).UpdateSchedule(ctx, sqlcgen.UpdateScheduleParams{
		ID: s.ID, Name: s.Name, CronExpr: s.CronExpr, Timezone: s.Timezone, TaskType: s.TaskType,
		Payload: s.Payload, Priority: s.Priority, Paused: s.Paused, LastFiredAt: timestamp(s.LastFiredAt), NextFireAt: timestamp(s.NextFireAt),
	})
	return mapError("update schedule", err)
}

// Delete removes a schedule.
func (r *Repository) Delete(ctx context.Context, id kernel.ID) (bool, error) {
	n, err := r.queries(ctx).DeleteSchedule(ctx, id)
	if err != nil {
		return false, fmt.Errorf("delete schedule: %w", err)
	}
	return n > 0, nil
}

// ClaimDue returns the schedules whose tick has come, locked.
func (r *Repository) ClaimDue(ctx context.Context, now time.Time, limit int) ([]domain.Schedule, error) {
	rows, err := r.queries(ctx).ClaimDueSchedules(ctx, sqlcgen.ClaimDueSchedulesParams{
		NextFireAt: timestamp(&now), Limit: int32(min(limit, 1000)), //nolint:gosec // bounded by min
	})
	if err != nil {
		return nil, fmt.Errorf("claim due schedules: %w", err)
	}
	return schedules(rows), nil
}

func mapError(what string, err error) error {
	if err == nil {
		return nil
	}
	var rejected *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return kernel.NewError(kernel.KindNotFound, "The schedule does not exist.")
	case errors.As(err, &rejected) && rejected.Code == uniqueViolation:
		return kernel.NewError(kernel.KindConflict, "A schedule with this name already exists.")
	case errors.As(err, &rejected) && strings.HasPrefix(rejected.Code, "22"):
		// A data exception: PostgreSQL cannot store a value, such as a NUL character in the payload.
		return kernel.InvalidInput("the schedule is not valid",
			kernel.FieldError{Field: "payload", Message: "holds a value that cannot be stored"})
	}
	return fmt.Errorf("%s: %w", what, err)
}

func timestamp(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}

func utc(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	at := value.Time.UTC()
	return &at
}

func schedule(row sqlcgen.CronSchedule) domain.Schedule {
	return domain.Schedule{
		ID: row.ID, Name: row.Name, CronExpr: row.CronExpr, Timezone: row.Timezone, TaskType: row.TaskType,
		Payload: row.Payload, Priority: row.Priority, Paused: row.Paused,
		LastFiredAt: utc(row.LastFiredAt), NextFireAt: utc(row.NextFireAt),
	}
}

func schedules(rows []sqlcgen.CronSchedule) []domain.Schedule {
	out := make([]domain.Schedule, len(rows))
	for i, row := range rows {
		out[i] = schedule(row)
	}
	return out
}
