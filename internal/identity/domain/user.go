package domain

import (
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Role says what a dashboard user may do (FR-038).
type Role string

// The roles.
const (
	RoleAdmin  Role = "admin"
	RoleViewer Role = "viewer"
)

// Valid reports whether the role exists.
func (r Role) Valid() bool { return r == RoleAdmin || r == RoleViewer }

// The limits of ADR-0137.
const (
	maxEmail    = 254
	minPassword = 12
	maxPassword = 128
)

// User is a person who logs in to the dashboard.
type User struct {
	ID           kernel.ID
	Email        string
	PasswordHash string
	Role         Role
	Active       bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ActiveAdmin reports whether the user can administer now.
func (u User) ActiveAdmin() bool { return u.Active && u.Role == RoleAdmin }

// CheckNewUser returns the email without the spaces around it, or an invalid input error that
// names every wrong field and never its value.
func CheckNewUser(email, password string, role Role) (string, error) {
	email = strings.TrimSpace(email)
	var fields []kernel.FieldError
	address, err := mail.ParseAddress(email)
	// Only the bare address: no display name, no angle brackets.
	if err != nil || address.Address != email || utf8.RuneCountInString(email) > maxEmail {
		fields = append(fields, kernel.FieldError{Field: "email", Message: "must be an email address of at most 254 characters"})
	}
	length := utf8.RuneCountInString(password)
	switch {
	case !utf8.ValidString(password) || length < minPassword || length > maxPassword:
		fields = append(fields, kernel.FieldError{Field: "password", Message: "must have 12 to 128 characters"})
	case strings.EqualFold(password, email):
		fields = append(fields, kernel.FieldError{Field: "password", Message: "must not be the email"})
	}
	if !role.Valid() {
		fields = append(fields, kernel.FieldError{Field: "role", Message: "must be admin or viewer"})
	}
	if len(fields) > 0 {
		return "", kernel.InvalidInput("the user is not valid", fields...)
	}
	return email, nil
}
