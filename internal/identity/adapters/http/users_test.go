package httpadapter_test

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	httpadapter "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/http"
	"github.com/Morraban-Grid/aion-grid/internal/identity/app"
	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// userService records what the handler asks and answers with one user.
type userService struct {
	created []app.NewUser
	changes []app.Change
	err     error
	user    domain.User
}

func (s *userService) Create(_ context.Context, _ domain.Principal, in app.NewUser) (domain.User, error) {
	s.created = append(s.created, in)
	return s.user, s.err
}

func (s *userService) Change(_ context.Context, _ domain.Principal, _ kernel.ID, change app.Change) (domain.User, error) {
	s.changes = append(s.changes, change)
	return s.user, s.err
}

func (s *userService) List(_ context.Context, _ domain.Principal, limit int, cursor string) (app.UserPage, error) {
	if limit < 0 || cursor == "-" {
		return app.UserPage{}, kernel.InvalidInput("Invalid page.")
	}
	return app.UserPage{Items: []domain.User{s.user}, NextCursor: "next"}, s.err
}

// users adapts the handler to the generated server, whose other operations are not reached here.
type usersServer struct {
	api.StrictServerInterface
	*httpadapter.Users
}

func (s usersServer) ListUsers(ctx context.Context, r api.ListUsersRequestObject) (api.ListUsersResponseObject, error) {
	return s.Users.ListUsers(ctx, r)
}

func (s usersServer) CreateUser(ctx context.Context, r api.CreateUserRequestObject) (api.CreateUserResponseObject, error) {
	return s.Users.CreateUser(ctx, r)
}

func (s usersServer) PatchUser(ctx context.Context, r api.PatchUserRequestObject) (api.PatchUserResponseObject, error) {
	return s.Users.PatchUser(ctx, r)
}

// AC-040-05, AC-040-06, AC-040-07, AC-040-11
func TestAC_040_05_06_07_Routes(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	service := &userService{user: domain.User{
		ID: uuid.New(), Email: "a@b.co", PasswordHash: "secret-hash", Role: domain.RoleViewer, Active: true, CreatedAt: at, UpdatedAt: at,
	}}
	handler := httpadapter.NewUsers(service)
	router := api.NewRouter(slog.New(slog.DiscardHandler), kernel.UUIDv7Generator{})
	authenticate := func(c *gin.Context) {
		c.Request = c.Request.WithContext(domain.WithPrincipal(c.Request.Context(),
			domain.Principal{Subject: "admin", Role: domain.RoleAdmin}))
	}
	api.Register(router, usersServer{Users: handler}, authenticate, handler.ReadBody)
	call := func(method, path, contentType, body string) (int, string) {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		if contentType != "" {
			request.Header.Set("Content-Type", contentType)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder.Code, recorder.Body.String()
	}
	const json = "application/json"
	user := `{"id":"` + service.user.ID.String() + `","email":"a@b.co","role":"viewer","active":true,"created_at":"2026-01-02T03:04:05Z","updated_at":"2026-01-02T03:04:05Z"}`

	status, body := call("GET", "/api/v1/users?limit=2", "", "")
	assert.Equal(t, 200, status, body)
	assert.JSONEq(t, `{"items":[`+user+`],"next_cursor":"next"}`, body)
	for _, query := range []string{"?limit=0", "?cursor="} {
		status, _ = call("GET", "/api/v1/users"+query, "", "")
		assert.Equal(t, 422, status, query)
	}

	status, body = call("POST", "/api/v1/users", json, `{"email":"a@b.co","password":"a long passphrase","role":"viewer"}`)
	assert.Equal(t, 201, status, body)
	assert.JSONEq(t, user, body)
	assert.Equal(t, []app.NewUser{{Email: "a@b.co", Password: "a long passphrase", Role: domain.RoleViewer}}, service.created)

	id := "/api/v1/users/" + service.user.ID.String()
	status, body = call("PATCH", id, json, `{"role":"admin","active":false}`)
	assert.Equal(t, 200, status, body)
	assert.Equal(t, []app.Change{{Role: new(domain.RoleAdmin), Active: new(false)}}, service.changes)
	status, _ = call("PATCH", "/api/v1/users/nope", json, `{"active":true}`)
	assert.Equal(t, 404, status)

	for name, c := range map[string]struct {
		method, path, contentType, body string
		status                          int
		field                           string
	}{
		"no type":       {"POST", "/api/v1/users", "", `{}`, 400, ""},
		"not json":      {"POST", "/api/v1/users", json, `{`, 400, ""},
		"an array":      {"PATCH", id, json, `[]`, 400, ""},
		"too large":     {"POST", "/api/v1/users", json, `{"email":"` + strings.Repeat("a", 20000) + `"}`, 413, ""},
		"missing":       {"POST", "/api/v1/users", json, `{}`, 422, "password"},
		"unknown":       {"POST", "/api/v1/users", json, `{"email":"a@b.co","password":"x","role":"viewer","active":true}`, 422, "active"},
		"wrong type":    {"POST", "/api/v1/users", json, `{"email":1,"password":"private-value","role":"viewer"}`, 422, "email"},
		"empty patch":   {"PATCH", id, json, `{}`, 422, "body"},
		"patch field":   {"PATCH", id, json, `{"email":"a@b.co"}`, 422, "email"},
		"patch boolean": {"PATCH", id, json, `{"active":"yes"}`, 422, "active"},
		"patch null":    {"PATCH", id, json, `{"role":null}`, 422, "role"},
	} {
		status, body := call(c.method, c.path, c.contentType, c.body)
		assert.Equal(t, c.status, status, "%s: %s", name, body)
		assert.Contains(t, body, c.field, name)
		assert.NotContains(t, body, "private-value", name)
	}
	assert.Len(t, service.created, 1)
	assert.Len(t, service.changes, 1)

	for kind, want := range map[kernel.Kind]int{kernel.KindConflict: 409, kernel.KindForbidden: 403, kernel.KindNotFound: 404} {
		service.err = kernel.NewError(kind, "no")
		status, body = call("PATCH", id, json, `{"active":true}`)
		assert.Equal(t, want, status, body)
		status, _ = call("POST", "/api/v1/users", json, `{"email":"a@b.co","password":"a long passphrase","role":"viewer"}`)
		assert.Equal(t, want, status)
		status, _ = call("GET", "/api/v1/users", "", "")
		assert.Equal(t, want, status)
	}
	assert.NotContains(t, body, "secret-hash")
}
