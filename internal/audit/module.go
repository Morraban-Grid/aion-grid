// Package audit is the public API of the audit module, which owns
// the append-only audit log and retention.
package audit

import (
	"github.com/Morraban-Grid/aion-grid/internal/audit/app"
	"github.com/Morraban-Grid/aion-grid/internal/audit/domain"
	"github.com/Morraban-Grid/aion-grid/internal/audit/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Entry is one line of the audit log.
type Entry = domain.Entry

// Repository stores audit entries.
type Repository = ports.Repository

// Module records audit entries.
type Module = app.Recorder

// New wires the module.
func New(repository Repository, clock kernel.Clock, ids kernel.IDGenerator) *Module {
	return app.NewRecorder(repository, clock, ids)
}
