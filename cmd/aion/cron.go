package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	auditpg "github.com/Morraban-Grid/aion-grid/internal/audit/adapters/postgres"
	"github.com/Morraban-Grid/aion-grid/internal/platform"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling"
	"github.com/Morraban-Grid/aion-grid/internal/shared/config"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks"
	taskspg "github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/postgres"
)

// cronSubmitter lets the scheduling module create tasks through the submission of the tasks module (FR-014).
type cronSubmitter struct{ submitter *tasks.Submitter }

func newCronSubmitter(settings config.Config, repository *taskspg.Repository, clock kernel.Clock,
	ids kernel.IDGenerator, logger *slog.Logger, pool *pgxpool.Pool, events *platform.Events,
	metrics *platform.Metrics) (cronSubmitter, error) {
	submitter, err := tasks.NewSubmitter(tasks.Settings{
		DefaultTimeout:    settings.DefaultTimeout,
		DefaultMaxRetries: settings.DefaultMaxRetries,
		MaxPayload:        settings.MaxPayload,
		IdempotencyTTL:    settings.IdempotencyTTL,
	}, tasks.SubmitterDependencies{
		Metrics: metrics, Tasks: repository, Outbox: repository, Transactor: repository,
		Audit: audit.New(newEventAudit(auditpg.NewRepository(pool), events), clock, ids), Clock: clock, IDs: ids, Logger: logger,
	})
	return cronSubmitter{submitter: submitter}, err
}

func (s cronSubmitter) Check(taskType string, payload []byte, priority string) error {
	return s.submitter.Check(taskType, payload, priority)
}

func (s cronSubmitter) Submit(ctx context.Context, request scheduling.TaskRequest) (string, error) {
	priority := tasks.Priority(request.Priority)
	submitted, err := s.submitter.Submit(ctx, tasks.SubmitCommand{
		ClientID: request.ClientID,
		Request:  tasks.Request{Type: request.Type, Payload: request.Payload, Options: tasks.Options{Priority: &priority}},
		Key:      request.Key, BodyHash: request.BodyHash,
	})
	return submitted.ID.String(), err
}

// retentionStore joins what the retention job deletes: the tasks module owns the tasks, the outbox and the
// idempotency keys, and the audit module owns the audit log.
type retentionStore struct {
	*taskspg.Repository
	audit *auditpg.Repository
}

func (s retentionStore) DeleteAuditEntries(ctx context.Context, before time.Time, limit int) (int, error) {
	return s.audit.DeleteBefore(ctx, before, limit)
}
