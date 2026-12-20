package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
)

// The addresses of `make dev-deps`: the tokens say the dashboard, which forwards to Hydra (ADR-0139).
const (
	localIssuer = "http://localhost:5173"
	localHydra  = "http://localhost:4444"
)

// Auth holds the settings to verify access tokens (ADR-0095).
type Auth struct {
	Issuer   string // exactly as Hydra writes it in the tokens
	JWKSURL  string
	Audience string
	// HydraAdminURL is the admin API of Hydra, which is never public, and DashboardURL where
	// the browser finds the dashboard (ADR-0138).
	HydraAdminURL string
	DashboardURL  string
	// TrustedProxies are the networks whose X-Forwarded-For is believed.
	TrustedProxies []string
}

// LoadAuth reads AION_AUTH_ISSUER, AION_AUTH_JWKS_URL, AION_AUTH_AUDIENCE, AION_HYDRA_ADMIN_URL,
// AION_DASHBOARD_URL and AION_TRUSTED_PROXIES. The defaults fit the local Hydra of `make dev-deps`. The returned error names every invalid variable.
func LoadAuth(lookup func(string) (string, bool)) (Auth, error) {
	var errs []error
	get := func(name, fallback string) string {
		if value, ok := lookup(name); ok && value != "" {
			return value
		}
		return fallback
	}
	checkURL := func(name, value string) {
		parsed, err := url.Parse(value)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			errs = append(errs, fmt.Errorf("%s: expected an http or https URL", name))
		}
	}
	auth := Auth{
		Issuer:   get("AION_AUTH_ISSUER", localIssuer),
		Audience: get("AION_AUTH_AUDIENCE", "aion-api"),
	}
	checkURL("AION_AUTH_ISSUER", auth.Issuer)
	// The local issuer is the dashboard, which need not run for the API: the keys come from Hydra itself.
	keys := strings.TrimRight(auth.Issuer, "/")
	if auth.Issuer == localIssuer {
		keys = localHydra
	}
	auth.JWKSURL = get("AION_AUTH_JWKS_URL", keys+"/.well-known/jwks.json")
	checkURL("AION_AUTH_JWKS_URL", auth.JWKSURL)
	if strings.ContainsAny(auth.Audience, " \t\r\n") {
		errs = append(errs, errors.New("AION_AUTH_AUDIENCE: expected a value without spaces"))
	}
	auth.HydraAdminURL = get("AION_HYDRA_ADMIN_URL", "http://127.0.0.1:4445")
	checkURL("AION_HYDRA_ADMIN_URL", auth.HydraAdminURL)
	auth.DashboardURL = get("AION_DASHBOARD_URL", "http://localhost:5173")
	checkURL("AION_DASHBOARD_URL", auth.DashboardURL)
	for part := range strings.SplitSeq(get("AION_TRUSTED_PROXIES", ""), ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		if _, err := netip.ParsePrefix(part); err != nil {
			errs = append(errs, errors.New("AION_TRUSTED_PROXIES: expected a list of networks such as 10.0.0.0/8"))
			break
		}
		auth.TrustedProxies = append(auth.TrustedProxies, part)
	}
	if err := errors.Join(errs...); err != nil {
		return Auth{}, fmt.Errorf("invalid configuration:\n%w", err)
	}
	return auth, nil
}
