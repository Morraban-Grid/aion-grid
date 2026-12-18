package app_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel/kerneltest"
)

// fakeSession is the end of a stream that a test reads.
type fakeSession struct {
	mu      sync.Mutex
	sent    []app.Command
	closed  bool
	failure error
	signal  chan struct{}
}

func newSession() *fakeSession { return &fakeSession{signal: make(chan struct{}, 64)} }

func (s *fakeSession) Send(command app.Command) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failure != nil {
		return s.failure
	}
	s.sent = append(s.sent, command)
	s.signal <- struct{}{}
	return nil
}

func (s *fakeSession) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
}

func (s *fakeSession) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// next waits for the next command of the given kind.
func (s *fakeSession) next(t *testing.T, kind app.CommandKind) app.Command {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		s.mu.Lock()
		for i, command := range s.sent {
			if command.Kind == kind {
				s.sent = append(s.sent[:i], s.sent[i+1:]...)
				s.mu.Unlock()
				return command
			}
		}
		s.mu.Unlock()
		select {
		case <-s.signal:
		case <-deadline:
			require.FailNow(t, "the command did not come")
		}
	}
}

type gatewayFixture struct {
	registry *registry
	clock    *kerneltest.Clock
	logs     *logBuffer
	gateway  *app.Gateway
}

func newGatewayFixture() *gatewayFixture {
	f := &gatewayFixture{registry: newRegistry(), clock: kerneltest.NewClock(epoch), logs: &logBuffer{}}
	f.gateway = app.NewGateway(app.GatewayConfig{
		Registry: f.registry, Clock: f.clock, Logger: slog.New(slog.NewJSONHandler(f.logs, nil)),
		Interval: 10 * time.Second, Misses: 3, Grace: 20 * time.Second, ReserveWait: 30 * time.Millisecond, CancelWait: 200 * time.Millisecond,
		Queues: []string{"py.critical", "py.high", "py.default", "py.low"},
	})
	return f
}

func workerUUID(n int) uuid.UUID {
	id, err := uuid.Parse("00000000-0000-7000-8000-" + padded(n))
	if err != nil {
		panic(err)
	}
	return id
}

func padded(n int) string {
	digits := []byte("000000000000")
	for i := len(digits) - 1; n > 0 && i >= 0; i-- {
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits)
}

func (f *gatewayFixture) connect(t *testing.T, n, concurrency int, types ...string) (*app.Conn, *fakeSession) {
	t.Helper()
	session := newSession()
	conn, err := f.gateway.Register(context.Background(), app.Registration{
		WorkerID: workerUUID(n).String(), TaskTypes: types, Concurrency: concurrency, Host: "10.0.0.7",
	}, session)
	require.NoError(t, err)
	return conn, session
}

// processor builds the processor of the gateway with attempts that run a task of the type "test.run".
func (f *gatewayFixture) processor(a *attempts) *app.GatewayProcessor {
	logger := slog.New(slog.NewJSONHandler(f.logs, nil))
	runner := app.NewRunnerWithHandlers(a, f.gateway.Handlers(), kernel.UUIDv7Generator{}.NewID(), logger)
	return app.NewGatewayProcessor(f.gateway, runner)
}

// AC-036-03
func TestAC_036_03_ABadRegistrationNamesTheField(t *testing.T) {
	f := newGatewayFixture()
	for name, test := range map[string]struct {
		registration app.Registration
		field        string
	}{
		"id":          {app.Registration{WorkerID: "not-a-uuid", TaskTypes: []string{"a"}, Concurrency: 1}, "worker_id"},
		"empty id":    {app.Registration{WorkerID: "", TaskTypes: []string{"a"}, Concurrency: 1}, "worker_id"},
		"no types":    {app.Registration{WorkerID: workerUUID(1).String(), Concurrency: 1}, "task_types"},
		"blank type":  {app.Registration{WorkerID: workerUUID(1).String(), TaskTypes: []string{""}, Concurrency: 1}, "task_types"},
		"concurrency": {app.Registration{WorkerID: workerUUID(1).String(), TaskTypes: []string{"a"}, Concurrency: 0}, "concurrency"},
	} {
		_, err := f.gateway.Register(context.Background(), test.registration, newSession())
		var failure *kernel.Error
		require.ErrorAs(t, err, &failure, name)
		assert.Equal(t, kernel.KindInvalidInput, failure.Kind, name)
		require.NotEmpty(t, failure.Fields, name)
		assert.Equal(t, test.field, failure.Fields[0].Field, name)
	}
	assert.Zero(t, f.registry.registered, "nothing is stored for a bad registration")
}

// AC-036-04
func TestAC_036_04_ARegisteredWorkerIsAnActivePythonWorker(t *testing.T) {
	f := newGatewayFixture()
	conn, _ := f.connect(t, 1, 4, "csv.process", "image.resize")

	row, found := f.registry.row(conn.WorkerID())
	require.True(t, found)
	assert.Equal(t, domain.WorkerActive, row.Status)
	assert.Equal(t, "python", row.Runtime)
	assert.Equal(t, []string{"py.critical", "py.high", "py.default", "py.low"}, row.Queues)
	assert.Equal(t, 4, row.Concurrency)
	assert.Equal(t, "10.0.0.7", row.Host)
	assert.Equal(t, epoch, row.StartedAt)
	assert.Equal(t, epoch, row.LastHeartbeatAt)
	assert.Equal(t, 10*time.Second, f.gateway.HeartbeatInterval())
}

// AC-036-12
func TestAC_036_12_AHeartbeatUpdatesTheRow(t *testing.T) {
	f := newGatewayFixture()
	conn, _ := f.connect(t, 1, 4, "test.run")
	f.clock.Advance(10 * time.Second)

	conn.Beat(context.Background(), 3)

	row, _ := f.registry.row(conn.WorkerID())
	assert.Equal(t, epoch.Add(10*time.Second), row.LastHeartbeatAt)
	assert.Equal(t, 3, row.RunningCount)
	assert.Equal(t, domain.WorkerActive, row.Status)
}

// AC-036-05, AC-036-07
func TestAC_036_05_07_TheJobGoesToTheWorkerAndItsResultEndsTheAttempt(t *testing.T) {
	f := newGatewayFixture()
	conn, session := f.connect(t, 1, 2, "test.run")
	a := running(time.Minute)
	a.start.Input.Attempt = 3
	done := make(chan domain.Verdict, 1)
	go func() { done <- f.processor(a).Run(context.Background(), deliveryOf(a)) }()

	assigned := session.next(t, app.CommandAssign)
	assert.Equal(t, a.start.Input.TaskID.String(), assigned.TaskID)
	assert.Equal(t, "test.run", assigned.Type)
	assert.Equal(t, `{"secret":1}`, string(assigned.Payload))
	assert.Equal(t, 3, assigned.Attempt)
	assert.Equal(t, map[string]string{"traceparent": "trace-1"}, assigned.Trace)
	assert.InDelta(t, time.Now().Add(time.Minute).UnixMilli(), assigned.DeadlineUnixMs, 5000)

	conn.Result(app.WorkerResult{TaskID: assigned.TaskID, Kind: app.ResultSuccess, JSON: []byte(`{"rows":3}`), Refs: []string{"s3://a/b"}})

	assert.Equal(t, domain.VerdictDone, <-done)
	ending := a.ending(t)
	assert.Equal(t, domain.EndSucceeded, ending.Kind)
	assert.Equal(t, `{"rows":3}`, string(ending.Result.JSON))
	assert.Equal(t, []string{"s3://a/b"}, ending.Result.Refs)
	require.Len(t, a.begun, 1)
	assert.Equal(t, conn.WorkerID(), a.begun[0].WorkerID, "the attempt has the id of the Python worker")
	assert.True(t, a.begun[0].Runnable)
	assert.NotContains(t, f.logs.String(), "secret", "AC-036-17: no payload in the logs")
	assert.NotContains(t, f.logs.String(), "rows", "AC-036-17: no result in the logs")
}

// AC-036-07
func TestAC_036_07_EachOutcomeEndsTheAttemptItsWay(t *testing.T) {
	for name, test := range map[string]struct {
		result app.WorkerResult
		kind   domain.EndingKind
		text   string
	}{
		"retryable":   {app.WorkerResult{Kind: app.ResultRetryable, Error: "the file is not ready"}, domain.EndFailed, "the file is not ready"},
		"permanent":   {app.WorkerResult{Kind: app.ResultPermanent, Error: "bad csv"}, domain.EndRejected, "bad csv"},
		"cancelled":   {app.WorkerResult{Kind: app.ResultCancelled}, domain.EndFailed, "cancelled"},
		"unspecified": {app.WorkerResult{Kind: app.ResultUnspecified}, domain.EndFailed, "outcome"},
	} {
		f := newGatewayFixture()
		conn, session := f.connect(t, 1, 1, "test.run")
		a := running(time.Minute)
		done := make(chan domain.Verdict, 1)
		go func() { done <- f.processor(a).Run(context.Background(), deliveryOf(a)) }()
		assigned := session.next(t, app.CommandAssign)

		test.result.TaskID = assigned.TaskID
		conn.Result(test.result)

		<-done
		ending := a.ending(t)
		assert.Equal(t, test.kind, ending.Kind, name)
		assert.Contains(t, ending.Error, test.text, name)
		assert.NotContains(t, f.logs.String(), test.text+"-secret", name)
	}
}

// AC-036-07
func TestAC_036_07_AResultForNoTaskIsIgnored(t *testing.T) {
	f := newGatewayFixture()
	conn, session := f.connect(t, 1, 1, "test.run")
	conn.Result(app.WorkerResult{TaskID: uuid.New().String(), Kind: app.ResultSuccess})

	a := running(time.Minute)
	done := make(chan domain.Verdict, 1)
	go func() { done <- f.processor(a).Run(context.Background(), deliveryOf(a)) }()
	assigned := session.next(t, app.CommandAssign)
	conn.Result(app.WorkerResult{TaskID: assigned.TaskID, Kind: app.ResultSuccess})
	conn.Result(app.WorkerResult{TaskID: assigned.TaskID, Kind: app.ResultPermanent, Error: "twice"})

	assert.Equal(t, domain.VerdictDone, <-done)
	assert.Equal(t, domain.EndSucceeded, a.ending(t).Kind, "the second result changes nothing")
}

// AC-036-06
func TestAC_036_06_AWorkerNeverHasMoreThanItsConcurrency(t *testing.T) {
	f := newGatewayFixture()
	f.connect(t, 1, 2, "test.run")
	first, err := f.gateway.Reserve(context.Background(), "test.run")
	require.NoError(t, err)
	second, err := f.gateway.Reserve(context.Background(), "test.run")
	require.NoError(t, err)

	_, err = f.gateway.Reserve(context.Background(), "test.run")
	assert.ErrorIs(t, err, domain.ErrNoWorker, "both slots are taken")

	first.Release()
	first.Release() // twice is harmless
	third, err := f.gateway.Reserve(context.Background(), "test.run")
	require.NoError(t, err)
	_, err = f.gateway.Reserve(context.Background(), "test.run")
	assert.ErrorIs(t, err, domain.ErrNoWorker, "the slot of the released reservation was freed once")
	second.Release()
	third.Release()
}

// AC-036-06
func TestAC_036_06_TheWorkerWithMoreFreeSlotsGetsTheJob(t *testing.T) {
	f := newGatewayFixture()
	small, _ := f.connect(t, 1, 1, "test.run")
	big, _ := f.connect(t, 2, 3, "test.run")
	other, _ := f.connect(t, 3, 9, "other.type")

	first, err := f.gateway.Reserve(context.Background(), "test.run")
	require.NoError(t, err)
	assert.Equal(t, big.WorkerID(), first.WorkerID())
	second, err := f.gateway.Reserve(context.Background(), "test.run")
	require.NoError(t, err)
	assert.Equal(t, big.WorkerID(), second.WorkerID(), "3 free against 1, then 2 against 1")
	third, err := f.gateway.Reserve(context.Background(), "test.run")
	require.NoError(t, err)
	assert.Equal(t, small.WorkerID(), third.WorkerID(), "1 free each: the lowest id")
	assert.NotEqual(t, other.WorkerID(), first.WorkerID(), "a worker without the type gets nothing")
}

// AC-036-10
func TestAC_036_10_WithoutAWorkerTheJobWaitsAndNoAttemptStarts(t *testing.T) {
	f := newGatewayFixture()
	a := running(time.Minute)

	assert.Equal(t, domain.VerdictWait, f.processor(a).Run(context.Background(), deliveryOf(a)), "nobody is connected")
	assert.Empty(t, a.begun, "no attempt, so no retry is spent")

	f.connect(t, 1, 1, "other.type")
	assert.Equal(t, domain.VerdictWait, f.processor(a).Run(context.Background(), deliveryOf(a)), "nobody declares the type")
	assert.Empty(t, a.begun)
	assert.Contains(t, f.logs.String(), "gateway job waits")
}

// AC-036-10
func TestAC_036_10_AFullFleetMakesTheJobWaitAndAFreedSlotLetsItRun(t *testing.T) {
	f := newGatewayFixture()
	conn, session := f.connect(t, 1, 1, "test.run")
	busy := running(time.Minute)
	first := make(chan domain.Verdict, 1)
	go func() { first <- f.processor(busy).Run(context.Background(), deliveryOf(busy)) }()
	assigned := session.next(t, app.CommandAssign)

	waiting := running(time.Minute)
	assert.Equal(t, domain.VerdictWait, f.processor(waiting).Run(context.Background(), deliveryOf(waiting)))
	assert.Empty(t, waiting.begun)

	conn.Result(app.WorkerResult{TaskID: assigned.TaskID, Kind: app.ResultSuccess})
	<-first
	next := make(chan domain.Verdict, 1)
	go func() { next <- f.processor(waiting).Run(context.Background(), deliveryOf(waiting)) }()
	session.next(t, app.CommandAssign)
	conn.Result(app.WorkerResult{TaskID: waiting.start.Input.TaskID.String(), Kind: app.ResultSuccess})
	assert.Equal(t, domain.VerdictDone, <-next)
}

// AC-036-08
func TestAC_036_08_ATimeoutSendsCancelAndALateResultIsIgnored(t *testing.T) {
	f := newGatewayFixture()
	conn, session := f.connect(t, 1, 1, "test.run")
	a := running(60 * time.Millisecond)
	done := make(chan domain.Verdict, 1)
	go func() { done <- f.processor(a).Run(context.Background(), deliveryOf(a)) }()
	assigned := session.next(t, app.CommandAssign)

	cancel := session.next(t, app.CommandCancel)
	assert.Equal(t, assigned.TaskID, cancel.TaskID)
	assert.Equal(t, "timeout", cancel.Reason)
	<-done
	assert.Equal(t, domain.EndTimedOut, a.ending(t).Kind)

	conn.Result(app.WorkerResult{TaskID: assigned.TaskID, Kind: app.ResultSuccess}) // late
	again := running(time.Minute)
	go func() { _ = f.processor(again).Run(context.Background(), deliveryOf(again)) }()
	session.next(t, app.CommandAssign) // the slot is free
}

// AC-036-09
func TestAC_036_09_ACancelledTaskSendsCancelAndWaitsForTheResult(t *testing.T) {
	f := newGatewayFixture()
	conn, session := f.connect(t, 1, 1, "test.run")
	a := running(time.Minute)
	cancelled := make(chan struct{})
	delivery := deliveryOf(a)
	delivery.Cancelled = cancelled
	done := make(chan domain.Verdict, 1)
	go func() { done <- f.processor(a).Run(context.Background(), delivery) }()
	assigned := session.next(t, app.CommandAssign)

	close(cancelled)
	cancel := session.next(t, app.CommandCancel)
	assert.Equal(t, assigned.TaskID, cancel.TaskID)
	assert.Equal(t, "cancelled by the client", cancel.Reason)
	select {
	case <-done:
		require.FailNow(t, "the attempt does not end until the worker answers")
	case <-time.After(50 * time.Millisecond):
	}

	conn.Result(app.WorkerResult{TaskID: assigned.TaskID, Kind: app.ResultCancelled})
	<-done
	assert.Equal(t, domain.EndFailed, a.ending(t).Kind, "the stored cancel request makes it cancelled (ADR-0112)")
}

// AC-036-11
func TestAC_036_11_ABrokenStreamLosesTheWorkerAndRequeuesItsTasks(t *testing.T) {
	f := newGatewayFixture()
	conn, session := f.connect(t, 1, 1, "test.run")
	a := running(time.Minute)
	a.next = domain.NextRetry
	done := make(chan domain.Verdict, 1)
	go func() { done <- f.processor(a).Run(context.Background(), deliveryOf(a)) }()
	session.next(t, app.CommandAssign)

	conn.Ended(context.Background())

	assert.Equal(t, domain.VerdictRequeue, <-done)
	assert.Equal(t, domain.EndLost, a.ending(t).Kind)
	row, _ := f.registry.row(conn.WorkerID())
	assert.Equal(t, domain.WorkerLost, row.Status)
	assert.Contains(t, f.logs.String(), "gateway worker lost")
}

// AC-036-11
func TestAC_036_11_ASilentWorkerIsLostAfterTheMisses(t *testing.T) {
	f := newGatewayFixture()
	quiet, quietSession := f.connect(t, 1, 1, "test.run")
	alive, _ := f.connect(t, 2, 1, "test.run")
	a := running(time.Minute)
	a.next = domain.NextRetry
	done := make(chan domain.Verdict, 1)
	go func() { done <- f.processor(a).Run(context.Background(), deliveryOf(a)) }()
	quietSession.next(t, app.CommandAssign)

	f.clock.Advance(29 * time.Second)
	alive.Beat(context.Background(), 0)
	f.gateway.Sweep(context.Background())
	row, _ := f.registry.row(quiet.WorkerID())
	assert.Equal(t, domain.WorkerActive, row.Status, "29 s is less than 3 × 10 s")

	f.clock.Advance(2 * time.Second)
	f.gateway.Sweep(context.Background())

	assert.Equal(t, domain.VerdictRequeue, <-done)
	assert.Equal(t, domain.EndLost, a.ending(t).Kind)
	row, _ = f.registry.row(quiet.WorkerID())
	assert.Equal(t, domain.WorkerLost, row.Status)
	assert.True(t, quietSession.isClosed())
	other, _ := f.registry.row(alive.WorkerID())
	assert.Equal(t, domain.WorkerActive, other.Status)
}

// AC-036-12
func TestAC_036_12_ADrainingWorkerGetsNoNewJobsAndIsStoppedWhenItLeaves(t *testing.T) {
	f := newGatewayFixture()
	conn, session := f.connect(t, 1, 2, "test.run")
	a := running(time.Minute)
	done := make(chan domain.Verdict, 1)
	go func() { done <- f.processor(a).Run(context.Background(), deliveryOf(a)) }()
	assigned := session.next(t, app.CommandAssign)

	conn.Drain(context.Background())
	row, _ := f.registry.row(conn.WorkerID())
	assert.Equal(t, domain.WorkerDraining, row.Status)
	_, err := f.gateway.Reserve(context.Background(), "test.run")
	assert.ErrorIs(t, err, domain.ErrNoWorker, "it has a free slot but it is draining")

	conn.Result(app.WorkerResult{TaskID: assigned.TaskID, Kind: app.ResultSuccess})
	assert.Equal(t, domain.VerdictDone, <-done, "the job in flight finished")
	conn.Ended(context.Background())
	row, _ = f.registry.row(conn.WorkerID())
	assert.Equal(t, domain.WorkerStopped, row.Status)
}

// AC-036-13
func TestAC_036_13_ASecondConnectionWithTheSameIdReplacesTheFirst(t *testing.T) {
	f := newGatewayFixture()
	first, firstSession := f.connect(t, 1, 1, "test.run")
	a := running(time.Minute)
	a.next = domain.NextRetry
	done := make(chan domain.Verdict, 1)
	go func() { done <- f.processor(a).Run(context.Background(), deliveryOf(a)) }()
	firstSession.next(t, app.CommandAssign)

	second, secondSession := f.connect(t, 1, 1, "test.run")

	assert.Equal(t, domain.VerdictRequeue, <-done, "the tasks of the old session are lost")
	assert.Equal(t, domain.EndLost, a.ending(t).Kind)
	assert.True(t, firstSession.isClosed())
	assert.Equal(t, first.WorkerID(), second.WorkerID())
	row, _ := f.registry.row(second.WorkerID())
	assert.Equal(t, domain.WorkerActive, row.Status)

	first.Ended(context.Background()) // the old stream ends late: it must not touch the new session
	row, _ = f.registry.row(second.WorkerID())
	assert.Equal(t, domain.WorkerActive, row.Status)
	reservation, err := f.gateway.Reserve(context.Background(), "test.run")
	require.NoError(t, err)
	assert.Equal(t, second.WorkerID(), reservation.WorkerID())
	assert.False(t, secondSession.isClosed())
}

// AC-036-14
func TestAC_036_14_TheStopTellsTheWorkersAndRequeuesWhatDoesNotFinish(t *testing.T) {
	f := newGatewayFixture()
	conn, session := f.connect(t, 1, 2, "test.run")
	a := running(time.Minute)
	a.next = domain.NextRetry
	processor := f.processor(a)
	done := make(chan domain.Verdict, 1)
	go func() { done <- processor.Run(context.Background(), deliveryOf(a)) }()
	session.next(t, app.CommandAssign)

	drained := make(chan struct{})
	drainCtx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	go func() { processor.Drain(drainCtx); close(drained) }()

	shutdown := session.next(t, app.CommandShutdown)
	assert.Equal(t, 20, shutdown.GraceSeconds)
	late := running(time.Minute)
	assert.Equal(t, domain.VerdictRequeue, f.processor(late).Run(context.Background(), deliveryOf(late)),
		"a job that arrives after the stop goes back to its queue")

	<-drained
	assert.Equal(t, domain.VerdictRequeue, <-done)
	assert.Equal(t, domain.EndInterrupted, a.ending(t).Kind)

	f.gateway.CloseAll(context.Background())
	assert.True(t, session.isClosed())
	row, _ := f.registry.row(conn.WorkerID())
	assert.Equal(t, domain.WorkerStopped, row.Status)
}

// AC-036-14
func TestAC_036_14_AJobThatFinishesInTheGraceIsNotRequeued(t *testing.T) {
	f := newGatewayFixture()
	conn, session := f.connect(t, 1, 1, "test.run")
	a := running(time.Minute)
	processor := f.processor(a)
	done := make(chan domain.Verdict, 1)
	go func() { done <- processor.Run(context.Background(), deliveryOf(a)) }()
	assigned := session.next(t, app.CommandAssign)
	drained := make(chan struct{})
	go func() { processor.Drain(context.Background()); close(drained) }()
	session.next(t, app.CommandShutdown)

	conn.Result(app.WorkerResult{TaskID: assigned.TaskID, Kind: app.ResultSuccess})

	<-drained
	assert.Equal(t, domain.VerdictDone, <-done)
	assert.Equal(t, domain.EndSucceeded, a.ending(t).Kind)
}

// AC-036-11
func TestAC_036_11_ASessionThatCannotBeWrittenIsLost(t *testing.T) {
	f := newGatewayFixture()
	conn, session := f.connect(t, 1, 1, "test.run")
	session.failure = errors.New("the stream is gone")
	a := running(time.Minute)
	a.next = domain.NextRetry

	verdict := f.processor(a).Run(context.Background(), deliveryOf(a))

	assert.Equal(t, domain.VerdictRequeue, verdict)
	assert.Equal(t, domain.EndLost, a.ending(t).Kind)
	row, _ := f.registry.row(conn.WorkerID())
	assert.Equal(t, domain.WorkerLost, row.Status)
}
