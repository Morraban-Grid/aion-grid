package app_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/identity/app"
	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/identity/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// memory is a repository, a transactor and an audit log that undo a failed transaction.
type memory struct {
	users  []domain.User
	audit  []ports.AuditEntry
	broken string // the operation that fails
	nextID int
	hashed int
}

var errBroken = errors.New("broken")

func (m *memory) fail(operation string) error {
	if m.broken == operation {
		return errBroken
	}
	return nil
}

func (m *memory) Insert(_ context.Context, user domain.User) error {
	for _, other := range m.users {
		if strings.EqualFold(other.Email, user.Email) {
			return kernel.NewError(kernel.KindConflict, "a user with this email already exists")
		}
	}
	m.users = append(m.users, user)
	return m.fail("insert")
}

func (m *memory) ByID(_ context.Context, id kernel.ID) (domain.User, error) {
	for _, user := range m.users {
		if user.ID == id {
			return user, m.fail("get")
		}
	}
	return domain.User{}, kernel.NewError(kernel.KindNotFound, "The user does not exist.")
}

func (m *memory) ByEmail(_ context.Context, email string) (domain.User, error) {
	for _, user := range m.users {
		if strings.EqualFold(user.Email, email) {
			return user, m.fail("get")
		}
	}
	return domain.User{}, kernel.NewError(kernel.KindNotFound, "The user does not exist.")
}

func (m *memory) List(_ context.Context, after *kernel.ID, limit int) ([]domain.User, error) {
	var page []domain.User
	for _, user := range slices.Backward(m.users) {
		if (after == nil || user.ID.Compare(*after) < 0) && len(page) < limit {
			page = append(page, user)
		}
	}
	return page, m.fail("list")
}

func (m *memory) LockActiveAdmins(context.Context) ([]kernel.ID, error) {
	var ids []kernel.ID
	for _, user := range m.users {
		if user.ActiveAdmin() {
			ids = append(ids, user.ID)
		}
	}
	return ids, m.fail("lock")
}

func (m *memory) Update(_ context.Context, user domain.User) error {
	for i := range m.users {
		if m.users[i].ID == user.ID {
			m.users[i] = user
		}
	}
	return m.fail("update")
}

func (m *memory) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	users, audit := slices.Clone(m.users), slices.Clone(m.audit)
	err := fn(ctx)
	if err != nil {
		m.users, m.audit = users, audit
	}
	return err
}

func (m *memory) Record(_ context.Context, entry ports.AuditEntry) error {
	m.audit = append(m.audit, entry)
	return m.fail("audit")
}

func (m *memory) Hash(_ context.Context, password string) (string, error) {
	m.hashed++
	return "hash-of-" + password, m.fail("hash")
}

func (m *memory) Verify(_ context.Context, hash, password string) (bool, error) {
	return hash == "hash-of-"+password, nil
}

func (m *memory) Now() time.Time { return time.Date(2026, 1, 1, 0, 0, m.nextID, 0, time.UTC) }

func (m *memory) NewID() kernel.ID {
	m.nextID++
	return kernel.ID{15: byte(m.nextID)}
}

const password = "a long passphrase"

func users(m *memory) *app.Users {
	return app.NewUsers(app.UsersDependencies{Repository: m, Transactor: m, Hasher: m, Audit: m, Clock: m, IDs: m})
}

func as(user domain.User) domain.Principal {
	return domain.Principal{ClientID: "dashboard", Subject: user.ID.String(), Role: domain.RoleAdmin}
}

// setup returns the use cases with a first admin made by the command.
func setup(t *testing.T) (*app.Users, *memory, domain.User) {
	t.Helper()
	m := &memory{}
	service := users(m)
	admin, err := service.Bootstrap(t.Context(), app.NewUser{Email: "root@example.com", Password: password})
	require.NoError(t, err)
	return service, m, admin
}

func kind(err error) kernel.Kind { return kernel.KindOf(err) }

// AC-040-05, AC-040-10, AC-040-11
func TestAC_040_05_Create(t *testing.T) {
	service, m, admin := setup(t)
	assert.Equal(t, domain.RoleAdmin, admin.Role)
	assert.True(t, admin.Active)
	assert.Equal(t, "hash-of-"+password, admin.PasswordHash)

	got, err := service.Create(t.Context(), as(admin), app.NewUser{Email: " v@example.com ", Password: password, Role: domain.RoleViewer})
	require.NoError(t, err)
	assert.Equal(t, "v@example.com", got.Email)
	assert.Equal(t, got.CreatedAt, got.UpdatedAt)
	assert.Equal(t, []ports.AuditEntry{
		{UserID: admin.ID.String(), Action: "created", To: "admin", Actor: "cli"},
		{UserID: got.ID.String(), Action: "created", To: "viewer", Actor: admin.ID.String()},
	}, m.audit)

	_, err = service.Create(t.Context(), as(admin), app.NewUser{Email: "V@example.com", Password: password, Role: domain.RoleViewer})
	assert.Equal(t, kernel.KindConflict, kind(err))
	hashed := m.hashed
	_, err = service.Create(t.Context(), as(admin), app.NewUser{Email: "x", Password: password, Role: domain.RoleViewer})
	assert.Equal(t, kernel.KindInvalidInput, kind(err))
	assert.Equal(t, hashed, m.hashed, "a wrong user is not hashed")
	_, err = service.Bootstrap(t.Context(), app.NewUser{Email: "root@example.com", Password: password})
	assert.Equal(t, kernel.KindConflict, kind(err))
	assert.Len(t, m.audit, 2)
}

// AC-040-09
func TestAC_040_09_OnlyActiveAdmins(t *testing.T) {
	service, m, admin := setup(t)
	viewer, err := service.Create(t.Context(), as(admin), app.NewUser{Email: "v@example.com", Password: password, Role: domain.RoleViewer})
	require.NoError(t, err)
	hashed := m.hashed
	machine := domain.Principal{ClientID: "client", Subject: "client"}
	for name, actor := range map[string]domain.Principal{
		"machine":        machine,
		"viewer claim":   {Subject: admin.ID.String(), Role: domain.RoleViewer},
		"stored viewer":  as(viewer),
		"unknown user":   {Subject: uuid.New().String(), Role: domain.RoleAdmin},
		"subject not id": {Subject: "admin", Role: domain.RoleAdmin},
	} {
		_, createErr := service.Create(t.Context(), actor, app.NewUser{Email: "n@example.com", Password: password, Role: domain.RoleAdmin})
		_, listErr := service.List(t.Context(), actor, 0, "")
		_, changeErr := service.Change(t.Context(), actor, viewer.ID, app.Change{Active: new(false)})
		for _, err := range []error{createErr, listErr, changeErr} {
			assert.Equal(t, kernel.KindForbidden, kind(err), name)
		}
	}
	assert.Equal(t, hashed, m.hashed)
}

// AC-040-06
func TestAC_040_06_List(t *testing.T) {
	service, _, admin := setup(t)
	for _, name := range []string{"b", "c", "d", "e"} {
		_, err := service.Create(t.Context(), as(admin), app.NewUser{Email: name + "@example.com", Password: password, Role: domain.RoleViewer})
		require.NoError(t, err)
	}
	var seen []string
	cursor := ""
	for range 3 {
		page, err := service.List(t.Context(), as(admin), 2, cursor)
		require.NoError(t, err)
		for _, user := range page.Items {
			seen = append(seen, user.Email[:1])
		}
		cursor = page.NextCursor
	}
	assert.Equal(t, []string{"e", "d", "c", "b", "r"}, seen)
	assert.Empty(t, cursor)
	all, err := service.List(t.Context(), as(admin), 0, "")
	require.NoError(t, err)
	assert.Len(t, all.Items, 5)
	for _, bad := range []struct {
		limit  int
		cursor string
	}{{limit: -1}, {limit: 201}, {cursor: "-"}, {cursor: "YWJj"}} {
		_, err := service.List(t.Context(), as(admin), bad.limit, bad.cursor)
		assert.Equal(t, kernel.KindInvalidInput, kind(err), bad)
	}
}

// AC-040-07, AC-040-10
func TestAC_040_07_Change(t *testing.T) {
	service, m, admin := setup(t)
	viewer, err := service.Create(t.Context(), as(admin), app.NewUser{Email: "v@example.com", Password: password, Role: domain.RoleViewer})
	require.NoError(t, err)
	m.audit = nil

	got, err := service.Change(t.Context(), as(admin), viewer.ID, app.Change{Role: new(domain.RoleAdmin), Active: new(false)})
	require.NoError(t, err)
	assert.Equal(t, domain.RoleAdmin, got.Role)
	assert.False(t, got.Active)
	got, err = service.Change(t.Context(), as(admin), viewer.ID, app.Change{Active: new(true)})
	require.NoError(t, err)
	assert.True(t, got.Active)
	actor, id := admin.ID.String(), viewer.ID.String()
	assert.Equal(t, []ports.AuditEntry{
		{UserID: id, Action: "role_changed", From: "viewer", To: "admin", Actor: actor},
		{UserID: id, Action: "deactivated", From: "active", To: "inactive", Actor: actor},
		{UserID: id, Action: "activated", From: "inactive", To: "active", Actor: actor},
	}, m.audit)

	before := got
	got, err = service.Change(t.Context(), as(admin), viewer.ID, app.Change{Role: new(domain.RoleAdmin), Active: new(true)})
	require.NoError(t, err)
	assert.Equal(t, before, got, "nothing changes")
	assert.Len(t, m.audit, 3)

	_, err = service.Change(t.Context(), as(admin), uuid.New(), app.Change{Active: new(true)})
	assert.Equal(t, kernel.KindNotFound, kind(err))
	for _, bad := range []app.Change{{}, {Role: new(domain.Role("root"))}} {
		_, err = service.Change(t.Context(), as(admin), viewer.ID, bad)
		assert.Equal(t, kernel.KindInvalidInput, kind(err))
	}
}

// AC-040-08
func TestAC_040_08_TheLastAdminStays(t *testing.T) {
	service, m, admin := setup(t)
	for _, change := range []app.Change{{Active: new(false)}, {Role: new(domain.RoleViewer)}} {
		_, err := service.Change(t.Context(), as(admin), admin.ID, change)
		assert.Equal(t, kernel.KindConflict, kind(err))
	}
	assert.Equal(t, admin, m.users[0])
	other, err := service.Create(t.Context(), as(admin), app.NewUser{Email: "o@example.com", Password: password, Role: domain.RoleAdmin})
	require.NoError(t, err)
	_, err = service.Change(t.Context(), as(admin), admin.ID, app.Change{Role: new(domain.RoleViewer)})
	require.NoError(t, err)
	// The demoted admin loses access at once, although the token still says admin.
	_, err = service.List(t.Context(), as(admin), 0, "")
	assert.Equal(t, kernel.KindForbidden, kind(err))
	_, err = service.Change(t.Context(), as(other), other.ID, app.Change{Active: new(false)})
	assert.Equal(t, kernel.KindConflict, kind(err))
}

// AC-040-10
func TestAC_040_10_FailuresLeaveNothing(t *testing.T) {
	for _, operation := range []string{"hash", "insert", "audit", "get", "list", "lock", "update"} {
		service, m, admin := setup(t)
		viewer, err := service.Create(t.Context(), as(admin), app.NewUser{Email: "v@example.com", Password: password, Role: domain.RoleViewer})
		require.NoError(t, err)
		m.broken = operation
		before, entries := slices.Clone(m.users), len(m.audit)
		_, createErr := service.Create(t.Context(), as(admin), app.NewUser{Email: "n@example.com", Password: password, Role: domain.RoleViewer})
		_, changeErr := service.Change(t.Context(), as(admin), viewer.ID, app.Change{Role: new(domain.RoleAdmin), Active: new(false)})
		_, listErr := service.List(t.Context(), as(admin), 0, "")
		assert.True(t, createErr != nil || changeErr != nil || listErr != nil, operation)
		if operation == "audit" || operation == "get" {
			assert.Equal(t, before, m.users, operation)
			assert.Len(t, m.audit, entries, operation)
		}
	}
}
