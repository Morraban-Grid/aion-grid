package app

import (
	"context"
	"strings"

	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/identity/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Authenticator tells who makes a request.
type Authenticator struct{ verifier ports.TokenVerifier }

// NewAuthenticator returns an authenticator that trusts the verifier.
func NewAuthenticator(verifier ports.TokenVerifier) *Authenticator {
	return &Authenticator{verifier: verifier}
}

// Authenticate reads an Authorization header of the form `Bearer <token>`.
func (a *Authenticator) Authenticate(ctx context.Context, header string) (domain.Principal, error) {
	fields := strings.Fields(header)
	switch {
	case len(fields) < 2 || !strings.EqualFold(fields[0], "Bearer"):
		return domain.Principal{}, refused(domain.ReasonMissing)
	case len(fields) > 2 || header != strings.TrimLeft(header, " "):
		return domain.Principal{}, refused(domain.ReasonMalformed)
	}
	return a.verifier.Verify(ctx, fields[1])
}

func refused(reason domain.Reason) error {
	return kernel.WrapError(kernel.KindUnauthenticated, "The access token is missing or not valid.", reason)
}

// AuthorizeRole checks that the principal is a user with the role.
func AuthorizeRole(principal domain.Principal, role domain.Role) error {
	if principal.Role == role && principal.Subject != "" {
		return nil
	}
	return kernel.WrapError(kernel.KindForbidden, "The token needs the role "+string(role)+".", domain.ReasonRole)
}

// AuthorizeUser checks that the principal is a user, of any role.
func AuthorizeUser(principal domain.Principal) error {
	if principal.Role.Valid() && principal.Subject != "" {
		return nil
	}
	return kernel.WrapError(kernel.KindForbidden, "The token has to be the one of a user.", domain.ReasonRole)
}

// Authorize checks that the principal has the scope.
func Authorize(principal domain.Principal, scope string) error {
	if principal.HasScope(scope) {
		return nil
	}
	return kernel.WrapError(kernel.KindForbidden, "The token needs the scope "+scope+".", domain.ReasonScope)
}
