package app

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"uuid"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// MaxDLQBatch is the most tasks that one call retries or discards (ADR-0110).
const MaxDLQBatch = 500

// The reasons why a task is not changed.
const (
	reasonNotFound = "not_found"
	reasonNotInDLQ = "not_in_dlq"
)

// DLQConfig is what the DLQ works with.
type DLQConfig struct {
	Repository ports.DLQRepository
	Outbox     ports.OutboxWriter
	Transactor ports.Transactor
	Audit      Auditor
	Clock      kernel.Clock
	IDs        kernel.IDGenerator
	Logger     *slog.Logger
}

// DLQ lists, retries and discards the tasks that ended `failed` or `dead` (FR-024).
type DLQ struct{ config DLQConfig }

// NewDLQ returns the use cases of the dead letter queue.
func NewDLQ(config DLQConfig) *DLQ { return &DLQ{config: config} }

// DLQFilter chooses tasks as the client wrote it. A nil field does not filter.
type DLQFilter struct {
	Status      *string
	Type        *string
	CreatedFrom *string
	CreatedTo   *string
}

// Selection says which tasks to change: exactly one of the two fields is set.
type Selection struct {
	IDs    *[]string
	Filter *DLQFilter
}

// Skipped is a task that was not changed and why.
type Skipped struct {
	ID     string
	Reason string
}

// Outcome is what a retry or a discard did.
type Outcome struct {
	Done    []string
	Skipped []Skipped
	// Remaining is how many tasks still fit the filter of the selection, 0 for a list of ids.
	Remaining int
}

// List returns a page of the tasks in the queue, newest first, or an invalid input error naming
// every wrong field.
func (d *DLQ) List(ctx context.Context, request ListRequest) (Page, error) {
	request.Priority = nil
	filter, err := request.filter(true)
	if err != nil {
		return Page{}, err
	}
	items, err := d.config.Repository.ListDLQ(ctx, filter)
	if err != nil {
		return Page{}, err
	}
	return pageOf(items, filter.Limit), nil
}

// Retry puts the selected tasks back in their queues with all their retries (ADR-0085).
func (d *DLQ) Retry(ctx context.Context, selection Selection, actor string) (Outcome, error) {
	return d.change(ctx, selection, "dlq_retry", actor, d.retry)
}

// Discard cancels the selected tasks (ADR-0084).
func (d *DLQ) Discard(ctx context.Context, selection Selection, actor string) (Outcome, error) {
	return d.change(ctx, selection, "dlq_discard", actor, d.discard)
}

// plan is a checked selection.
type plan struct {
	ids    []string
	filter ports.TaskFilter
	byIDs  bool
}

func (d *DLQ) change(ctx context.Context, selection Selection, action, actor string,
	apply func(context.Context, domain.Snapshot, string, string) error) (Outcome, error) {
	chosen, err := check(selection)
	if err != nil {
		return Outcome{}, err
	}
	outcome := Outcome{Done: []string{}, Skipped: []Skipped{}}
	if chosen.byIDs {
		err = d.changeIDs(ctx, chosen.ids, action, actor, apply, &outcome)
	} else {
		err = d.changeMatching(ctx, chosen.filter, action, actor, apply, &outcome)
	}
	if err != nil {
		return Outcome{}, err
	}
	d.config.Logger.InfoContext(ctx, "dlq "+action,
		"client_id", actor, "done", len(outcome.Done), "skipped", len(outcome.Skipped), "remaining", outcome.Remaining)
	return outcome, nil
}

// changeIDs changes the tasks one by one, each in its own transaction, so that a failure does not
// undo the ones that are done.
func (d *DLQ) changeIDs(ctx context.Context, ids []string, action, actor string,
	apply func(context.Context, domain.Snapshot, string, string) error, outcome *Outcome) error {
	c := d.config
	for _, raw := range ids {
		id, err := uuid.Parse(raw)
		if err != nil {
			outcome.Skipped = append(outcome.Skipped, Skipped{ID: raw, Reason: reasonNotFound})
			continue
		}
		changed, err := d.inTransaction(ctx, func(ctx context.Context) (bool, error) {
			claimed, err := c.Repository.ClaimDLQ(ctx, []kernel.ID{id})
			if err != nil || len(claimed) == 0 {
				return false, err
			}
			return true, apply(ctx, claimed[0], action, actor)
		})
		if err != nil {
			return err
		}
		if changed {
			outcome.Done = append(outcome.Done, raw)
			continue
		}
		reason := reasonNotInDLQ
		exists, err := c.Repository.Exists(ctx, id)
		if err != nil {
			return err
		}
		if !exists {
			reason = reasonNotFound
		}
		outcome.Skipped = append(outcome.Skipped, Skipped{ID: raw, Reason: reason})
	}
	return nil
}

// changeMatching changes up to MaxDLQBatch tasks that fit the filter, the oldest first.
func (d *DLQ) changeMatching(ctx context.Context, filter ports.TaskFilter, action, actor string,
	apply func(context.Context, domain.Snapshot, string, string) error, outcome *Outcome) error {
	c := d.config
	for len(outcome.Done) < MaxDLQBatch {
		var changed string
		found, err := d.inTransaction(ctx, func(ctx context.Context) (bool, error) {
			claimed, err := c.Repository.ClaimDLQByFilter(ctx, filter, 1)
			if err != nil || len(claimed) == 0 {
				return false, err
			}
			changed = claimed[0].ID.String()
			return true, apply(ctx, claimed[0], action, actor)
		})
		if err != nil {
			return err
		}
		if !found {
			break
		}
		outcome.Done = append(outcome.Done, changed)
	}
	remaining, err := c.Repository.CountDLQ(ctx, filter)
	if err != nil {
		return err
	}
	outcome.Remaining = remaining
	return nil
}

func (d *DLQ) inTransaction(ctx context.Context, fn func(context.Context) (bool, error)) (bool, error) {
	var changed bool
	err := d.config.Transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		var err error
		changed, err = fn(ctx)
		return err
	})
	return changed, err
}

func (d *DLQ) retry(ctx context.Context, stored domain.Snapshot, action, actor string) error {
	c := d.config
	task := domain.Restore(stored)
	transition, err := task.RetryFromDLQ(c.Clock.Now())
	if err != nil {
		return err
	}
	if err := c.Repository.UpdateRetried(ctx, task.Snapshot()); err != nil {
		return err
	}
	event := domain.OutboxEvent{ID: c.IDs.NewID(), TaskID: stored.ID, Kind: domain.OutboxEnqueue, CreatedAt: transition.At}
	if err := c.Outbox.Add(ctx, event); err != nil {
		return err
	}
	return d.record(ctx, stored.ID, action, actor, transition)
}

func (d *DLQ) discard(ctx context.Context, stored domain.Snapshot, action, actor string) error {
	task := domain.Restore(stored)
	transition, err := task.Discard(d.config.Clock.Now())
	if err != nil {
		return err
	}
	if err := d.config.Repository.UpdateStatus(ctx, task.Snapshot()); err != nil {
		return err
	}
	return d.record(ctx, stored.ID, action, actor, transition)
}

func (d *DLQ) record(ctx context.Context, id kernel.ID, action, actor string, transition domain.Transition) error {
	return d.config.Audit.Record(ctx, audit.Entry{
		Entity: "task", EntityID: id.String(), Action: action,
		FromState: string(transition.From), ToState: string(transition.To), Actor: actor, At: transition.At,
	})
}

// check reads the selection, or returns an invalid input error naming every wrong field.
func check(selection Selection) (plan, error) {
	var fields []kernel.FieldError
	wrong := func(field, message string) {
		fields = append(fields, kernel.FieldError{Field: field, Message: message})
	}
	var chosen plan
	switch {
	case selection.IDs != nil && selection.Filter != nil:
		wrong("ids", "send either ids or filter, not both")
		wrong("filter", "send either ids or filter, not both")
	case selection.IDs == nil && selection.Filter == nil:
		wrong("ids", "send ids or a filter")
		wrong("filter", "send ids or a filter")
	case selection.IDs != nil:
		chosen.byIDs = true
		chosen.ids = unique(*selection.IDs)
		if n := len(*selection.IDs); n < 1 || n > MaxDLQBatch {
			wrong("ids", "expected from 1 to "+strconv.Itoa(MaxDLQBatch)+" identifiers")
		}
		// A null in the array of the request arrives as an empty identifier.
		if slices.Contains(chosen.ids, "") {
			wrong("ids", "identifiers must not be empty or null")
		}
	default:
		filter, err := ListRequest{
			Status: selection.Filter.Status, Type: selection.Filter.Type,
			CreatedFrom: selection.Filter.CreatedFrom, CreatedTo: selection.Filter.CreatedTo,
		}.filter(true)
		if invalid, ok := err.(*kernel.Error); ok { //nolint:errorlint // filter returns it directly
			for _, field := range invalid.Fields {
				wrong("filter."+field.Field, field.Message)
			}
		}
		chosen.filter = filter
	}
	if len(fields) > 0 {
		return plan{}, kernel.InvalidInput("the selection is not valid", fields...)
	}
	return chosen, nil
}

// unique removes the repeated values and keeps the order.
func unique(values []string) []string {
	seen := make(map[string]bool, len(values))
	list := make([]string, 0, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			list = append(list, value)
		}
	}
	return list
}
