package app_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// attempts remembers what the runner asked and answers what the test says.
type attempts struct {
	mu        sync.Mutex
	start     domain.Start
	beginErr  error
	next      domain.Next
	finishErr error
	begun     []domain.BeginRequest
	endings   []domain.Ending
}

func (a *attempts) Begin(_ context.Context, request domain.BeginRequest) (domain.Start, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.begun = append(a.begun, request)
	return a.start, a.beginErr
}

func (a *attempts) Finish(ctx context.Context, _ domain.Start, ending domain.Ending) (domain.Next, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.NextDone, err
	}
	a.endings = append(a.endings, ending)
	return a.next, a.finishErr
}

func (a *attempts) ending(t *testing.T) domain.Ending {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	require.Len(t, a.endings, 1)
	return a.endings[0]
}

type handlerFunc func(context.Context, domain.Input) (domain.Result, error)

func (f handlerFunc) Handle(ctx context.Context, input domain.Input) (domain.Result, error) {
	return f(ctx, input)
}

var workerID = kernel.UUIDv7Generator{}.NewID()

func running(timeout time.Duration) *attempts {
	return &attempts{start: domain.Start{
		Action: domain.ActionRun, ExecutionID: kernel.UUIDv7Generator{}.NewID(), Timeout: timeout,
		Input: domain.Input{TaskID: uuid.New(), Type: "test.run", Payload: []byte(`{"secret":1}`), Attempt: 1},
	}}
}

func runner(a *attempts, handle handlerFunc) (*app.Runner, *bytes.Buffer) {
	logs := &bytes.Buffer{}
	handlers := map[string]ports.Handler{}
	if handle != nil {
		handlers["test.run"] = handle
	}
	return app.NewRunner(a, handlers, workerID, slog.New(slog.NewJSONHandler(logs, nil))), logs
}

func deliveryOf(a *attempts) domain.Delivery {
	return domain.Delivery{TaskID: a.start.Input.TaskID.String(), Type: "test.run", Trace: "trace-1"}
}

// AC-019-01, AC-019-02
func TestRunnerRunsTheHandler(t *testing.T) {
	a := running(time.Minute)
	var seen domain.Input
	r, logs := runner(a, func(_ context.Context, input domain.Input) (domain.Result, error) {
		seen = input
		return domain.Result{JSON: []byte(`{"ok":true}`), Refs: []string{"a"}}, nil
	})
	assert.Equal(t, domain.VerdictDone, r.Run(context.Background(), deliveryOf(a)))
	assert.Equal(t, a.start.Input, seen)
	assert.Equal(t, []domain.BeginRequest{{TaskID: a.start.Input.TaskID, WorkerID: workerID, Runnable: true}}, a.begun)
	ending := a.ending(t)
	assert.Equal(t, domain.EndSucceeded, ending.Kind)
	assert.Equal(t, `{"ok":true}`, string(ending.Result.JSON))
	assert.Equal(t, []string{"a"}, ending.Result.Refs)
	for _, want := range []string{a.start.Input.TaskID.String(), "trace-1", workerID.String()} {
		assert.Contains(t, logs.String(), want)
	}
	assert.NotContains(t, logs.String(), "secret")
	assert.NotContains(t, logs.String(), `ok\"`)
}

// AC-019-03
func TestRunnerFailures(t *testing.T) {
	long := strings.Repeat("é", 4000) + "\x00\xff"
	for name, test := range map[string]struct {
		handle handlerFunc
		want   string
	}{
		"error": {func(context.Context, domain.Input) (domain.Result, error) { return domain.Result{}, errors.New("boom") }, "boom"},
		"panic": {func(context.Context, domain.Input) (domain.Result, error) { panic("kaboom") }, "panic: kaboom"},
		"long": {func(context.Context, domain.Input) (domain.Result, error) {
			return domain.Result{}, errors.New("x\x00" + long)
		}, "x"},
	} {
		a := running(time.Minute)
		a.next = domain.NextRetry
		r, _ := runner(a, test.handle)
		assert.Equal(t, domain.VerdictRetry, r.Run(context.Background(), deliveryOf(a)), name)
		ending := a.ending(t)
		assert.Equal(t, domain.EndFailed, ending.Kind, name)
		assert.True(t, strings.HasPrefix(ending.Error, test.want), "%s: %q", name, ending.Error)
		assert.LessOrEqual(t, len(ending.Error), 4096, name)
		assert.True(t, utf8.ValidString(ending.Error), name)
		assert.NotContains(t, ending.Error, "\x00", name)
	}
}

// AC-019-06, AC-026-01, AC-026-03, AC-026-05
func TestRunnerTimeout(t *testing.T) {
	for name, handle := range map[string]handlerFunc{
		"obeys": func(ctx context.Context, _ domain.Input) (domain.Result, error) {
			<-ctx.Done()
			return domain.Result{}, ctx.Err()
		},
		"ignores": func(context.Context, domain.Input) (domain.Result, error) {
			time.Sleep(5 * time.Second)
			return domain.Result{}, nil
		},
	} {
		a := running(100 * time.Millisecond)
		a.next = domain.NextRetry
		r, logs := runner(a, handle)
		began := time.Now()
		assert.Equal(t, domain.VerdictRetry, r.Run(context.Background(), deliveryOf(a)), name)
		assert.Less(t, time.Since(began), 2*time.Second, name)
		ending := a.ending(t)
		assert.Equal(t, domain.EndTimedOut, ending.Kind, name)
		assert.Contains(t, ending.Error, "timeout", name)
		assert.Contains(t, logs.String(), `"msg":"attempt timed out"`, name)
		assert.Contains(t, logs.String(), `"level":"WARN"`, name)
		assert.Contains(t, logs.String(), `"task_id":"`+a.start.Input.TaskID.String()+`"`, name)
		assert.Contains(t, logs.String(), `"attempt":1`, name)
		assert.Contains(t, logs.String(), `"timeout":100000000`, name)
		assert.NotContains(t, logs.String(), "secret", name)
	}
}

// AC-019-10, AC-019-11
func TestRunnerWithoutRunning(t *testing.T) {
	for action, want := range map[domain.Action]domain.Verdict{
		domain.ActionDrop: domain.VerdictDone, domain.ActionWait: domain.VerdictWait,
	} {
		a := running(time.Minute)
		a.start.Action = action
		r, _ := runner(a, func(context.Context, domain.Input) (domain.Result, error) {
			panic("the handler must not run")
		})
		assert.Equal(t, want, r.Run(context.Background(), deliveryOf(a)))
		assert.Empty(t, a.endings)
	}

	a := running(time.Minute)
	a.start.Action = domain.ActionWait
	r, logs := runner(a, nil)
	assert.Equal(t, domain.VerdictWait, r.Run(context.Background(), deliveryOf(a)))
	require.Len(t, a.begun, 1)
	assert.False(t, a.begun[0].Runnable)
	assert.Contains(t, logs.String(), `"level":"WARN"`)

	delivery := deliveryOf(a)
	delivery.TaskID = "not-an-id"
	assert.Equal(t, domain.VerdictDone, r.Run(context.Background(), delivery))
	assert.Len(t, a.begun, 1)
}

// AC-019-14
func TestRunnerDatabaseFailures(t *testing.T) {
	ok := func(context.Context, domain.Input) (domain.Result, error) { return domain.Result{}, nil }
	a := running(time.Minute)
	a.beginErr = errors.New("down")
	r, _ := runner(a, ok)
	assert.Equal(t, domain.VerdictWait, r.Run(context.Background(), deliveryOf(a)))
	assert.Empty(t, a.endings)

	a = running(time.Minute)
	a.finishErr = errors.New("down")
	r, _ = runner(a, ok)
	assert.Equal(t, domain.VerdictWait, r.Run(context.Background(), deliveryOf(a)))
}

// AC-019-13
func TestRunnerDrainWaits(t *testing.T) {
	a := running(time.Minute)
	started, release := make(chan struct{}), make(chan struct{})
	r, _ := runner(a, func(context.Context, domain.Input) (domain.Result, error) {
		close(started)
		<-release
		return domain.Result{}, nil
	})
	verdict := make(chan domain.Verdict, 1)
	go func() { verdict <- r.Run(context.Background(), deliveryOf(a)) }()
	<-started
	drained := make(chan struct{})
	go func() { r.Drain(context.Background()); close(drained) }()
	select {
	case <-drained:
		t.Fatal("drained while a handler runs")
	case <-time.After(100 * time.Millisecond):
	}
	assert.Equal(t, domain.VerdictRequeue, r.Run(context.Background(), deliveryOf(a)), "nothing new starts")
	assert.Len(t, a.begun, 1)
	close(release)
	assert.Equal(t, domain.VerdictDone, <-verdict)
	<-drained
	assert.Equal(t, domain.EndSucceeded, a.ending(t).Kind)
}

// AC-019-13
func TestRunnerDrainInterrupts(t *testing.T) {
	a := running(time.Minute)
	a.next = domain.NextRetry
	started, cancelled := make(chan struct{}), make(chan struct{})
	r, _ := runner(a, func(ctx context.Context, _ domain.Input) (domain.Result, error) {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return domain.Result{}, ctx.Err()
	})
	verdict := make(chan domain.Verdict, 1)
	go func() { verdict <- r.Run(context.Background(), deliveryOf(a)) }()
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	r.Drain(ctx)
	assert.Equal(t, domain.EndInterrupted, a.ending(t).Kind, "saved before Drain returns")
	assert.Equal(t, domain.VerdictRequeue, <-verdict)
	<-cancelled
}

// AC-026-04
func TestAC_026_04_OnlyTheDeadlineIsATimeout(t *testing.T) {
	for name, handle := range map[string]handlerFunc{
		"error": func(context.Context, domain.Input) (domain.Result, error) {
			return domain.Result{}, errors.New("boom")
		},
		"panic": func(context.Context, domain.Input) (domain.Result, error) { panic("boom") },
	} {
		a := running(time.Minute)
		a.next = domain.NextRetry
		r, logs := runner(a, handle)
		assert.Equal(t, domain.VerdictRetry, r.Run(context.Background(), deliveryOf(a)), name)
		assert.Equal(t, domain.EndFailed, a.ending(t).Kind, name)
		assert.NotContains(t, logs.String(), "attempt timed out", name)
	}
}

// AC-028-05, AC-028-06
func TestAC_028_05_06_TheSignalCancelsTheHandler(t *testing.T) {
	a := running(time.Minute)
	a.next = domain.NextDone
	started := make(chan struct{})
	r, logs := runner(a, func(ctx context.Context, _ domain.Input) (domain.Result, error) {
		close(started)
		<-ctx.Done()
		return domain.Result{}, ctx.Err()
	})
	cancelled := make(chan struct{})
	delivery := deliveryOf(a)
	delivery.Cancelled = cancelled
	go func() {
		<-started
		close(cancelled)
	}()

	began := time.Now()
	assert.Equal(t, domain.VerdictDone, r.Run(context.Background(), delivery))
	assert.Less(t, time.Since(began), 5*time.Second, "it did not wait for the timeout")
	ending := a.ending(t)
	assert.Equal(t, domain.EndFailed, ending.Kind, "the stored request decides the final state, not the runner")
	assert.Contains(t, ending.Error, "canceled")
	assert.NotContains(t, logs.String(), "secret")
}

// AC-028-05
func TestASignalAfterTheEndChangesNothing(t *testing.T) {
	a := running(time.Minute)
	r, _ := runner(a, func(context.Context, domain.Input) (domain.Result, error) {
		return domain.Result{JSON: []byte(`{}`)}, nil
	})
	cancelled := make(chan struct{})
	delivery := deliveryOf(a)
	delivery.Cancelled = cancelled
	assert.Equal(t, domain.VerdictDone, r.Run(context.Background(), delivery))
	close(cancelled)
	assert.Equal(t, domain.EndSucceeded, a.ending(t).Kind)
}

// AC-029-02
func TestAC_029_02_TheRunnerCountsTheAttemptsThatRun(t *testing.T) {
	a := running(time.Minute)
	a.next = domain.NextDone
	started, release := make(chan struct{}), make(chan struct{})
	r, _ := runner(a, func(context.Context, domain.Input) (domain.Result, error) {
		close(started)
		<-release
		return domain.Result{JSON: []byte(`{}`)}, nil
	})
	assert.Zero(t, r.Running())
	done := make(chan domain.Verdict, 1)
	go func() { done <- r.Run(context.Background(), deliveryOf(a)) }()
	<-started
	assert.Equal(t, 1, r.Running())
	close(release)
	<-done
	assert.Zero(t, r.Running())
}

// AC-030-03
func TestAC_030_03_AHandlerThatNeverReturnsDoesNotBlockTheStop(t *testing.T) {
	a := running(time.Minute)
	a.next = domain.NextRetry
	started, forever := make(chan struct{}), make(chan struct{})
	defer close(forever)
	r, _ := runner(a, func(context.Context, domain.Input) (domain.Result, error) {
		close(started)
		<-forever // ignores its context
		return domain.Result{JSON: []byte(`{"late":true}`)}, nil
	})
	verdict := make(chan domain.Verdict, 1)
	go func() { verdict <- r.Run(context.Background(), deliveryOf(a)) }()
	<-started

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	began := time.Now()
	r.Drain(ctx)
	assert.Less(t, time.Since(began), 2*time.Second)
	assert.Equal(t, domain.VerdictRequeue, <-verdict)
	assert.Equal(t, domain.EndInterrupted, a.ending(t).Kind)
}

// AC-030-09
func TestAC_030_09_TheInterruptedAttemptIsLogged(t *testing.T) {
	a := running(time.Minute)
	a.next = domain.NextRetry
	started := make(chan struct{})
	r, logs := runner(a, func(ctx context.Context, _ domain.Input) (domain.Result, error) {
		close(started)
		<-ctx.Done()
		return domain.Result{}, ctx.Err()
	})
	verdict := make(chan domain.Verdict, 1)
	go func() { verdict <- r.Run(context.Background(), deliveryOf(a)) }()
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	r.Drain(ctx)
	<-verdict

	text := logs.String()
	assert.Contains(t, text, "attempt interrupted: the task goes back to its queue")
	assert.Contains(t, text, a.start.Input.TaskID.String())
	assert.Contains(t, text, `"attempt":1`)
	assert.NotContains(t, text, "secret", "never the payload")
}

// AC-036-11: a handler that says the worker is lost ends the attempt as lost and the job goes back at once.
func TestAC_036_11_ALostWorkerEndsTheAttemptAsLostAndRequeues(t *testing.T) {
	a := running(time.Minute)
	a.next = domain.NextRetry
	r, _ := runner(a, func(context.Context, domain.Input) (domain.Result, error) {
		return domain.Result{}, errors.Join(errors.New("the stream broke"), domain.ErrWorkerLost)
	})

	assert.Equal(t, domain.VerdictRequeue, r.Run(context.Background(), deliveryOf(a)))
	assert.Equal(t, domain.EndLost, a.ending(t).Kind)
}

// AC-036-05: the attempt belongs to the worker that the delivery names.
func TestAC_036_05_TheAttemptHasTheWorkerOfTheDelivery(t *testing.T) {
	a := running(time.Minute)
	r, _ := runner(a, func(context.Context, domain.Input) (domain.Result, error) { return domain.Result{}, nil })
	other := kernel.UUIDv7Generator{}.NewID()
	delivery := deliveryOf(a)
	delivery.WorkerID = other

	r.Run(context.Background(), delivery)
	r.Run(context.Background(), deliveryOf(a))

	require.Len(t, a.begun, 2)
	assert.Equal(t, other, a.begun[0].WorkerID)
	assert.Equal(t, workerID, a.begun[1].WorkerID, "without it the runner uses its own id")
}

type oneHandler struct{ handler ports.Handler }

func (o oneHandler) Handler(taskType string) (ports.Handler, bool) {
	return o.handler, taskType == "test.run" && o.handler != nil
}

// AC-036-05: the runner asks a set for its handlers, so that they can change while it runs.
func TestAC_036_05_TheRunnerAsksTheSetOfHandlers(t *testing.T) {
	a := running(time.Minute)
	called := false
	r := app.NewRunnerWithHandlers(a, oneHandler{handlerFunc(func(context.Context, domain.Input) (domain.Result, error) {
		called = true
		return domain.Result{}, nil
	})}, workerID, slog.New(slog.DiscardHandler))

	assert.Equal(t, domain.VerdictDone, r.Run(context.Background(), deliveryOf(a)))
	assert.True(t, called)
	assert.True(t, a.begun[0].Runnable)

	b := running(time.Minute)
	none := app.NewRunnerWithHandlers(b, oneHandler{}, workerID, slog.New(slog.DiscardHandler))
	b.start.Action = domain.ActionWait // what the tasks module answers to a job that cannot run
	assert.Equal(t, domain.VerdictWait, none.Run(context.Background(), deliveryOf(b)))
	assert.False(t, b.begun[0].Runnable)
}
