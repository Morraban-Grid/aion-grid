package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// DetectorConfig is what the lost-worker detector works with.
type DetectorConfig struct {
	Registry ports.WorkerRegistry
	// Interval and Misses give the limit: a worker is lost after Interval × Misses without a heartbeat.
	Interval time.Duration
	Misses   int
	// Retention is how long a lost or stopped worker is kept.
	Retention time.Duration
	Clock     kernel.Clock
	Logger    *slog.Logger
}

// LostDetector marks the workers that stopped sending heartbeats and deletes the old ones (FR-029,
// ADR-0113). It only touches the registry, never a task or an execution.
type LostDetector struct{ config DetectorConfig }

// NewLostDetector returns the detector.
func NewLostDetector(config DetectorConfig) *LostDetector { return &LostDetector{config: config} }

// DispatchBatch is one round of the detector, so that a relay can run it. The limit is not used. It
// returns how many rows it changed.
func (d *LostDetector) DispatchBatch(ctx context.Context, _ int) (int, error) {
	c := d.config
	now := c.Clock.Now().UTC()
	lost, err := c.Registry.MarkLost(ctx, domain.LostBefore(now, c.Interval, c.Misses))
	if err != nil {
		return 0, err
	}
	for _, worker := range lost {
		c.Logger.WarnContext(ctx, "worker lost", "worker_id", worker.ID.String(), "last_heartbeat_at", worker.LastHeartbeatAt)
	}
	deleted, err := c.Registry.DeleteOlder(ctx, now.Add(-c.Retention))
	if err != nil {
		return len(lost), err
	}
	if deleted > 0 {
		c.Logger.InfoContext(ctx, "workers deleted", "count", deleted)
	}
	return len(lost) + deleted, nil
}
