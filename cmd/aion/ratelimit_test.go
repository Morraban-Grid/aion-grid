package main

import (
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

// AC-015-06: Redis cannot be reached (the default of these tests), and the API still answers.
func TestAC_015_06_RedisDown(t *testing.T) {
	base, logs := startAPI(t, settings(nil))
	started := time.Now()
	status, body, headers := getAs(t, base, "/api/v1/task-types", "Bearer "+fullToken(t))

	assert.Equal(t, http.StatusOK, status, body)
	assert.Less(t, time.Since(started), 3*time.Second)
	for _, name := range []string{"RateLimit-Limit", "RateLimit-Remaining", "RateLimit-Reset", "Retry-After"} {
		assert.Empty(t, headers.Get(name), name)
	}
	entry := logs.entry("rate limiter unavailable")
	require.NotNil(t, entry, "%s", logs)
	assert.Equal(t, "WARN", entry["level"])
	assert.NotContains(t, logs.String(), "s3cr3t")
}

// AC-015-10: the contract declares the 429 answer and its headers on every operation.
func TestAC_015_10_ContractDeclares429(t *testing.T) {
	raw, err := os.ReadFile("../../api/openapi.yaml")
	require.NoError(t, err)
	type response struct {
		Ref     string              `yaml:"$ref"`
		Headers map[string]struct{} `yaml:"headers"`
	}
	var document struct {
		Paths map[string]map[string]struct {
			Security  []map[string][]string `yaml:"security"`
			Responses map[string]response   `yaml:"responses"`
		} `yaml:"paths"`
		Components struct {
			Responses map[string]response `yaml:"responses"`
		} `yaml:"components"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &document))

	tooMany := document.Components.Responses["TooManyRequests"]
	for _, name := range []string{"Retry-After", "RateLimit-Limit", "RateLimit-Remaining", "RateLimit-Reset"} {
		assert.Contains(t, tooMany.Headers, name)
	}
	for path, operations := range document.Paths {
		for method, operation := range operations {
			if len(operation.Security) == 0 {
				continue // without a token there is no client to count; the login has its own limit (041)
			}
			assert.Equal(t, "#/components/responses/TooManyRequests", operation.Responses["429"].Ref, "%s %s", method, path)
			for status, answer := range operation.Responses {
				if status[0] != '2' {
					continue
				}
				for _, name := range []string{"RateLimit-Limit", "RateLimit-Remaining", "RateLimit-Reset"} {
					assert.Contains(t, answer.Headers, name, "%s %s %s", method, path, status)
				}
			}
		}
	}
}
