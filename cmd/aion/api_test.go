package main

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// AC-009-02, AC-009-06: the running api role answers through the contract router.
func TestAPIRoleUsesTheContractRouter(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var stdout, stderr syncBuffer
	code := make(chan int, 1)
	go func() { code <- run(ctx, []string{"api"}, lookup(settings(nil)), &stdout, &stderr) }()
	defer func() {
		cancel()
		assert.Equal(t, 0, <-code, stderr.String())
	}()
	base := "http://" + address(t, &stdout)

	for path, want := range map[string]struct {
		status int
		body   string
	}{
		"/api/v1/missing": {404, "urn:aion:problem:not_found"},
		"/healthz":        {200, `{"status":"ok"}`},
		"/readyz":         {503, `"unreachable"`},
	} {
		response, err := http.Get(base + path)
		require.NoError(t, err)
		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
		assert.Equal(t, want.status, response.StatusCode, path)
		assert.Contains(t, string(body), want.body, path)
		assert.NotEmpty(t, response.Header.Get("X-Request-ID"), path)
	}
}
