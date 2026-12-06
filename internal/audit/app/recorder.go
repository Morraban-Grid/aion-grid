package app

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/audit/domain"
	"github.com/Morraban-Grid/aion-grid/internal/audit/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Recorder appends to the audit log.
type Recorder struct {
	repository ports.Repository
	clock      kernel.Clock
	ids        kernel.IDGenerator
}

// NewRecorder returns a recorder.
func NewRecorder(repository ports.Repository, clock kernel.Clock, ids kernel.IDGenerator) *Recorder {
	return &Recorder{repository: repository, clock: clock, ids: ids}
}

// Record stores an entry with a new identifier. An entry without a time gets the current one.
func (r *Recorder) Record(ctx context.Context, entry domain.Entry) error {
	entry.ID = r.ids.NewID()
	if entry.At.IsZero() {
		entry.At = r.clock.Now()
	}
	return r.repository.Append(ctx, entry)
}
