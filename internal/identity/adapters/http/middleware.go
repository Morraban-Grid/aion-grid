// Package httpadapter authenticates the requests of the REST API.
package httpadapter

import (
	"errors"
	"log/slog"

	"github.com/gin-gonic/gin"

	"github.com/Morraban-Grid/aion-grid/internal/identity/app"
	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Middleware runs before the generated server.
type Middleware = gin.HandlerFunc

// Require checks the token of every request to a route of the table and the scope the route
// needs. A route that is not in the table is refused, so that a new one is never open by mistake.
// It answers before the parameters and the body of the request are read.
func Require(auth *app.Authenticator, requirements []domain.Requirement, log *slog.Logger) Middleware {
	table := make(map[string]domain.Requirement, len(requirements))
	for _, requirement := range requirements {
		table[requirement.Method+" "+requirement.Path] = requirement
	}
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		if table[c.Request.Method+" "+c.FullPath()].Public {
			return
		}
		required, declared := table[c.Request.Method+" "+c.FullPath()]
		if !declared {
			log.WarnContext(ctx, "route without a declared scope", "method", c.Request.Method, "path", c.FullPath())
			api.WriteError(c, kernel.NewError(kernel.KindForbidden, "The route is not available."))
			return
		}
		principal, err := auth.Authenticate(ctx, c.GetHeader("Authorization"))
		switch {
		case err != nil:
		case required.AnyUser:
			err = app.AuthorizeUser(principal)
		case required.Role != "":
			err = app.AuthorizeRole(principal, required.Role)
		default:
			err = app.Authorize(principal, required.Scope)
		}
		if err != nil {
			refuse(c, log, err, required.Scope)
			return
		}
		log.DebugContext(ctx, "authenticated", "client_id", principal.ClientID)
		c.Request = c.Request.WithContext(domain.WithPrincipal(ctx, principal))
	}
}

// refuse answers the error of an authentication and logs why, never with the token.
func refuse(c *gin.Context, log *slog.Logger, err error, scope string) {
	var reason domain.Reason
	errors.As(err, &reason)
	log.InfoContext(c.Request.Context(), "request refused", "kind", string(kernel.KindOf(err)), "reason", string(reason))
	switch kernel.KindOf(err) {
	case kernel.KindUnauthenticated:
		challenge := "Bearer"
		if reason != domain.ReasonMissing {
			challenge = `Bearer error="invalid_token"`
		}
		c.Header("WWW-Authenticate", challenge)
	case kernel.KindForbidden:
		// A role is not a scope: asking for another scope would not help.
		if scope != "" {
			c.Header("WWW-Authenticate", `Bearer error="insufficient_scope", scope="`+scope+`"`)
		}
	case kernel.KindUnavailable:
	default:
		err = kernel.WrapError(kernel.KindInternal, "authentication failed", err)
	}
	api.WriteError(c, err)
}
