package app

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Pages of the list of workers.
const (
	DefaultWorkerLimit = 50
	MaxWorkerLimit     = 200
)

// Workers lists the workers of the registry.
type Workers struct{ lister ports.WorkerLister }

// NewWorkers returns the use case.
func NewWorkers(lister ports.WorkerLister) *Workers { return &Workers{lister: lister} }

// WorkersRequest is a list of workers. A Limit of 0 is the default; Cursor is empty for the first page.
type WorkersRequest struct {
	Status, Runtime *string
	Limit           int
	Cursor          string
}

// WorkerPage is a page of workers. NextCursor is empty on the last one.
type WorkerPage struct {
	Items      []domain.Worker
	NextCursor string
}

var workerStatuses = []domain.WorkerStatus{domain.WorkerActive, domain.WorkerDraining, domain.WorkerLost, domain.WorkerStopped}

// List returns a page of workers, newest start first.
func (w *Workers) List(ctx context.Context, request WorkersRequest) (WorkerPage, error) {
	limit := request.Limit
	if limit == 0 {
		limit = DefaultWorkerLimit
	}
	var fields []kernel.FieldError
	wrong := func(field, message string) {
		fields = append(fields, kernel.FieldError{Field: field, Message: message})
	}
	if limit < 1 || limit > MaxWorkerLimit {
		wrong("limit", "must be between 1 and 200")
	}
	if request.Status != nil && !isStatus(*request.Status) {
		wrong("status", "must be active, draining, lost or stopped")
	}
	if request.Runtime != nil && *request.Runtime != "go" && *request.Runtime != "python" {
		wrong("runtime", "must be go or python")
	}
	var after *ports.WorkerPosition
	if request.Cursor != "" {
		at, id, err := kernel.DecodeCursor(request.Cursor)
		if err != nil {
			wrong("cursor", "is not a cursor of this API")
		} else {
			after = &ports.WorkerPosition{StartedAt: at, ID: id}
		}
	}
	if len(fields) > 0 {
		return WorkerPage{}, kernel.InvalidInput("Invalid query.", fields...)
	}
	items, err := w.lister.List(ctx, domain.WorkerFilter{Status: request.Status, Runtime: request.Runtime}, after, limit+1)
	if err != nil {
		return WorkerPage{}, err
	}
	page := WorkerPage{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		last := page.Items[limit-1]
		page.NextCursor = kernel.EncodeCursor(last.StartedAt, last.ID)
	}
	return page, nil
}

func isStatus(value string) bool {
	for _, status := range workerStatuses {
		if string(status) == value {
			return true
		}
	}
	return false
}
