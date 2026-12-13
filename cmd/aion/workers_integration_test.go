//go:build integration

package main

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution"
	executionpg "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/postgres"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// heartbeats are the settings of the rigs of this file: a lost worker after 600 ms.
var heartbeats = map[string]string{
	"AION_HEARTBEAT_INTERVAL": "200ms", "AION_HEARTBEAT_MISSES": "3", "AION_WORKER_CONCURRENCY": "3",
}

type workerRow struct {
	ID                    kernel.ID
	Runtime, Host, Status string
	Queues                []string
	Concurrency, Running  int
	Started, Beat         time.Time
}

func (r relayRig) workers(t *testing.T) map[kernel.ID]workerRow {
	t.Helper()
	rows, err := r.pool.Query(context.Background(),
		`select id, runtime, hostname, status, queues, concurrency, running_count, started_at, last_heartbeat_at from workers`)
	require.NoError(t, err)
	defer rows.Close()
	found := map[kernel.ID]workerRow{}
	for rows.Next() {
		var w workerRow
		require.NoError(t, rows.Scan(&w.ID, &w.Runtime, &w.Host, &w.Status, &w.Queues, &w.Concurrency, &w.Running, &w.Started, &w.Beat))
		found[w.ID] = w
	}
	require.NoError(t, rows.Err())
	return found
}

func (r relayRig) onlyWorker(t *testing.T) workerRow {
	t.Helper()
	var worker workerRow
	require.Eventually(t, func() bool {
		all := r.workers(t)
		for _, w := range all {
			worker = w
		}
		return len(all) == 1
	}, 20*time.Second, 50*time.Millisecond)
	return worker
}

// addWorker stores a worker row that was last heard the given time ago.
func (r relayRig) addWorker(t *testing.T, status string, ago time.Duration) kernel.ID {
	t.Helper()
	id := kernel.UUIDv7Generator{}.NewID()
	heard := time.Now().UTC().Add(-ago)
	_, err := r.pool.Exec(context.Background(), `insert into workers (id, runtime, hostname, queues, concurrency, status,
		last_heartbeat_at, running_count, started_at) values ($1, 'go', 'host', '{go.default}', 1, $2, $3, 0, $3)`, id, status, heard)
	require.NoError(t, err)
	return id
}

func (r relayRig) workerStatus(t *testing.T, id kernel.ID) string {
	t.Helper()
	return r.text(t, `select coalesce((select status from workers where id = $1), 'deleted')`, id)
}

// startWorker starts the worker role with the short delays of the tests and returns its stop function.
func startWorker(t *testing.T, rig relayRig) func() int {
	t.Helper()
	before := worker
	t.Cleanup(func() { worker = before })
	worker.retryDelay, worker.waitDelay = 100*time.Millisecond, 100*time.Millisecond
	worker.taskCheck, worker.delayedCheck = 50*time.Millisecond, 100*time.Millisecond
	_, stop := startRole(t, "worker", rig.values(heartbeats))
	return stop
}

// AC-029-01, AC-029-02
func TestAC_029_01_02_AWorkerRegistersAndBeats(t *testing.T) {
	rig := newRelayRig(t)
	startWorker(t, rig)

	w := rig.onlyWorker(t)
	assert.Equal(t, "go", w.Runtime)
	assert.Equal(t, "active", w.Status)
	assert.NotEmpty(t, w.Host)
	assert.Equal(t, []string{"go.critical", "go.default", "go.high", "go.low"}, w.Queues)
	assert.Equal(t, 3, w.Concurrency)
	assert.WithinDuration(t, time.Now(), w.Started, time.Minute)

	require.Eventually(t, func() bool { return rig.workers(t)[w.ID].Beat.After(w.Beat) }, 20*time.Second, 50*time.Millisecond,
		"the heartbeat moves the time")

	id := rig.chaosJob(t, `{"sleep_ms":2500}`, 60, 1)
	require.Eventually(t, func() bool { return rig.workers(t)[w.ID].Running == 1 }, 20*time.Second, 50*time.Millisecond)
	rig.waitFor(t, id, "succeeded")
	require.Eventually(t, func() bool { return rig.workers(t)[w.ID].Running == 0 }, 20*time.Second, 50*time.Millisecond)
	assert.Equal(t, w.ID.String(), rig.text(t, `select worker_id::text from executions where task_id = $1`, id),
		"the executions carry the id of the registry")
}

// AC-029-08
func TestAC_029_08_AWorkerThatStopsIsStopped(t *testing.T) {
	rig := newRelayRig(t)
	stop := startWorker(t, rig)
	w := rig.onlyWorker(t)
	require.Equal(t, "active", w.Status)

	assert.Equal(t, 0, stop())
	stopped := rig.workers(t)[w.ID]
	assert.Equal(t, "stopped", stopped.Status)
	assert.Zero(t, stopped.Running)
}

// AC-029-05, AC-029-06, AC-029-07, AC-029-09
func TestAC_029_05_06_07_09_TheSchedulerMarksAndDeletes(t *testing.T) {
	rig := newRelayRig(t)
	silent := rig.addWorker(t, "active", 5*time.Second)
	draining := rig.addWorker(t, "draining", 5*time.Second)
	recent := rig.addWorker(t, "active", 0)
	stopped := rig.addWorker(t, "stopped", 5*time.Second)
	oldLost := rig.addWorker(t, "lost", 25*time.Hour)
	oldStopped := rig.addWorker(t, "stopped", 25*time.Hour)

	// A task that the lost worker was running: the detector does not touch it.
	task := rig.seed(t, func(s *relaySeed) { s.Status, s.NoEvent = "running", true })
	_, err := rig.pool.Exec(context.Background(), `update tasks set attempt_count = 1 where id = $1`, task)
	require.NoError(t, err)
	_, err = rig.pool.Exec(context.Background(), `insert into executions (id, task_id, attempt_number, worker_id, started_at)
		values ($1, $2, 1, $3, now())`, kernel.UUIDv7Generator{}.NewID(), task, silent)
	require.NoError(t, err)
	tasksBefore := rig.text(t, `select coalesce(string_agg(t.id::text || t.status || t.updated_at::text || t.attempt_count, ',' order by t.id), '') from tasks t`)
	executionsBefore := rig.text(t, `select coalesce(string_agg(e.id::text || coalesce(e.outcome, 'open'), ',' order by e.id), '') from executions e`)

	startRole(t, "scheduler", rig.values(heartbeats))
	require.Eventually(t, func() bool {
		return rig.workerStatus(t, silent) == "lost" && rig.workerStatus(t, draining) == "lost" &&
			rig.workerStatus(t, oldLost) == "deleted" && rig.workerStatus(t, oldStopped) == "deleted"
	}, 20*time.Second, 50*time.Millisecond)
	assert.Equal(t, "stopped", rig.workerStatus(t, stopped))
	assert.Equal(t, "active", rig.workerStatus(t, recent), "heard just now")

	assert.Equal(t, tasksBefore, rig.text(t, `select coalesce(string_agg(t.id::text || t.status || t.updated_at::text || t.attempt_count, ',' order by t.id), '') from tasks t`))
	assert.Equal(t, executionsBefore, rig.text(t, `select coalesce(string_agg(e.id::text || coalesce(e.outcome, 'open'), ',' order by e.id), '') from executions e`))
	assert.Zero(t, rig.count(t, `select count(*) from audit_log`), "the detector writes no audit entry")
}

// AC-029-06
func TestAC_029_06_ALostWorkerThatBeatsIsActiveAgain(t *testing.T) {
	rig := newRelayRig(t)
	repository := executionpg.NewRepository(rig.pool)
	id := rig.addWorker(t, "lost", time.Minute)

	previous, found, err := repository.Beat(context.Background(), id, execution.WorkerActive, time.Now().UTC(), 2)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, execution.WorkerLost, previous)
	assert.Equal(t, "active", rig.workerStatus(t, id))
	assert.Equal(t, 2, rig.workers(t)[id].Running)

	stopped := rig.addWorker(t, "stopped", time.Minute)
	previous, found, err = repository.Beat(context.Background(), stopped, execution.WorkerActive, time.Now().UTC(), 0)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, execution.WorkerStopped, previous)
	assert.Equal(t, "stopped", rig.workerStatus(t, stopped), "a heartbeat does not revive it")

	_, found, err = repository.Beat(context.Background(), kernel.UUIDv7Generator{}.NewID(), execution.WorkerActive, time.Now().UTC(), 0)
	require.NoError(t, err)
	assert.False(t, found)
}

// AC-029-10
func TestAC_029_10_SeveralDetectorsMarkEachWorkerOnce(t *testing.T) {
	rig := newRelayRig(t)
	const workers = 20
	for range workers {
		rig.addWorker(t, "active", time.Minute)
	}
	for range 5 {
		rig.addWorker(t, "lost", 48*time.Hour)
	}
	repository := executionpg.NewRepository(rig.pool)
	detector := func() *execution.LostDetector {
		return execution.NewLostDetector(execution.DetectorConfig{
			Registry: repository, Interval: 10 * time.Second, Misses: 3, Retention: 24 * time.Hour,
			Clock: kernel.SystemClock{}, Logger: slog.New(slog.DiscardHandler),
		})
	}
	var wg sync.WaitGroup
	changed := make(chan int, 6)
	errs := make(chan error, 6)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := detector().DispatchBatch(context.Background(), 100)
			changed <- n
			errs <- err
		}()
	}
	wg.Wait()
	close(changed)
	close(errs)
	for err := range errs {
		assert.NoError(t, err)
	}
	total := 0
	for n := range changed {
		total += n
	}
	// 20 marked lost and, as they are old only after 24 h, the 5 old ones deleted.
	assert.Equal(t, workers+5, total, "each change was made by one detector only")
	assert.Equal(t, workers, rig.count(t, `select count(*) from workers where status = 'lost'`))
}

// AC-029-03, AC-029-12
func TestAC_029_12_OnlyTheWorkerThatStopsBeatingIsLost(t *testing.T) {
	rig := newRelayRig(t)
	startRole(t, "scheduler", rig.values(heartbeats))
	startWorker(t, rig)
	live := rig.onlyWorker(t)

	// A worker that dies: it registers and beats, then nothing more, and it never says it stopped.
	dead := execution.NewPresence(execution.PresenceConfig{
		Registry: executionpg.NewRepository(rig.pool),
		Worker:   execution.Worker{ID: kernel.UUIDv7Generator{}.NewID(), Runtime: "go", Host: "dead", Queues: []string{"go.default"}, Concurrency: 1},
		Interval: 100 * time.Millisecond, Clock: kernel.SystemClock{}, Logger: slog.New(slog.DiscardHandler),
	})
	require.NoError(t, dead.Register(context.Background()))
	beating, die := context.WithCancel(context.Background())
	go dead.Beats(beating)
	deadID := func() kernel.ID {
		for id, w := range rig.workers(t) {
			if w.Host == "dead" {
				return id
			}
		}
		return kernel.ID{}
	}()
	require.NotEqual(t, kernel.ID{}, deadID)
	time.Sleep(400 * time.Millisecond)
	assert.Equal(t, "active", rig.workerStatus(t, deadID), "it was alive while it beat")
	die()

	require.Eventually(t, func() bool { return rig.workerStatus(t, deadID) == "lost" }, 20*time.Second, 50*time.Millisecond)
	assert.Equal(t, "active", rig.workerStatus(t, live.ID), "the live worker is not touched")
}
