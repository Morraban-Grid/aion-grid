// Package httpadapter serves the audit log of the REST API.
package httpadapter

import (
	"context"
	"strings"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/audit/app"
	"github.com/Morraban-Grid/aion-grid/internal/audit/domain"
	"github.com/Morraban-Grid/aion-grid/internal/identity"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Handler serves GET /audit.
type Handler struct{ log *app.Log }

// NewHandler returns the handler.
func NewHandler(log *app.Log) *Handler { return &Handler{log: log} }

// Scopes tells the scope that each route of the module needs.
func Scopes() []identity.Requirement {
	return []identity.Requirement{{Method: "GET", Path: "/api/v1/audit", Scope: identity.ScopeAuditRead}}
}

// ListAudit answers GET /audit.
func (h *Handler) ListAudit(ctx context.Context, request api.ListAuditRequestObject) (api.ListAuditResponseObject, error) {
	params := request.Params
	var fields []kernel.FieldError
	instant := func(name string, raw *string) *time.Time {
		if raw == nil {
			return nil
		}
		at, err := time.Parse(time.RFC3339Nano, strings.ToUpper(*raw))
		if err != nil {
			fields = append(fields, kernel.FieldError{Field: name, Message: "must be an RFC 3339 time"})
			return nil
		}
		return &at
	}
	list := app.ListRequest{Filter: domain.Filter{
		Entity: params.Entity, EntityID: params.EntityId, Action: params.Action, Actor: params.Actor,
		From: instant("from", params.From), To: instant("to", params.To),
	}}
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
	if len(fields) > 0 {
		return nil, kernel.InvalidInput("Invalid query.", fields...)
	}
	page, err := h.log.List(ctx, list)
	if err != nil {
		return nil, err
	}
	items := make([]api.AuditEntry, len(page.Items))
	for i, entry := range page.Items {
		items[i] = api.AuditEntry{
			Id: entry.ID.String(), Entity: entry.Entity, EntityId: entry.EntityID, Action: entry.Action,
			FromState: optional(entry.FromState), ToState: optional(entry.ToState), Actor: entry.Actor,
			Reason: optional(entry.Reason), At: entry.At,
		}
	}
	return api.ListAudit200JSONResponse{Body: api.AuditPage{Items: items, NextCursor: optional(page.NextCursor)}}, nil
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
