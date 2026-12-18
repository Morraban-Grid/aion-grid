package httpadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/gin-gonic/gin"

	"github.com/Morraban-Grid/aion-grid/internal/identity/app"
	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const (
	usersPath = "/api/v1/users"
	userPath  = "/api/v1/users/:id"
	maxBody   = 16 * 1024
	// inputKey holds the input read from a request.
	inputKey = "aion.identity.input"
)

// UserService is what the handler needs from the use cases.
type UserService interface {
	Create(ctx context.Context, actor domain.Principal, in app.NewUser) (domain.User, error)
	Change(ctx context.Context, actor domain.Principal, id kernel.ID, change app.Change) (domain.User, error)
	List(ctx context.Context, actor domain.Principal, limit int, cursor string) (app.UserPage, error)
}

// Users serves the user endpoints.
type Users struct{ users UserService }

// NewUsers returns the handler.
func NewUsers(users UserService) *Users { return &Users{users: users} }

// UserScopes tells the role that each user route needs.
func UserScopes() []domain.Requirement {
	return []domain.Requirement{
		{Method: "GET", Path: usersPath, Role: domain.RoleAdmin},
		{Method: "POST", Path: usersPath, Role: domain.RoleAdmin},
		{Method: "PATCH", Path: userPath, Role: domain.RoleAdmin},
	}
}

// ReadBody reads and checks the body of a creation or a change itself, because the generated code
// would ignore unknown fields. Other requests pass.
func (h *Users) ReadBody(c *gin.Context) {
	create := c.Request.Method == http.MethodPost && c.FullPath() == usersPath
	patch := c.Request.Method == http.MethodPatch && c.FullPath() == userPath
	if !create && !patch {
		return
	}
	// The authentication runs before this; without it nothing is read.
	if _, authenticated := domain.PrincipalFrom(c.Request.Context()); !authenticated {
		api.WriteError(c, unauthenticated())
		return
	}
	mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" {
		api.WriteBadRequest(c, "The body has to be sent as application/json.")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxBody))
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
		var in app.NewUser
		in, fields = parseNewUser(members)
		c.Set(inputKey, in)
	} else {
		var change app.Change
		change, fields = parseChange(members)
		c.Set(inputKey, change)
	}
	if len(fields) > 0 {
		api.WriteError(c, kernel.InvalidInput("the user is not valid", fields...))
		return
	}
	// The generated code decodes the body again; it has nothing left to do with it.
	c.Request.Body = io.NopCloser(strings.NewReader("{}"))
}

// text reads a JSON string.
func text(raw []byte) (string, bool) {
	var value string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &value) != nil {
		return "", false
	}
	return value, true
}

func parseNewUser(members map[string]json.RawMessage) (app.NewUser, []kernel.FieldError) {
	var in app.NewUser
	var fields []kernel.FieldError
	wrong := func(field, message string) {
		fields = append(fields, kernel.FieldError{Field: field, Message: message})
	}
	values := map[string]*string{"email": &in.Email, "password": &in.Password, "role": (*string)(&in.Role)}
	for _, name := range []string{"email", "password", "role"} {
		if _, present := members[name]; !present {
			wrong(name, "is required")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(members)) {
		target, known := values[name]
		if !known {
			wrong(name, "is not a known field")
			continue
		}
		value, ok := text(bytes.TrimSpace(members[name]))
		if !ok {
			wrong(name, "must be a string")
		}
		*target = value
	}
	return in, fields
}

func parseChange(members map[string]json.RawMessage) (app.Change, []kernel.FieldError) {
	var change app.Change
	var fields []kernel.FieldError
	wrong := func(field, message string) {
		fields = append(fields, kernel.FieldError{Field: field, Message: message})
	}
	if len(members) == 0 {
		wrong("body", "must change at least one field")
	}
	for _, name := range slices.Sorted(maps.Keys(members)) {
		raw := bytes.TrimSpace(members[name])
		switch name {
		case "role":
			if value, ok := text(raw); ok {
				change.Role = new(domain.Role(value))
			} else {
				wrong(name, "must be admin or viewer")
			}
		case "active":
			if value := string(raw); value == "true" || value == "false" {
				change.Active = new(value == "true")
			} else {
				wrong(name, "must be true or false")
			}
		default:
			wrong(name, "is not a known field")
		}
	}
	return change, fields
}

func unauthenticated() error {
	return kernel.NewError(kernel.KindUnauthenticated, "The access token is missing or not valid.")
}

// request returns the context of the request and who made it.
func request(ctx context.Context) (context.Context, *gin.Context, domain.Principal, error) {
	c, ok := ctx.(*gin.Context)
	if !ok {
		return ctx, nil, domain.Principal{}, errors.New("users: no request context")
	}
	principal, authenticated := domain.PrincipalFrom(c.Request.Context())
	if !authenticated {
		return ctx, nil, domain.Principal{}, unauthenticated()
	}
	return c.Request.Context(), c, principal, nil
}

func userBody(u domain.User) api.User {
	return api.User{
		Id: u.ID.String(), Email: u.Email, Role: api.UserRole(u.Role), Active: u.Active,
		CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt,
	}
}

// ListUsers answers GET /users.
func (h *Users) ListUsers(ctx context.Context, r api.ListUsersRequestObject) (api.ListUsersResponseObject, error) {
	ctx, _, principal, err := request(ctx)
	if err != nil {
		return nil, err
	}
	// A value that is given and empty is refused, unlike one that is not given.
	limit, cursor := 0, ""
	if r.Params.Limit != nil {
		if limit = *r.Params.Limit; limit == 0 {
			limit = -1
		}
	}
	if r.Params.Cursor != nil {
		if cursor = *r.Params.Cursor; cursor == "" {
			cursor = "-"
		}
	}
	page, err := h.users.List(ctx, principal, limit, cursor)
	if err != nil {
		return nil, err
	}
	result := api.UserPage{Items: make([]api.User, len(page.Items))}
	for i, user := range page.Items {
		result.Items[i] = userBody(user)
	}
	if page.NextCursor != "" {
		result.NextCursor = &page.NextCursor
	}
	return api.ListUsers200JSONResponse{Body: result}, nil
}

// CreateUser answers POST /users with the input that ReadBody prepared.
func (h *Users) CreateUser(ctx context.Context, _ api.CreateUserRequestObject) (api.CreateUserResponseObject, error) {
	ctx, c, principal, err := request(ctx)
	if err != nil {
		return nil, err
	}
	in, ok := c.MustGet(inputKey).(app.NewUser)
	if !ok {
		return nil, errors.New("users: the request was not read")
	}
	user, err := h.users.Create(ctx, principal, in)
	if err != nil {
		return nil, err
	}
	return api.CreateUser201JSONResponse{Body: userBody(user)}, nil
}

// PatchUser answers PATCH /users/{id}.
func (h *Users) PatchUser(ctx context.Context, r api.PatchUserRequestObject) (api.PatchUserResponseObject, error) {
	ctx, c, principal, err := request(ctx)
	if err != nil {
		return nil, err
	}
	// Whatever is not an identifier is not a user either.
	id, err := uuid.Parse(r.Id)
	if err != nil {
		return nil, kernel.NewError(kernel.KindNotFound, "The user does not exist.")
	}
	change, ok := c.MustGet(inputKey).(app.Change)
	if !ok {
		return nil, errors.New("users: the request was not read")
	}
	user, err := h.users.Change(ctx, principal, id, change)
	if err != nil {
		return nil, err
	}
	return api.PatchUser200JSONResponse{Body: userBody(user)}, nil
}
