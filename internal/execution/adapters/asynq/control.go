package asynqadapter

import (
	"context"
	"errors"
	"time"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

// Control reads and pauses the Asynq queues (ADR-0120, ADR-0121).
type Control struct {
	inspector *asynq.Inspector
	redis     redis.UniversalClient
}

// NewControl returns a control that uses the Redis client of the process. It does not close it.
func NewControl(redis redis.UniversalClient) *Control {
	return &Control{inspector: asynq.NewInspectorFromRedisClient(redis), redis: redis}
}

// State returns what Asynq knows about the queue. A queue that was never used has the zero state, except
// that it may be paused before anyone used it.
func (c *Control) State(ctx context.Context, queue domain.Queue) (domain.QueueState, error) {
	paused, err := c.paused(ctx, queue)
	if err != nil {
		return domain.QueueState{}, err
	}
	// Asynq lists a queue in this set from its first task on; GetQueueInfo fails for a queue that is not in it,
	// with an error that cannot be told from a broken connection.
	known, err := c.redis.SIsMember(ctx, "asynq:queues", queue.String()).Result()
	if err != nil {
		return domain.QueueState{}, unavailable(err)
	}
	if !known {
		return domain.QueueState{Paused: paused}, nil
	}
	info, err := c.inspector.GetQueueInfo(queue.String())
	switch {
	case errors.Is(err, asynq.ErrQueueNotFound):
		return domain.QueueState{Paused: paused}, nil
	case err != nil:
		return domain.QueueState{}, unavailable(err)
	}
	return domain.QueueState{
		Paused: paused,
		Depth: domain.Depth{
			Pending: info.Pending, Active: info.Active, Scheduled: info.Scheduled, Retry: info.Retry, Archived: info.Archived,
		},
		ProcessedToday: info.Processed, FailedToday: info.Failed, Latency: info.Latency,
	}, nil
}

// Pause pauses the queue, even if nobody used it yet. Asynq's own call refuses a queue that it does not know, so
// the flag is set as Asynq does it: the key `asynq:{queue}:paused` holds the time of the pause. A server does not
// fetch from a queue whose key exists. The tests check this against a real server.
func (c *Control) Pause(ctx context.Context, queue domain.Queue) (bool, error) {
	created, err := c.redis.SetNX(ctx, pausedKey(queue), time.Now().Unix(), 0).Result()
	if err != nil {
		return false, unavailable(err)
	}
	return !created, nil
}

// Resume removes the flag of the pause.
func (c *Control) Resume(ctx context.Context, queue domain.Queue) (bool, error) {
	deleted, err := c.redis.Del(ctx, pausedKey(queue)).Result()
	if err != nil {
		return false, unavailable(err)
	}
	return deleted > 0, nil
}

// paused tells whether the flag of Asynq is set. GetQueueInfo cannot tell it for a queue that was never used.
func (c *Control) paused(ctx context.Context, queue domain.Queue) (bool, error) {
	exists, err := c.redis.Exists(ctx, pausedKey(queue)).Result()
	if err != nil {
		return false, unavailable(err)
	}
	return exists > 0, nil
}

func pausedKey(queue domain.Queue) string { return "asynq:{" + queue.String() + "}:paused" }
