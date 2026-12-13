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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel/kerneltest"
)

var epoch = time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

// registry is an in-memory registry with the rules of the SQL one.
type registry struct {
	mu         sync.Mutex
	rows       map[kernel.ID]domain.Worker
	statuses   []domain.WorkerStatus // what SetStatus was asked, in order
	beats      int
	failBeat   int   // the next beats that fail
	failSet    error // returned by SetStatus
	failReg    error // returned by Register
	registered int
	deleted    int
}

func newRegistry() *registry { return &registry{rows: map[kernel.ID]domain.Worker{}} }

func (r *registry) Register(_ context.Context, w domain.Worker) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failReg != nil {
		return r.failReg
	}
	r.rows[w.ID] = w
	r.registered++
	return nil
}

func (r *registry) Beat(_ context.Context, id kernel.ID, status domain.WorkerStatus, at time.Time, running int) (domain.WorkerStatus, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.beats++
	if r.failBeat > 0 {
		r.failBeat--
		return "", false, errors.New("password=s3cr3t: the database is down")
	}
	w, found := r.rows[id]
	if !found {
		return "", false, nil
	}
	previous := w.Status
	if w.Status != domain.WorkerStopped {
		w.Status = status
	}
	w.LastHeartbeatAt, w.RunningCount = at, running
	r.rows[id] = w
	return previous, true, nil
}

func (r *registry) SetStatus(_ context.Context, id kernel.ID, status domain.WorkerStatus, at time.Time, running int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failSet != nil {
		return r.failSet
	}
	r.statuses = append(r.statuses, status)
	w := r.rows[id]
	w.Status, w.LastHeartbeatAt, w.RunningCount = status, at, running
	r.rows[id] = w
	return nil
}

func (r *registry) MarkLost(_ context.Context, before time.Time) ([]domain.LostWorker, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var lost []domain.LostWorker
	for id, w := range r.rows {
		if (w.Status == domain.WorkerActive || w.Status == domain.WorkerDraining) && w.LastHeartbeatAt.Before(before) {
			w.Status = domain.WorkerLost
			r.rows[id] = w
			lost = append(lost, domain.LostWorker{ID: id, LastHeartbeatAt: w.LastHeartbeatAt})
		}
	}
	return lost, nil
}

func (r *registry) DeleteOlder(_ context.Context, before time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for id, w := range r.rows {
		if (w.Status == domain.WorkerLost || w.Status == domain.WorkerStopped) && w.LastHeartbeatAt.Before(before) {
			delete(r.rows, id)
			n++
		}
	}
	r.deleted += n
	return n, nil
}

func (r *registry) row(id kernel.ID) (domain.Worker, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	w, ok := r.rows[id]
	return w, ok
}

func (r *registry) beatCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.beats
}

type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type presenceFixture struct {
	registry *registry
	clock    *kerneltest.Clock
	logs     *logBuffer
	presence *app.Presence
	worker   domain.Worker
	running  func() int
}

func newPresence(running func() int) presenceFixture {
	f := presenceFixture{registry: newRegistry(), clock: kerneltest.NewClock(epoch), logs: &logBuffer{}, running: running}
	f.worker = domain.Worker{
		ID: kernel.UUIDv7Generator{}.NewID(), Runtime: "go", Host: "host-1", Queues: []string{"go.critical", "go.default"},
		Concurrency: 4,
	}
	f.presence = app.NewPresence(app.PresenceConfig{
		Registry: f.registry, Worker: f.worker, Interval: 5 * time.Millisecond, Running: running, Clock: f.clock,
		Logger: slog.New(slog.NewJSONHandler(f.logs, nil)),
	})
	return f
}

// AC-029-01
func TestAC_029_01_TheWorkerIsRegisteredBeforeItWorks(t *testing.T) {
	f := newPresence(func() int { return 0 })
	var seen domain.Worker
	var found bool
	err := f.presence.Run(context.Background(), func(context.Context) error {
		seen, found = f.registry.row(f.worker.ID)
		return nil
	})
	require.NoError(t, err)
	require.True(t, found, "the row exists when the work starts")
	assert.Equal(t, domain.Worker{
		ID: f.worker.ID, Runtime: "go", Host: "host-1", Queues: []string{"go.critical", "go.default"}, Concurrency: 4,
		Status: domain.WorkerActive, LastHeartbeatAt: epoch, RunningCount: 0, StartedAt: epoch,
	}, seen)
	assert.Contains(t, f.logs.String(), "worker registered")
}

// AC-029-03
func TestAWorkerThatCannotRegisterWorksAndIsRegisteredLater(t *testing.T) {
	f := newPresence(nil)
	f.registry.failReg = errors.New("the database is down")
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- f.presence.Run(context.Background(), func(context.Context) error { <-release; return nil })
	}()
	time.Sleep(30 * time.Millisecond)
	_, ok := f.registry.row(f.worker.ID)
	assert.False(t, ok)

	f.registry.mu.Lock()
	f.registry.failReg = nil
	f.registry.mu.Unlock()
	require.Eventually(t, func() bool { _, ok := f.registry.row(f.worker.ID); return ok }, 5*time.Second, time.Millisecond)
	close(release)
	require.NoError(t, <-done)
}

// AC-029-02
func TestAC_029_02_EveryBeatStoresTheTimeAndTheCount(t *testing.T) {
	running := 3
	var mu sync.Mutex
	f := newPresence(func() int { mu.Lock(); defer mu.Unlock(); return running })
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	require.NoError(t, f.presence.Register(ctx))
	go f.presence.Beats(ctx)

	f.clock.Advance(7 * time.Second)
	require.Eventually(t, func() bool {
		w, _ := f.registry.row(f.worker.ID)
		return w.LastHeartbeatAt.Equal(epoch.Add(7*time.Second)) && w.RunningCount == 3
	}, 5*time.Second, time.Millisecond)

	mu.Lock()
	running = 1
	mu.Unlock()
	f.clock.Advance(3 * time.Second)
	require.Eventually(t, func() bool {
		w, _ := f.registry.row(f.worker.ID)
		return w.LastHeartbeatAt.Equal(epoch.Add(10*time.Second)) && w.RunningCount == 1
	}, 5*time.Second, time.Millisecond)
	w, _ := f.registry.row(f.worker.ID)
	assert.Equal(t, domain.WorkerActive, w.Status)
}

// AC-029-03
func TestAC_029_03_AFailedBeatDoesNotStopTheWorker(t *testing.T) {
	f := newPresence(nil)
	f.registry.failBeat = 2
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- f.presence.Run(context.Background(), func(ctx context.Context) error { <-release; return nil })
	}()

	require.Eventually(t, func() bool { return f.registry.beatCount() >= 4 }, 5*time.Second, time.Millisecond)
	select {
	case err := <-done:
		require.Failf(t, "the worker stopped", "%v", err)
	default:
	}
	logs := f.logs.String()
	assert.Contains(t, logs, "heartbeat failed")
	assert.NotContains(t, logs, "s3cr3t"+"\"", "")
	close(release)
	require.NoError(t, <-done)
}

// AC-029-03
func TestAC_029_03_AMissingRowIsRegisteredAgain(t *testing.T) {
	f := newPresence(nil)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	require.NoError(t, f.presence.Register(ctx))
	f.registry.mu.Lock()
	delete(f.registry.rows, f.worker.ID)
	f.registry.mu.Unlock()
	go f.presence.Beats(ctx)

	require.Eventually(t, func() bool { _, ok := f.registry.row(f.worker.ID); return ok }, 5*time.Second, time.Millisecond)
	assert.Contains(t, f.logs.String(), "registered again")
}

// AC-029-04
func TestAC_029_04_BeatsDoNotWaitForTheWork(t *testing.T) {
	f := newPresence(nil)
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- f.presence.Run(context.Background(), func(context.Context) error { <-release; return nil })
	}()
	// The work does nothing but wait, as a worker whose handlers are all busy: the beats go on.
	require.Eventually(t, func() bool { return f.registry.beatCount() >= 3 }, 5*time.Second, time.Millisecond)
	close(release)
	require.NoError(t, <-done)
}

// AC-029-06
func TestAC_029_06_ALostWorkerThatBeatsIsBack(t *testing.T) {
	f := newPresence(nil)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	require.NoError(t, f.presence.Register(ctx))
	f.registry.mu.Lock()
	w := f.registry.rows[f.worker.ID]
	w.Status = domain.WorkerLost
	f.registry.rows[f.worker.ID] = w
	f.registry.mu.Unlock()
	go f.presence.Beats(ctx)

	require.Eventually(t, func() bool {
		w, _ := f.registry.row(f.worker.ID)
		return w.Status == domain.WorkerActive
	}, 5*time.Second, time.Millisecond)
	require.Eventually(t, func() bool { return strings.Contains(f.logs.String(), "worker back") }, 5*time.Second, time.Millisecond)
}

// AC-029-06
func TestAStoppedWorkerIsNotChangedByABeat(t *testing.T) {
	f := newPresence(nil)
	require.NoError(t, f.presence.Register(context.Background()))
	f.registry.mu.Lock()
	w := f.registry.rows[f.worker.ID]
	w.Status = domain.WorkerStopped
	f.registry.rows[f.worker.ID] = w
	f.registry.mu.Unlock()
	ctx, stop := context.WithCancel(context.Background())
	go f.presence.Beats(ctx)
	require.Eventually(t, func() bool { return f.registry.beatCount() >= 3 }, 5*time.Second, time.Millisecond)
	stop()
	got, _ := f.registry.row(f.worker.ID)
	assert.Equal(t, domain.WorkerStopped, got.Status)
	assert.NotContains(t, f.logs.String(), "worker back")
}

// AC-029-08
func TestAC_029_08_DrainingThenStopped(t *testing.T) {
	f := newPresence(func() int { return 2 })
	ctx, stop := context.WithCancel(context.Background())
	started := make(chan struct{})
	finish := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- f.presence.Run(ctx, func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			<-finish // the running attempts are still finishing
			return nil
		})
	}()
	<-started
	stop()
	require.Eventually(t, func() bool {
		w, _ := f.registry.row(f.worker.ID)
		return w.Status == domain.WorkerDraining
	}, 5*time.Second, time.Millisecond)
	// The beats of a draining worker say so.
	time.Sleep(30 * time.Millisecond)
	w, _ := f.registry.row(f.worker.ID)
	assert.Equal(t, domain.WorkerDraining, w.Status)

	close(finish)
	require.NoError(t, <-done)
	w, _ = f.registry.row(f.worker.ID)
	assert.Equal(t, domain.WorkerStopped, w.Status)
	assert.Zero(t, w.RunningCount)
	assert.Equal(t, []domain.WorkerStatus{domain.WorkerDraining, domain.WorkerStopped}, f.registry.statuses)
	assert.Contains(t, f.logs.String(), "worker stopped")
}

// AC-029-08
func TestAC_029_08_AStopWithTheDatabaseDownGoesOn(t *testing.T) {
	f := newPresence(nil)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- f.presence.Run(ctx, func(ctx context.Context) error {
			<-ctx.Done()
			return nil
		})
	}()
	require.Eventually(t, func() bool { _, ok := f.registry.row(f.worker.ID); return ok }, 5*time.Second, time.Millisecond)
	f.registry.mu.Lock()
	f.registry.failSet = errors.New("the database is down")
	f.registry.mu.Unlock()
	stop()
	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(10 * time.Second):
		require.Fail(t, "the stop did not finish")
	}
	assert.Contains(t, f.logs.String(), "worker status not saved")
}

// AC-029-05
func TestAC_029_05_TheLimit(t *testing.T) {
	now := epoch.Add(time.Hour)
	assert.Equal(t, now.Add(-30*time.Second), domain.LostBefore(now, 10*time.Second, 3))
	assert.Equal(t, now.Add(-10*time.Second), domain.LostBefore(now, 5*time.Second, 2))
}

type detectorFixture struct {
	registry *registry
	clock    *kerneltest.Clock
	logs     *logBuffer
	detector *app.LostDetector
}

func newDetector() detectorFixture {
	f := detectorFixture{registry: newRegistry(), clock: kerneltest.NewClock(epoch), logs: &logBuffer{}}
	f.detector = app.NewLostDetector(app.DetectorConfig{
		Registry: f.registry, Interval: 10 * time.Second, Misses: 3, Retention: 24 * time.Hour, Clock: f.clock,
		Logger: slog.New(slog.NewJSONHandler(f.logs, nil)),
	})
	return f
}

func (f detectorFixture) add(status domain.WorkerStatus, heard time.Duration) kernel.ID {
	id := kernel.UUIDv7Generator{}.NewID()
	f.registry.rows[id] = domain.Worker{ID: id, Runtime: "go", Status: status, LastHeartbeatAt: epoch.Add(heard), StartedAt: epoch}
	return id
}

// AC-029-05
func TestAC_029_05_TheDetectorMarksTheWorkersThatAreSilent(t *testing.T) {
	f := newDetector()
	f.clock.Set(epoch.Add(time.Minute))
	silent := f.add(domain.WorkerActive, 0)                  // 60 s ago
	draining := f.add(domain.WorkerDraining, 20*time.Second) // 40 s ago
	exactly := f.add(domain.WorkerActive, 30*time.Second)    // exactly 30 s ago: alive
	recent := f.add(domain.WorkerActive, 55*time.Second)     // alive
	stopped := f.add(domain.WorkerStopped, 0)                // not changed
	lost := f.add(domain.WorkerLost, 0)                      // already lost

	changed, err := f.detector.DispatchBatch(context.Background(), 100)
	require.NoError(t, err)
	assert.Equal(t, 2, changed)
	status := func(id kernel.ID) domain.WorkerStatus { w, _ := f.registry.row(id); return w.Status }
	assert.Equal(t, domain.WorkerLost, status(silent))
	assert.Equal(t, domain.WorkerLost, status(draining))
	assert.Equal(t, domain.WorkerActive, status(exactly))
	assert.Equal(t, domain.WorkerActive, status(recent))
	assert.Equal(t, domain.WorkerStopped, status(stopped))
	assert.Equal(t, domain.WorkerLost, status(lost))
	assert.Contains(t, f.logs.String(), "worker lost")
	assert.Contains(t, f.logs.String(), silent.String())
	assert.NotContains(t, f.logs.String(), lost.String())

	again, err := f.detector.DispatchBatch(context.Background(), 100)
	require.NoError(t, err)
	assert.Zero(t, again, "a worker is marked once")
}

// AC-029-09
func TestAC_029_09_TheDetectorDeletesTheOldOnes(t *testing.T) {
	f := newDetector()
	f.clock.Set(epoch.Add(48 * time.Hour))
	oldLost := f.add(domain.WorkerLost, 0)
	oldStopped := f.add(domain.WorkerStopped, 0)
	recentLost := f.add(domain.WorkerLost, 30*time.Hour)
	recentStopped := f.add(domain.WorkerStopped, 47*time.Hour)
	active := f.add(domain.WorkerActive, 48*time.Hour-time.Second)

	changed, err := f.detector.DispatchBatch(context.Background(), 100)
	require.NoError(t, err)
	assert.Equal(t, 2, changed)
	for _, id := range []kernel.ID{oldLost, oldStopped} {
		_, ok := f.registry.row(id)
		assert.False(t, ok)
	}
	for _, id := range []kernel.ID{recentLost, recentStopped, active} {
		_, ok := f.registry.row(id)
		assert.True(t, ok)
	}
	assert.Contains(t, f.logs.String(), "workers deleted")
}

// AC-029-09
func TestAnOldActiveWorkerIsMarkedLostAndDeletedInOneRound(t *testing.T) {
	f := newDetector()
	f.clock.Set(epoch.Add(48 * time.Hour))
	id := f.add(domain.WorkerActive, 0)
	changed, err := f.detector.DispatchBatch(context.Background(), 100)
	require.NoError(t, err)
	assert.Equal(t, 2, changed, "marked and deleted")
	_, ok := f.registry.row(id)
	assert.False(t, ok)
	assert.Contains(t, f.logs.String(), "worker lost")
}
