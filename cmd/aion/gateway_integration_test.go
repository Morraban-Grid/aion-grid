//go:build integration

package main

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	workerv1 "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/grpc/gen/aion/worker/v1"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const gatewayToken = "test-gateway-token" // the one of settings()

// Markers that must never reach a log of the gateway (AC-036-17).
const (
	payloadMark = "PAYLOAD-MARK-7f3a"
	resultMark  = "RESULT-MARK-9c1d"
	errorMark   = "ERROR-MARK-2b8e"
)

// pythonWorker is a Go client that plays the part of a Python worker.
type pythonWorker struct {
	t      *testing.T
	id     uuid.UUID
	stream workerv1.WorkerService_ConnectClient
	cancel context.CancelFunc
	in     chan *workerv1.GatewayMessage
	silent atomic.Bool // when set, no heartbeat is sent
	ended  chan struct{}
}

// startGateway runs the gateway with the short delays of the tests and returns its output, its stop function
// and the address of its gRPC server.
func startGateway(t *testing.T, rig relayRig, overrides map[string]string) (*syncBuffer, func() int, string) {
	t.Helper()
	before := worker
	t.Cleanup(func() { worker = before })
	worker.retryDelay, worker.waitDelay = 100*time.Millisecond, 100*time.Millisecond
	worker.taskCheck, worker.delayedCheck = 50*time.Millisecond, 100*time.Millisecond
	values := rig.values(heartbeats)
	for name, value := range overrides {
		values[name] = value
	}
	logs, stop := startRole(t, "gateway", values)
	require.Eventually(t, func() bool { return logs.entry("gateway listening") != nil }, 20*time.Second, 10*time.Millisecond, "%s", logs)
	return logs, stop, logs.entry("gateway listening")["grpc_addr"].(string)
}

// connectPython opens a stream, registers and starts the heartbeats.
func connectPython(t *testing.T, addr string, id uuid.UUID, concurrency int32, types ...string) *pythonWorker {
	t.Helper()
	connection, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+gatewayToken))
	t.Cleanup(func() { cancel(); _ = connection.Close() })
	stream, err := workerv1.NewWorkerServiceClient(connection).Connect(ctx)
	require.NoError(t, err)
	if len(types) == 0 {
		types = []string{"chaos.run"}
	}
	require.NoError(t, stream.Send(&workerv1.WorkerMessage{Msg: &workerv1.WorkerMessage_Register{Register: &workerv1.Register{
		WorkerId: id.String(), TaskTypes: types, Concurrency: concurrency, Version: "test",
	}}}))
	registered, err := stream.Recv()
	require.NoError(t, err)
	require.NotNil(t, registered.GetRegistered())

	w := &pythonWorker{t: t, id: id, stream: stream, cancel: cancel, in: make(chan *workerv1.GatewayMessage, 64), ended: make(chan struct{})}
	go func() {
		defer close(w.ended)
		for {
			message, err := stream.Recv()
			if err != nil {
				return
			}
			w.in <- message
		}
	}()
	go func() {
		for {
			select {
			case <-w.ended:
				return
			case <-time.After(100 * time.Millisecond):
				if !w.silent.Load() {
					_ = stream.Send(&workerv1.WorkerMessage{Msg: &workerv1.WorkerMessage_Heartbeat{Heartbeat: &workerv1.Heartbeat{WorkerId: id.String()}}})
				}
			}
		}
	}()
	return w
}

// next waits for the next message that the match accepts.
func (w *pythonWorker) next(match func(*workerv1.GatewayMessage) bool) *workerv1.GatewayMessage {
	w.t.Helper()
	deadline := time.After(20 * time.Second)
	for {
		select {
		case message := <-w.in:
			if match(message) {
				return message
			}
		case <-deadline:
			require.FailNow(w.t, "the message did not come")
		}
	}
}

func (w *pythonWorker) assignment() *workerv1.Assignment {
	w.t.Helper()
	return w.next(func(m *workerv1.GatewayMessage) bool { return m.GetAssignment() != nil }).GetAssignment()
}

func (w *pythonWorker) cancelled() *workerv1.Cancel {
	w.t.Helper()
	return w.next(func(m *workerv1.GatewayMessage) bool { return m.GetCancel() != nil }).GetCancel()
}

func (w *pythonWorker) shutdown() *workerv1.Shutdown {
	w.t.Helper()
	return w.next(func(m *workerv1.GatewayMessage) bool { return m.GetShutdown() != nil }).GetShutdown()
}

func (w *pythonWorker) send(message *workerv1.WorkerMessage) {
	w.t.Helper()
	require.NoError(w.t, w.stream.Send(message))
}

func (w *pythonWorker) result(taskID string, outcome workerv1.Result_Outcome, json, text string) {
	w.t.Helper()
	w.send(&workerv1.WorkerMessage{Msg: &workerv1.WorkerMessage_Result{Result: &workerv1.Result{
		TaskId: taskID, Outcome: outcome, ResultJson: []byte(json), Error: text,
	}}})
}

func (w *pythonWorker) closed() bool {
	select {
	case <-w.ended:
		return true
	default:
		return false
	}
}

// pythonJob stores a queued task and publishes its job in the python queue.
func (r relayRig) pythonJob(t *testing.T, mutate func(*relaySeed)) kernel.ID {
	t.Helper()
	task := relaySeed{}
	id := r.seed(t, func(s *relaySeed) {
		s.Status, s.NoEvent = "queued", true
		s.Payload = `{"sleep_ms":1,"mark":"` + payloadMark + `"}`
		if mutate != nil {
			mutate(s)
		}
		task = *s
	})
	r.publish(t, id, "python", task.Priority, task)
	return id
}

func (r relayRig) waitWorker(t *testing.T, id uuid.UUID, status string) {
	t.Helper()
	require.Eventually(t, func() bool { return r.workerStatus(t, id) == status }, 20*time.Second, 25*time.Millisecond,
		"the worker should be %s, it is %s", status, r.workerStatus(t, id))
}

// AC-036-04, AC-036-05, AC-036-07, AC-036-12, AC-036-16, AC-036-17
func TestAC_036_APythonWorkerRunsAJob(t *testing.T) {
	rig := newRelayRig(t)
	logs, _, addr := startGateway(t, rig, nil)
	id := uuid.New()
	w := connectPython(t, addr, id, 2)

	row := rig.workers(t)[id]
	assert.Equal(t, "python", row.Runtime)
	assert.Equal(t, "active", row.Status)
	assert.Equal(t, []string{"py.critical", "py.default", "py.high", "py.low"}, row.Queues)
	assert.Equal(t, 2, row.Concurrency)

	task := rig.pythonJob(t, nil)
	assigned := w.assignment()
	assert.Equal(t, task.String(), assigned.GetTaskId())
	assert.Equal(t, "chaos.run", assigned.GetType())
	assert.JSONEq(t, `{"sleep_ms":1,"mark":"`+payloadMark+`"}`, string(assigned.GetPayloadJson()))
	assert.EqualValues(t, 1, assigned.GetAttempt())
	assert.NotZero(t, assigned.GetDeadlineUnixMs())
	assert.Equal(t, "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01", assigned.GetTraceContext()["traceparent"])
	require.Eventually(t, func() bool { return rig.status(t, task) == "running" }, 20*time.Second, 25*time.Millisecond)

	w.result(task.String(), workerv1.Result_OUTCOME_SUCCESS, `{"mark":"`+resultMark+`"}`, "")

	rig.waitFor(t, task, "succeeded")
	assert.JSONEq(t, `{"mark":"`+resultMark+`"}`, rig.result(t, task))
	assert.Equal(t, "1:succeeded", rig.executions(t, task))
	assert.Equal(t, id.String(), rig.text(t, `select worker_id::text from executions where task_id = $1`, task),
		"the attempt has the id of the Python worker")
	assert.Equal(t, 1, rig.attemptCount(t, task))
	rig.gone(t, "py.default", task)

	// A heartbeat moves the count of running jobs.
	w.send(&workerv1.WorkerMessage{Msg: &workerv1.WorkerMessage_Heartbeat{Heartbeat: &workerv1.Heartbeat{WorkerId: id.String(), Running: 1}}})
	require.Eventually(t, func() bool { return rig.workers(t)[id].Running == 1 }, 20*time.Second, 25*time.Millisecond)

	for _, secret := range []string{payloadMark, resultMark, gatewayToken} {
		assert.NotContains(t, logs.String(), secret)
	}
	assert.NotNil(t, logs.entry("gateway assignment sent"))
}

// AC-036-07
func TestAC_036_07_RetryableAndPermanentResults(t *testing.T) {
	rig := newRelayRig(t)
	_, _, addr := startGateway(t, rig, nil)
	w := connectPython(t, addr, uuid.New(), 2)

	retried := rig.pythonJob(t, func(s *relaySeed) { s.MaxRetries = 2 })
	first := w.assignment()
	w.result(first.GetTaskId(), workerv1.Result_OUTCOME_RETRYABLE_ERROR, "", errorMark)
	second := w.assignment()
	assert.Equal(t, retried.String(), second.GetTaskId())
	assert.EqualValues(t, 2, second.GetAttempt(), "a retryable error spends a retry")
	w.result(second.GetTaskId(), workerv1.Result_OUTCOME_SUCCESS, `{}`, "")
	rig.waitFor(t, retried, "succeeded")
	assert.Equal(t, "1:retryable_error 2:succeeded", rig.executions(t, retried))

	failed := rig.pythonJob(t, func(s *relaySeed) { s.MaxRetries = 5 })
	w.result(w.assignment().GetTaskId(), workerv1.Result_OUTCOME_PERMANENT_ERROR, "", "bad input")
	rig.waitFor(t, failed, "failed")
	assert.Equal(t, "1:permanent_error", rig.executions(t, failed))
	assert.Equal(t, "bad input", rig.lastError(t, failed))

	unknown := rig.pythonJob(t, func(s *relaySeed) { s.MaxRetries = 0 })
	w.result(w.assignment().GetTaskId(), workerv1.Result_OUTCOME_UNSPECIFIED, "", "")
	w.result(uuid.New().String(), workerv1.Result_OUTCOME_SUCCESS, "", "") // a result for no task is ignored
	rig.waitFor(t, unknown, "dead")                                        // a failure with no retry left goes to the dead letter queue
}

// AC-036-08
func TestAC_036_08_ATimeoutCancelsTheJobAndALateResultIsIgnored(t *testing.T) {
	rig := newRelayRig(t)
	_, _, addr := startGateway(t, rig, nil)
	w := connectPython(t, addr, uuid.New(), 1)

	task := rig.pythonJob(t, func(s *relaySeed) { s.Timeout, s.MaxRetries = 1, 0 })
	assigned := w.assignment()
	cancel := w.cancelled()
	assert.Equal(t, task.String(), cancel.GetTaskId())
	assert.Equal(t, "timeout", cancel.GetReason())
	rig.waitFor(t, task, "dead")
	assert.Equal(t, "1:timeout", rig.executions(t, task))

	w.result(assigned.GetTaskId(), workerv1.Result_OUTCOME_SUCCESS, `{"late":true}`, "") // the attempt ended already
	time.Sleep(time.Second)
	assert.Equal(t, "dead", rig.status(t, task))
	assert.Empty(t, rig.result(t, task))

	next := rig.pythonJob(t, nil) // the slot of the timed out job was freed
	assert.Equal(t, next.String(), w.assignment().GetTaskId())
}

// AC-036-09
func TestAC_036_09_ACancelledTaskIsToldToStop(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	startRole(t, "scheduler", rig.values(nil))
	_, _, addr := startGateway(t, rig, nil)
	w := connectPython(t, addr, uuid.New(), 1)
	task := rig.pythonJob(t, func(s *relaySeed) { s.Timeout, s.MaxRetries = 120, 3 })
	assigned := w.assignment()
	rig.waitFor(t, task, "running")

	code, body := cancelCall(t, api, task)
	require.Equal(t, 202, code, body)

	cancel := w.cancelled()
	assert.Equal(t, assigned.GetTaskId(), cancel.GetTaskId())
	assert.Equal(t, "cancelled by the client", cancel.GetReason())
	w.result(assigned.GetTaskId(), workerv1.Result_OUTCOME_CANCELLED, "", "")
	rig.waitFor(t, task, "cancelled")
	assert.Equal(t, "1:cancelled", rig.executions(t, task))
	assert.Equal(t, 1, rig.attemptCount(t, task), "no retry was spent")
}

// AC-036-10
func TestAC_036_10_WithoutAWorkerTheJobWaits(t *testing.T) {
	rig := newRelayRig(t)
	logs, _, addr := startGateway(t, rig, nil)
	task := rig.pythonJob(t, nil)

	time.Sleep(3 * time.Second)
	assert.Equal(t, "queued", rig.status(t, task))
	assert.Empty(t, rig.executions(t, task), "no attempt started")
	assert.Zero(t, rig.attemptCount(t, task), "no retry is spent")
	assert.NotNil(t, logs.entry("gateway job waits: no worker has a free slot for it"))

	w := connectPython(t, addr, uuid.New(), 1)
	assert.Equal(t, task.String(), w.assignment().GetTaskId(), "the job is taken as soon as there is a worker")
}

// AC-036-10
func TestAC_036_10_AFullWorkerLeavesTheNextJobWaiting(t *testing.T) {
	rig := newRelayRig(t)
	_, _, addr := startGateway(t, rig, nil)
	w := connectPython(t, addr, uuid.New(), 1)
	first := rig.pythonJob(t, nil)
	firstAssigned := w.assignment()
	second := rig.pythonJob(t, nil)

	time.Sleep(3 * time.Second)
	assert.Equal(t, "queued", rig.status(t, second))
	assert.Zero(t, rig.attemptCount(t, second))

	w.result(firstAssigned.GetTaskId(), workerv1.Result_OUTCOME_SUCCESS, `{}`, "")
	rig.waitFor(t, first, "succeeded")
	assert.Equal(t, second.String(), w.assignment().GetTaskId())
}

// AC-036-11
func TestAC_036_11_ABrokenStreamLosesTheWorkerAndTheTaskGoesToAnother(t *testing.T) {
	rig := newRelayRig(t)
	_, _, addr := startGateway(t, rig, nil)
	lost := uuid.New()
	first := connectPython(t, addr, lost, 1)
	task := rig.pythonJob(t, func(s *relaySeed) { s.MaxRetries = 0 })
	first.assignment()
	rig.waitFor(t, task, "running")

	first.cancel() // the connection breaks

	rig.waitWorker(t, lost, "lost")
	rig.waitFor(t, task, "queued")
	assert.Zero(t, rig.attemptCount(t, task), "a lost worker does not spend a retry, even with none left")
	assert.Equal(t, "1:lost", rig.executions(t, task))

	second := connectPython(t, addr, uuid.New(), 1)
	assert.Equal(t, task.String(), second.assignment().GetTaskId())
}

// AC-036-11
func TestAC_036_11_ASilentWorkerIsLost(t *testing.T) {
	rig := newRelayRig(t)
	_, _, addr := startGateway(t, rig, nil)
	quiet := uuid.New()
	w := connectPython(t, addr, quiet, 1)
	task := rig.pythonJob(t, nil)
	w.assignment()
	rig.waitFor(t, task, "running")

	w.silent.Store(true) // the stream stays open but there are no heartbeats

	rig.waitWorker(t, quiet, "lost")
	rig.waitFor(t, task, "queued")
	assert.Equal(t, "1:lost", rig.executions(t, task))
	require.Eventually(t, w.closed, 20*time.Second, 25*time.Millisecond, "the gateway closed the stream")
}

// AC-036-12
func TestAC_036_12_DrainingAndStopped(t *testing.T) {
	rig := newRelayRig(t)
	_, _, addr := startGateway(t, rig, nil)
	id := uuid.New()
	w := connectPython(t, addr, id, 2)

	w.send(&workerv1.WorkerMessage{Msg: &workerv1.WorkerMessage_Draining{Draining: &workerv1.Draining{WorkerId: id.String()}}})
	rig.waitWorker(t, id, "draining")
	task := rig.pythonJob(t, nil)
	time.Sleep(3 * time.Second)
	assert.Equal(t, "queued", rig.status(t, task), "a draining worker gets no jobs")

	w.cancel()
	rig.waitWorker(t, id, "stopped")
}

// AC-036-13
func TestAC_036_13_TheSameIdReplacesTheOldSession(t *testing.T) {
	rig := newRelayRig(t)
	_, _, addr := startGateway(t, rig, nil)
	id := uuid.New()
	old := connectPython(t, addr, id, 1)
	task := rig.pythonJob(t, nil)
	old.assignment()
	rig.waitFor(t, task, "running")

	replacement := connectPython(t, addr, id, 1)

	require.Eventually(t, old.closed, 20*time.Second, 25*time.Millisecond, "the old stream is closed")
	assert.Equal(t, task.String(), replacement.assignment().GetTaskId(), "the task of the old session goes to the new one")
	assert.Equal(t, "active", rig.workers(t)[id].Status)
	assert.Contains(t, rig.executions(t, task), "1:lost")
	assert.Len(t, rig.workers(t), 1)
}

// AC-036-14
func TestAC_036_14_TheStopTellsTheWorkersAndRequeuesTheJobsLeft(t *testing.T) {
	rig := newRelayRig(t)
	_, stop, addr := startGateway(t, rig, nil)
	id := uuid.New()
	w := connectPython(t, addr, id, 2)
	task := rig.pythonJob(t, func(s *relaySeed) { s.MaxRetries = 0 })
	w.assignment()
	rig.waitFor(t, task, "running")

	started := time.Now()
	exit := make(chan int, 1)
	go func() { exit <- stop() }()

	shutdown := w.shutdown()
	assert.EqualValues(t, 2, shutdown.GetGraceSeconds(), "AION_SHUTDOWN_GRACE of 5 s minus what the stop keeps for itself")
	assert.Equal(t, 0, <-exit)
	assert.Less(t, time.Since(started), 10*time.Second)
	assert.Equal(t, "queued", rig.status(t, task), "the job that did not finish goes back to its queue")
	assert.Equal(t, "1:requeued", rig.executions(t, task))
	assert.Zero(t, rig.attemptCount(t, task))
	assert.Equal(t, "stopped", rig.workerStatus(t, id))
	assert.Contains(t, strings.TrimSpace(rig.text(t, `select coalesce(string_agg(status, ','), '') from workers`)), "stopped")
}

// AC-036-14
func TestAC_036_14_AJobThatFinishesInTheGraceIsNotRequeued(t *testing.T) {
	rig := newRelayRig(t)
	_, stop, addr := startGateway(t, rig, nil)
	w := connectPython(t, addr, uuid.New(), 1)
	task := rig.pythonJob(t, nil)
	assigned := w.assignment()
	rig.waitFor(t, task, "running")
	exit := make(chan int, 1)
	go func() { exit <- stop() }()
	w.shutdown()

	w.result(assigned.GetTaskId(), workerv1.Result_OUTCOME_SUCCESS, `{}`, "")

	assert.Equal(t, 0, <-exit)
	assert.Equal(t, "succeeded", rig.status(t, task))
}

// AC-036-16
func TestAC_036_16_TheGatewayTakesOnlyPythonJobs(t *testing.T) {
	rig := newRelayRig(t)
	_, _, addr := startGateway(t, rig, nil)
	w := connectPython(t, addr, uuid.New(), 1)
	goJob := rig.queued(t, "default", nil)

	time.Sleep(2 * time.Second)

	assert.Equal(t, "queued", rig.status(t, goJob), "the job of the Go queue stays for the Go workers")
	assert.Empty(t, w.in)
}

// AC-036-17
func TestAC_036_17_TheLogsNeverHaveWhatTheTasksCarry(t *testing.T) {
	rig := newRelayRig(t)
	logs, _, addr := startGateway(t, rig, nil)
	w := connectPython(t, addr, uuid.New(), 1)
	task := rig.pythonJob(t, func(s *relaySeed) { s.MaxRetries = 1 })
	w.result(w.assignment().GetTaskId(), workerv1.Result_OUTCOME_RETRYABLE_ERROR, "", errorMark)
	w.result(w.assignment().GetTaskId(), workerv1.Result_OUTCOME_SUCCESS, `{"mark":"`+resultMark+`"}`, "")
	rig.waitFor(t, task, "succeeded")

	for _, secret := range []string{payloadMark, resultMark, errorMark, gatewayToken} {
		assert.NotContains(t, logs.String(), secret)
	}
	entry := logs.entry("gateway result received")
	require.NotNil(t, entry)
	assert.Equal(t, task.String(), entry["task_id"])
	assert.NotEmpty(t, entry["worker_id"])
}
