//go:build integration

package asynqadapter_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	asynqadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/asynq"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// AC-033-01: a queue that Redis does not know has zeros and is not paused.
func TestAC_033_01_AnUnknownQueueHasZeros(t *testing.T) {
	r := newRig(t)
	state, err := asynqadapter.NewControl(r.client).State(context.Background(), queueOf(t, "go", "default"))
	require.NoError(t, err)
	assert.Equal(t, domain.QueueState{}, state)
}

// AC-033-02: the depth follows what was published, queue by queue.
func TestAC_033_02_TheDepthIsPerQueue(t *testing.T) {
	r := newRig(t)
	control := asynqadapter.NewControl(r.client)
	ctx := context.Background()
	for range 3 {
		require.NoError(t, r.broker.Enqueue(ctx, jobOn(t, kernel.UUIDv7Generator{}.NewID().String(), queueOf(t, "go", "default"))))
	}
	later := jobOn(t, kernel.UUIDv7Generator{}.NewID().String(), queueOf(t, "go", "default"))
	later.ProcessAt = time.Now().Add(time.Hour)
	require.NoError(t, r.broker.Enqueue(ctx, later))
	require.NoError(t, r.broker.Enqueue(ctx, jobOn(t, kernel.UUIDv7Generator{}.NewID().String(), queueOf(t, "python", "low"))))

	state, err := control.State(ctx, queueOf(t, "go", "default"))
	require.NoError(t, err)
	assert.Equal(t, domain.Depth{Pending: 3, Scheduled: 1}, state.Depth)
	other, err := control.State(ctx, queueOf(t, "python", "low"))
	require.NoError(t, err)
	assert.Equal(t, domain.Depth{Pending: 1}, other.Depth)
	empty, err := control.State(ctx, queueOf(t, "go", "critical"))
	require.NoError(t, err)
	assert.Equal(t, domain.Depth{}, empty.Depth)

	// The latency is the age of the oldest pending task.
	time.Sleep(1100 * time.Millisecond)
	state, err = control.State(ctx, queueOf(t, "go", "default"))
	require.NoError(t, err)
	assert.GreaterOrEqual(t, state.Latency, time.Second)
	assert.Less(t, state.Latency, time.Minute)
	assert.Zero(t, empty.Latency)
}

// AC-033-02: what a worker processed and what failed today are counted.
func TestAC_033_02_ProcessedAndFailedToday(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	failures := 0
	r.listen(t, goQueues(t), 2, func(_ context.Context, d delivery) error {
		if d.id == "fail" {
			failures++
			return kernel.NewError(kernel.KindInternal, "boom")
		}
		return nil
	})
	good := jobOn(t, "ok-1", queueOf(t, "go", "default"))
	bad := jobOn(t, "fail", queueOf(t, "go", "default"))
	bad.MaxRetry = 0
	require.NoError(t, r.broker.Enqueue(ctx, good))
	require.NoError(t, r.broker.Enqueue(ctx, bad))
	control := asynqadapter.NewControl(r.client)
	require.Eventually(t, func() bool {
		state, err := control.State(ctx, queueOf(t, "go", "default"))
		return err == nil && state.ProcessedToday >= 2 && state.FailedToday >= 1
	}, 20*time.Second, 50*time.Millisecond)
}

// AC-033-03, AC-033-05, AC-033-06: the pause is kept in Redis, and the broker agrees with it.
func TestAC_033_03_05_06_PauseAndResume(t *testing.T) {
	r := newRig(t)
	control := asynqadapter.NewControl(r.client)
	ctx := context.Background()
	queue := queueOf(t, "go", "high")

	was, err := control.Pause(ctx, queue)
	require.NoError(t, err)
	assert.False(t, was)
	state, err := control.State(ctx, queue)
	require.NoError(t, err)
	assert.True(t, state.Paused, "paused even though nobody ever used the queue")
	was, err = control.Pause(ctx, queue)
	require.NoError(t, err)
	assert.True(t, was, "pausing again changes nothing")

	require.NoError(t, r.broker.Enqueue(ctx, jobOn(t, kernel.UUIDv7Generator{}.NewID().String(), queue)))
	info, err := r.inspector.GetQueueInfo("go.high")
	require.NoError(t, err)
	assert.True(t, info.Paused, "Asynq sees the flag")
	assert.Equal(t, 1, info.Pending, "a paused queue still takes tasks")

	other, err := control.State(ctx, queueOf(t, "go", "low"))
	require.NoError(t, err)
	assert.False(t, other.Paused)

	was, err = control.Resume(ctx, queue)
	require.NoError(t, err)
	assert.True(t, was)
	was, err = control.Resume(ctx, queue)
	require.NoError(t, err)
	assert.False(t, was, "resuming again changes nothing")
	state, err = control.State(ctx, queue)
	require.NoError(t, err)
	assert.False(t, state.Paused)
}

// AC-033-03, AC-033-04: a server does not take tasks from a paused queue until it is resumed.
func TestAC_033_03_04_APausedQueueRunsNothing(t *testing.T) {
	r := newRig(t)
	control := asynqadapter.NewControl(r.client)
	ctx := context.Background()
	_, err := control.Pause(ctx, queueOf(t, "go", "default"))
	require.NoError(t, err)
	seen := newRecorder()
	r.listen(t, goQueues(t), 2, seen.handle)

	require.NoError(t, r.broker.Enqueue(ctx, jobOn(t, "held", queueOf(t, "go", "default"))))
	require.NoError(t, r.broker.Enqueue(ctx, jobOn(t, "free", queueOf(t, "go", "low"))))
	assert.Equal(t, "free", seen.next(t, 20*time.Second).id, "the other queue keeps running")
	time.Sleep(time.Second)
	assert.Empty(t, seen.seen, "nothing came from the paused queue")

	_, err = control.Resume(ctx, queueOf(t, "go", "default"))
	require.NoError(t, err)
	assert.Equal(t, "held", seen.next(t, 20*time.Second).id)
}

// AC-033-12: a Redis that does not answer is unavailable, not an internal error.
func TestAC_033_12_RedisDown(t *testing.T) {
	r := newRig(t)
	control := asynqadapter.NewControl(r.client)
	require.NoError(t, r.client.Close())
	ctx := context.Background()
	queue := queueOf(t, "go", "default")
	_, err := control.State(ctx, queue)
	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err))
	_, err = control.Pause(ctx, queue)
	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err))
	_, err = control.Resume(ctx, queue)
	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err))
}
