//go:build integration

package asynqadapter_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	asynqadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/asynq"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

// lockedBuffer is a log destination that several goroutines write.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// scripted answers each delivery with the next verdict and notes when it came.
type scripted struct {
	mu       sync.Mutex
	verdicts []domain.Verdict
	times    []time.Time
	done     chan struct{}
}

func newScripted(verdicts ...domain.Verdict) *scripted {
	return &scripted{verdicts: verdicts, done: make(chan struct{})}
}

func (s *scripted) Run(_ context.Context, _ domain.Delivery) domain.Verdict {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.times = append(s.times, time.Now())
	if len(s.times) == len(s.verdicts) {
		defer close(s.done)
	}
	return s.verdicts[len(s.times)-1]
}

func (s *scripted) Drain(context.Context) {}

func (s *scripted) wait(t *testing.T) []time.Time {
	t.Helper()
	select {
	case <-s.done:
	case <-time.After(30 * time.Second):
		require.FailNow(t, "the deliveries did not come")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Time(nil), s.times...)
}

// fractions gives the jitter one value after the other.
func fractions(values ...float64) func() float64 {
	var mu sync.Mutex
	next := 0
	return func() float64 {
		mu.Lock()
		defer mu.Unlock()
		v := values[min(next, len(values)-1)]
		next++
		return v
	}
}

// serve runs a server with a script until the test ends.
func (r rig) serve(t *testing.T, processor *scripted, options asynqadapter.ServerOptions) *lockedBuffer {
	t.Helper()
	logs := &lockedBuffer{}
	options.Queues = map[string]int{"go.default": 1}
	options.Concurrency = 1
	options.DrainTimeout = time.Second
	options.TaskCheck, options.DelayedCheck = 20*time.Millisecond, 50*time.Millisecond
	options.Logger = slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	ctx, stop := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		assert.NoError(t, asynqadapter.NewServer(r.client, processor, options).Run(ctx))
	}()
	t.Cleanup(func() { stop(); <-finished })
	return logs
}

// AC-025-04, AC-025-05, AC-025-09
func TestAC_025_04_RetriesWaitForTheBackoff(t *testing.T) {
	r := newRig(t)
	processor := newScripted(domain.VerdictRetry, domain.VerdictRetry, domain.VerdictRetry, domain.VerdictDone)
	logs := r.serve(t, processor, asynqadapter.ServerOptions{
		RetryBase: 2 * time.Second, RetryCap: 5 * time.Second,
		Jitter: fractions(0.6, 0.9, 0.5),
	})
	job := jobOn(t, "0190f3c4-0000-7000-8000-000000000025", queueOf(t, "go", "default"))
	job.MaxRetry = 5
	require.NoError(t, r.broker.Enqueue(context.Background(), job))

	waits := []time.Duration{1200 * time.Millisecond, 3600 * time.Millisecond, 2500 * time.Millisecond}
	times := processor.wait(t)
	require.Len(t, times, 4)
	// ceilings 2 s, 4 s, 5 s (8 s cut by the cap); waits 1.2 s, 3.6 s, 2.5 s. Asynq keeps the time of
	// a retry in whole seconds, so a delivery can come up to a second early.
	for i, wait := range waits {
		gap := times[i+1].Sub(times[i])
		assert.GreaterOrEqual(t, gap, wait-time.Second, "retry %d waits for its backoff", i+1)
		assert.Less(t, gap, wait+2*time.Second, "retry %d does not wait much longer", i+1)
	}

	scheduled := 0
	for line := range strings.SplitSeq(strings.TrimSpace(logs.String()), "\n") {
		var entry map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &entry))
		if entry["msg"] != "retry scheduled" {
			continue
		}
		scheduled++
		assert.Equal(t, job.TaskID, entry["task_id"])
		assert.EqualValues(t, scheduled, entry["attempt"])
		wait, ok := entry["wait"].(float64)
		require.True(t, ok, "wait is logged as a duration: %v", entry["wait"])
		assert.EqualValues(t, waits[scheduled-1], time.Duration(wait))
	}
	assert.Equal(t, 3, scheduled)
	assert.NotContains(t, logs.String(), "sleep_ms", "the payload is never logged")
}

// AC-025-10
func TestAC_025_10_OtherDelaysKeepTheirOwn(t *testing.T) {
	r := newRig(t)
	processor := newScripted(domain.VerdictWait, domain.VerdictRequeue, domain.VerdictDone)
	r.serve(t, processor, asynqadapter.ServerOptions{
		RetryBase: time.Hour, RetryCap: time.Hour, Jitter: fractions(0.99),
		WaitDelay: 2 * time.Second,
	})
	require.NoError(t, r.broker.Enqueue(context.Background(), jobOn(t, "0190f3c4-0000-7000-8000-000000000026", queueOf(t, "go", "default"))))

	times := processor.wait(t)
	require.Len(t, times, 3)
	assert.GreaterOrEqual(t, times[1].Sub(times[0]), time.Second, "a job that waits uses the wait delay (Asynq counts whole seconds)")
	assert.Less(t, times[1].Sub(times[0]), 5*time.Second, "not the backoff of an hour")
	assert.Less(t, times[2].Sub(times[1]), time.Second, "a requeue is delivered at once")
}

// holding keeps every job until its cancellation arrives or the test ends.
type holding struct {
	started   chan string
	cancelled chan string
}

func (h *holding) Run(ctx context.Context, delivery domain.Delivery) domain.Verdict {
	h.started <- delivery.TaskID
	select {
	case <-delivery.Cancelled:
		h.cancelled <- delivery.TaskID
	case <-ctx.Done():
	case <-time.After(20 * time.Second):
	}
	return domain.VerdictDone
}

func (*holding) Drain(context.Context) {}

// AC-028-05
func TestAC_028_05_TheBrokerCancelsTheJobThatRuns(t *testing.T) {
	r := newRig(t)
	processor := &holding{started: make(chan string, 2), cancelled: make(chan string, 2)}
	opts := asynqadapter.ServerOptions{Queues: map[string]int{"go.default": 1}, Concurrency: 2, DrainTimeout: time.Second,
		TaskCheck: 20 * time.Millisecond, DelayedCheck: 50 * time.Millisecond}
	opts.Logger = slog.New(slog.NewJSONHandler(&lockedBuffer{}, nil))
	ctx, stop := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		assert.NoError(t, asynqadapter.NewServer(r.client, processor, opts).Run(ctx))
	}()
	t.Cleanup(func() { stop(); <-finished })

	queue := queueOf(t, "go", "default")
	first := jobOn(t, "0190f3c4-0000-7000-8000-000000000028", queue)
	second := jobOn(t, "0190f3c4-0000-7000-8000-000000000029", queue)
	require.NoError(t, r.broker.Enqueue(context.Background(), first))
	require.NoError(t, r.broker.Enqueue(context.Background(), second))
	for range 2 {
		select {
		case <-processor.started:
		case <-time.After(15 * time.Second):
			require.FailNow(t, "the jobs did not start")
		}
	}

	require.NoError(t, r.broker.Cancel(context.Background(), first.TaskID))
	select {
	case id := <-processor.cancelled:
		assert.Equal(t, first.TaskID, id)
	case <-time.After(10 * time.Second):
		require.FailNow(t, "the job was not told to cancel")
	}
	select {
	case id := <-processor.cancelled:
		assert.Fail(t, "another job was cancelled", id)
	case <-time.After(time.Second):
	}

	require.NoError(t, r.broker.Cancel(context.Background(), "0190f3c4-0000-7000-8000-00000000ffff"),
		"a task that nobody runs is not an error")
}
