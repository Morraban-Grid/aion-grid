package config

import (
	"errors"
	"fmt"
)

// Server holds the settings a running role needs (ADR-0079). The URLs contain secrets and must
// never be logged.
type Server struct {
	HTTPAddr    string
	DatabaseURL string
	RedisURL    string
}

// LoadServer reads the settings of a role. defaultAddr is used when AION_HTTP_ADDR is unset.
func LoadServer(defaultAddr string, lookup func(string) (string, bool)) (Server, error) {
	var errs []error
	required := func(name string) string {
		value, ok := lookup(name)
		if !ok || value == "" {
			errs = append(errs, fmt.Errorf("%s: expected a value", name))
		}
		return value
	}
	server := Server{
		HTTPAddr:    defaultAddr,
		DatabaseURL: required("AION_DATABASE_URL"),
		RedisURL:    required("AION_REDIS_URL"),
	}
	if addr, ok := lookup("AION_HTTP_ADDR"); ok && addr != "" {
		server.HTTPAddr = addr
	}
	if err := errors.Join(errs...); err != nil {
		return Server{}, fmt.Errorf("invalid configuration:\n%w", err)
	}
	return server, nil
}
