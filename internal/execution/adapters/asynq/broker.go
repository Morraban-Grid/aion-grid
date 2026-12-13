// Package asynqadapter is the Broker of the execution module on Asynq and Redis (ADR-0099).
package asynqadapter

import (
	"context"
	"errors"
	"time"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// The broker is given more room than the task, so that it never ends a job before the worker has
// recorded the attempt (ADR-0102).
const (
	spareRetries = 1
	spareTimeout = 30 * time.Second
)

// Broker publishes jobs to Asynq queues and removes them.
type Broker struct {
	client    *asynq.Client
	inspector *asynq.Inspector
	redis     redis.UniversalClient
}

// NewBroker returns a broker that uses the Redis client of the process. It does not close it.
func NewBroker(redis redis.UniversalClient) *Broker {
	return &Broker{client: asynq.NewClientFromRedisClient(redis), inspector: asynq.NewInspectorFromRedisClient(redis), redis: redis}
}

// Enqueue publishes a job. The Asynq task id is the id of the task, so publishing it twice is
// detected, and a task that completed is not kept (ADR-0099).
func (b *Broker) Enqueue(ctx context.Context, job domain.Job) error {
	if err := job.Validate(); err != nil {
		return err
	}
	payload, err := Encode(job.Payload, job.Trace)
	if err != nil {
		return kernel.InvalidInput("the job cannot be published",
			kernel.FieldError{Field: "payload", Message: "has to be JSON"})
	}
	options := []asynq.Option{
		asynq.TaskID(job.TaskID),
		asynq.Queue(job.Queue.String()),
		asynq.Timeout(job.Timeout + spareTimeout),
		asynq.MaxRetry(job.MaxRetry + spareRetries),
	}
	if job.ProcessAt.After(time.Now()) {
		options = append(options, asynq.ProcessAt(job.ProcessAt))
	}
	_, err = b.client.EnqueueContext(ctx, asynq.NewTask(job.Type, payload), options...)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, asynq.ErrTaskIDConflict):
		return domain.ErrAlreadyEnqueued
	default:
		return unavailable(err)
	}
}

// Remove takes a task out of its queue before it runs.
func (b *Broker) Remove(_ context.Context, queue domain.Queue, taskID string) error {
	name := queue.String()
	for range 2 {
		info, err := b.inspector.GetTaskInfo(name, taskID)
		switch {
		case errors.Is(err, asynq.ErrTaskNotFound), errors.Is(err, asynq.ErrQueueNotFound):
			return nil
		case err != nil:
			return unavailable(err)
		}
		switch info.State {
		case asynq.TaskStateActive:
			return domain.ErrActive
		case asynq.TaskStateArchived, asynq.TaskStateCompleted:
			return nil
		}
		err = b.inspector.DeleteTask(name, taskID)
		if err == nil || errors.Is(err, asynq.ErrTaskNotFound) {
			return nil
		}
		// The task may have become active between the two calls: look at it again.
	}
	return unavailable(errors.New("the task could not be removed"))
}

// cancelChannel is the Redis channel on which the workers hear that a task was cancelled. Asynq's own
// cancellation is not used: it makes Asynq give up the job and deliver it again while the handler runs.
const cancelChannel = "aion:cancel"

// Cancel tells the worker that runs the task to cancel its handler. A message that nobody hears is not
// an error: the stored request decides how the task ends (ADR-0112).
func (b *Broker) Cancel(ctx context.Context, taskID string) error {
	if err := b.redis.Publish(ctx, cancelChannel, taskID).Err(); err != nil {
		return unavailable(err)
	}
	return nil
}

// unavailable hides the Redis error from clients; the cause is kept for the logs.
func unavailable(cause error) error {
	return kernel.WrapError(kernel.KindUnavailable, "the broker is not available", cause)
}
