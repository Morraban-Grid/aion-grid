package app

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Morraban-Grid/aion-grid/internal/execution"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// ExecutionLister reads the executions of a task.
type ExecutionLister interface {
	ListByTask(ctx context.Context, taskID kernel.ID) ([]execution.Execution, error)
}

// Queries reads tasks.
type Queries struct {
	tasks      ports.TaskReader
	executions ExecutionLister
}

// NewQueries returns the queries on a reader.
func NewQueries(tasks ports.TaskReader, executions ExecutionLister) *Queries {
	return &Queries{tasks: tasks, executions: executions}
}

var errNotATask = kernel.NewError(kernel.KindNotFound, "the task does not exist")

// Get returns one task, or a not found error.
func (q *Queries) Get(ctx context.Context, id kernel.ID) (domain.Snapshot, error) {
	task, found, err := q.tasks.Get(ctx, id)
	if err != nil {
		return domain.Snapshot{}, err
	}
	if !found {
		return domain.Snapshot{}, errNotATask
	}
	return task, nil
}

// Attempt is one execution of a task, as the queries show it.
type Attempt = execution.Execution

// Executions returns the executions of a task, or a not found error when there is no such task.
func (q *Queries) Executions(ctx context.Context, id kernel.ID) ([]Attempt, error) {
	found, err := q.tasks.Exists(ctx, id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errNotATask
	}
	return q.executions.ListByTask(ctx, id)
}

// ListRequest is a list as the client wrote it. A nil field was not sent.
type ListRequest struct {
	Status      *string
	Type        *string
	Priority    *string
	CreatedFrom *string
	CreatedTo   *string
	Limit       *int
	Cursor      *string
}

// Page is a page of a list.
type Page struct {
	Items      []domain.Summary
	NextCursor *string
}

// List returns a page of tasks, newest first, or an invalid input error naming every wrong field.
func (q *Queries) List(ctx context.Context, request ListRequest) (Page, error) {
	filter, err := request.filter(false)
	if err != nil {
		return Page{}, err
	}
	items, err := q.tasks.List(ctx, filter)
	if err != nil {
		return Page{}, err
	}
	return pageOf(items, filter.Limit), nil
}

// pageOf makes a page of what a list returned for a filter that asked for one task more than the page.
func pageOf(items []domain.Summary, asked int) Page {
	page := Page{Items: items}
	if len(items) == asked {
		// One more than the page was asked for: there is a next page.
		page.Items = items[:asked-1]
		last := page.Items[len(page.Items)-1]
		cursor := kernel.EncodeCursor(last.CreatedAt, last.ID)
		page.NextCursor = &cursor
	}
	if page.Items == nil {
		page.Items = []domain.Summary{}
	}
	return page
}

// filter checks the request. The filter asks for one task more than the page size. For the dead
// letter queue only failed and dead are valid statuses.
func (r ListRequest) filter(dlq bool) (ports.TaskFilter, error) {
	var filter ports.TaskFilter
	var fields []kernel.FieldError
	wrong := func(field, message string) {
		fields = append(fields, kernel.FieldError{Field: field, Message: message})
	}
	if r.Status != nil {
		status := domain.Status(*r.Status)
		if !status.Valid() {
			wrong("status", "must be one of the states of a task")
		} else if dlq && status != domain.StatusFailed && status != domain.StatusDead {
			wrong("status", "must be failed or dead")
		}
		filter.Status = &status
	}
	if r.Priority != nil {
		priority := domain.Priority(*r.Priority)
		if !priority.Valid() {
			wrong("priority", "must be critical, high, default or low")
		}
		filter.Priority = &priority
	}
	if r.Type != nil {
		// PostgreSQL cannot compare with a NUL character or with bytes that are not UTF-8.
		if *r.Type == "" || !utf8.ValidString(*r.Type) || strings.ContainsRune(*r.Type, 0) {
			wrong("type", "must be a non-empty text without NUL characters")
		}
		filter.Type = r.Type
	}
	var failed bool
	if filter.CreatedFrom, failed = parseTime(r.CreatedFrom); failed {
		wrong("created_from", "must be an RFC 3339 time")
	}
	if filter.CreatedTo, failed = parseTime(r.CreatedTo); failed {
		wrong("created_to", "must be an RFC 3339 time")
	}
	if filter.CreatedFrom != nil && filter.CreatedTo != nil && filter.CreatedFrom.After(*filter.CreatedTo) {
		wrong("created_from", "must not be after created_to")
	}
	limit, err := kernel.PageLimit(r.Limit)
	var invalid *kernel.Error
	if errors.As(err, &invalid) {
		fields = append(fields, invalid.Fields...)
	}
	filter.Limit = limit + 1
	if r.Cursor != nil {
		createdAt, id, err := kernel.DecodeCursor(*r.Cursor)
		if errors.As(err, &invalid) {
			fields = append(fields, invalid.Fields...)
		} else {
			filter.After = &ports.Position{CreatedAt: createdAt, ID: id}
		}
	}
	if len(fields) > 0 {
		return ports.TaskFilter{}, kernel.InvalidInput("the query is not valid", fields...)
	}
	return filter, nil
}

// parseTime reads an optional RFC 3339 time. failed is true when it is there and wrong.
func parseTime(value *string) (at *time.Time, failed bool) {
	if value == nil {
		return nil, false
	}
	parsed, err := time.Parse(time.RFC3339Nano, strings.ToUpper(*value))
	if err != nil {
		return nil, true
	}
	utc := parsed.UTC()
	return &utc, false
}
