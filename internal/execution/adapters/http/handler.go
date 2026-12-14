// Package httpadapter serves the queues and the workers of the REST API.
package httpadapter

import (
	"context"

	"github.com/gin-gonic/gin"

	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/identity"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Handler serves GET /queues, POST /queues/{name}/pause, POST /queues/{name}/resume and GET /workers.
type Handler struct {
	queues  *app.Queues
	workers *app.Workers
}

// NewHandler returns the handler.
func NewHandler(queues *app.Queues, workers *app.Workers) *Handler {
	return &Handler{queues: queues, workers: workers}
}

// Scopes tells the scope that each route of the module needs.
func Scopes() []identity.Requirement {
	return []identity.Requirement{
		{Method: "GET", Path: "/api/v1/queues", Scope: identity.ScopeQueuesRead},
		{Method: "POST", Path: "/api/v1/queues/:name/pause", Scope: identity.ScopeQueuesWrite},
		{Method: "POST", Path: "/api/v1/queues/:name/resume", Scope: identity.ScopeQueuesWrite},
		{Method: "GET", Path: "/api/v1/workers", Scope: identity.ScopeWorkersRead},
	}
}

// ListQueues answers GET /queues.
func (h *Handler) ListQueues(ctx context.Context, _ api.ListQueuesRequestObject) (api.ListQueuesResponseObject, error) {
	stats, err := h.queues.List(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.Queue, len(stats))
	for i, one := range stats {
		items[i] = queue(one)
	}
	return api.ListQueues200JSONResponse{Body: api.QueueList{Items: items}}, nil
}

// PauseQueue answers POST /queues/{name}/pause.
func (h *Handler) PauseQueue(ctx context.Context, request api.PauseQueueRequestObject) (api.PauseQueueResponseObject, error) {
	ctx, client, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	stats, err := h.queues.Pause(ctx, request.Name, client)
	if err != nil {
		return nil, err
	}
	return api.PauseQueue200JSONResponse{Body: queue(stats)}, nil
}

// ResumeQueue answers POST /queues/{name}/resume.
func (h *Handler) ResumeQueue(ctx context.Context, request api.ResumeQueueRequestObject) (api.ResumeQueueResponseObject, error) {
	ctx, client, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	stats, err := h.queues.Resume(ctx, request.Name, client)
	if err != nil {
		return nil, err
	}
	return api.ResumeQueue200JSONResponse{Body: queue(stats)}, nil
}

// ListWorkers answers GET /workers.
func (h *Handler) ListWorkers(ctx context.Context, request api.ListWorkersRequestObject) (api.ListWorkersResponseObject, error) {
	params := request.Params
	list := app.WorkersRequest{}
	if params.Status != nil {
		status := string(*params.Status)
		list.Status = &status
	}
	if params.Runtime != nil {
		runtime := string(*params.Runtime)
		list.Runtime = &runtime
	}
	if params.Limit != nil {
		// An explicit 0 is out of range; only a missing limit takes the default.
		list.Limit = *params.Limit
		if list.Limit == 0 {
			list.Limit = -1
		}
	}
	if params.Cursor != nil {
		list.Cursor = *params.Cursor
		if list.Cursor == "" {
			list.Cursor = "-"
		}
	}
	page, err := h.workers.List(ctx, list)
	if err != nil {
		return nil, err
	}
	items := make([]api.Worker, len(page.Items))
	for i, worker := range page.Items {
		items[i] = api.Worker{
			Id: worker.ID.String(), Runtime: api.Runtime(worker.Runtime), Host: worker.Host, Queues: worker.Queues,
			Concurrency: worker.Concurrency, Status: api.WorkerStatus(worker.Status), LastHeartbeatAt: worker.LastHeartbeatAt,
			RunningCount: worker.RunningCount, StartedAt: worker.StartedAt,
		}
	}
	body := api.WorkerPage{Items: items}
	if page.NextCursor != "" {
		body.NextCursor = &page.NextCursor
	}
	return api.ListWorkers200JSONResponse{Body: body}, nil
}

func queue(stats domain.QueueStats) api.Queue {
	return api.Queue{
		Name: stats.Queue.String(), Runtime: api.Runtime(stats.Queue.Runtime()), Priority: api.Priority(stats.Queue.Priority()),
		Weight: stats.Weight, Paused: stats.Paused,
		Depth: api.QueueDepth{
			Pending: stats.Depth.Pending, Active: stats.Depth.Active, Scheduled: stats.Depth.Scheduled,
			Retry: stats.Depth.Retry, Archived: stats.Depth.Archived,
		},
		ProcessedToday: stats.ProcessedToday, FailedToday: stats.FailedToday, LatencySeconds: stats.Latency.Seconds(),
	}
}

// actor returns the client of the request and the context to work with. The strict server hands over the
// context of gin, which does not carry the principal.
func actor(ctx context.Context) (context.Context, string, error) {
	if c, ok := ctx.(*gin.Context); ok {
		ctx = c.Request.Context()
	}
	principal, authenticated := identity.PrincipalFrom(ctx)
	if !authenticated {
		return ctx, "", kernel.NewError(kernel.KindUnauthenticated, "The access token is missing or not valid.")
	}
	return ctx, principal.ClientID, nil
}
