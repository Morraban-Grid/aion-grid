package app

import (
	"context"
	"encoding/base64"
	"slices"
	"uuid"

	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/identity/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const (
	defaultPage = 50
	maxPage     = 200
	// cliActor is who creates a user with the command.
	cliActor = "cli"
)

// UsersDependencies are what the use cases of the users need.
type UsersDependencies struct {
	Repository ports.UserRepository
	Transactor ports.Transactor
	Hasher     ports.PasswordHasher
	Audit      ports.AuditRecorder
	Clock      kernel.Clock
	IDs        kernel.IDGenerator
}

// Users administers the dashboard users (FR-039, FR-041).
type Users struct{ deps UsersDependencies }

// NewUsers returns the use cases.
func NewUsers(deps UsersDependencies) *Users { return &Users{deps: deps} }

// NewUser is what a creation asks for.
type NewUser struct {
	Email    string
	Password string
	Role     domain.Role
}

// Change is what a change asks for; a nil field stays as it is.
type Change struct {
	Role   *domain.Role
	Active *bool
}

// UserPage is a page of users. NextCursor is empty on the last one.
type UserPage struct {
	Items      []domain.User
	NextCursor string
}

// Create makes a user for an admin.
func (u *Users) Create(ctx context.Context, actor domain.Principal, in NewUser) (domain.User, error) {
	// Checked before hashing, which is expensive, and again in the transaction.
	if _, err := u.admin(ctx, actor); err != nil {
		return domain.User{}, err
	}
	return u.create(ctx, in, func(ctx context.Context) (string, error) { return u.admin(ctx, actor) })
}

// Bootstrap makes an admin for the command line, which has the database already.
func (u *Users) Bootstrap(ctx context.Context, in NewUser) (domain.User, error) {
	in.Role = domain.RoleAdmin
	return u.create(ctx, in, func(context.Context) (string, error) { return cliActor, nil })
}

func (u *Users) create(ctx context.Context, in NewUser, actor func(context.Context) (string, error)) (domain.User, error) {
	email, err := domain.CheckNewUser(in.Email, in.Password, in.Role)
	if err != nil {
		return domain.User{}, err
	}
	hash, err := u.deps.Hasher.Hash(ctx, in.Password)
	if err != nil {
		return domain.User{}, err
	}
	now := u.deps.Clock.Now()
	user := domain.User{
		ID: u.deps.IDs.NewID(), Email: email, PasswordHash: hash, Role: in.Role, Active: true,
		CreatedAt: now, UpdatedAt: now,
	}
	err = u.deps.Transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		by, err := actor(ctx)
		if err != nil {
			return err
		}
		if err := u.deps.Repository.Insert(ctx, user); err != nil {
			return err
		}
		return u.deps.Audit.Record(ctx, ports.AuditEntry{
			UserID: user.ID.String(), Action: "created", To: string(user.Role), Actor: by,
		})
	})
	if err != nil {
		return domain.User{}, err
	}
	return user, nil
}

// Change sets the role or the active flag of a user. The last active admin cannot lose either.
func (u *Users) Change(ctx context.Context, actor domain.Principal, id kernel.ID, change Change) (domain.User, error) {
	if change.Role == nil && change.Active == nil {
		return domain.User{}, kernel.InvalidInput("the user is not valid",
			kernel.FieldError{Field: "body", Message: "must change at least one field"})
	}
	if change.Role != nil && !change.Role.Valid() {
		return domain.User{}, kernel.InvalidInput("the user is not valid",
			kernel.FieldError{Field: "role", Message: "must be admin or viewer"})
	}
	var user domain.User
	err := u.deps.Transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		// Every change locks the admins first, so changes run one after another and two of them
		// cannot remove the last two admins at once.
		admins, err := u.deps.Repository.LockActiveAdmins(ctx)
		if err != nil {
			return err
		}
		by, err := u.admin(ctx, actor)
		if err != nil {
			return err
		}
		if user, err = u.deps.Repository.ByID(ctx, id); err != nil {
			return err
		}
		old := user
		if change.Role != nil {
			user.Role = *change.Role
		}
		if change.Active != nil {
			user.Active = *change.Active
		}
		if user == old {
			return nil
		}
		if old.ActiveAdmin() && !user.ActiveAdmin() &&
			!slices.ContainsFunc(admins, func(admin kernel.ID) bool { return admin != id }) {
			return kernel.NewError(kernel.KindConflict, "The last active admin cannot be deactivated or demoted.")
		}
		user.UpdatedAt = u.deps.Clock.Now()
		if err := u.deps.Repository.Update(ctx, user); err != nil {
			return err
		}
		return u.record(ctx, old, user, by)
	})
	if err != nil {
		return domain.User{}, err
	}
	return user, nil
}

func (u *Users) record(ctx context.Context, old, changed domain.User, actor string) error {
	entry := ports.AuditEntry{UserID: changed.ID.String(), Actor: actor}
	if old.Role != changed.Role {
		role := entry
		role.Action, role.From, role.To = "role_changed", string(old.Role), string(changed.Role)
		if err := u.deps.Audit.Record(ctx, role); err != nil {
			return err
		}
	}
	if old.Active != changed.Active {
		entry.Action, entry.From, entry.To = "deactivated", "active", "inactive"
		if changed.Active {
			entry.Action, entry.From, entry.To = "activated", "inactive", "active"
		}
		return u.deps.Audit.Record(ctx, entry)
	}
	return nil
}

// List returns the users newest first. A limit of 0 is the default.
func (u *Users) List(ctx context.Context, actor domain.Principal, limit int, cursor string) (UserPage, error) {
	if _, err := u.admin(ctx, actor); err != nil {
		return UserPage{}, err
	}
	if limit == 0 {
		limit = defaultPage
	}
	if limit < 1 || limit > maxPage {
		return UserPage{}, kernel.InvalidInput("Invalid page.",
			kernel.FieldError{Field: "limit", Message: "must be from 1 to 200"})
	}
	var after *kernel.ID
	if cursor != "" {
		data, err := base64.RawURLEncoding.DecodeString(cursor)
		var id kernel.ID
		if err != nil || len(data) != len(id) {
			return UserPage{}, kernel.InvalidInput("Invalid page.",
				kernel.FieldError{Field: "cursor", Message: "not a cursor of this list"})
		}
		copy(id[:], data)
		after = &id
	}
	found, err := u.deps.Repository.List(ctx, after, limit+1)
	if err != nil {
		return UserPage{}, err
	}
	page := UserPage{Items: found}
	if len(found) > limit {
		page.Items = found[:limit]
		last := page.Items[limit-1].ID
		page.NextCursor = base64.RawURLEncoding.EncodeToString(last[:])
	}
	return page, nil
}

// admin returns the id of the actor when the token says admin and the database still agrees.
func (u *Users) admin(ctx context.Context, actor domain.Principal) (string, error) {
	refused := func() error {
		return kernel.WrapError(kernel.KindForbidden, "Only an active admin may do this.", domain.ReasonRole)
	}
	if err := AuthorizeRole(actor, domain.RoleAdmin); err != nil {
		return "", err
	}
	id, err := uuid.Parse(actor.Subject)
	if err != nil {
		return "", refused()
	}
	user, err := u.deps.Repository.ByID(ctx, id)
	switch {
	case kernel.KindOf(err) == kernel.KindNotFound:
		return "", refused()
	case err != nil:
		return "", err
	case !user.ActiveAdmin():
		return "", refused()
	}
	return user.ID.String(), nil
}
