package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// RetentionBatch is how many rows a transaction of the retention job deletes (ADR-0118).
const RetentionBatch = 1000

// Retention is the handler of system.retention: it deletes the data older than Days days. It is safe to
// repeat, and it stops between two batches when its context ends.
type Retention struct {
	Store  ports.Retention
	Days   int
	Clock  kernel.Clock
	Logger *slog.Logger
	// Batch is RetentionBatch unless a test says otherwise.
	Batch int
}

// retentionResult is what the task stores and the log shows: how many rows of each kind were deleted.
type retentionResult struct {
	Tasks           int `json:"tasks"`
	AuditEntries    int `json:"audit_entries"`
	OutboxEvents    int `json:"outbox_events"`
	IdempotencyKeys int `json:"idempotency_keys"`
}

// Handle deletes the old rows, one kind after the other.
func (r Retention) Handle(ctx context.Context, input domain.Input) (domain.Result, error) {
	var payload map[string]json.RawMessage
	decoder := json.NewDecoder(bytes.NewReader(input.Payload))
	if err := decoder.Decode(&payload); err != nil || len(payload) != 0 {
		return domain.Result{}, domain.Permanent(errors.New("the payload of system.retention is not valid"))
	}
	batch := r.Batch
	if batch <= 0 {
		batch = RetentionBatch
	}
	now := r.Clock.Now()
	before := now.AddDate(0, 0, -r.Days)

	var result retentionResult
	steps := []struct {
		name  string
		total *int
		run   func(context.Context, time.Time, int) (int, error)
		at    time.Time
	}{
		{"tasks", &result.Tasks, r.Store.DeleteEndedTasks, before},
		{"audit entries", &result.AuditEntries, r.Store.DeleteAuditEntries, before},
		{"outbox events", &result.OutboxEvents, r.Store.DeletePublishedEvents, before},
		{"idempotency keys", &result.IdempotencyKeys, r.Store.DeleteExpiredKeys, now},
	}
	for _, step := range steps {
		for {
			if err := ctx.Err(); err != nil {
				return domain.Result{}, err
			}
			n, err := step.run(ctx, step.at, batch)
			*step.total += n
			if err != nil {
				return domain.Result{}, fmt.Errorf("delete %s: %w", step.name, err)
			}
			if n < batch {
				break
			}
		}
	}
	r.Logger.InfoContext(ctx, "retention done", "days", r.Days, "tasks", result.Tasks,
		"audit_entries", result.AuditEntries, "outbox_events", result.OutboxEvents, "idempotency_keys", result.IdempotencyKeys)
	encoded, err := json.Marshal(result)
	if err != nil {
		return domain.Result{}, fmt.Errorf("write the result: %w", err)
	}
	return domain.Result{JSON: encoded}, nil
}
