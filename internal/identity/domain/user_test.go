package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

func fields(t *testing.T, err error) []string {
	t.Helper()
	var wrong *kernel.Error
	require.True(t, errors.As(err, &wrong), "%v", err)
	require.Equal(t, kernel.KindInvalidInput, wrong.Kind)
	var names []string
	for _, field := range wrong.Fields {
		names = append(names, field.Field)
	}
	return names
}

// AC-040-01
func TestAC_040_01_Rules(t *testing.T) {
	const password = "a long passphrase"
	long := strings.Repeat("a", 242) + "@example.com" // 254 characters
	for name, email := range map[string]string{"plain": "a@b.co", "spaces": "  a@b.co \n", "longest": long} {
		got, err := domain.CheckNewUser(email, password, domain.RoleViewer)
		assert.NoError(t, err, name)
		assert.Equal(t, strings.TrimSpace(email), got, name)
	}
	for _, email := range []string{"", "a", "a@", "@b.co", "a b@c.co", "Name <a@b.co>", "a@b.co,c@d.co", "a" + long} {
		_, err := domain.CheckNewUser(email, password, domain.RoleAdmin)
		assert.Equal(t, []string{"email"}, fields(t, err), email)
	}
	for _, ok := range []string{strings.Repeat("x", 12), strings.Repeat("ñ", 12), strings.Repeat("x", 128), "  spaces kept  "} {
		_, err := domain.CheckNewUser("a@b.co", ok, domain.RoleAdmin)
		assert.NoError(t, err, ok)
	}
	for _, bad := range []string{"", strings.Repeat("x", 11), strings.Repeat("ñ", 11), strings.Repeat("x", 129), "Someone@Example.com", "\xff" + strings.Repeat("x", 12)} {
		_, err := domain.CheckNewUser("someone@example.com", bad, domain.RoleAdmin)
		require.Equal(t, []string{"password"}, fields(t, err), bad)
		if bad != "" {
			assert.NotContains(t, err.Error(), bad)
		}
	}
	_, err := domain.CheckNewUser("no", "short", "root")
	assert.Equal(t, []string{"email", "password", "role"}, fields(t, err))
}
