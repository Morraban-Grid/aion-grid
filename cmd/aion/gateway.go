package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"
	"google.golang.org/grpc"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	auditpg "github.com/Morraban-Grid/aion-grid/internal/audit/adapters/postgres"
	"github.com/Morraban-Grid/aion-grid/internal/execution"
	asynqadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/asynq"
	grpcadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/grpc"
	executionpg "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/postgres"
	"github.com/Morraban-Grid/aion-grid/internal/platform"
	"github.com/Morraban-Grid/aion-grid/internal/shared/config"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks"
	taskspg "github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/postgres"
)

const (
	// reserveWait is how long a job waits for a free slot of a Python worker before it is left for later (ADR-0128).
	reserveWait = 2 * time.Second
	// cancelWait is how long a cancelled job waits for the answer of its worker.
	cancelWait = 5 * time.Second
	// grpcStopWait is how long the gRPC server waits for the streams that are left before it closes them.
	grpcStopWait = 2 * time.Second
)

// gatewayRole is the gRPC server of the Python workers together with the broker server of the python queues.
type gatewayRole struct {
	addr    string
	grpc    *grpc.Server
	gateway *execution.Gateway
	server  *asynqadapter.Server
	logger  *slog.Logger
}

// newGateway joins the queues of the python runtime, the runner of execution and the workers that connect
// (spec 036). The settings of the gateway are read before, so that a missing token stops the start.
func newGateway(settings config.Config, gateway config.Gateway, pool *pgxpool.Pool, redis goredis.UniversalClient,
	logger *slog.Logger, events *platform.Events,
	metrics *platform.Metrics) (*gatewayRole, error) {
	queues, err := execution.Queues("python", execution.Weights(settings.QueueWeights))
	if err != nil {
		return nil, err
	}
	clock, ids := kernel.SystemClock{}, kernel.UUIDv7Generator{}
	repository := taskspg.NewRepository(pool)
	attempts := tasks.NewAttempts(tasks.AttemptsDependencies{
		Metrics:    metrics,
		Tasks:      repository,
		Executions: executionpg.NewRepository(pool),
		Transactor: repository,
		Audit:      audit.New(newEventAudit(auditpg.NewRepository(pool), events), clock, ids),
		Clock:      clock,
		IDs:        ids,
		Logger:     logger,
	})
	drain := drainTimeout(settings.ShutdownGrace)
	hub := execution.NewGateway(execution.GatewayConfig{
		Registry: newEventRegistry(executionpg.NewRepository(pool), events), Clock: clock, Logger: logger,
		Interval: settings.HeartbeatInterval, Misses: settings.HeartbeatMisses, Grace: drain,
		ReserveWait: reserveWait, CancelWait: cancelWait, Queues: slices.Sorted(maps.Keys(queues)),
	})
	processor := execution.NewGatewayProcessor(attempts, hub, ids.NewID(), logger)
	server := asynqadapter.NewServer(redis, processor, asynqadapter.ServerOptions{
		Queues:       queues,
		Concurrency:  settings.GatewayConcurrency,
		DrainTimeout: drain,
		RetryBase:    settings.RetryBase,
		RetryCap:     settings.RetryCap,
		RetryDelay:   worker.retryDelay,
		WaitDelay:    worker.waitDelay,
		TaskCheck:    worker.taskCheck,
		DelayedCheck: worker.delayedCheck,
		Logger:       logger,
	})
	return &gatewayRole{
		addr: gateway.Addr, grpc: grpcadapter.NewServer(hub, gateway.Token, logger), gateway: hub, server: server, logger: logger,
	}, nil
}

// Run listens for the workers and takes jobs until ctx ends. A stop tells the workers to finish, waits for
// their jobs, sends back the ones that do not finish and closes the sessions (FR-030).
func (g *gatewayRole) Run(ctx context.Context) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", g.addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", g.addr, err)
	}
	served := make(chan error, 1)
	go func() { served <- g.grpc.Serve(listener) }()
	monitoring, stopMonitor := context.WithCancel(context.WithoutCancel(ctx))
	monitored := make(chan struct{})
	go func() {
		defer close(monitored)
		g.gateway.Monitor(monitoring)
	}()
	g.logger.Info("gateway listening", "grpc_addr", listener.Addr().String())

	err = g.server.Run(ctx) // returns after the drain
	stopMonitor()
	<-monitored
	g.gateway.CloseAll(context.WithoutCancel(ctx))
	stopped := time.AfterFunc(grpcStopWait, g.grpc.Stop)
	g.grpc.GracefulStop()
	stopped.Stop()
	if serveErr := <-served; serveErr != nil && !errors.Is(serveErr, grpc.ErrServerStopped) {
		err = errors.Join(err, serveErr)
	}
	return err
}
