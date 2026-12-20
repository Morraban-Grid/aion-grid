package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// claimAttempts bounds how often a submission starts again after losing its key to another one.
const claimAttempts = 3

var errKeyTaken = errors.New("the idempotency key was claimed by another request")

// Auditor records audit entries in the transaction of the context.
type Auditor interface {
	Record(ctx context.Context, entry audit.Entry) error
}

// SubmitterConfig is what a Submitter works with.
type SubmitterConfig struct {
	Metrics    ports.Metrics // optional
	Registry   *Registry
	Tasks      ports.TaskRepository
	Outbox     ports.OutboxWriter
	Transactor ports.Transactor
	Audit      Auditor
	Clock      kernel.Clock
	IDs        kernel.IDGenerator
	KeyTTL     time.Duration
	Logger     *slog.Logger
}

// Submitter creates tasks (section 8.1).
type Submitter struct{ config SubmitterConfig }

// NewSubmitter returns a submitter.
func NewSubmitter(config SubmitterConfig) *Submitter {
	config.Metrics = measured(config.Metrics)
	return &Submitter{config: config}
}

// SubmitCommand is one submission. Key is empty when the client sent no idempotency key; BodyHash
// identifies the data sent.
type SubmitCommand struct {
	ClientID string
	Request
	ProcessAt *time.Time
	Key       string
	BodyHash  string
}

// Submitted is the task of a submission. Replayed means that an earlier one had created it.
type Submitted struct {
	ID       kernel.ID
	Status   domain.Status
	Replayed bool
}

// Submit stores a new pending task with its outbox event and audit entry, all or nothing. A live
// key answers with the task it created, or with a conflict when the data differs.
func (s *Submitter) Submit(ctx context.Context, command SubmitCommand) (Submitted, error) {
	resolved, err := s.config.Registry.Check(command.Request)
	if err != nil {
		return Submitted{}, err
	}
	for range claimAttempts {
		if command.Key != "" {
			existing, found, err := s.config.Tasks.FindKey(ctx, command.ClientID, command.Key, s.config.Clock.Now())
			if err != nil {
				return Submitted{}, err
			}
			if found {
				if existing.BodyHash != command.BodyHash {
					return Submitted{}, kernel.NewError(kernel.KindConflict,
						"the idempotency key was already used with different data")
				}
				return Submitted{ID: existing.TaskID, Status: existing.Status, Replayed: true}, nil
			}
		}
		submitted, err := s.create(ctx, command, resolved)
		if !errors.Is(err, errKeyTaken) {
			return submitted, err
		}
	}
	return Submitted{}, kernel.WrapError(kernel.KindInternal, "the task could not be stored", errKeyTaken)
}

func (s *Submitter) create(ctx context.Context, command SubmitCommand, resolved domain.Resolved) (Submitted, error) {
	task, err := domain.NewTask(domain.NewTaskParams{
		Type:           command.Type,
		ClientID:       command.ClientID,
		Priority:       resolved.Priority,
		Payload:        command.Payload,
		ProcessAt:      command.ProcessAt,
		Timeout:        resolved.Timeout,
		MaxRetries:     resolved.MaxRetries,
		IdempotencyKey: command.Key,
	}, s.config.IDs, s.config.Clock)
	if err != nil {
		return Submitted{}, err
	}
	snapshot := task.Snapshot()

	err = s.config.Transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.config.Tasks.Insert(ctx, snapshot); err != nil {
			return err
		}
		if command.Key != "" {
			claimed, err := s.config.Tasks.ClaimKey(ctx, ports.KeyRecord{
				ClientID:  command.ClientID,
				Key:       command.Key,
				BodyHash:  command.BodyHash,
				TaskID:    snapshot.ID,
				ExpiresAt: snapshot.CreatedAt.Add(s.config.KeyTTL),
			}, snapshot.CreatedAt)
			if err != nil {
				return err
			}
			if !claimed {
				return errKeyTaken
			}
		}
		event := domain.OutboxEvent{
			ID: s.config.IDs.NewID(), TaskID: snapshot.ID, Kind: domain.OutboxEnqueue, CreatedAt: snapshot.CreatedAt,
		}
		if err := s.config.Outbox.Add(ctx, event); err != nil {
			return err
		}
		return s.config.Audit.Record(ctx, audit.Entry{
			Entity:   "task",
			EntityID: snapshot.ID.String(),
			Action:   "submit",
			ToState:  string(snapshot.Status),
			Actor:    snapshot.ClientID,
			At:       snapshot.CreatedAt,
		})
	})
	if err != nil {
		return Submitted{}, err
	}
	s.config.Metrics.Submitted(snapshot.Type, string(snapshot.Priority))
	s.config.Logger.InfoContext(ctx, "task submitted", "task_id", snapshot.ID.String(), "type", snapshot.Type)
	return Submitted{ID: snapshot.ID, Status: snapshot.Status}, nil
}

// Check returns an invalid input error naming every problem of a task made of these values, or nil.
// It is for the modules that create tasks by themselves.
func (s *Submitter) Check(taskType string, payload []byte, priority string) error {
	p := domain.Priority(priority)
	_, err := s.config.Registry.Check(Request{Type: taskType, Payload: payload, Options: domain.Options{Priority: &p}})
	return err
}
