package app

import (
	"cmp"
	"context"
	"log/slog"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/execution"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// workerActor is who the audit log names for the changes that a worker makes.
const workerActor = "worker"

// AttemptsConfig is what Attempts works with.
type AttemptsConfig struct {
	Metrics    ports.Metrics // optional
	Tasks      ports.AttemptRepository
	Executions execution.ExecutionWriter
	Transactor ports.Transactor
	Audit      Auditor
	Clock      kernel.Clock
	IDs        kernel.IDGenerator
	Logger     *slog.Logger
}

// Attempts changes a task, its executions and the audit log together as a worker runs it.
type Attempts struct{ config AttemptsConfig }

// NewAttempts returns the use cases of a worker.
func NewAttempts(config AttemptsConfig) *Attempts {
	config.Metrics = measured(config.Metrics)
	return &Attempts{config: config}
}

// endedAttempt is counted once the change that ended it is committed.
type endedAttempt struct {
	taskType, outcome string
	took              time.Duration
}

func (a *Attempts) count(ended endedAttempt) {
	if ended.outcome != "" {
		a.config.Metrics.Ended(ended.taskType, ended.outcome, ended.took)
	}
}

// Begin starts an attempt of a queued task. A task left running belongs to a worker that did not
// answer: its attempt is closed as lost and no retry is spent.
func (a *Attempts) Begin(ctx context.Context, request execution.BeginRequest) (execution.Start, error) {
	var start execution.Start
	var lost endedAttempt
	err := a.config.Transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		var err error
		start, err = a.begin(ctx, request, &lost)
		return err
	})
	if err != nil {
		return execution.Start{}, err
	}
	a.count(lost)
	return start, nil
}

func (a *Attempts) begin(ctx context.Context, request execution.BeginRequest, ended *endedAttempt) (execution.Start, error) {
	c := a.config
	stored, found, err := c.Tasks.GetForUpdate(ctx, request.TaskID)
	switch {
	case err != nil:
		return execution.Start{}, err
	case !found:
		return execution.Start{Action: execution.ActionDrop}, nil
	}
	switch stored.Status {
	case domain.StatusSucceeded, domain.StatusFailed, domain.StatusDead, domain.StatusCancelled:
		return execution.Start{Action: execution.ActionDrop}, nil
	case domain.StatusPending:
		return execution.Start{Action: execution.ActionWait}, nil
	case domain.StatusScheduled:
		// Its job arrived before the task is due, or the scheduler has not released it yet (ADR-0107).
		if stored.ProcessAt != nil && stored.ProcessAt.After(c.Clock.Now()) {
			return execution.Start{Action: execution.ActionWait}, nil
		}
	}
	if stored.CancelRequestedAt != nil && (stored.Status == domain.StatusQueued || stored.Status == domain.StatusRunning) {
		return a.cancelBeforeRunning(ctx, stored, ended)
	}
	if !request.Runnable {
		return execution.Start{Action: execution.ActionWait}, nil
	}

	task, now := domain.Restore(stored), c.Clock.Now().UTC()
	switch stored.Status {
	case domain.StatusScheduled:
		if err := a.apply(ctx, stored.ID, "release", "", func() (domain.Transition, error) { return task.Release(now) }); err != nil {
			return execution.Start{}, err
		}
	case domain.StatusRetrying:
		if err := a.apply(ctx, stored.ID, "retry", "", func() (domain.Transition, error) { return task.BackoffElapsed(now) }); err != nil {
			return execution.Start{}, err
		}
	case domain.StatusRunning:
		lost, open, err := c.Executions.FindOpen(ctx, stored.ID)
		if err != nil {
			return execution.Start{}, err
		}
		if open {
			if err := c.Executions.Close(ctx, lost.ID, execution.OutcomeLost, "", now); err != nil {
				return execution.Start{}, err
			}
			*ended = endedAttempt{stored.Type, execution.OutcomeLost, now.Sub(lost.StartedAt)}
		}
		if err := a.apply(ctx, stored.ID, "requeue", "the worker did not answer",
			func() (domain.Transition, error) { return task.Requeue(now) }); err != nil {
			return execution.Start{}, err
		}
	}
	if err := a.apply(ctx, stored.ID, "start", "", func() (domain.Transition, error) { return task.Start(now) }); err != nil {
		return execution.Start{}, err
	}

	previous, err := c.Executions.Count(ctx, stored.ID)
	if err != nil {
		return execution.Start{}, err
	}
	attempt := execution.Execution{
		ID: c.IDs.NewID(), TaskID: stored.ID, AttemptNumber: previous + 1, WorkerID: request.WorkerID, StartedAt: now,
	}
	if err := c.Executions.Open(ctx, attempt); err != nil {
		return execution.Start{}, err
	}
	if err := c.Tasks.UpdateExecution(ctx, task.Snapshot()); err != nil {
		return execution.Start{}, err
	}
	return execution.Start{
		Action: execution.ActionRun, ExecutionID: attempt.ID, Timeout: stored.Timeout,
		Input: execution.Input{TaskID: stored.ID, Type: stored.Type, Payload: stored.Payload, Attempt: attempt.AttemptNumber},
	}, nil
}

// cancelBeforeRunning ends a task whose cancellation was requested and that is delivered again before it
// ran: its worker stopped or the job went back to the queue (ADR-0112). Nothing runs.
func (a *Attempts) cancelBeforeRunning(ctx context.Context, stored domain.Snapshot, ended *endedAttempt) (execution.Start, error) {
	c := a.config
	task, now := domain.Restore(stored), c.Clock.Now().UTC()
	transition := func() (domain.Transition, error) { return task.Cancel(now) }
	if stored.Status == domain.StatusRunning {
		lost, open, err := c.Executions.FindOpen(ctx, stored.ID)
		if err != nil {
			return execution.Start{}, err
		}
		if open {
			if err := c.Executions.Close(ctx, lost.ID, execution.OutcomeLost, "", now); err != nil {
				return execution.Start{}, err
			}
			*ended = endedAttempt{stored.Type, execution.OutcomeLost, now.Sub(lost.StartedAt)}
		}
		transition = func() (domain.Transition, error) { return task.ConfirmCancellation(now) }
	}
	if err := a.apply(ctx, stored.ID, "cancel", "cancellation requested", transition); err != nil {
		return execution.Start{}, err
	}
	if err := c.Tasks.UpdateExecution(ctx, task.Snapshot()); err != nil {
		return execution.Start{}, err
	}
	c.Logger.InfoContext(ctx, "task cancelled before it ran again", "task_id", stored.ID.String())
	return execution.Start{Action: execution.ActionDrop}, nil
}

// apply makes one transition and records it.
func (a *Attempts) apply(ctx context.Context, id kernel.ID, action, reason string, transition func() (domain.Transition, error)) error {
	made, err := transition()
	if err != nil {
		return err
	}
	return a.config.Audit.Record(ctx, audit.Entry{
		Entity: "task", EntityID: id.String(), Action: action, Reason: reason,
		FromState: string(made.From), ToState: string(made.To), Actor: workerActor, At: made.At,
	})
}

// Finish saves how an attempt ended. A result that cannot be stored fails the task for good.
func (a *Attempts) Finish(ctx context.Context, start execution.Start, ending execution.Ending) (execution.Next, error) {
	next, err := a.finish(ctx, start, ending, "")
	if err != nil && ending.Kind == execution.EndSucceeded && kernel.KindOf(err) == kernel.KindInvalidInput {
		return a.finish(ctx, start, ending, "the result is not valid: "+err.Error())
	}
	return next, err
}

// finish saves an ending in one transaction. invalid says why a success has to be a permanent failure.
func (a *Attempts) finish(ctx context.Context, start execution.Start, ending execution.Ending, invalid string) (execution.Next, error) {
	c := a.config
	next := execution.NextDone
	var ended endedAttempt
	err := c.Transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		id := start.Input.TaskID
		stored, found, err := c.Tasks.GetForUpdate(ctx, id)
		if err != nil || !found {
			return err
		}
		open, running, err := c.Executions.FindOpen(ctx, id)
		if err != nil {
			return err
		}
		if !running || open.ID != start.ExecutionID || stored.Status != domain.StatusRunning {
			c.Logger.WarnContext(ctx, "attempt not saved: the task went on without it", "task_id", id.String())
			return nil
		}

		task, now := domain.Restore(stored), c.Clock.Now().UTC()
		var action, outcome, message string
		var transition func() (domain.Transition, error)
		switch {
		case stored.CancelRequestedAt != nil && (invalid != "" || ending.Kind != execution.EndSucceeded):
			// A client asked to cancel and the attempt did not finish its work (ADR-0112).
			action, outcome, message = "cancel", execution.OutcomeCancelled, cmp.Or(invalid, ending.Error)
			transition = func() (domain.Transition, error) { return task.ConfirmCancellation(now) }
		case invalid != "":
			action, outcome, message = "fail", execution.OutcomePermanentError, invalid
			transition = func() (domain.Transition, error) { return task.FailPermanent(invalid, now) }
		case ending.Kind == execution.EndSucceeded:
			action, outcome = "complete", execution.OutcomeSucceeded
			transition = func() (domain.Transition, error) { return task.Succeed(ending.Result.JSON, ending.Result.Refs, now) }
		case ending.Kind == execution.EndInterrupted:
			action, outcome = "requeue", execution.OutcomeRequeued
			transition = func() (domain.Transition, error) { return task.Requeue(now) }
		case ending.Kind == execution.EndLost:
			action, outcome, message = "requeue", execution.OutcomeLost, ending.Error
			transition = func() (domain.Transition, error) { return task.Requeue(now) }
		case ending.Kind == execution.EndRejected:
			action, outcome, message = "fail", execution.OutcomePermanentError, ending.Error
			transition = func() (domain.Transition, error) { return task.FailPermanent(ending.Error, now) }
		case ending.Kind == execution.EndTimedOut:
			action, outcome, message = "fail", execution.OutcomeTimeout, ending.Error
			transition = func() (domain.Transition, error) { return task.FailRetryable(ending.Error, now) }
		default:
			action, outcome, message = "fail", execution.OutcomeRetryableError, ending.Error
			transition = func() (domain.Transition, error) { return task.FailRetryable(ending.Error, now) }
		}
		if err := a.apply(ctx, id, action, "", transition); err != nil {
			return err
		}
		if status := task.Status(); status == domain.StatusRetrying || status == domain.StatusQueued {
			next = execution.NextRetry
		}
		if err := c.Executions.Close(ctx, open.ID, outcome, message, now); err != nil {
			return err
		}
		ended = endedAttempt{stored.Type, outcome, now.Sub(open.StartedAt)}
		return c.Tasks.UpdateExecution(ctx, task.Snapshot())
	})
	if err != nil {
		return execution.NextDone, err
	}
	a.count(ended)
	return next, nil
}
