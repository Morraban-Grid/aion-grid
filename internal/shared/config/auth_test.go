package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/config"
)

func values(m map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) { value, ok := m[name]; return value, ok }
}

// AC-014-07
func TestLoadAuthDefaults(t *testing.T) {
	auth, err := config.LoadAuth(values(nil))
	require.NoError(t, err)
	assert.Equal(t, config.Auth{
		Issuer: "http://localhost:5173", JWKSURL: "http://localhost:4444/.well-known/jwks.json", Audience: "aion-api",
		HydraAdminURL: "http://127.0.0.1:4445", DashboardURL: "http://localhost:5173",
	}, auth)

	auth, err = config.LoadAuth(values(map[string]string{
		"AION_AUTH_ISSUER": "https://auth.example/", "AION_AUTH_AUDIENCE": "other",
	}))
	require.NoError(t, err)
	assert.Equal(t, "https://auth.example/.well-known/jwks.json", auth.JWKSURL, "no double slash")
	assert.Equal(t, "https://auth.example/", auth.Issuer, "the issuer is kept as written")

	auth, err = config.LoadAuth(values(map[string]string{"AION_AUTH_JWKS_URL": "http://hydra:4444/keys"}))
	require.NoError(t, err)
	assert.Equal(t, "http://hydra:4444/keys", auth.JWKSURL)
}

// AC-041-09
func TestAC_041_09_SettingsOfTheSessions(t *testing.T) {
	auth, err := config.LoadAuth(values(map[string]string{
		"AION_HYDRA_ADMIN_URL": "http://hydra:4445", "AION_DASHBOARD_URL": "https://aion.example",
		"AION_TRUSTED_PROXIES": "10.0.0.0/8, fd00::/8",
	}))
	require.NoError(t, err)
	assert.Equal(t, "http://hydra:4445", auth.HydraAdminURL)
	assert.Equal(t, "https://aion.example", auth.DashboardURL)
	assert.Equal(t, []string{"10.0.0.0/8", "fd00::/8"}, auth.TrustedProxies)

	_, err = config.LoadAuth(values(map[string]string{
		"AION_HYDRA_ADMIN_URL": "hydra", "AION_DASHBOARD_URL": "x", "AION_TRUSTED_PROXIES": "10.0.0.1",
	}))
	require.Error(t, err)
	for _, name := range []string{"AION_HYDRA_ADMIN_URL", "AION_DASHBOARD_URL", "AION_TRUSTED_PROXIES"} {
		assert.Contains(t, err.Error(), name)
	}
}

func TestLoadAuthRejects(t *testing.T) {
	_, err := config.LoadAuth(values(map[string]string{
		"AION_AUTH_ISSUER": "ftp://x", "AION_AUTH_JWKS_URL": "not a url", "AION_AUTH_AUDIENCE": "a b",
	}))
	require.Error(t, err)
	for _, name := range []string{"AION_AUTH_ISSUER", "AION_AUTH_JWKS_URL", "AION_AUTH_AUDIENCE"} {
		assert.Contains(t, err.Error(), name)
	}
	_, err = config.LoadAuth(values(map[string]string{"AION_AUTH_JWKS_URL": "http://"}))
	assert.Error(t, err)
}
