package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/identity/app"
	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

type verifier struct {
	token     string
	principal domain.Principal
	err       error
}

func (v *verifier) Verify(_ context.Context, token string) (domain.Principal, error) {
	v.token = token
	return v.principal, v.err
}

// AC-014-03
func TestAuthenticate(t *testing.T) {
	want := domain.Principal{ClientID: "c", Scopes: []string{"tasks:read"}}
	for header, token := range map[string]string{"Bearer abc.def": "abc.def", "bearer abc": "abc", "BEARER  abc": "abc"} {
		v := &verifier{principal: want}
		got, err := app.NewAuthenticator(v).Authenticate(context.Background(), header)
		require.NoError(t, err, header)
		assert.Equal(t, want, got)
		assert.Equal(t, token, v.token)
	}

	for _, header := range []string{"", "Bearer", "Bearer ", "Basic abc", "abc", "Bearer a b", "Token abc", " Bearer abc"} {
		v := &verifier{}
		_, err := app.NewAuthenticator(v).Authenticate(context.Background(), header)
		assert.Equal(t, kernel.KindUnauthenticated, kernel.KindOf(err), "%q", header)
		assert.Empty(t, v.token, "the verifier is not asked for %q", header)
	}
}

func TestAuthenticatePassesTheVerifierError(t *testing.T) {
	boom := kernel.NewError(kernel.KindUnavailable, "keys")
	_, err := app.NewAuthenticator(&verifier{err: boom}).Authenticate(context.Background(), "Bearer abc")
	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err))

	_, err = app.NewAuthenticator(&verifier{err: errors.New("odd")}).Authenticate(context.Background(), "Bearer abc")
	assert.Equal(t, kernel.KindInternal, kernel.KindOf(err))
}

// AC-014-05
func TestAuthorize(t *testing.T) {
	principal := domain.Principal{ClientID: "c", Scopes: []string{"tasks:read"}}
	assert.NoError(t, app.Authorize(principal, domain.ScopeTasksRead))

	err := app.Authorize(principal, domain.ScopeTasksWrite)
	assert.Equal(t, kernel.KindForbidden, kernel.KindOf(err))
	assert.Contains(t, err.Error(), "tasks:write")
	assert.Equal(t, kernel.KindForbidden, kernel.KindOf(app.Authorize(domain.Principal{}, domain.ScopeTasksRead)))
}
