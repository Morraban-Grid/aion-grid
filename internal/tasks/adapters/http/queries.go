package httpadapter

import (
	"context"
	"encoding/json"
	"time"
	"uuid"

	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

// taskID reads the identifier of a path. Whatever is not an identifier is not a task either.
func taskID(raw string) (kernel.ID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return kernel.ID{}, kernel.NewError(kernel.KindNotFound, "the task does not exist")
	}
	return id, nil
}

// GetTask answers GET /tasks/{id}.
func (h *Handler) GetTask(ctx context.Context, request api.GetTaskRequestObject) (api.GetTaskResponseObject, error) {
	id, err := taskID(request.Id)
	if err != nil {
		return nil, err
	}
	task, err := h.queries.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return api.GetTask200JSONResponse{Body: taskBody(task)}, nil
}

// taskBody shows a task as GET /tasks/{id} does.
func taskBody(task domain.Snapshot) api.Task {
	var refs *[]string
	if task.ResultRefs != nil {
		refs = &task.ResultRefs
	}
	return api.Task{
		Id:             task.ID.String(),
		Type:           task.Type,
		Status:         api.Status(task.Status),
		Priority:       api.Priority(task.Priority),
		Payload:        json.RawMessage(task.Payload),
		ProcessAt:      task.ProcessAt,
		TimeoutSeconds: int(task.Timeout / time.Second),
		MaxRetries:     task.MaxRetries,
		AttemptCount:   task.AttemptCount,
		Result:         rawOrNull(task.Result),
		ResultRefs:     refs,
		LastError:      optional(task.LastError),
		ClientId:       task.ClientID,
		TraceId:        optional(task.TraceID),
		CreatedAt:      task.CreatedAt,
		UpdatedAt:      task.UpdatedAt,
		FinishedAt:     task.FinishedAt,
	}
}

// ListTasks answers GET /tasks.
func (h *Handler) ListTasks(ctx context.Context, request api.ListTasksRequestObject) (api.ListTasksResponseObject, error) {
	params := request.Params
	list := app.ListRequest{Type: params.Type, CreatedFrom: params.CreatedFrom, CreatedTo: params.CreatedTo, Limit: params.Limit, Cursor: params.Cursor}
	if params.Status != nil {
		status := string(*params.Status)
		list.Status = &status
	}
	if params.Priority != nil {
		priority := string(*params.Priority)
		list.Priority = &priority
	}
	page, err := h.queries.List(ctx, list)
	if err != nil {
		return nil, err
	}
	items := make([]api.TaskSummary, len(page.Items))
	for i, item := range page.Items {
		items[i] = summary(item)
	}
	return api.ListTasks200JSONResponse{Body: api.TaskPage{Items: items, NextCursor: page.NextCursor}}, nil
}

func summary(item domain.Summary) api.TaskSummary {
	return api.TaskSummary{
		Id:           item.ID.String(),
		Type:         item.Type,
		Status:       api.Status(item.Status),
		Priority:     api.Priority(item.Priority),
		AttemptCount: item.AttemptCount,
		LastError:    optional(item.LastError),
		ProcessAt:    item.ProcessAt,
		CreatedAt:    item.CreatedAt,
		UpdatedAt:    item.UpdatedAt,
		FinishedAt:   item.FinishedAt,
	}
}

// ListTaskExecutions answers GET /tasks/{id}/executions.
func (h *Handler) ListTaskExecutions(ctx context.Context, request api.ListTaskExecutionsRequestObject) (api.ListTaskExecutionsResponseObject, error) {
	id, err := taskID(request.Id)
	if err != nil {
		return nil, err
	}
	executions, err := h.queries.Executions(ctx, id)
	if err != nil {
		return nil, err
	}
	items := make([]api.Execution, len(executions))
	for i, item := range executions {
		items[i] = executionBody(item)
	}
	return api.ListTaskExecutions200JSONResponse{Body: api.ExecutionPage{Items: items}}, nil
}

func executionBody(item app.Attempt) api.Execution {
	var outcome *api.ExecutionOutcome
	if item.Outcome != "" {
		value := api.ExecutionOutcome(item.Outcome)
		outcome = &value
	}
	return api.Execution{
		Id:            item.ID.String(),
		AttemptNumber: item.AttemptNumber,
		WorkerId:      item.WorkerID.String(),
		StartedAt:     item.StartedAt,
		FinishedAt:    item.FinishedAt,
		Outcome:       outcome,
		Error:         optional(item.Error),
	}
}

// optional is nil for an empty text, which the API shows as null.
func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// rawOrNull returns the JSON as it is stored, or null.
func rawOrNull(raw []byte) json.RawMessage {
	if raw == nil {
		return json.RawMessage("null")
	}
	return json.RawMessage(raw)
}
