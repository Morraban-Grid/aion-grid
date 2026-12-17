package grpcadapter_test

import (
	"context"
	"errors"
	"flag"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	workerv1 "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/grpc/gen/aion/worker/v1"
)

var update = flag.Bool("update", false, "write the golden file of the Assignment again")

// testdata is the folder of the golden files, shared with the Python tests.
var testdata = filepath.Join("..", "..", "..", "..", "proto", "testdata")

// shape describes a field as "name=number:kind", with "[]" for a repeated one and "map" for a map.
func shape(f protoreflect.FieldDescriptor) string {
	kind := f.Kind().String()
	switch {
	case f.IsMap():
		kind = "map<" + f.MapKey().Kind().String() + "," + f.MapValue().Kind().String() + ">"
	case f.IsList():
		kind = "[]" + kind
	}
	return string(f.Name()) + "=" + itoa(int(f.Number())) + ":" + kind
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	text := ""
	for ; n > 0; n /= 10 {
		text = string(rune('0'+n%10)) + text
	}
	return text
}

func fields(m protoreflect.MessageDescriptor) []string {
	var out []string
	for i := 0; i < m.Fields().Len(); i++ {
		out = append(out, shape(m.Fields().Get(i)))
	}
	return out
}

// AC-035-01
func TestAC_035_01_TheServiceAndTheMessagesAreThoseOfTheSpec(t *testing.T) {
	file := workerv1.File_aion_worker_v1_worker_proto
	assert.Equal(t, protoreflect.FullName("aion.worker.v1"), file.Package())

	require.Equal(t, 1, file.Services().Len())
	service := file.Services().Get(0)
	assert.Equal(t, protoreflect.Name("WorkerService"), service.Name())
	require.Equal(t, 1, service.Methods().Len())
	connect := service.Methods().Get(0)
	assert.Equal(t, protoreflect.Name("Connect"), connect.Name())
	assert.True(t, connect.IsStreamingClient())
	assert.True(t, connect.IsStreamingServer())
	assert.Equal(t, protoreflect.Name("WorkerMessage"), connect.Input().Name())
	assert.Equal(t, protoreflect.Name("GatewayMessage"), connect.Output().Name())

	want := map[string][]string{
		"Register":   {"worker_id=1:string", "task_types=2:[]string", "concurrency=3:int32", "version=4:string"},
		"Registered": {"worker_id=1:string", "heartbeat_interval_seconds=2:int32"},
		"Heartbeat":  {"worker_id=1:string", "running=2:int32"},
		"Assignment": {
			"task_id=1:string", "type=2:string", "payload_json=3:bytes", "attempt=4:int32",
			"deadline_unix_ms=5:int64", "trace_context=6:map<string,string>",
		},
		"Progress": {"task_id=1:string", "percent=2:int32", "message=3:string"},
		"Result": {
			"task_id=1:string", "outcome=2:enum", "result_json=3:bytes", "result_refs=4:[]string", "error=5:string",
		},
		"Cancel":   {"task_id=1:string", "reason=2:string"},
		"Draining": {"worker_id=1:string"},
		"Shutdown": {"grace_seconds=1:int32"},
	}
	for name, expected := range want {
		message := file.Messages().ByName(protoreflect.Name(name))
		require.NotNil(t, message, name)
		assert.Equal(t, expected, fields(message), name)
	}
	assert.Equal(t, len(want)+2, file.Messages().Len(), "the nine messages and the two envelopes, nothing else")
}

// AC-035-02
func TestAC_035_02_TheEnvelopesHaveOneOfWithTheNumbersOfTheSpec(t *testing.T) {
	file := workerv1.File_aion_worker_v1_worker_proto
	members := func(message string) []string {
		descriptor := file.Messages().ByName(protoreflect.Name(message))
		require.NotNil(t, descriptor)
		require.Equal(t, 1, descriptor.Oneofs().Len())
		oneof := descriptor.Oneofs().ByName("msg")
		require.NotNil(t, oneof)
		assert.Equal(t, descriptor.Fields().Len(), oneof.Fields().Len(), "every field is in the oneof")
		var out []string
		for i := 0; i < oneof.Fields().Len(); i++ {
			f := oneof.Fields().Get(i)
			out = append(out, string(f.Name())+"="+itoa(int(f.Number()))+":"+string(f.Message().Name()))
		}
		return out
	}
	assert.Equal(t, []string{
		"register=1:Register", "heartbeat=2:Heartbeat", "progress=3:Progress", "result=4:Result", "draining=5:Draining",
	}, members("WorkerMessage"))
	assert.Equal(t, []string{
		"registered=1:Registered", "assignment=2:Assignment", "cancel=3:Cancel", "shutdown=4:Shutdown",
	}, members("GatewayMessage"))
}

// AC-035-03
func TestAC_035_03_TheOutcomeValuesHaveThePrefix(t *testing.T) {
	outcome := workerv1.File_aion_worker_v1_worker_proto.Messages().ByName("Result").Enums().ByName("Outcome")
	require.NotNil(t, outcome)
	var values []string
	for i := 0; i < outcome.Values().Len(); i++ {
		v := outcome.Values().Get(i)
		values = append(values, string(v.Name())+"="+itoa(int(v.Number())))
	}
	assert.Equal(t, []string{
		"OUTCOME_UNSPECIFIED=0", "OUTCOME_SUCCESS=1", "OUTCOME_RETRYABLE_ERROR=2",
		"OUTCOME_PERMANENT_ERROR=3", "OUTCOME_CANCELLED=4",
	}, values)
	assert.Equal(t, workerv1.Result_OUTCOME_UNSPECIFIED, (&workerv1.Result{TaskId: "t"}).GetOutcome())
}

func assignment() *workerv1.Assignment {
	return &workerv1.Assignment{
		TaskId: "01a277c2-e346-7096-b716-76546ef25c5e", Type: "chaos.run", PayloadJson: []byte(`{"sleep_ms":1}`),
		Attempt: 2, DeadlineUnixMs: 1797000000000,
		TraceContext: map[string]string{"traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"},
	}
}

// AC-035-08: the bytes that Go writes are the bytes that Python reads, and the other way round.
func TestAC_035_08_TheGoldenAssignmentIsTheSameInBothLanguages(t *testing.T) {
	written, err := proto.MarshalOptions{Deterministic: true}.Marshal(assignment())
	require.NoError(t, err)
	path := filepath.Join(testdata, "assignment.bin")
	if *update {
		require.NoError(t, os.WriteFile(path, written, 0o644))
	}
	golden, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, golden, written, "run `go test -update` to write the file again on purpose")

	var read workerv1.Assignment
	require.NoError(t, proto.Unmarshal(golden, &read))
	assert.True(t, proto.Equal(assignment(), &read))
}

// AC-035-08
func TestAC_035_08_AResultWrittenByPythonIsReadByGo(t *testing.T) {
	golden, err := os.ReadFile(filepath.Join(testdata, "result.bin"))
	require.NoError(t, err)

	var read workerv1.Result
	require.NoError(t, proto.Unmarshal(golden, &read))

	assert.Equal(t, "01a277c2-e346-7096-b716-76546ef25c5e", read.GetTaskId())
	assert.Equal(t, workerv1.Result_OUTCOME_RETRYABLE_ERROR, read.GetOutcome())
	assert.Equal(t, `{"rows":3}`, string(read.GetResultJson()))
	assert.Equal(t, []string{"s3://aion-files/t/out.csv"}, read.GetResultRefs())
	assert.Equal(t, "the file is not ready", read.GetError())
}

type scriptedServer struct {
	workerv1.UnimplementedWorkerServiceServer
	received chan *workerv1.Result
}

func (s *scriptedServer) Connect(stream grpc.BidiStreamingServer[workerv1.WorkerMessage, workerv1.GatewayMessage]) error {
	first, err := stream.Recv()
	if err != nil {
		return err
	}
	register := first.GetRegister()
	if register == nil {
		return errors.New("the first message must be Register")
	}
	if err := stream.Send(&workerv1.GatewayMessage{Msg: &workerv1.GatewayMessage_Registered{
		Registered: &workerv1.Registered{WorkerId: register.GetWorkerId(), HeartbeatIntervalSeconds: 10},
	}}); err != nil {
		return err
	}
	if err := stream.Send(&workerv1.GatewayMessage{Msg: &workerv1.GatewayMessage_Assignment{Assignment: assignment()}}); err != nil {
		return err
	}
	answer, err := stream.Recv()
	if err != nil {
		return err
	}
	s.received <- answer.GetResult()
	return nil
}

// AC-035-09
func TestAC_035_09_AServerAndAClientTalkOverTheGeneratedStubs(t *testing.T) {
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	scripted := &scriptedServer{received: make(chan *workerv1.Result, 1)}
	workerv1.RegisterWorkerServiceServer(server, scripted)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	connection, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })

	stream, err := workerv1.NewWorkerServiceClient(connection).Connect(context.Background())
	require.NoError(t, err)
	require.NoError(t, stream.Send(&workerv1.WorkerMessage{Msg: &workerv1.WorkerMessage_Register{
		Register: &workerv1.Register{WorkerId: "w-1", TaskTypes: []string{"csv.process"}, Concurrency: 2, Version: "0.1.0"},
	}}))

	registered, err := stream.Recv()
	require.NoError(t, err)
	assert.Equal(t, "w-1", registered.GetRegistered().GetWorkerId())
	assert.EqualValues(t, 10, registered.GetRegistered().GetHeartbeatIntervalSeconds())

	assigned, err := stream.Recv()
	require.NoError(t, err)
	assert.True(t, proto.Equal(assignment(), assigned.GetAssignment()))

	require.NoError(t, stream.Send(&workerv1.WorkerMessage{Msg: &workerv1.WorkerMessage_Result{
		Result: &workerv1.Result{TaskId: assigned.GetAssignment().GetTaskId(), Outcome: workerv1.Result_OUTCOME_SUCCESS},
	}}))
	require.NoError(t, stream.CloseSend())

	got := <-scripted.received
	assert.Equal(t, workerv1.Result_OUTCOME_SUCCESS, got.GetOutcome())
	_, err = stream.Recv()
	assert.Equal(t, io.EOF, err, "the stream ends cleanly")
}
