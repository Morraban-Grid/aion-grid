package domain

import (
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// WorkerStatus is the state of a worker (section 6.1).
type WorkerStatus string

// The states of a worker (ADR-0113, ADR-0114).
const (
	WorkerActive   WorkerStatus = "active"
	WorkerDraining WorkerStatus = "draining"
	WorkerLost     WorkerStatus = "lost"
	WorkerStopped  WorkerStatus = "stopped"
)

// Worker is a process that runs tasks, as the registry knows it.
type Worker struct {
	ID              kernel.ID
	Runtime         string
	Host            string
	Queues          []string
	Concurrency     int
	Status          WorkerStatus
	LastHeartbeatAt time.Time
	RunningCount    int
	StartedAt       time.Time
}

// LostWorker is a worker that was marked lost and when it was last heard.
type LostWorker struct {
	ID              kernel.ID
	LastHeartbeatAt time.Time
}

// LostBefore is the instant before which a heartbeat is too old: a worker that did not send one in
// interval × misses is lost. A heartbeat exactly at that instant is still on time (FR-029).
func LostBefore(now time.Time, interval time.Duration, misses int) time.Time {
	return now.Add(-interval * time.Duration(misses))
}
