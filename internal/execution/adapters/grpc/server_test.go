package grpcadapter_test

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	grpcadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/grpc"
	workerv1 "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/grpc/gen/aion/worker/v1"
	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel/kerneltest"
)

const token = "s3cr3t-gateway-token"

type registry struct {
	mu   sync.Mutex
	rows map[kernel.ID]domain.Worker
}

func (r *registry) Register(_ context.Context, w domain.Worker) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows[w.ID] = w
	return nil
}

func (r *registry) Beat(_ context.Context, id kernel.ID, status domain.WorkerStatus, at time.Time, running int) (domain.WorkerStatus, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	w, ok := r.rows[id]
	if !ok {
		return "", false, nil
	}
	previous := w.Status
	w.Status, w.LastHeartbeatAt, w.RunningCount = status, at, running
	r.rows[id] = w
	return previous, true, nil
}

func (r *registry) SetStatus(_ context.Context, id kernel.ID, status domain.WorkerStatus, _ time.Time, _ int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	w := r.rows[id]
	w.Status = status
	r.rows[id] = w
	return nil
}

func (r *registry) MarkLost(context.Context, time.Time) ([]domain.LostWorker, error) { return nil, nil }
func (r *registry) DeleteOlder(context.Context, time.Time) (int, error)              { return 0, nil }

func (r *registry) status(id kernel.ID) domain.WorkerStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rows[id].Status
}

type logs struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type rig struct {
	gateway  *app.Gateway
	registry *registry
	logs     *logs
	client   workerv1.WorkerServiceClient
}

func start(t *testing.T) *rig {
	t.Helper()
	r := &rig{registry: &registry{rows: map[kernel.ID]domain.Worker{}}, logs: &logs{}}
	logger := slog.New(slog.NewJSONHandler(r.logs, nil))
	r.gateway = app.NewGateway(app.GatewayConfig{
		Registry: r.registry, Clock: kerneltest.NewClock(time.Now()), Logger: logger, Interval: 7 * time.Second, Misses: 3,
		ReserveWait: 20 * time.Millisecond, CancelWait: 100 * time.Millisecond, Grace: time.Second,
		Queues: []string{"py.default"},
	})
	listener := bufconn.Listen(1 << 20)
	server := grpcadapter.NewServer(r.gateway, token, logger)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	connection, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })
	r.client = workerv1.NewWorkerServiceClient(connection)
	return r
}

func withToken(value string) context.Context {
	return metadata.AppendToOutgoingContext(context.Background(), "authorization", value)
}

func register(id string, types []string, concurrency int32) *workerv1.WorkerMessage {
	return &workerv1.WorkerMessage{Msg: &workerv1.WorkerMessage_Register{
		Register: &workerv1.Register{WorkerId: id, TaskTypes: types, Concurrency: concurrency, Version: "0.1.0"},
	}}
}

func connect(t *testing.T, r *rig, id uuid.UUID) (workerv1.WorkerService_ConnectClient, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(withToken("Bearer " + token))
	stream, err := r.client.Connect(ctx)
	require.NoError(t, err)
	require.NoError(t, stream.Send(register(id.String(), []string{"test.run"}, 2)))
	first, err := stream.Recv()
	require.NoError(t, err)
	require.NotNil(t, first.GetRegistered())
	t.Cleanup(cancel)
	return stream, cancel
}

func code(err error) codes.Code { return status.Code(err) }

// AC-036-02
func TestAC_036_02_TheTokenIsRequired(t *testing.T) {
	r := start(t)
	for name, header := range map[string]string{
		"none": "", "wrong": "Bearer not-the-token", "no scheme": token, "basic": "Basic " + token, "prefix": "Bearer " + token + "x",
	} {
		ctx := context.Background()
		if header != "" {
			ctx = withToken(header)
		}
		stream, err := r.client.Connect(ctx)
		if err == nil {
			_ = stream.Send(register(uuid.New().String(), []string{"test.run"}, 1))
			_, err = stream.Recv()
		}
		assert.Equal(t, codes.Unauthenticated, code(err), name)
	}
	assert.Empty(t, r.registry.rows, "no worker is registered")
	assert.NotContains(t, r.logs.String(), token)
	assert.NotContains(t, r.logs.String(), "not-the-token")

	id := uuid.New()
	connect(t, r, id)
	assert.Equal(t, domain.WorkerActive, r.registry.status(id))
}

// AC-036-03
func TestAC_036_03_ABadFirstMessageIsInvalidArgument(t *testing.T) {
	r := start(t)
	for name, test := range map[string]struct {
		first *workerv1.WorkerMessage
		field string
	}{
		"not register": {&workerv1.WorkerMessage{Msg: &workerv1.WorkerMessage_Heartbeat{Heartbeat: &workerv1.Heartbeat{}}}, "register"},
		"empty":        {&workerv1.WorkerMessage{}, "register"},
		"id":           {register("nope", []string{"a"}, 1), "worker_id"},
		"types":        {register(uuid.New().String(), nil, 1), "task_types"},
		"concurrency":  {register(uuid.New().String(), []string{"a"}, 0), "concurrency"},
	} {
		stream, err := r.client.Connect(withToken("Bearer " + token))
		require.NoError(t, err, name)
		require.NoError(t, stream.Send(test.first), name)
		_, err = stream.Recv()
		assert.Equal(t, codes.InvalidArgument, code(err), name)
		assert.Contains(t, status.Convert(err).Message(), test.field, name)
	}
	assert.Empty(t, r.registry.rows)
}

// AC-036-04
func TestAC_036_04_RegisteredAnswersWithTheHeartbeatInterval(t *testing.T) {
	r := start(t)
	id := uuid.New()
	stream, err := r.client.Connect(withToken("Bearer " + token))
	require.NoError(t, err)
	require.NoError(t, stream.Send(register(id.String(), []string{"test.run"}, 3)))

	answer, err := stream.Recv()
	require.NoError(t, err)
	assert.Equal(t, id.String(), answer.GetRegistered().GetWorkerId())
	assert.EqualValues(t, 7, answer.GetRegistered().GetHeartbeatIntervalSeconds())
	assert.Equal(t, domain.WorkerActive, r.registry.status(id))
	assert.Equal(t, "python", r.registry.rows[id].Runtime)
}

// AC-036-05, AC-036-07
func TestAC_036_05_07_AnAssignmentReachesTheClientAndItsResultReachesTheGateway(t *testing.T) {
	r := start(t)
	id := uuid.New()
	stream, _ := connect(t, r, id)

	reservation, err := r.gateway.Reserve(context.Background(), "test.run")
	require.NoError(t, err)
	call, err := reservation.Assign(app.Assignment{
		TaskID: "t-1", Type: "test.run", Payload: []byte(`{"a":1}`), Attempt: 2, DeadlineUnixMs: 1797000000000,
		Trace: map[string]string{"traceparent": "00-aa-bb-01"},
	})
	require.NoError(t, err)

	got, err := stream.Recv()
	require.NoError(t, err)
	assignment := got.GetAssignment()
	require.NotNil(t, assignment)
	assert.Equal(t, "t-1", assignment.GetTaskId())
	assert.Equal(t, "test.run", assignment.GetType())
	assert.Equal(t, `{"a":1}`, string(assignment.GetPayloadJson()))
	assert.EqualValues(t, 2, assignment.GetAttempt())
	assert.EqualValues(t, 1797000000000, assignment.GetDeadlineUnixMs())
	assert.Equal(t, map[string]string{"traceparent": "00-aa-bb-01"}, assignment.GetTraceContext())

	require.NoError(t, stream.Send(&workerv1.WorkerMessage{Msg: &workerv1.WorkerMessage_Result{Result: &workerv1.Result{
		TaskId: "t-1", Outcome: workerv1.Result_OUTCOME_SUCCESS, ResultJson: []byte(`{"ok":true}`), ResultRefs: []string{"s3://a/b"},
	}}}))
	result, err := call.Wait(context.Background())
	require.NoError(t, err)
	assert.Equal(t, `{"ok":true}`, string(result.JSON))
	assert.Equal(t, []string{"s3://a/b"}, result.Refs)
	reservation.Release()
}

// AC-036-07
func TestAC_036_07_TheOutcomesAreTranslated(t *testing.T) {
	for outcome, want := range map[workerv1.Result_Outcome]error{
		workerv1.Result_OUTCOME_RETRYABLE_ERROR: nil,
		workerv1.Result_OUTCOME_PERMANENT_ERROR: nil,
	} {
		_ = want
		r := start(t)
		stream, _ := connect(t, r, uuid.New())
		reservation, err := r.gateway.Reserve(context.Background(), "test.run")
		require.NoError(t, err)
		call, err := reservation.Assign(app.Assignment{TaskID: "t", Type: "test.run"})
		require.NoError(t, err)
		_, err = stream.Recv()
		require.NoError(t, err)
		require.NoError(t, stream.Send(&workerv1.WorkerMessage{Msg: &workerv1.WorkerMessage_Result{Result: &workerv1.Result{
			TaskId: "t", Outcome: outcome, Error: "it broke",
		}}}))

		_, err = call.Wait(context.Background())

		require.Error(t, err)
		assert.Contains(t, err.Error(), "it broke")
		assert.Equal(t, outcome == workerv1.Result_OUTCOME_PERMANENT_ERROR, domain.IsPermanent(err), outcome.String())
		reservation.Release()
	}
}

// AC-036-12
func TestAC_036_12_AHeartbeatAndDrainingAreWrittenToTheRegistry(t *testing.T) {
	r := start(t)
	id := uuid.New()
	stream, _ := connect(t, r, id)

	require.NoError(t, stream.Send(&workerv1.WorkerMessage{Msg: &workerv1.WorkerMessage_Heartbeat{
		Heartbeat: &workerv1.Heartbeat{WorkerId: id.String(), Running: 2},
	}}))
	require.Eventually(t, func() bool {
		r.registry.mu.Lock()
		defer r.registry.mu.Unlock()
		return r.registry.rows[id].RunningCount == 2
	}, 5*time.Second, 5*time.Millisecond)

	require.NoError(t, stream.Send(&workerv1.WorkerMessage{Msg: &workerv1.WorkerMessage_Draining{
		Draining: &workerv1.Draining{WorkerId: id.String()},
	}}))
	require.Eventually(t, func() bool { return r.registry.status(id) == domain.WorkerDraining }, 5*time.Second, 5*time.Millisecond)

	require.NoError(t, stream.CloseSend())
	require.Eventually(t, func() bool { return r.registry.status(id) == domain.WorkerStopped }, 5*time.Second, 5*time.Millisecond)
}

// AC-036-11
func TestAC_036_11_AStreamThatEndsWithoutDrainingIsALostWorker(t *testing.T) {
	r := start(t)
	id := uuid.New()
	_, cancel := connect(t, r, id)

	cancel()

	require.Eventually(t, func() bool { return r.registry.status(id) == domain.WorkerLost }, 5*time.Second, 5*time.Millisecond)
}

// AC-036-15
func TestAC_036_15_ProgressAndUnknownMessagesKeepTheStreamOpen(t *testing.T) {
	r := start(t)
	id := uuid.New()
	stream, _ := connect(t, r, id)

	require.NoError(t, stream.Send(&workerv1.WorkerMessage{Msg: &workerv1.WorkerMessage_Progress{
		Progress: &workerv1.Progress{TaskId: "t", Percent: 10, Message: "private words"},
	}}))
	require.NoError(t, stream.Send(&workerv1.WorkerMessage{}))
	require.NoError(t, stream.Send(register(id.String(), []string{"test.run"}, 2))) // a second Register
	require.NoError(t, stream.Send(&workerv1.WorkerMessage{Msg: &workerv1.WorkerMessage_Heartbeat{
		Heartbeat: &workerv1.Heartbeat{WorkerId: id.String(), Running: 1},
	}}))

	require.Eventually(t, func() bool {
		r.registry.mu.Lock()
		defer r.registry.mu.Unlock()
		return r.registry.rows[id].RunningCount == 1
	}, 5*time.Second, 5*time.Millisecond, "the stream is still read")
	assert.Equal(t, domain.WorkerActive, r.registry.status(id))
	assert.NotContains(t, r.logs.String(), "private words")
}

// AC-036-14: the gateway tells the worker to shut down.
func TestAC_036_14_TheClientGetsShutdown(t *testing.T) {
	r := start(t)
	stream, _ := connect(t, r, uuid.New())

	r.gateway.Shutdown()

	got, err := stream.Recv()
	require.NoError(t, err)
	assert.EqualValues(t, 1, got.GetShutdown().GetGraceSeconds())
}
