// Package httpadapter serves the task endpoints of the REST API.
package httpadapter

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
)

// Handler implements the task operations of the generated server interface.
type Handler struct{ registry *app.Registry }

// NewHandler returns the handler of the task endpoints.
func NewHandler(registry *app.Registry) *Handler { return &Handler{registry: registry} }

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
