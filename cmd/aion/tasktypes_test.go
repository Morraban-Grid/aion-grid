package main

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// AC-011-07
func TestAC_011_07_BadEnvironment(t *testing.T) {
	for _, tt := range []struct{ name, value string }{
		{"AION_DEFAULT_TIMEOUT", "2h"},
		{"AION_DEFAULT_TIMEOUT", "1500ms"},
		{"AION_DEFAULT_MAX_RETRIES", "101"},
	} {
		var stdout, stderr bytes.Buffer
		values := settings(map[string]string{tt.name: tt.value})
		// The limit keeps the test from waiting forever if the role starts.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		code := run(ctx, []string{"api"}, lookup(values), &stdout, &stderr)
		cancel()
		assert.Equal(t, 1, code, tt.value)
		assert.Contains(t, stderr.String(), tt.name)
		assert.NotContains(t, stdout.String(), "listening")
	}
}
