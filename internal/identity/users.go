package identity

import (
	"context"

	argon2adapter "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/argon2"
	httpadapter "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/http"
	"github.com/Morraban-Grid/aion-grid/internal/identity/app"
	"github.com/Morraban-Grid/aion-grid/internal/identity/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Types of the users of the dashboard.
type (
	// UserRepository stores the users and UserTransactor runs their changes.
	UserRepository = ports.UserRepository
	UserTransactor = ports.Transactor
	// AuditRecorder writes the changes of the users and AuditEntry is one of them.
	AuditRecorder = ports.AuditRecorder
	AuditEntry    = ports.AuditEntry
	// UsersHandler serves /users.
	UsersHandler = httpadapter.Users
)

// UsersDependencies are what the administration of users needs.
type UsersDependencies struct {
	Repository UserRepository
	Transactor UserTransactor
	Audit      AuditRecorder
	Clock      kernel.Clock
	IDs        kernel.IDGenerator
}

// Users administers the dashboard users (ADR-0137).
type Users struct {
	service *app.Users
	handler *httpadapter.Users
}

// NewUsers wires the administration of users.
func NewUsers(deps UsersDependencies) *Users {
	service := app.NewUsers(app.UsersDependencies{
		Repository: deps.Repository, Transactor: deps.Transactor, Hasher: argon2adapter.New(),
		Audit: deps.Audit, Clock: deps.Clock, IDs: deps.IDs,
	})
	return &Users{service: service, handler: httpadapter.NewUsers(service)}
}

// HTTP returns the handler of the routes and Middleware the one that reads their bodies.
func (u *Users) HTTP() *UsersHandler { return u.handler }

// Middleware reads the bodies of the user routes.
func (u *Users) Middleware() Middleware { return u.handler.ReadBody }

// CreateAdmin makes an active admin for the command line and returns its id.
func (u *Users) CreateAdmin(ctx context.Context, email, password string) (kernel.ID, error) {
	user, err := u.service.Bootstrap(ctx, app.NewUser{Email: email, Password: password})
	return user.ID, err
}

// UserScopes tells the role that each user route needs.
func UserScopes() []Requirement { return httpadapter.UserScopes() }
