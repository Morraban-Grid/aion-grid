// Package httpadapter serves the schedule operations of the REST API.
package httpadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/gin-gonic/gin"

	"github.com/Morraban-Grid/aion-grid/internal/identity"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling/app"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const (
	basePath = "/api/v1/schedules"
	itemPath = "/api/v1/schedules/:id"
	// bodyAllowance is what a body may hold besides the payload.
	bodyAllowance = 16 * 1024
	// inputKey holds the input read from a request.
	inputKey = "aion.scheduling.input"
)

// Middleware runs before the generated server.
type Middleware = gin.HandlerFunc

// Handler serves the schedule endpoints.
type Handler struct {
	schedules  *app.Schedules
	maxPayload int64
}

// NewHandler returns the handler.
func NewHandler(schedules *app.Schedules, maxPayload int64) *Handler {
	return &Handler{schedules: schedules, maxPayload: maxPayload}
}

// Scopes tells the scope that each route of the module needs.
func Scopes() []identity.Requirement {
	return []identity.Requirement{
		{Method: "GET", Path: basePath, Scope: identity.ScopeSchedulesRead},
		{Method: "POST", Path: basePath, Scope: identity.ScopeSchedulesWrite},
		{Method: "GET", Path: itemPath, Scope: identity.ScopeSchedulesRead},
		{Method: "PATCH", Path: itemPath, Scope: identity.ScopeSchedulesWrite},
		{Method: "DELETE", Path: itemPath, Scope: identity.ScopeSchedulesWrite},
		{Method: "POST", Path: itemPath + "/pause", Scope: identity.ScopeSchedulesWrite},
		{Method: "POST", Path: itemPath + "/resume", Scope: identity.ScopeSchedulesWrite},
	}
}

// ReadBody reads and checks the body of a creation or a change itself, because the generated code
// would ignore unknown fields and would not tell the wrong ones apart. Other requests pass.
func (h *Handler) ReadBody(c *gin.Context) {
	create := c.Request.Method == http.MethodPost && c.FullPath() == basePath
	patch := c.Request.Method == http.MethodPatch && c.FullPath() == itemPath
	if !create && !patch {
		return
	}
	// The authentication runs before this; without it nothing is read.
	principal, authenticated := identity.PrincipalFrom(c.Request.Context())
	if !authenticated {
		api.WriteError(c, kernel.NewError(kernel.KindUnauthenticated, "The access token is missing or not valid."))
		return
	}
	mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" {
		api.WriteBadRequest(c, "The body has to be sent as application/json.")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, h.maxPayload+bodyAllowance))
	var overLimit *http.MaxBytesError
	if errors.As(err, &overLimit) {
		api.WriteError(c, kernel.NewError(kernel.KindContentTooLarge, "the body is too large"))
		return
	}
	var members map[string]json.RawMessage
	if err != nil || !utf8.Valid(body) || json.Unmarshal(body, &members) != nil || members == nil {
		api.WriteBadRequest(c, "The body has to be a JSON object.")
		return
	}
	var fields []kernel.FieldError
	if create {
		var in app.CreateInput
		in, fields = parseCreate(members)
		in.Actor = principal.ClientID
		c.Set(inputKey, in)
		if len(fields) > 0 {
			fields = mergeFields(fields, h.schedules.Problems(in))
		}
	} else {
		var in app.PatchInput
		in, fields = parsePatch(members)
		in.Actor = principal.ClientID
		c.Set(inputKey, in)
	}
	if len(fields) > 0 {
		api.WriteError(c, kernel.InvalidInput("the schedule is not valid", fields...))
		return
	}
	// The generated code decodes the body again; it has nothing left to do with it.
	c.Request.Body = io.NopCloser(strings.NewReader("{}"))
}

// mergeFields adds the problems that are not about a field already named.
func mergeFields(named, more []kernel.FieldError) []kernel.FieldError {
	for _, field := range more {
		if !slices.ContainsFunc(named, func(f kernel.FieldError) bool { return f.Field == field.Field }) {
			named = append(named, field)
		}
	}
	return named
}

// reader collects what a body holds and what is wrong with it.
type reader struct {
	fields []kernel.FieldError
}

func (r *reader) wrong(field, message string) {
	r.fields = append(r.fields, kernel.FieldError{Field: field, Message: message})
}

func (r *reader) text(name string, raw []byte) *string {
	if len(raw) == 0 || raw[0] != '"' {
		r.wrong(name, "must be a string")
		return nil
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		r.wrong(name, "must be a string")
		return nil
	}
	return &value
}

func (r *reader) object(name string, raw []byte) []byte {
	if len(raw) == 0 || raw[0] != '{' {
		r.wrong(name, "must be an object")
		return nil
	}
	return raw
}

func parseCreate(members map[string]json.RawMessage) (app.CreateInput, []kernel.FieldError) {
	var in app.CreateInput
	var r reader
	for _, required := range []string{"name", "cron_expr", "task_type"} {
		if _, present := members[required]; !present {
			r.wrong(required, "is required")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(members)) {
		raw := bytes.TrimSpace(members[name])
		switch name {
		case "name":
			if v := r.text(name, raw); v != nil {
				in.Name = *v
			}
		case "cron_expr":
			if v := r.text(name, raw); v != nil {
				in.CronExpr = *v
			}
		case "timezone":
			if v := r.text(name, raw); v != nil {
				in.Timezone = *v
			}
		case "task_type":
			if v := r.text(name, raw); v != nil {
				in.TaskType = *v
			}
		case "priority":
			if v := r.text(name, raw); v != nil {
				in.Priority = *v
			}
		case "payload":
			in.Payload = r.object(name, raw)
		case "paused":
			if string(raw) == "true" || string(raw) == "false" {
				in.Paused = string(raw) == "true"
			} else {
				r.wrong(name, "must be true or false")
			}
		default:
			r.wrong(name, "is not a known field")
		}
	}
	return in, r.fields
}

func parsePatch(members map[string]json.RawMessage) (app.PatchInput, []kernel.FieldError) {
	var in app.PatchInput
	var r reader
	if len(members) == 0 {
		r.wrong("body", "must change at least one field")
	}
	for _, name := range slices.Sorted(maps.Keys(members)) {
		raw := bytes.TrimSpace(members[name])
		switch name {
		case "name":
			in.Name = r.text(name, raw)
		case "cron_expr":
			in.CronExpr = r.text(name, raw)
		case "timezone":
			in.Timezone = r.text(name, raw)
		case "task_type":
			in.TaskType = r.text(name, raw)
		case "priority":
			in.Priority = r.text(name, raw)
		case "payload":
			in.Payload = r.object(name, raw)
		default:
			r.wrong(name, "is not a known field")
		}
	}
	return in, r.fields
}

// scheduleID reads the identifier of a path. Whatever is not an identifier is not a schedule either.
func scheduleID(raw string) (kernel.ID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return kernel.ID{}, kernel.NewError(kernel.KindNotFound, "The schedule does not exist.")
	}
	return id, nil
}

// actor returns the client of the request and the context to work with.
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

func body(s domain.Schedule) (api.Schedule, error) {
	payload := map[string]any{}
	if err := json.Unmarshal(s.Payload, &payload); err != nil {
		return api.Schedule{}, fmt.Errorf("payload of schedule %s: %w", s.ID, err)
	}
	return api.Schedule{
		Id: s.ID.String(), Name: s.Name, CronExpr: s.CronExpr, Timezone: s.Timezone, TaskType: s.TaskType,
		Payload: payload, Priority: api.Priority(s.Priority), Paused: s.Paused,
		LastFiredAt: s.LastFiredAt, NextFireAt: s.NextFireAt,
	}, nil
}

func input[T any](ctx context.Context) (T, error) {
	var zero T
	c, ok := ctx.(*gin.Context)
	if !ok {
		return zero, errors.New("schedule: no request context")
	}
	in, ok := c.MustGet(inputKey).(T)
	if !ok {
		return zero, errors.New("schedule: the request was not read")
	}
	return in, nil
}

// ListSchedules answers GET /schedules.
func (h *Handler) ListSchedules(ctx context.Context, request api.ListSchedulesRequestObject) (api.ListSchedulesResponseObject, error) {
	limit := 0
	if request.Params.Limit != nil {
		limit = *request.Params.Limit
		if limit == 0 {
			limit = -1
		}
	}
	cursor := ""
	if request.Params.Cursor != nil {
		cursor = *request.Params.Cursor
		if cursor == "" {
			cursor = "-"
		}
	}
	page, err := h.schedules.List(ctx, limit, cursor)
	if err != nil {
		return nil, err
	}
	items := make([]api.Schedule, len(page.Items))
	for i, item := range page.Items {
		if items[i], err = body(item); err != nil {
			return nil, err
		}
	}
	result := api.SchedulePage{Items: items}
	if page.NextCursor != "" {
		result.NextCursor = &page.NextCursor
	}
	return api.ListSchedules200JSONResponse{Body: result}, nil
}

// CreateSchedule answers POST /schedules with the input that ReadBody prepared.
func (h *Handler) CreateSchedule(ctx context.Context, _ api.CreateScheduleRequestObject) (api.CreateScheduleResponseObject, error) {
	in, err := input[app.CreateInput](ctx)
	if err != nil {
		return nil, err
	}
	if c, ok := ctx.(*gin.Context); ok {
		ctx = c.Request.Context()
	}
	schedule, err := h.schedules.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := body(schedule)
	if err != nil {
		return nil, err
	}
	return api.CreateSchedule201JSONResponse{Body: out}, nil
}

// GetSchedule answers GET /schedules/{id}.
func (h *Handler) GetSchedule(ctx context.Context, request api.GetScheduleRequestObject) (api.GetScheduleResponseObject, error) {
	id, err := scheduleID(request.Id)
	if err != nil {
		return nil, err
	}
	schedule, err := h.schedules.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	out, err := body(schedule)
	if err != nil {
		return nil, err
	}
	return api.GetSchedule200JSONResponse{Body: out}, nil
}

// PatchSchedule answers PATCH /schedules/{id} with the input that ReadBody prepared.
func (h *Handler) PatchSchedule(ctx context.Context, request api.PatchScheduleRequestObject) (api.PatchScheduleResponseObject, error) {
	id, err := scheduleID(request.Id)
	if err != nil {
		return nil, err
	}
	in, err := input[app.PatchInput](ctx)
	if err != nil {
		return nil, err
	}
	if c, ok := ctx.(*gin.Context); ok {
		ctx = c.Request.Context()
	}
	schedule, err := h.schedules.Patch(ctx, id, in)
	if err != nil {
		return nil, err
	}
	out, err := body(schedule)
	if err != nil {
		return nil, err
	}
	return api.PatchSchedule200JSONResponse{Body: out}, nil
}

// DeleteSchedule answers DELETE /schedules/{id}.
func (h *Handler) DeleteSchedule(ctx context.Context, request api.DeleteScheduleRequestObject) (api.DeleteScheduleResponseObject, error) {
	id, err := scheduleID(request.Id)
	if err != nil {
		return nil, err
	}
	ctx, client, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.schedules.Delete(ctx, id, client); err != nil {
		return nil, err
	}
	return api.DeleteSchedule204Response{}, nil
}

// PauseSchedule answers POST /schedules/{id}/pause.
func (h *Handler) PauseSchedule(ctx context.Context, request api.PauseScheduleRequestObject) (api.PauseScheduleResponseObject, error) {
	id, err := scheduleID(request.Id)
	if err != nil {
		return nil, err
	}
	ctx, client, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	schedule, err := h.schedules.Pause(ctx, id, client)
	if err != nil {
		return nil, err
	}
	out, err := body(schedule)
	if err != nil {
		return nil, err
	}
	return api.PauseSchedule200JSONResponse{Body: out}, nil
}

// ResumeSchedule answers POST /schedules/{id}/resume.
func (h *Handler) ResumeSchedule(ctx context.Context, request api.ResumeScheduleRequestObject) (api.ResumeScheduleResponseObject, error) {
	id, err := scheduleID(request.Id)
	if err != nil {
		return nil, err
	}
	ctx, client, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	schedule, err := h.schedules.Resume(ctx, id, client)
	if err != nil {
		return nil, err
	}
	out, err := body(schedule)
	if err != nil {
		return nil, err
	}
	return api.ResumeSchedule200JSONResponse{Body: out}, nil
}
