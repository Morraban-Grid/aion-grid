// Package grpcadapter serves the worker contract of spec 035 to the Python workers (spec 036).
package grpcadapter

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	workerv1 "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/grpc/gen/aion/worker/v1"
	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// queueSize is how many commands wait for a slow worker before its session is closed.
const queueSize = 64

// NewServer returns the gRPC server of the gateway. Every call needs the token (ADR-0129).
func NewServer(gateway *app.Gateway, token string, logger *slog.Logger, options ...grpc.ServerOption) *grpc.Server {
	service := &service{gateway: gateway, log: logger, token: sha256.Sum256([]byte("Bearer " + token))}
	options = append([]grpc.ServerOption{
		grpc.StreamInterceptor(service.authenticate),
		grpc.KeepaliveParams(keepalive.ServerParameters{Time: 20 * time.Second, Timeout: 10 * time.Second}),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 5 * time.Second, PermitWithoutStream: true}),
	}, options...)
	server := grpc.NewServer(options...)
	workerv1.RegisterWorkerServiceServer(server, service)
	return server
}

type service struct {
	workerv1.UnimplementedWorkerServiceServer
	gateway *app.Gateway
	log     *slog.Logger
	token   [sha256.Size]byte // of "Bearer <token>"
}

// authenticate refuses a call whose metadata does not carry the token. The token is never logged.
func (s *service) authenticate(srv any, stream grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	md, _ := metadata.FromIncomingContext(stream.Context())
	given := sha256.Sum256([]byte(strings.Join(md.Get("authorization"), ",")))
	if len(md.Get("authorization")) != 1 || subtle.ConstantTimeCompare(given[:], s.token[:]) != 1 {
		s.log.WarnContext(stream.Context(), "gateway worker refused", "reason", "the token is missing or wrong")
		return status.Error(codes.Unauthenticated, "the token is missing or wrong")
	}
	return handler(srv, stream)
}

// Connect is the stream of one worker.
func (s *service) Connect(stream grpc.BidiStreamingServer[workerv1.WorkerMessage, workerv1.GatewayMessage]) error {
	ctx := stream.Context()
	first, err := stream.Recv()
	if err != nil {
		return err
	}
	register := first.GetRegister()
	if register == nil {
		return status.Error(codes.InvalidArgument, "the first message has to be register")
	}
	session := &session{out: make(chan app.Command, queueSize), closed: make(chan struct{})}
	conn, err := s.gateway.Register(ctx, app.Registration{
		WorkerID: register.GetWorkerId(), TaskTypes: register.GetTaskTypes(),
		Concurrency: int(register.GetConcurrency()), Host: host(ctx),
	}, session)
	if err != nil {
		var invalid *kernel.Error
		if errors.As(err, &invalid) && len(invalid.Fields) > 0 {
			return status.Errorf(codes.InvalidArgument, "%s: %s", invalid.Fields[0].Field, invalid.Fields[0].Message)
		}
		return status.Error(codes.Internal, "the worker could not be registered")
	}
	defer conn.Ended(ctx)
	defer session.Close()

	err = stream.Send(&workerv1.GatewayMessage{Msg: &workerv1.GatewayMessage_Registered{Registered: &workerv1.Registered{
		WorkerId: register.GetWorkerId(), HeartbeatIntervalSeconds: int32(s.gateway.HeartbeatInterval() / time.Second),
	}}})
	if err != nil {
		return err
	}

	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		s.read(ctx, stream, conn)
	}()
	for {
		select {
		case command := <-session.out:
			if err := stream.Send(message(command)); err != nil {
				return err
			}
		case <-session.closed:
			for {
				select {
				case command := <-session.out:
					if err := stream.Send(message(command)); err != nil {
						return err
					}
				default:
					return nil
				}
			}
		case <-readerDone:
			return nil
		}
	}
}

// read passes what the worker says to the gateway until the stream ends.
func (s *service) read(ctx context.Context, stream grpc.BidiStreamingServer[workerv1.WorkerMessage, workerv1.GatewayMessage], conn *app.Conn) {
	for {
		in, err := stream.Recv()
		if err != nil {
			return
		}
		switch m := in.GetMsg().(type) {
		case *workerv1.WorkerMessage_Heartbeat:
			conn.Beat(ctx, int(m.Heartbeat.GetRunning()))
		case *workerv1.WorkerMessage_Draining:
			conn.Drain(ctx)
		case *workerv1.WorkerMessage_Result:
			conn.Result(app.WorkerResult{
				TaskID: m.Result.GetTaskId(), Kind: kindOf(m.Result.GetOutcome()), JSON: m.Result.GetResultJson(),
				Refs: m.Result.GetResultRefs(), Error: m.Result.GetError(),
			})
		default:
			// Progress is not stored (spec 036), a second Register has nothing to add and an unknown
			// message is not an error: the contract may grow (ADR-0126).
		}
	}
}

func kindOf(outcome workerv1.Result_Outcome) app.ResultKind {
	switch outcome {
	case workerv1.Result_OUTCOME_SUCCESS:
		return app.ResultSuccess
	case workerv1.Result_OUTCOME_RETRYABLE_ERROR:
		return app.ResultRetryable
	case workerv1.Result_OUTCOME_PERMANENT_ERROR:
		return app.ResultPermanent
	case workerv1.Result_OUTCOME_CANCELLED:
		return app.ResultCancelled
	default:
		return app.ResultUnspecified
	}
}

func message(command app.Command) *workerv1.GatewayMessage {
	switch command.Kind {
	case app.CommandAssign:
		return &workerv1.GatewayMessage{Msg: &workerv1.GatewayMessage_Assignment{Assignment: &workerv1.Assignment{
			TaskId: command.TaskID, Type: command.Type, PayloadJson: command.Payload, Attempt: int32(command.Attempt),
			DeadlineUnixMs: command.DeadlineUnixMs, TraceContext: command.Trace,
		}}}
	case app.CommandCancel:
		return &workerv1.GatewayMessage{Msg: &workerv1.GatewayMessage_Cancel{Cancel: &workerv1.Cancel{
			TaskId: command.TaskID, Reason: command.Reason,
		}}}
	default:
		return &workerv1.GatewayMessage{Msg: &workerv1.GatewayMessage_Shutdown{Shutdown: &workerv1.Shutdown{
			GraceSeconds: int32(command.GraceSeconds),
		}}}
	}
}

func host(ctx context.Context) string {
	p, ok := peer.FromContext(ctx)
	if !ok || p.Addr == nil {
		return ""
	}
	if h, _, err := net.SplitHostPort(p.Addr.String()); err == nil {
		return h
	}
	return p.Addr.String()
}

// session queues the commands of the gateway for the stream of a worker, so that a worker that does not
// read cannot block the gateway.
type session struct {
	out    chan app.Command
	closed chan struct{}
	once   sync.Once
}

// Send queues a command. A full queue means that the worker does not read: its session is lost.
func (s *session) Send(command app.Command) error {
	select {
	case <-s.closed:
		return errors.New("the session is closed")
	default:
	}
	select {
	case s.out <- command:
		return nil
	default:
		return errors.New("the worker does not read its commands")
	}
}

// Close ends the stream once what is queued is written.
func (s *session) Close() { s.once.Do(func() { close(s.closed) }) }
