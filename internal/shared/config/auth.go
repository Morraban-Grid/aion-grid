package config

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Auth holds the settings to verify access tokens (ADR-0095).
type Auth struct {
	Issuer   string // exactly as Hydra writes it in the tokens
	JWKSURL  string
	Audience string
}

// LoadAuth reads AION_AUTH_ISSUER, AION_AUTH_JWKS_URL and AION_AUTH_AUDIENCE. The defaults fit the
// local Hydra of `make dev-deps`. The returned error names every invalid variable.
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
		Issuer:   get("AION_AUTH_ISSUER", "http://localhost:4444"),
		Audience: get("AION_AUTH_AUDIENCE", "aion-api"),
	}
	checkURL("AION_AUTH_ISSUER", auth.Issuer)
	auth.JWKSURL = get("AION_AUTH_JWKS_URL", strings.TrimRight(auth.Issuer, "/")+"/.well-known/jwks.json")
	checkURL("AION_AUTH_JWKS_URL", auth.JWKSURL)
	if strings.ContainsAny(auth.Audience, " \t\r\n") {
		errs = append(errs, errors.New("AION_AUTH_AUDIENCE: expected a value without spaces"))
	}
	if err := errors.Join(errs...); err != nil {
		return Auth{}, fmt.Errorf("invalid configuration:\n%w", err)
	}
	return auth, nil
}
