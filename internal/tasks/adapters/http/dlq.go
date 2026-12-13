package httpadapter

import (
	"context"
	"errors"

	"github.com/gin-gonic/gin"

	"github.com/Morraban-Grid/aion-grid/internal/identity"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
)

// ListDlq answers GET /dlq.
func (h *Handler) ListDlq(ctx context.Context, request api.ListDlqRequestObject) (api.ListDlqResponseObject, error) {
	params := request.Params
	list := app.ListRequest{Type: params.Type, CreatedFrom: params.CreatedFrom, CreatedTo: params.CreatedTo, Limit: params.Limit, Cursor: params.Cursor}
	if params.Status != nil {
		status := string(*params.Status)
		list.Status = &status
	}
	page, err := h.dlq.List(ctx, list)
	if err != nil {
		return nil, err
	}
	items := make([]api.TaskSummary, len(page.Items))
	for i, item := range page.Items {
		items[i] = summary(item)
	}
	return api.ListDlq200JSONResponse{Body: api.TaskPage{Items: items, NextCursor: page.NextCursor}}, nil
}

// RetryDlq answers POST /dlq/retry.
func (h *Handler) RetryDlq(ctx context.Context, request api.RetryDlqRequestObject) (api.RetryDlqResponseObject, error) {
	outcome, err := h.changeDLQ(ctx, request.Body, h.dlq.Retry)
	if err != nil {
		return nil, err
	}
	return api.RetryDlq200JSONResponse{Body: resultBody(outcome)}, nil
}

// DiscardDlq answers POST /dlq/discard.
func (h *Handler) DiscardDlq(ctx context.Context, request api.DiscardDlqRequestObject) (api.DiscardDlqResponseObject, error) {
	outcome, err := h.changeDLQ(ctx, request.Body, h.dlq.Discard)
	if err != nil {
		return nil, err
	}
	return api.DiscardDlq200JSONResponse{Body: resultBody(outcome)}, nil
}

// changeDLQ reads the client of the request and the selection, and makes the change.
func (h *Handler) changeDLQ(ctx context.Context, body *api.DlqSelection,
	change func(context.Context, app.Selection, string) (app.Outcome, error)) (app.Outcome, error) {
	if c, ok := ctx.(*gin.Context); ok {
		ctx = c.Request.Context()
	}
	principal, authenticated := identity.PrincipalFrom(ctx)
	if !authenticated {
		return app.Outcome{}, kernel.NewError(kernel.KindUnauthenticated, "The access token is missing or not valid.")
	}
	if body == nil {
		return app.Outcome{}, errors.New("the request body was not read")
	}
	selection := app.Selection{IDs: body.Ids}
	if f := body.Filter; f != nil {
		selection.Filter = &app.DLQFilter{Type: f.Type, CreatedFrom: f.CreatedFrom, CreatedTo: f.CreatedTo}
		if f.Status != nil {
			status := string(*f.Status)
			selection.Filter.Status = &status
		}
	}
	return change(ctx, selection, principal.ClientID)
}

func resultBody(outcome app.Outcome) api.DlqResult {
	skipped := make([]api.DlqSkipped, len(outcome.Skipped))
	for i, item := range outcome.Skipped {
		skipped[i] = api.DlqSkipped{Id: item.ID, Reason: api.DlqSkippedReason(item.Reason)}
	}
	return api.DlqResult{Done: outcome.Done, Skipped: skipped, Remaining: outcome.Remaining}
}

// CancelTask answers POST /tasks/{id}/cancel.
func (h *Handler) CancelTask(ctx context.Context, request api.CancelTaskRequestObject) (api.CancelTaskResponseObject, error) {
	id, err := taskID(request.Id)
	if err != nil {
		return nil, err
	}
	if c, ok := ctx.(*gin.Context); ok {
		ctx = c.Request.Context()
	}
	principal, authenticated := identity.PrincipalFrom(ctx)
	if !authenticated {
		return nil, kernel.NewError(kernel.KindUnauthenticated, "The access token is missing or not valid.")
	}
	cancellation, err := h.canceller.Cancel(ctx, id, principal.ClientID)
	if err != nil {
		return nil, err
	}
	if cancellation.Requested {
		return api.CancelTask202JSONResponse{Body: taskBody(cancellation.Task)}, nil
	}
	return api.CancelTask200JSONResponse{Body: taskBody(cancellation.Task)}, nil
}
