// Package postgres stores tasks, idempotency keys and outbox events in PostgreSQL.
package postgres

import (
	"context"
	"encoding/json"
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

// Get returns one task, and false when there is none.
func (r *Repository) Get(ctx context.Context, id kernel.ID) (domain.Snapshot, bool, error) {
	row, err := r.queries(ctx).GetTask(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Snapshot{}, false, nil
	}
	if err != nil {
		return domain.Snapshot{}, false, fmt.Errorf("get task: %w", err)
	}
	snapshot, err := snapshotOf(row)
	if err != nil {
		return domain.Snapshot{}, false, err
	}
	return snapshot, true, nil
}

// snapshotOf converts a stored row into the data of a task.
func snapshotOf(row sqlcgen.Task) (domain.Snapshot, error) {
	snapshot := domain.Snapshot{
		ID:             row.ID,
		Type:           row.Type,
		ClientID:       row.ClientID,
		Priority:       domain.Priority(row.Priority),
		Status:         domain.Status(row.Status),
		Payload:        row.Payload,
		ProcessAt:      utc(row.ProcessAt),
		Timeout:        time.Duration(row.TimeoutSeconds) * time.Second,
		MaxRetries:     int(row.MaxRetries),
		AttemptCount:   int(row.AttemptCount),
		Result:         row.Result,
		LastError:      row.LastError.String,
		IdempotencyKey: row.IdempotencyKey.String,
		TraceID:        row.TraceID.String,
		CreatedAt:      row.CreatedAt.Time.UTC(),
		UpdatedAt:      row.UpdatedAt.Time.UTC(),
		FinishedAt:     utc(row.FinishedAt),

		CancelRequestedAt: utc(row.CancelRequestedAt),
	}
	if row.ResultRefs != nil {
		if err := json.Unmarshal(row.ResultRefs, &snapshot.ResultRefs); err != nil {
			return domain.Snapshot{}, fmt.Errorf("read result references: %w", err)
		}
	}
	return snapshot, nil
}

// ClaimEvents returns the unpublished events with their tasks, locked for the transaction.
func (r *Repository) ClaimEvents(ctx context.Context, limit int) ([]ports.ClaimedEvent, error) {
	if limit < 1 || limit > math.MaxInt32 {
		return nil, errors.New("claim outbox events: the limit does not fit")
	}
	queries := r.queries(ctx)
	rows, err := queries.ClaimOutboxEvents(ctx, int32(limit)) //nolint:gosec // checked above
	if err != nil {
		return nil, fmt.Errorf("claim outbox events: %w", err)
	}
	claimed := make([]ports.ClaimedEvent, 0, len(rows))
	for _, row := range rows {
		// The task is locked by the claim, so reading it here cannot see a change in between.
		stored, err := queries.GetTask(ctx, row.TaskID)
		if err != nil {
			return nil, fmt.Errorf("read the task of an outbox event: %w", err)
		}
		task, err := snapshotOf(stored)
		if err != nil {
			return nil, err
		}
		claimed = append(claimed, ports.ClaimedEvent{
			Event: domain.OutboxEvent{
				ID: row.ID, TaskID: row.TaskID, Kind: domain.OutboxKind(row.Kind), CreatedAt: row.CreatedAt.Time.UTC(),
			},
			Task: task,
		})
	}
	return claimed, nil
}

// ClaimDue returns the scheduled tasks whose time has come, locked for the transaction.
func (r *Repository) ClaimDue(ctx context.Context, at time.Time, limit int) ([]domain.Snapshot, error) {
	if limit < 1 || limit > math.MaxInt32 {
		return nil, errors.New("claim due tasks: the limit does not fit")
	}
	rows, err := r.queries(ctx).ClaimDueScheduled(ctx, sqlcgen.ClaimDueScheduledParams{
		ProcessAt: timestamp(at), Limit: int32(limit), //nolint:gosec // checked above
	})
	if err != nil {
		return nil, fmt.Errorf("claim due tasks: %w", err)
	}
	due := make([]domain.Snapshot, 0, len(rows))
	for _, row := range rows {
		snapshot, err := snapshotOf(row)
		if err != nil {
			return nil, err
		}
		due = append(due, snapshot)
	}
	return due, nil
}

// MarkPublished records that an outbox event was published.
func (r *Repository) MarkPublished(ctx context.Context, eventID kernel.ID, at time.Time) error {
	if err := r.queries(ctx).MarkEventPublished(ctx, sqlcgen.MarkEventPublishedParams{ID: eventID, PublishedAt: timestamp(at)}); err != nil {
		return fmt.Errorf("mark outbox event published: %w", err)
	}
	return nil
}

// UpdateStatus stores the status of a task and when it changed.
func (r *Repository) UpdateStatus(ctx context.Context, task domain.Snapshot) error {
	err := r.queries(ctx).UpdateTaskStatus(ctx, sqlcgen.UpdateTaskStatusParams{
		ID: task.ID, Status: string(task.Status), UpdatedAt: timestamp(task.UpdatedAt), FinishedAt: optionalTime(task.FinishedAt),
	})
	if err != nil {
		return fmt.Errorf("update task status: %w", err)
	}
	return nil
}

// UpdateCancelRequested stores the time of the request to cancel a running task.
func (r *Repository) UpdateCancelRequested(ctx context.Context, task domain.Snapshot) error {
	err := r.queries(ctx).UpdateTaskCancelRequested(ctx, sqlcgen.UpdateTaskCancelRequestedParams{
		ID: task.ID, CancelRequestedAt: optionalTime(task.CancelRequestedAt), UpdatedAt: timestamp(task.UpdatedAt),
	})
	if err != nil {
		return fmt.Errorf("update task cancel request: %w", err)
	}
	return nil
}

// Exists reports whether the task is stored.
func (r *Repository) Exists(ctx context.Context, id kernel.ID) (bool, error) {
	found, err := r.queries(ctx).TaskExists(ctx, id)
	if err != nil {
		return false, fmt.Errorf("check task: %w", err)
	}
	return found, nil
}

// List returns the tasks that fit the filter, newest first.
func (r *Repository) List(ctx context.Context, filter ports.TaskFilter) ([]domain.Summary, error) {
	params := sqlcgen.ListTasksParams{
		Status:      optionalText(string(valueOr(filter.Status, ""))),
		Type:        optionalText(valueOr(filter.Type, "")),
		Priority:    optionalText(string(valueOr(filter.Priority, ""))),
		CreatedFrom: optionalTime(filter.CreatedFrom),
		CreatedTo:   optionalTime(filter.CreatedTo),
		PageSize:    int32(min(filter.Limit, math.MaxInt32)), //nolint:gosec // limited above
	}
	if filter.After != nil {
		params.AfterCreatedAt = timestamp(filter.After.CreatedAt)
		params.AfterID = pgtype.UUID{Bytes: filter.After.ID, Valid: true}
	}
	rows, err := r.queries(ctx).ListTasks(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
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

func valueOr[T any](value *T, fallback T) T {
	if value == nil {
		return fallback
	}
	return *value
}

func utc(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	at := value.Time.UTC()
	return &at
}

// GetForUpdate returns one task and locks it until the end of the transaction of the context.
func (r *Repository) GetForUpdate(ctx context.Context, id kernel.ID) (domain.Snapshot, bool, error) {
	row, err := r.queries(ctx).GetTaskForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Snapshot{}, false, nil
	}
	if err != nil {
		return domain.Snapshot{}, false, fmt.Errorf("lock task: %w", err)
	}
	snapshot, err := snapshotOf(row)
	if err != nil {
		return domain.Snapshot{}, false, err
	}
	return snapshot, true, nil
}

// UpdateExecution stores what an attempt changes in a task.
func (r *Repository) UpdateExecution(ctx context.Context, task domain.Snapshot) error {
	if task.AttemptCount > math.MaxInt32 {
		return errors.New("update task: the attempt count does not fit")
	}
	var refs []byte
	if len(task.ResultRefs) > 0 {
		var err error
		if refs, err = json.Marshal(task.ResultRefs); err != nil {
			return fmt.Errorf("write result references: %w", err)
		}
	}
	err := r.queries(ctx).UpdateTaskExecution(ctx, sqlcgen.UpdateTaskExecutionParams{
		ID: task.ID, Status: string(task.Status),
		AttemptCount: int32(task.AttemptCount), //nolint:gosec // checked above
		Result:       task.Result, ResultRefs: refs, LastError: optionalText(task.LastError),
		UpdatedAt: timestamp(task.UpdatedAt), FinishedAt: optionalTime(task.FinishedAt),
	})
	// Class 22 is a data exception: the result holds something PostgreSQL cannot store.
	var rejected *pgconn.PgError
	if errors.As(err, &rejected) && strings.HasPrefix(rejected.Code, "22") {
		return kernel.InvalidInput("the result cannot be stored")
	}
	if err != nil {
		return fmt.Errorf("update task: %w", err)
	}
	return nil
}

// OutboxBacklog returns how many messages wait to be published and the age of the oldest.
func (r *Repository) OutboxBacklog(ctx context.Context) (int, time.Duration, error) {
	row, err := r.queries(ctx).OutboxBacklog(ctx)
	if err != nil {
		return 0, 0, err
	}
	return int(row.Pending), time.Duration(row.AgeSeconds * float64(time.Second)), nil
}
