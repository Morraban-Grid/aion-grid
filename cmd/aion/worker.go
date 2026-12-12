package main

import (
	"log/slog"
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

// maxSaveTime is what the grace period keeps for saving the interrupted attempts.
const maxSaveTime = 5 * time.Second

// newWorker joins the queues, the runner of execution and the changes of tasks (spec 019).
func newWorker(settings config.Config, pool *pgxpool.Pool, redis goredis.UniversalClient,
	lookup func(string) (string, bool), logger *slog.Logger) (*asynqadapter.Server, error) {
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
		}
	}
	queues, err := execution.Queues("go", execution.Weights(settings.QueueWeights))
	if err != nil {
		return nil, err
	}
	clock, ids := kernel.SystemClock{}, kernel.UUIDv7Generator{}
	repository := taskspg.NewRepository(pool)
	attempts := tasks.NewAttempts(tasks.AttemptsDependencies{
		Tasks:      repository,
		Executions: executionpg.NewRepository(pool),
		Transactor: repository,
		Audit:      audit.New(auditpg.NewRepository(pool), clock, ids),
		Clock:      clock,
		IDs:        ids,
		Logger:     logger,
	})
	runner := execution.NewRunner(attempts, handlers, ids.NewID(), logger)
	return asynqadapter.NewServer(redis, runner, asynqadapter.ServerOptions{
		Queues:       queues,
		Concurrency:  settings.WorkerConcurrency,
		DrainTimeout: settings.ShutdownGrace - min(maxSaveTime, settings.ShutdownGrace/2),
		RetryBase:    settings.RetryBase,
		RetryCap:     settings.RetryCap,
		RetryDelay:   worker.retryDelay,
		WaitDelay:    worker.waitDelay,
		TaskCheck:    worker.taskCheck,
		DelayedCheck: worker.delayedCheck,
		Logger:       logger,
	}), nil
}
