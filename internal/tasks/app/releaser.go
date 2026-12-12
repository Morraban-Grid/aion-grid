package app

import (
	"context"
	"log/slog"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// ReleaserConfig is what a Releaser works with.
type ReleaserConfig struct {
	Due        ports.ScheduleReader
	Tasks      ports.TaskRepository
	Transactor ports.Transactor
	Audit      Auditor
	Clock      kernel.Clock
	Logger     *slog.Logger
}

// Releaser moves the delayed tasks whose time has come from scheduled to queued (FR-012, ADR-0107).
// The broker already holds their jobs with their time, so nothing is published.
type Releaser struct{ config ReleaserConfig }

// NewReleaser returns a releaser.
func NewReleaser(config ReleaserConfig) *Releaser { return &Releaser{config: config} }

// ReleaseBatch releases up to limit tasks in one transaction and returns how many. An error saves
// nothing.
func (r *Releaser) ReleaseBatch(ctx context.Context, limit int) (int, error) {
	c := r.config
	released := 0
	err := c.Transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		now := c.Clock.Now()
		due, err := c.Due.ClaimDue(ctx, now, limit)
		if err != nil {
			return err
		}
		released = 0
		for _, snapshot := range due {
			task := domain.Restore(snapshot)
			transition, err := task.Release(now)
			if err != nil {
				return err
			}
			if err := c.Tasks.UpdateStatus(ctx, task.Snapshot()); err != nil {
				return err
			}
			if err := c.Audit.Record(ctx, audit.Entry{
				Entity: "task", EntityID: snapshot.ID.String(), Action: "release",
				FromState: string(transition.From), ToState: string(transition.To), Actor: schedulerActor, At: transition.At,
			}); err != nil {
				return err
			}
			c.Logger.InfoContext(ctx, "task released", "task_id", snapshot.ID.String())
			released++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return released, nil
}
