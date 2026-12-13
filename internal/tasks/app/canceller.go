package app

import (
	"context"
	"log/slog"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// CancellerConfig is what the cancellation of tasks works with.
type CancellerConfig struct {
	Repository ports.CancelRepository
	Outbox     ports.OutboxWriter
	Transactor ports.Transactor
	Audit      Auditor
	Clock      kernel.Clock
	IDs        kernel.IDGenerator
	Logger     *slog.Logger
}

// Canceller cancels the tasks that clients ask to cancel (FR-025, ADR-0111, ADR-0112).
type Canceller struct{ config CancellerConfig }

// NewCanceller returns the use case of the cancellation of a task.
func NewCanceller(config CancellerConfig) *Canceller { return &Canceller{config: config} }

// Cancellation is the answer to a request to cancel a task.
type Cancellation struct {
	// Task is the task after the request.
	Task domain.Snapshot
	// Requested is true when the task was running: it is cancelled when its worker stops.
	Requested bool
}

// Cancel cancels a task that waits, or asks the worker of a running one to stop. The task is locked
// for the whole change, so a worker that ends it at the same time is either before or after it.
func (c *Canceller) Cancel(ctx context.Context, id kernel.ID, clientID string) (Cancellation, error) {
	cfg := c.config
	var result Cancellation
	err := cfg.Transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		stored, found, err := cfg.Repository.GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if !found {
			return errNotATask
		}
		task := domain.Restore(stored)
		if stored.Status == domain.StatusRunning && stored.CancelRequestedAt != nil {
			result = Cancellation{Task: stored, Requested: true}
			return nil
		}
		action := "cancel"
		var transition domain.Transition
		if stored.Status == domain.StatusRunning {
			action = "cancel_request"
			if transition, err = task.RequestCancellation(cfg.Clock.Now()); err != nil {
				return err
			}
			err = cfg.Repository.UpdateCancelRequested(ctx, task.Snapshot())
		} else {
			if transition, err = task.Cancel(cfg.Clock.Now()); err != nil {
				return err
			}
			err = cfg.Repository.UpdateStatus(ctx, task.Snapshot())
		}
		if err != nil {
			return err
		}
		event := domain.OutboxEvent{ID: cfg.IDs.NewID(), TaskID: id, Kind: domain.OutboxCancel, CreatedAt: transition.At}
		if err := cfg.Outbox.Add(ctx, event); err != nil {
			return err
		}
		if err := cfg.Audit.Record(ctx, audit.Entry{
			Entity: "task", EntityID: id.String(), Action: action,
			FromState: string(transition.From), ToState: string(transition.To), Actor: clientID, At: transition.At,
		}); err != nil {
			return err
		}
		result = Cancellation{Task: task.Snapshot(), Requested: stored.Status == domain.StatusRunning}
		return nil
	})
	if err != nil {
		return Cancellation{}, err
	}
	cfg.Logger.InfoContext(ctx, "cancellation "+map[bool]string{true: "requested", false: "done"}[result.Requested],
		"task_id", id.String(), "client_id", clientID)
	return result, nil
}
