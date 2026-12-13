// Package httpadapter serves the task endpoints of the REST API.
package httpadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
)

// Handler implements the task operations of the generated server interface.
type Handler struct {
	registry   *app.Registry
	submitter  *app.Submitter
	queries    *app.Queries
	dlq        *app.DLQ
	canceller  *app.Canceller
	maxPayload int64
}

// NewHandler returns the handler of the task endpoints. maxPayload is in bytes.
func NewHandler(registry *app.Registry, submitter *app.Submitter, queries *app.Queries, dlq *app.DLQ,
	canceller *app.Canceller, maxPayload int64) *Handler {
	return &Handler{registry: registry, submitter: submitter, queries: queries, dlq: dlq, canceller: canceller, maxPayload: maxPayload}
}

// SubmitTask answers POST /tasks with the command that ReadSubmission prepared.
func (h *Handler) SubmitTask(ctx context.Context, _ api.SubmitTaskRequestObject) (api.SubmitTaskResponseObject, error) {
	c, ok := ctx.(*gin.Context)
	if !ok {
		return nil, errors.New("submit task: no request context")
	}
	command, ok := c.MustGet(commandKey).(app.SubmitCommand)
	if !ok {
		return nil, errors.New("submit task: the request was not read")
	}
	submitted, err := h.submitter.Submit(c.Request.Context(), command)
	if err != nil {
		return nil, err
	}
	body := api.SubmittedTask{Id: submitted.ID.String(), Status: api.Status(submitted.Status)}
	// The router sets X-Request-ID, so the header is left to it.
	if submitted.Replayed {
		return api.SubmitTask200JSONResponse{Body: body}, nil
	}
	return api.SubmitTask202JSONResponse{Body: body}, nil
}

// ListTaskTypes answers GET /task-types with every type in one page (ADR-0087).
func (h *Handler) ListTaskTypes(context.Context, api.ListTaskTypesRequestObject) (api.ListTaskTypesResponseObject, error) {
	types := h.registry.List()
	items := make([]api.TaskType, 0, len(types))
	for _, taskType := range types {
		var schema map[string]any
		if err := json.Unmarshal(taskType.Schema, &schema); err != nil {
			return nil, fmt.Errorf("schema of %s: %w", taskType.Name, err)
		}
		items = append(items, api.TaskType{
			Name:                  taskType.Name,
			Runtime:               api.TaskTypeRuntime(taskType.Runtime),
			Schema:                schema,
			DefaultPriority:       api.Priority(taskType.DefaultPriority),
			DefaultTimeoutSeconds: int(taskType.DefaultTimeout / time.Second),
			MaxTimeoutSeconds:     int(taskType.MaxTimeout / time.Second),
			DefaultMaxRetries:     taskType.DefaultMaxRetries,
		})
	}
	// The router sets X-Request-ID, so the header is left to it.
	return api.ListTaskTypes200JSONResponse{Body: api.TaskTypePage{Items: items}}, nil
}
