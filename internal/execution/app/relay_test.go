package app_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
)

// dispatcher answers the rounds of the relay from a script and records them.
type dispatcher struct {
	mu     sync.Mutex
	taken  []int // what each round returns; after the end, zero
	errs   map[int]error
	limits []int
	times  []time.Time
	ctxErr []error // the error of the context of each round when it ended
	work   time.Duration
	called chan struct{}
}

func (d *dispatcher) DispatchBatch(ctx context.Context, limit int) (int, error) {
	d.mu.Lock()
	n := len(d.limits)
	d.limits = append(d.limits, limit)
	d.times = append(d.times, time.Now())
	taken := 0
	if n < len(d.taken) {
		taken = d.taken[n]
	}
	err := d.errs[n]
	called := d.called
	d.mu.Unlock()

	if called != nil {
		select {
		case called <- struct{}{}:
		default:
		}
	}
	time.Sleep(d.work)
	d.mu.Lock()
	d.ctxErr = append(d.ctxErr, ctx.Err())
	d.mu.Unlock()
	return taken, err
}

func (d *dispatcher) calls() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.limits)
}

func relay(d *dispatcher, settings app.RelaySettings) *app.Relay {
	return app.NewRelay(d, settings, slog.New(slog.DiscardHandler))
}

func run(t *testing.T, r *app.Relay) (cancel func(), done chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done = make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	t.Cleanup(cancel)
	return cancel, done
}

// AC-018-08
func TestRelayTakesBatchesAtOnce(t *testing.T) {
	d := &dispatcher{taken: []int{10, 10, 10, 4}}
	cancel, done := run(t, relay(d, app.RelaySettings{Poll: 400 * time.Millisecond, Batch: 10, Grace: time.Second, ErrorWait: time.Second}))
	require.Eventually(t, func() bool { return d.calls() >= 5 }, 3*time.Second, 5*time.Millisecond)
	cancel()
	require.NoError(t, <-done)

	d.mu.Lock()
	defer d.mu.Unlock()
	for _, limit := range d.limits {
		assert.Equal(t, 10, limit, "the batch of the settings")
	}
	assert.Less(t, d.times[3].Sub(d.times[0]), 300*time.Millisecond, "full batches are followed at once")
	assert.GreaterOrEqual(t, d.times[4].Sub(d.times[3]), 350*time.Millisecond, "a short batch waits the poll")
}

func TestRelayWaitsLongerAfterAnError(t *testing.T) {
	d := &dispatcher{errs: map[int]error{0: errors.New("redis is down")}}
	cancel, done := run(t, relay(d, app.RelaySettings{Poll: 10 * time.Millisecond, Batch: 10, Grace: time.Second, ErrorWait: 300 * time.Millisecond}))
	require.Eventually(t, func() bool { return d.calls() >= 3 }, 3*time.Second, 5*time.Millisecond)
	cancel()
	require.NoError(t, <-done)

	d.mu.Lock()
	defer d.mu.Unlock()
	assert.GreaterOrEqual(t, d.times[1].Sub(d.times[0]), 250*time.Millisecond, "after an error")
	assert.Less(t, d.times[2].Sub(d.times[1]), 200*time.Millisecond, "back to the poll after a good round")
}

// AC-018-09
func TestRelayFinishesTheRound(t *testing.T) {
	d := &dispatcher{work: 300 * time.Millisecond, called: make(chan struct{}, 1)}
	cancel, done := run(t, relay(d, app.RelaySettings{Poll: 10 * time.Millisecond, Batch: 10, Grace: 5 * time.Second, ErrorWait: time.Second}))
	<-d.called
	cancel() // the round is in progress

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		require.FailNow(t, "the relay did not stop")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	require.Len(t, d.ctxErr, 1, "no new round starts")
	assert.NoError(t, d.ctxErr[0], "the round in progress was not cancelled")
}

func TestRelayStopsAtOnceWhenIdle(t *testing.T) {
	d := &dispatcher{}
	cancel, done := run(t, relay(d, app.RelaySettings{Poll: time.Hour, Batch: 10, Grace: time.Second, ErrorWait: time.Hour}))
	require.Eventually(t, func() bool { return d.calls() == 1 }, 2*time.Second, 5*time.Millisecond)
	started := time.Now()
	cancel()
	require.NoError(t, <-done)
	assert.Less(t, time.Since(started), time.Second)
}

func TestRoundIsBoundedByTheGrace(t *testing.T) {
	var deadline time.Time
	check := dispatcherFunc(func(ctx context.Context, _ int) (int, error) {
		deadline, _ = ctx.Deadline()
		return 0, nil
	})
	cancel, done := run(t, app.NewRelay(check, app.RelaySettings{Poll: time.Hour, Batch: 1, Grace: 4 * time.Second, ErrorWait: time.Hour}, slog.New(slog.DiscardHandler)))
	time.Sleep(100 * time.Millisecond)
	cancel()
	require.NoError(t, <-done)
	assert.WithinDuration(t, time.Now().Add(4*time.Second), deadline, 2*time.Second)
}

type dispatcherFunc func(context.Context, int) (int, error)

func (f dispatcherFunc) DispatchBatch(ctx context.Context, limit int) (int, error) {
	return f(ctx, limit)
}

// AC-024-07: a failed round is logged with the name of the loop, and the next one works.
func TestRelayNamesItsLoopInTheLogs(t *testing.T) {
	d := &dispatcher{taken: []int{0, 3}, errs: map[int]error{0: errors.New("database away")}}
	logs := &syncLogs{}
	r := app.NewRelay(d, app.RelaySettings{
		Name: "scheduled", Poll: 5 * time.Millisecond, Batch: 10, Grace: time.Second, ErrorWait: 5 * time.Millisecond,
	}, slog.New(slog.NewJSONHandler(logs, nil)))
	cancel, done := run(t, r)
	require.Eventually(t, func() bool { return d.calls() >= 3 }, 3*time.Second, 5*time.Millisecond)
	cancel()
	require.NoError(t, <-done)
	assert.Contains(t, logs.String(), "scheduled round failed")
	assert.Contains(t, logs.String(), "database away")

	other := &syncLogs{}
	failing := &dispatcher{errs: map[int]error{0: errors.New("x")}}
	cancel, done = run(t, app.NewRelay(failing, app.RelaySettings{
		Poll: 5 * time.Millisecond, Batch: 10, Grace: time.Second, ErrorWait: 5 * time.Millisecond,
	}, slog.New(slog.NewJSONHandler(other, nil))))
	require.Eventually(t, func() bool { return failing.calls() >= 2 }, 3*time.Second, 5*time.Millisecond)
	cancel()
	require.NoError(t, <-done)
	assert.Contains(t, other.String(), "outbox round failed")
}

type syncLogs struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *syncLogs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *syncLogs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}
