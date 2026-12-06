package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// startAPI runs the api role until the test ends and returns its base URL.
func startAPI(t *testing.T, values map[string]string) (string, *syncBuffer) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	stdout, stderr := &syncBuffer{}, &syncBuffer{}
	code := make(chan int, 1)
	go func() { code <- run(ctx, []string{"api"}, lookup(values), stdout, stderr) }()
	t.Cleanup(func() {
		cancel()
		assert.Equal(t, 0, <-code, stderr.String())
	})
	return "http://" + address(t, stdout), stdout
}

// submit posts a task and returns the status code and the body.
func submit(t *testing.T, base, body, key string) (int, string) {
	t.Helper()
	return submitAs(t, base, "Bearer "+fullToken(t), body, key)
}

// submitAs posts a task with the given Authorization header, which may be empty.
func submitAs(t *testing.T, base, authorization, body, key string) (int, string) {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, base+"/api/v1/tasks", strings.NewReader(body))
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/json")
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	client := http.Client{Timeout: 30 * time.Second}
	response, err := client.Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	answer, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, string(answer)
}

const chaosTask = `{"type":"chaos.run","payload":{"sleep_ms":1}}`

// AC-012-11
func TestAC_012_11_DatabaseDown(t *testing.T) {
	base, _ := startAPI(t, settings(nil))
	for _, key := range []string{"", "key"} {
		status, body := submit(t, base, chaosTask, key)
		assert.Equal(t, 500, status, body)
		assert.Contains(t, body, "urn:aion:problem:internal")
		for _, secret := range []string{"s3cr3t", "127.0.0.1", "connect"} {
			assert.NotContains(t, body, secret)
		}
	}
}
