package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// statusTimeout bounds each save of the status of a worker when it stops, so that a database that does not
// answer cannot make the stop longer than its budget (spec 030).
const statusTimeout = 2 * time.Second

// PresenceConfig is what a worker needs to show that it is alive.
type PresenceConfig struct {
	Registry ports.WorkerRegistry
	// Worker is the row to register; its status, times and count are set by the presence.
	Worker domain.Worker
	// Interval is the time between heartbeats (AION_HEARTBEAT_INTERVAL).
	Interval time.Duration
	// Running tells how many attempts run now.
	Running func() int
	Clock   kernel.Clock
	Logger  *slog.Logger
}

// Presence registers a worker, sends its heartbeats and tells how it stops (FR-028, ADR-0114).
type Presence struct {
	config PresenceConfig
	log    *slog.Logger

	mu     sync.Mutex
	status domain.WorkerStatus
}

// NewPresence returns the presence of a worker.
func NewPresence(config PresenceConfig) *Presence {
	return &Presence{
		config: config, status: domain.WorkerActive,
		log: config.Logger.With("worker_id", config.Worker.ID.String()),
	}
}

// Register stores the worker as active, before it takes jobs.
func (p *Presence) Register(ctx context.Context) error {
	worker := p.config.Worker
	now := p.config.Clock.Now().UTC()
	worker.Status, worker.LastHeartbeatAt, worker.StartedAt, worker.RunningCount = p.current(), now, now, p.running()
	if err := p.config.Registry.Register(ctx, worker); err != nil {
		return err
	}
	p.log.InfoContext(ctx, "worker registered", "host", worker.Host, "concurrency", worker.Concurrency)
	return nil
}

// Beats sends a heartbeat every interval until ctx ends. A heartbeat that fails is logged and the
// next one tries again. It does not share any lock with the runner of the jobs.
func (p *Presence) Beats(ctx context.Context) {
	ticker := time.NewTicker(p.config.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.beat(ctx)
		}
	}
}

func (p *Presence) beat(ctx context.Context) {
	c, status := p.config, p.current()
	now := c.Clock.Now().UTC()
	previous, found, err := c.Registry.Beat(ctx, c.Worker.ID, status, now, p.running())
	switch {
	case err != nil:
		if ctx.Err() == nil {
			p.log.WarnContext(ctx, "heartbeat failed", "reason", err.Error())
		}
	case !found:
		// The row was deleted: the worker is registered again.
		p.log.WarnContext(ctx, "worker row missing: registered again")
		if err := p.Register(ctx); err != nil && ctx.Err() == nil {
			p.log.WarnContext(ctx, "heartbeat failed", "reason", err.Error())
		}
	case previous == domain.WorkerLost:
		p.log.InfoContext(ctx, "worker back", "status", string(status))
	}
}

// Run registers the worker, sends the heartbeats while work runs, and says how it ends: draining when
// ctx ends, stopped when work returns. A worker that cannot register works anyway, as one that loses the
// database later does: its heartbeats register it as soon as the database is back.
func (p *Presence) Run(ctx context.Context, work func(context.Context) error) error {
	if err := p.Register(ctx); err != nil {
		p.log.WarnContext(ctx, "heartbeat failed", "reason", err.Error())
	}
	beating, stopBeats := context.WithCancel(context.WithoutCancel(ctx))
	beatsDone := make(chan struct{})
	go func() {
		defer close(beatsDone)
		p.Beats(beating)
	}()
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		select {
		case <-ctx.Done():
			p.save(domain.WorkerDraining, "worker draining")
		case <-beatsDone:
		}
	}()

	err := work(ctx)
	stopBeats()
	<-beatsDone
	<-watched // a draining that is being saved must not come after stopped
	p.save(domain.WorkerStopped, "worker stopped")
	return err
}

// save stores a status with a context that a stop does not cancel.
func (p *Presence) save(status domain.WorkerStatus, message string) {
	if status == domain.WorkerStopped || status == domain.WorkerDraining {
		p.mu.Lock()
		p.status = status
		p.mu.Unlock()
	}
	ctx, cancel := context.WithTimeout(context.Background(), statusTimeout)
	defer cancel()
	running := p.running()
	if status == domain.WorkerStopped {
		running = 0
	}
	if err := p.config.Registry.SetStatus(ctx, p.config.Worker.ID, status, p.config.Clock.Now().UTC(), running); err != nil {
		p.log.WarnContext(ctx, "worker status not saved", "status", string(status), "reason", err.Error())
		return
	}
	p.log.InfoContext(ctx, message)
}

func (p *Presence) current() domain.WorkerStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

func (p *Presence) running() int {
	if p.config.Running == nil {
		return 0
	}
	return p.config.Running()
}
