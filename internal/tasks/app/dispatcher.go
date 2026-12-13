package app

import (
	"context"
	"errors"
	"log/slog"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/execution"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// schedulerActor is who the audit log names for the changes that the relay makes.
const schedulerActor = "scheduler"

// DispatcherConfig is what a Dispatcher works with.
type DispatcherConfig struct {
	Claims     ports.OutboxReader
	Tasks      ports.TaskRepository
	Broker     execution.Broker
	Transactor ports.Transactor
	Audit      Auditor
	Registry   *Registry
	Clock      kernel.Clock
	Logger     *slog.Logger
}

// Dispatcher publishes the tasks of the outbox to the broker (section 8.2, ADR-0100).
type Dispatcher struct{ config DispatcherConfig }

// NewDispatcher returns a dispatcher.
func NewDispatcher(config DispatcherConfig) *Dispatcher { return &Dispatcher{config: config} }

// DispatchBatch publishes up to limit tasks in one transaction and returns how many events it
// took. If the broker cannot be reached it saves what it published before, leaves the rest and
// returns the error of the broker. A database error saves nothing.
func (d *Dispatcher) DispatchBatch(ctx context.Context, limit int) (int, error) {
	var taken int
	var brokerErr error
	err := d.config.Transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		claimed, err := d.config.Claims.ClaimEvents(ctx, limit)
		if err != nil {
			return err
		}
		taken = len(claimed)
		for _, event := range claimed {
			if brokerErr, err = d.dispatch(ctx, event); err != nil || brokerErr != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return taken, err
	}
	return taken, brokerErr
}

// dispatch publishes one event. It returns the error of the broker when it cannot be reached, so
// that the caller stops, and a database error when something could not be saved.
func (d *Dispatcher) dispatch(ctx context.Context, claimed ports.ClaimedEvent) (brokerErr, err error) {
	c, task := d.config, claimed.Task
	now := c.Clock.Now()
	if claimed.Event.Kind == domain.OutboxCancel {
		return d.cancel(ctx, claimed)
	}
	if task.Status != domain.StatusPending && task.Status != domain.StatusQueued {
		return nil, c.Claims.MarkPublished(ctx, claimed.Event.ID, now) // for example it was cancelled
	}
	job, err := d.job(task)
	if err != nil {
		c.Logger.ErrorContext(ctx, "task cannot be published", "task_id", task.ID.String(), "reason", err.Error())
		return nil, nil
	}
	switch err := c.Broker.Enqueue(ctx, job); {
	case err == nil, errors.Is(err, execution.ErrAlreadyEnqueued):
	case kernel.KindOf(err) == kernel.KindUnavailable:
		return err, nil
	default:
		c.Logger.ErrorContext(ctx, "task cannot be published", "task_id", task.ID.String(), "reason", err.Error())
		return nil, nil
	}

	if task.Status == domain.StatusQueued {
		// A task retried from the dead letter queue is already queued and audited (spec 027); only its
		// job was missing.
		if err := c.Claims.MarkPublished(ctx, claimed.Event.ID, now); err != nil {
			return nil, err
		}
		c.Logger.InfoContext(ctx, "task published", "task_id", task.ID.String(), "queue", job.Queue.String(), "status", string(task.Status))
		return nil, nil
	}

	restored := domain.Restore(task)
	transition, err := restored.Publish(now)
	if err != nil {
		return nil, err
	}
	if err := c.Tasks.UpdateStatus(ctx, restored.Snapshot()); err != nil {
		return nil, err
	}
	if err := c.Audit.Record(ctx, audit.Entry{
		Entity: "task", EntityID: task.ID.String(), Action: "publish",
		FromState: string(transition.From), ToState: string(transition.To), Actor: schedulerActor, At: transition.At,
	}); err != nil {
		return nil, err
	}
	if err := c.Claims.MarkPublished(ctx, claimed.Event.ID, now); err != nil {
		return nil, err
	}
	c.Logger.InfoContext(ctx, "task published", "task_id", task.ID.String(), "queue", job.Queue.String(), "status", string(transition.To))
	return nil, nil
}

// job builds what the broker needs from a task.
func (d *Dispatcher) job(task domain.Snapshot) (execution.Job, error) {
	taskType, known := d.config.Registry.Lookup(task.Type)
	if !known {
		return execution.Job{}, errors.New("the task type is not registered")
	}
	queue, err := execution.NewQueue(string(taskType.Runtime), string(task.Priority))
	if err != nil {
		return execution.Job{}, err
	}
	job := execution.Job{
		TaskID: task.ID.String(), Type: task.Type, Queue: queue, Payload: task.Payload, Trace: task.TraceID,
		Timeout: task.Timeout, MaxRetry: task.MaxRetries,
	}
	if task.ProcessAt != nil {
		job.ProcessAt = *task.ProcessAt
	}
	return job, nil
}

// cancel makes the broker follow a cancellation: the job of a cancelled task leaves its queue, and the
// worker of a running task is asked to stop (ADR-0112). The stored state decides, so a task that is in
// any other state has nothing to do.
func (d *Dispatcher) cancel(ctx context.Context, claimed ports.ClaimedEvent) (brokerErr, err error) {
	c, task := d.config, claimed.Task
	var done error
	switch {
	case task.Status == domain.StatusCancelled:
		job, err := d.job(task)
		if err != nil {
			c.Logger.ErrorContext(ctx, "cancellation cannot be published", "task_id", task.ID.String(), "reason", err.Error())
			break
		}
		// A job that a worker already has is left to it: the stored state tells it what to do.
		if done = c.Broker.Remove(ctx, job.Queue, task.ID.String()); errors.Is(done, execution.ErrActive) {
			done = nil
		}
	case task.Status == domain.StatusRunning && task.CancelRequestedAt != nil:
		done = c.Broker.Cancel(ctx, task.ID.String())
	}
	if done != nil {
		if kernel.KindOf(done) == kernel.KindUnavailable {
			return done, nil
		}
		c.Logger.ErrorContext(ctx, "cancellation cannot be published", "task_id", task.ID.String(), "reason", done.Error())
		return nil, nil
	}
	if err := c.Claims.MarkPublished(ctx, claimed.Event.ID, c.Clock.Now()); err != nil {
		return nil, err
	}
	c.Logger.InfoContext(ctx, "cancellation signalled", "task_id", task.ID.String(), "status", string(task.Status))
	return nil, nil
}
