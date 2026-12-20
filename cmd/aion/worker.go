package main

import (
	"context"
	"log/slog"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	auditpg "github.com/Morraban-Grid/aion-grid/internal/audit/adapters/postgres"
	"github.com/Morraban-Grid/aion-grid/internal/execution"
	asynqadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/asynq"
	pdfadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/pdf"
	executionpg "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/postgres"
	s3adapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/s3"
	smtpadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/smtp"
	"github.com/Morraban-Grid/aion-grid/internal/platform"
	"github.com/Morraban-Grid/aion-grid/internal/shared/config"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks"
	taskspg "github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/postgres"
)

// workerSetup is what the role worker runs. The zero delays take the defaults of the server.
type workerSetup struct {
	handlers                                       execution.Handlers
	retryDelay, waitDelay, taskCheck, delayedCheck time.Duration
}

// worker is empty in the program: newWorker then uses the handlers of the types it knows how to run,
// and the jobs of the others wait in their queues (ADR-0101). Tests replace it.
var worker workerSetup

// What the grace period keeps for the end of a stop (spec 030): saving the interrupted attempts, saving the
// status of the worker and closing Asynq.
const reserveForStop = 5*time.Second + 2*time.Second + time.Second

// drainTimeout is how long the handlers may keep running after a stop: the grace period minus the reserve, or half
// of it when it is shorter, so that the whole stop fits in AION_SHUTDOWN_GRACE (NFR-012).
func drainTimeout(grace time.Duration) time.Duration { return grace - min(reserveForStop, grace/2) }

// newWorker joins the queues, the runner of execution and the changes of tasks (spec 019).
func newWorker(settings config.Config, pool *pgxpool.Pool, redis goredis.UniversalClient,
	lookup func(string) (string, bool), logger *slog.Logger, events *platform.Events,
	metrics *platform.Metrics) (*workerRole, error) {
	mail, err := config.LoadMail(lookup)
	if err != nil {
		return nil, err
	}
	files, err := config.LoadStorage(lookup)
	if err != nil {
		return nil, err
	}
	handlers := worker.handlers
	if handlers == nil {
		storage, err := s3adapter.New(s3adapter.Options{Endpoint: files.Endpoint, AccessKey: files.AccessKey,
			SecretKey: files.SecretKey, Bucket: files.Bucket, MaxFile: files.MaxFile})
		if err != nil {
			return nil, err
		}
		handlers = execution.Handlers{
			"chaos.run":  execution.ChaosHandler(),
			"email.send": execution.EmailHandler(smtpadapter.New(mail.Addr, mail.From)),
			"report.pdf": execution.ReportHandler(pdfadapter.New(), storage),
			// The daily cleaning of old data (spec 032).
			"system.retention": execution.RetentionHandler(
				retentionStore{Repository: taskspg.NewRepository(pool), audit: auditpg.NewRepository(pool)},
				settings.RetentionDays, kernel.SystemClock{}, logger),
		}
	}
	queues, err := execution.Queues("go", execution.Weights(settings.QueueWeights))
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
	workerID := ids.NewID()
	runner := execution.NewRunner(attempts, handlers, workerID, logger)
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}
	presence := execution.NewPresence(execution.PresenceConfig{
		Registry: newEventRegistry(executionpg.NewRepository(pool), events),
		Worker: execution.Worker{
			ID: workerID, Runtime: "go", Host: host, Queues: slices.Sorted(maps.Keys(queues)),
			Concurrency: settings.WorkerConcurrency,
		},
		Interval: settings.HeartbeatInterval, Running: runner.Running, Clock: clock, Logger: logger,
	})
	server := asynqadapter.NewServer(redis, runner, asynqadapter.ServerOptions{
		Queues:       queues,
		Concurrency:  settings.WorkerConcurrency,
		DrainTimeout: drainTimeout(settings.ShutdownGrace),
		RetryBase:    settings.RetryBase,
		RetryCap:     settings.RetryCap,
		RetryDelay:   worker.retryDelay,
		WaitDelay:    worker.waitDelay,
		TaskCheck:    worker.taskCheck,
		DelayedCheck: worker.delayedCheck,
		Logger:       logger,
	})
	return &workerRole{server: server, presence: presence}, nil
}

// workerRole is the server of the queues together with the presence of the worker in the registry.
type workerRole struct {
	server   *asynqadapter.Server
	presence *execution.Presence
}

// Run registers the worker, takes jobs until ctx ends and leaves the registry as stopped (spec 029).
func (w *workerRole) Run(ctx context.Context) error { return w.presence.Run(ctx, w.server.Run) }
