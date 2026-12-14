package httpadapter_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	httpadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/http"
	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
	"github.com/Morraban-Grid/aion-grid/internal/identity"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

type control struct{}

func (control) State(context.Context, domain.Queue) (domain.QueueState, error) {
	return domain.QueueState{}, nil
}
func (control) Pause(context.Context, domain.Queue) (bool, error)  { return false, nil }
func (control) Resume(context.Context, domain.Queue) (bool, error) { return false, nil }

type lister struct{}

func (lister) List(context.Context, domain.WorkerFilter, *ports.WorkerPosition, int) ([]domain.Worker, error) {
	return nil, nil
}

type log struct{}

func (log) Record(context.Context, audit.Entry) error { return nil }

func newHandler() *httpadapter.Handler {
	return httpadapter.NewHandler(app.NewQueues(app.QueuesConfig{Control: control{}, Audit: log{}}), app.NewWorkers(lister{}))
}

// AC-033-11: every route has the scope of ADR-0122.
func TestAC_033_11_Scopes(t *testing.T) {
	got := map[string]string{}
	for _, requirement := range httpadapter.Scopes() {
		got[requirement.Method+" "+requirement.Path] = requirement.Scope
	}
	assert.Equal(t, map[string]string{
		"GET /api/v1/queues":               identity.ScopeQueuesRead,
		"POST /api/v1/queues/:name/pause":  identity.ScopeQueuesWrite,
		"POST /api/v1/queues/:name/resume": identity.ScopeQueuesWrite,
		"GET /api/v1/workers":              identity.ScopeWorkersRead,
	}, got)
}

// AC-033-11: a request without a principal never reaches the queue.
func TestAC_033_11_NoPrincipalIsUnauthenticated(t *testing.T) {
	_, err := newHandler().PauseQueue(context.Background(), api.PauseQueueRequestObject{Name: "go.default"})
	assert.Equal(t, kernel.KindUnauthenticated, kernel.KindOf(err))
	_, err = newHandler().ResumeQueue(context.Background(), api.ResumeQueueRequestObject{Name: "go.default"})
	assert.Equal(t, kernel.KindUnauthenticated, kernel.KindOf(err))
}

// AC-033-10: an explicit limit of 0 and an empty cursor are wrong, not the default.
func TestAC_033_10_ExplicitEmptyValuesAreInvalid(t *testing.T) {
	zero, empty := 0, ""
	_, err := newHandler().ListWorkers(context.Background(), api.ListWorkersRequestObject{Params: api.ListWorkersParams{Limit: &zero}})
	assert.Equal(t, kernel.KindInvalidInput, kernel.KindOf(err))
	_, err = newHandler().ListWorkers(context.Background(), api.ListWorkersRequestObject{Params: api.ListWorkersParams{Cursor: &empty}})
	assert.Equal(t, kernel.KindInvalidInput, kernel.KindOf(err))

	response, err := newHandler().ListWorkers(context.Background(), api.ListWorkersRequestObject{})
	require.NoError(t, err)
	assert.Empty(t, response.(api.ListWorkers200JSONResponse).Body.Items)
}

// AC-033-01: the answer has the eight queues.
func TestAC_033_01_ListHasEightQueues(t *testing.T) {
	response, err := newHandler().ListQueues(context.Background(), api.ListQueuesRequestObject{})
	require.NoError(t, err)
	assert.Len(t, response.(api.ListQueues200JSONResponse).Body.Items, 8)
}
