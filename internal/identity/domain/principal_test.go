package domain_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
)

func TestHasScope(t *testing.T) {
	principal := domain.Principal{ClientID: "c", Scopes: []string{domain.ScopeTasksRead}}
	assert.True(t, principal.HasScope(domain.ScopeTasksRead))
	assert.False(t, principal.HasScope(domain.ScopeTasksWrite))
	assert.False(t, principal.HasScope(""))
	assert.False(t, domain.Principal{}.HasScope(domain.ScopeTasksRead))
}

func TestPrincipalInContext(t *testing.T) {
	_, found := domain.PrincipalFrom(context.Background())
	assert.False(t, found)
	ctx := domain.WithPrincipal(context.Background(), domain.Principal{ClientID: "c"})
	principal, found := domain.PrincipalFrom(ctx)
	assert.True(t, found)
	assert.Equal(t, "c", principal.ClientID)
}

func TestReasonIsAnError(t *testing.T) {
	assert.Equal(t, "expired", domain.ReasonExpired.Error())
}
