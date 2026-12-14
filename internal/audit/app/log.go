package app

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/audit/domain"
	"github.com/Morraban-Grid/aion-grid/internal/audit/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Pages of the list.
const (
	DefaultLimit = 50
	MaxLimit     = 200
)

// Log reads the audit log.
type Log struct{ reader ports.Reader }

// NewLog returns a log on a reader.
func NewLog(reader ports.Reader) *Log { return &Log{reader: reader} }

// Page is a page of entries. NextCursor is empty on the last one.
type Page struct {
	Items      []domain.Entry
	NextCursor string
}

// ListRequest is a list of entries. A Limit of 0 is the default; Cursor is empty for the first page.
type ListRequest struct {
	domain.Filter
	Limit  int
	Cursor string
}

// List returns a page of entries, newest first.
func (l *Log) List(ctx context.Context, request ListRequest) (Page, error) {
	limit := request.Limit
	if limit == 0 {
		limit = DefaultLimit
	}
	var fields []kernel.FieldError
	if limit < 1 || limit > MaxLimit {
		fields = append(fields, kernel.FieldError{Field: "limit", Message: "must be between 1 and 200"})
	}
	if request.From != nil && request.To != nil && request.From.After(*request.To) {
		fields = append(fields, kernel.FieldError{Field: "from", Message: "must not be after to"})
	}
	for name, value := range map[string]*string{"entity": request.Entity, "entity_id": request.EntityID, "action": request.Action, "actor": request.Actor} {
		if value != nil && *value == "" {
			fields = append(fields, kernel.FieldError{Field: name, Message: "must not be empty"})
		}
	}
	var after *ports.Position
	if request.Cursor != "" {
		at, id, err := kernel.DecodeCursor(request.Cursor)
		if err != nil {
			return Page{}, err
		}
		after = &ports.Position{At: at, ID: id}
	}
	if len(fields) > 0 {
		return Page{}, kernel.InvalidInput("Invalid query.", fields...)
	}
	entries, err := l.reader.List(ctx, request.Filter, after, limit+1)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: entries}
	if len(entries) > limit {
		page.Items = entries[:limit]
		last := page.Items[limit-1]
		page.NextCursor = kernel.EncodeCursor(last.At, last.ID)
	}
	return page, nil
}
