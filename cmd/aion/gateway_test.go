package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

// AC-036-01
func TestAC_036_01_TheGatewayNeedsItsToken(t *testing.T) {
	values := settings(nil)
	delete(values, "AION_GATEWAY_TOKEN")
	var stdout, stderr bytes.Buffer

	code := run(context.Background(), []string{"gateway"}, lookup(values), &stdout, &stderr)

	assert.Equal(t, 1, code)
	assert.Contains(t, stderr.String(), "AION_GATEWAY_TOKEN")
	assert.NotContains(t, stdout.String(), "listening")
}

// AC-036-01
func TestAC_036_01_TheOtherRolesDoNotNeedTheToken(t *testing.T) {
	missing := settings(nil)
	delete(missing, "AION_GATEWAY_TOKEN")
	for _, role := range []string{"api", "scheduler", "worker"} {
		ctx, cancel := context.WithCancel(context.Background())
		var stdout, stderr syncBuffer
		code := make(chan int, 1)
		go func() { code <- run(ctx, []string{role}, lookup(missing), &stdout, &stderr) }()
		address(t, &stdout)
		cancel()
		assert.Equal(t, 0, <-code, role+": "+stderr.String())
	}
}
