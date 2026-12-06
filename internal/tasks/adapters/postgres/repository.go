// Package postgres stores tasks, idempotency keys and outbox events in PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Morraban-Grid/aion-grid/internal/shared/database"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/postgres/sqlcgen"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// Repository is the task repository, outbox writer and transactor of PostgreSQL.
type Repository struct{ pool *pgxpool.Pool }

// NewRepository returns a repository on the pool.
func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func (r *Repository) queries(ctx context.Context) *sqlcgen.Queries {
	return sqlcgen.New(database.Conn(ctx, r.pool))
}

// WithinTransaction runs fn in one transaction (ADR-0091).
func (r *Repository) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return database.InTransaction(ctx, r.pool, fn)
}

// Insert stores a new task.
func (r *Repository) Insert(ctx context.Context, task domain.Snapshot) error {
	if task.MaxRetries > math.MaxInt32 || task.AttemptCount > math.MaxInt32 || task.Timeout/time.Second > math.MaxInt32 {
		return errors.New("insert task: a number does not fit its column")
	}
	err := r.queries(ctx).InsertTask(ctx, sqlcgen.InsertTaskParams{
		ID:             task.ID,
		Type:           task.Type,
		Priority:       string(task.Priority),
		Status:         string(task.Status),
		Payload:        task.Payload,
		ProcessAt:      optionalTime(task.ProcessAt),
		TimeoutSeconds: int32(task.Timeout / time.Second), //nolint:gosec // checked above
		MaxRetries:     int32(task.MaxRetries),            //nolint:gosec // checked above
		AttemptCount:   int32(task.AttemptCount),          //nolint:gosec // checked above
		IdempotencyKey: optionalText(task.IdempotencyKey),
		ClientID:       task.ClientID,
		TraceID:        optionalText(task.TraceID),
		CreatedAt:      timestamp(task.CreatedAt),
		UpdatedAt:      timestamp(task.UpdatedAt),
	})
	// Class 22 is a data exception: the payload holds something PostgreSQL cannot store, such as a
	// NUL character.
	var rejected *pgconn.PgError
	if errors.As(err, &rejected) && strings.HasPrefix(rejected.Code, "22") {
		return kernel.InvalidInput("the task is not valid",
			kernel.FieldError{Field: "payload", Message: "holds a value that cannot be stored"})
	}
	if err != nil {
		return fmt.Errorf("insert task: %w", err)
	}
	return nil
}

// FindKey returns a key that has not expired.
func (r *Repository) FindKey(ctx context.Context, clientID, key string, now time.Time) (ports.ExistingKey, bool, error) {
	row, err := r.queries(ctx).FindLiveKey(ctx, sqlcgen.FindLiveKeyParams{ClientID: clientID, Key: key, Now: timestamp(now)})
	if errors.Is(err, pgx.ErrNoRows) {
		return ports.ExistingKey{}, false, nil
	}
	if err != nil {
		return ports.ExistingKey{}, false, fmt.Errorf("find idempotency key: %w", err)
	}
	return ports.ExistingKey{BodyHash: row.BodyHash, TaskID: row.TaskID, Status: domain.Status(row.Status)}, true, nil
}

// ClaimKey stores a key that nobody holds.
func (r *Repository) ClaimKey(ctx context.Context, record ports.KeyRecord, now time.Time) (bool, error) {
	rows, err := r.queries(ctx).ClaimKey(ctx, sqlcgen.ClaimKeyParams{
		ClientID:  record.ClientID,
		Key:       record.Key,
		BodyHash:  record.BodyHash,
		TaskID:    record.TaskID,
		ExpiresAt: timestamp(record.ExpiresAt),
		Now:       timestamp(now),
	})
	if err != nil {
		return false, fmt.Errorf("claim idempotency key: %w", err)
	}
	return rows == 1, nil
}

// Add stores an outbox event.
func (r *Repository) Add(ctx context.Context, event domain.OutboxEvent) error {
	err := r.queries(ctx).InsertOutboxEvent(ctx, sqlcgen.InsertOutboxEventParams{
		ID: event.ID, TaskID: event.TaskID, Kind: string(event.Kind), CreatedAt: timestamp(event.CreatedAt),
	})
	if err != nil {
		return fmt.Errorf("insert outbox event: %w", err)
	}
	return nil
}

func timestamp(at time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: at, Valid: true} }

func optionalTime(at *time.Time) pgtype.Timestamptz {
	if at == nil {
		return pgtype.Timestamptz{}
	}
	return timestamp(*at)
}

func optionalText(value string) pgtype.Text {
	return pgtype.Text{String: value, Valid: value != ""}
}
