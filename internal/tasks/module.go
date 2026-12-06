// Package tasks is the public API of the tasks module, which owns
// the task aggregate, state machine, registry, submission, queries, cancellation and idempotency.
package tasks

import (
	"errors"
	"fmt"
	"time"

	httpadapter "github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/http"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/jsonschema"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

// Settings are the configured defaults of the task types.
type Settings struct {
	DefaultTimeout    time.Duration
	DefaultMaxRetries int
}

// HTTPHandler serves the task operations of the REST API.
type HTTPHandler = httpadapter.Handler

// Module is the wired tasks module.
type Module struct{ handler *HTTPHandler }

// New builds the task type registry. The error names the environment variable that is not allowed.
func New(settings Settings) (*Module, error) {
	chaos := domain.ChaosRun(settings.DefaultTimeout, settings.DefaultMaxRetries)
	var errs []error
	if d := settings.DefaultTimeout; d <= 0 || d%time.Second != 0 || d > chaos.MaxTimeout {
		errs = append(errs, fmt.Errorf("AION_DEFAULT_TIMEOUT: expected whole seconds up to %s", chaos.MaxTimeout))
	}
	if n := settings.DefaultMaxRetries; n < 0 || n > domain.MaxClientRetries {
		errs = append(errs, fmt.Errorf("AION_DEFAULT_MAX_RETRIES: expected at most %d", domain.MaxClientRetries))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("invalid configuration:\n%w", err)
	}
	registry, err := app.NewRegistry([]domain.TaskType{chaos}, jsonschema.NewCompiler())
	if err != nil {
		return nil, err
	}
	return &Module{handler: httpadapter.NewHandler(registry)}, nil
}

// HTTP returns the handler of the task endpoints.
func (m *Module) HTTP() *HTTPHandler { return m.handler }
