//go:build integration

package asynqadapter_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/redis"

	asynqadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/asynq"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

var weights = domain.Weights{Critical: 8, High: 4, Default: 2, Low: 1}

// rig is a real Redis 8, the broker, and an inspector to look inside.
type rig struct {
	client    *goredis.Client
	broker    *asynqadapter.Broker
	inspector *asynq.Inspector
}

func newRig(t *testing.T) rig {
	t.Helper()
	ctx := context.Background()
	container, err := redis.Run(ctx, "redis:8.12.0-alpine")
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	url, err := container.ConnectionString(ctx)
	require.NoError(t, err)
	options, err := goredis.ParseURL(url)
	require.NoError(t, err)
	client := goredis.NewClient(options)
	t.Cleanup(func() { _ = client.Close() })
	inspector := asynq.NewInspectorFromRedisClient(client)
	t.Cleanup(func() { _ = inspector.Close() })
	return rig{client: client, broker: asynqadapter.NewBroker(client), inspector: inspector}
}

func queueOf(t *testing.T, runtime, priority string) domain.Queue {
	t.Helper()
	queue, err := domain.NewQueue(runtime, priority)
	require.NoError(t, err)
	return queue
}

func jobOn(t *testing.T, id string, queue domain.Queue) domain.Job {
	t.Helper()
	return domain.Job{
		TaskID: id, Type: "chaos.run", Queue: queue, Payload: []byte(`{"sleep_ms":1}`),
		Trace: "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01", Timeout: time.Minute, MaxRetry: 3,
	}
}

// delivery is what a handler saw.
type delivery struct {
	id, kind, queue string
	payload, trace  string
	deadline        time.Time
	retried         int
}

// listen starts an Asynq server on the queues of a runtime, like a worker would.
func (r rig) listen(t *testing.T, queues map[string]int, concurrency int, handle func(context.Context, delivery) error) {
	t.Helper()
	server := asynq.NewServerFromRedisClient(r.client, asynq.Config{
		Concurrency:              concurrency,
		Queues:                   queues,
		RetryDelayFunc:           func(int, error, *asynq.Task) time.Duration { return 10 * time.Millisecond },
		DelayedTaskCheckInterval: 100 * time.Millisecond,
		TaskCheckInterval:        50 * time.Millisecond,
		ShutdownTimeout:          2 * time.Second,
		Logger:                   quiet{},
	})
	err := server.Start(asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		payload, trace, err := asynqadapter.Decode(task.Payload())
		if err != nil {
			return errors.Join(err, asynq.SkipRetry)
		}
		d := delivery{kind: task.Type(), payload: string(payload), trace: trace}
		d.id, _ = asynq.GetTaskID(ctx)
		d.queue, _ = asynq.GetQueueName(ctx)
		d.retried, _ = asynq.GetRetryCount(ctx)
		d.deadline, _ = ctx.Deadline()
		return handle(ctx, d)
	}))
	require.NoError(t, err)
	t.Cleanup(server.Shutdown)
}

type quiet struct{}

func (quiet) Debug(...any) {}
func (quiet) Info(...any)  {}
func (quiet) Warn(...any)  {}
func (quiet) Error(...any) {}
func (quiet) Fatal(...any) {}

func goQueues(t *testing.T) map[string]int {
	t.Helper()
	queues, err := domain.Queues("go", weights)
	require.NoError(t, err)
	return queues
}

// recorder collects deliveries.
type recorder struct {
	mu   sync.Mutex
	list []delivery
	seen chan delivery
}

func newRecorder() *recorder { return &recorder{seen: make(chan delivery, 1000)} }

func (r *recorder) handle(_ context.Context, d delivery) error {
	r.mu.Lock()
	r.list = append(r.list, d)
	r.mu.Unlock()
	r.seen <- d
	return nil
}

func (r *recorder) next(t *testing.T, within time.Duration) delivery {
	t.Helper()
	select {
	case d := <-r.seen:
		return d
	case <-time.After(within):
		require.FailNow(t, "nothing was delivered")
		return delivery{}
	}
}

func (r *recorder) nothingFor(t *testing.T, wait time.Duration) {
	t.Helper()
	select {
	case d := <-r.seen:
		require.FailNow(t, "unexpected delivery", "%+v", d)
	case <-time.After(wait):
	}
}

// AC-017-01
func TestAC_017_01_EnqueueAndReceive(t *testing.T) {
	r := newRig(t)
	seen := newRecorder()
	r.listen(t, map[string]int{"go.default": 1}, 1, seen.handle)
	job := jobOn(t, "0190f3c4-0000-7000-8000-000000000001", queueOf(t, "go", "default"))
	require.NoError(t, r.broker.Enqueue(context.Background(), job))

	got := seen.next(t, 10*time.Second)
	assert.Equal(t, job.TaskID, got.id, "the Asynq id is the Aion id")
	assert.Equal(t, "chaos.run", got.kind)
	assert.Equal(t, "go.default", got.queue)
	assert.Equal(t, `{"sleep_ms":1}`, got.payload)
	assert.Equal(t, job.Trace, got.trace)
	assert.WithinDuration(t, time.Now().Add(time.Minute), got.deadline, 5*time.Second, "the timeout of the job")
}

// AC-017-03
func TestAC_017_03_WeightedConsumption(t *testing.T) {
	r := newRig(t)
	critical, low := queueOf(t, "go", "critical"), queueOf(t, "go", "low")
	for i := range 30 {
		require.NoError(t, r.broker.Enqueue(context.Background(), jobOn(t, "critical-"+string(rune('a'+i)), critical)))
		require.NoError(t, r.broker.Enqueue(context.Background(), jobOn(t, "low-"+string(rune('a'+i)), low)))
	}
	seen := newRecorder()
	r.listen(t, goQueues(t), 1, seen.handle)

	firstCritical := 0
	for range 20 {
		if seen.next(t, 15*time.Second).queue == "go.critical" {
			firstCritical++
		}
	}
	assert.GreaterOrEqual(t, firstCritical, 12, "with weights 8 and 1 about 18 of the first 20 are critical")
}

// AC-017-04
func TestAC_017_04_RuntimesAreSeparate(t *testing.T) {
	r := newRig(t)
	goSeen := newRecorder()
	r.listen(t, goQueues(t), 2, goSeen.handle)
	require.NoError(t, r.broker.Enqueue(context.Background(), jobOn(t, "py-task", queueOf(t, "python", "default"))))
	require.NoError(t, r.broker.Enqueue(context.Background(), jobOn(t, "go-task", queueOf(t, "go", "default"))))

	assert.Equal(t, "go-task", goSeen.next(t, 10*time.Second).id)
	goSeen.nothingFor(t, 1500*time.Millisecond)

	pyQueues, err := domain.Queues("python", weights)
	require.NoError(t, err)
	pySeen := newRecorder()
	r.listen(t, pyQueues, 2, pySeen.handle)
	got := pySeen.next(t, 10*time.Second)
	assert.Equal(t, "py-task", got.id)
	assert.Equal(t, "py.default", got.queue)
}

// AC-017-05
func TestAC_017_05_AlreadyEnqueued(t *testing.T) {
	r := newRig(t)
	job := jobOn(t, "same-task", queueOf(t, "go", "default"))
	require.NoError(t, r.broker.Enqueue(context.Background(), job))
	err := r.broker.Enqueue(context.Background(), job)
	assert.ErrorIs(t, err, domain.ErrAlreadyEnqueued)

	seen := newRecorder()
	r.listen(t, goQueues(t), 2, seen.handle)
	assert.Equal(t, "same-task", seen.next(t, 10*time.Second).id)
	seen.nothingFor(t, 1*time.Second)
}

// AC-017-06
func TestAC_017_06_Delayed(t *testing.T) {
	r := newRig(t)
	seen := newRecorder()
	r.listen(t, goQueues(t), 2, seen.handle)
	queue := queueOf(t, "go", "default")

	later := jobOn(t, "later", queue)
	later.ProcessAt = time.Now().Add(2500 * time.Millisecond)
	require.NoError(t, r.broker.Enqueue(context.Background(), later))
	info, err := r.inspector.GetTaskInfo("go.default", "later")
	require.NoError(t, err)
	assert.Equal(t, asynq.TaskStateScheduled, info.State)

	seen.nothingFor(t, 1500*time.Millisecond)
	assert.Equal(t, "later", seen.next(t, 8*time.Second).id, "delivered once the time has come")

	past := jobOn(t, "past", queue)
	past.ProcessAt = time.Now().Add(-time.Hour)
	require.NoError(t, r.broker.Enqueue(context.Background(), past))
	assert.Equal(t, "past", seen.next(t, 5*time.Second).id, "a time in the past means now")
}

// AC-017-07
func TestAC_017_07_Remove(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	queue := queueOf(t, "go", "default")

	// Waiting and scheduled tasks are removed and never delivered.
	require.NoError(t, r.broker.Enqueue(ctx, jobOn(t, "waiting", queue)))
	scheduled := jobOn(t, "scheduled", queue)
	scheduled.ProcessAt = time.Now().Add(time.Hour)
	require.NoError(t, r.broker.Enqueue(ctx, scheduled))
	require.NoError(t, r.broker.Remove(ctx, queue, "waiting"))
	require.NoError(t, r.broker.Remove(ctx, queue, "scheduled"))
	for _, id := range []string{"waiting", "scheduled"} {
		_, err := r.inspector.GetTaskInfo("go.default", id)
		assert.ErrorIs(t, err, asynq.ErrTaskNotFound, id)
	}

	// A task that is not there is not an error, in a queue that exists or not.
	assert.NoError(t, r.broker.Remove(ctx, queue, "never-existed"))
	assert.NoError(t, r.broker.Remove(ctx, queueOf(t, "python", "low"), "never-existed"))

	// A task in the retry state is removed too; a dead one is left alone; a running one is not stopped.
	var active atomic.Bool
	release := make(chan struct{})
	finished := make(chan struct{})
	r.listenWithDelay(t, goQueues(t), time.Hour, func(_ context.Context, d delivery) error {
		switch d.id {
		case "retrying":
			return errors.New("try later")
		case "dead":
			return errors.Join(errors.New("never"), asynq.SkipRetry)
		case "running":
			active.Store(true)
			<-release
			close(finished)
		}
		return nil
	})
	for _, id := range []string{"retrying", "dead", "running"} {
		require.NoError(t, r.broker.Enqueue(ctx, jobOn(t, id, queue)))
	}
	require.Eventually(t, func() bool {
		a, e1 := r.inspector.GetTaskInfo("go.default", "retrying")
		b, e2 := r.inspector.GetTaskInfo("go.default", "dead")
		return e1 == nil && e2 == nil && a.State == asynq.TaskStateRetry && b.State == asynq.TaskStateArchived && active.Load()
	}, 15*time.Second, 50*time.Millisecond)

	require.NoError(t, r.broker.Remove(ctx, queue, "retrying"))
	_, err := r.inspector.GetTaskInfo("go.default", "retrying")
	assert.ErrorIs(t, err, asynq.ErrTaskNotFound)

	require.NoError(t, r.broker.Remove(ctx, queue, "dead"))
	info, err := r.inspector.GetTaskInfo("go.default", "dead")
	require.NoError(t, err, "an archived task is not touched")
	assert.Equal(t, asynq.TaskStateArchived, info.State)

	assert.ErrorIs(t, r.broker.Remove(ctx, queue, "running"), domain.ErrActive)
	close(release)
	select {
	case <-finished:
	case <-time.After(10 * time.Second):
		require.FailNow(t, "the running task did not finish")
	}
}

// listenWithDelay is listen with a long retry delay, to keep a task in the retry state.
func (r rig) listenWithDelay(t *testing.T, queues map[string]int, delay time.Duration, handle func(context.Context, delivery) error) {
	t.Helper()
	server := asynq.NewServerFromRedisClient(r.client, asynq.Config{
		Concurrency:              4,
		Queues:                   queues,
		RetryDelayFunc:           func(int, error, *asynq.Task) time.Duration { return delay },
		DelayedTaskCheckInterval: 100 * time.Millisecond,
		TaskCheckInterval:        50 * time.Millisecond,
		ShutdownTimeout:          2 * time.Second,
		Logger:                   quiet{},
	})
	require.NoError(t, server.Start(asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		d := delivery{kind: task.Type()}
		d.id, _ = asynq.GetTaskID(ctx)
		return handle(ctx, d)
	})))
	t.Cleanup(server.Shutdown)
}

// AC-017-08
func TestAC_017_08_TimeoutAndRetries(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	queue := queueOf(t, "go", "default")

	var calls atomic.Int32
	var ended atomic.Int64
	started := make(chan time.Time, 10)
	r.listen(t, goQueues(t), 2, func(c context.Context, d delivery) error {
		switch d.id {
		case "failing":
			calls.Add(1)
			return errors.New("boom")
		case "slow":
			started <- time.Now()
			<-c.Done()
			ended.Store(time.Now().UnixNano())
			return c.Err()
		}
		return nil
	})

	failing := jobOn(t, "failing", queue)
	failing.MaxRetry = 2
	require.NoError(t, r.broker.Enqueue(ctx, failing))
	require.Eventually(t, func() bool {
		info, err := r.inspector.GetTaskInfo("go.default", "failing")
		return err == nil && info.State == asynq.TaskStateArchived
	}, 15*time.Second, 50*time.Millisecond)
	assert.Equal(t, int32(3), calls.Load(), "one run and two retries")

	slow := jobOn(t, "slow", queue)
	slow.Timeout, slow.MaxRetry = time.Second, 0
	require.NoError(t, r.broker.Enqueue(ctx, slow))
	began := <-started
	require.Eventually(t, func() bool { return ended.Load() != 0 }, 10*time.Second, 20*time.Millisecond)
	took := time.Duration(ended.Load() - began.UnixNano())
	assert.InDelta(t, float64(time.Second), float64(took), float64(700*time.Millisecond), "the context ends at the timeout")
}

// AC-017-09
func TestAC_017_09_Redis8(t *testing.T) {
	r := newRig(t)
	info, err := r.client.Info(context.Background(), "server").Result()
	require.NoError(t, err)
	assert.True(t, strings.Contains(info, "redis_version:8."), info)
}
