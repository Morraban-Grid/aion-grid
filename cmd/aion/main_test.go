package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var roles = []string{"api", "scheduler", "worker", "gateway"}

// syncBuffer collects the output of a running role.
type syncBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

// entry returns the first log line with the given message.
func (b *syncBuffer) entry(message string) map[string]any {
	for line := range strings.Lines(b.String()) {
		var entry map[string]any
		if json.Unmarshal([]byte(line), &entry) == nil && entry["msg"] == message {
			return entry
		}
	}
	return nil
}

// address waits until the role is listening and returns where.
func address(t *testing.T, output *syncBuffer) string {
	t.Helper()
	require.Eventually(t, func() bool { return output.entry("listening") != nil },
		20*time.Second, 10*time.Millisecond, "%s", output)
	return output.entry("listening")["addr"].(string)
}

// settings point to dependencies that are not there, which must not stop a start.
func settings(overrides map[string]string) map[string]string {
	values := map[string]string{
		"AION_HTTP_ADDR":     "127.0.0.1:0",
		"AION_DATABASE_URL":  "postgres://aion:s3cr3t-db@127.0.0.1:1/aion?sslmode=disable",
		"AION_REDIS_URL":     "redis://:s3cr3t-redis@127.0.0.1:1/0",
		"AION_AUTH_ISSUER":   testIssuerName,
		"AION_AUTH_JWKS_URL": sharedIssuer().server.URL,
		"AION_AUTH_AUDIENCE": testAudience,
		"AION_S3_ENDPOINT":   "http://127.0.0.1:1",
		"AION_S3_ACCESS_KEY": "test-access",
		"AION_S3_SECRET_KEY": "test-secret",
		// The gateway needs its token and a free port for its gRPC server (spec 036).
		"AION_GATEWAY_TOKEN":     "test-gateway-token",
		"AION_GATEWAY_GRPC_ADDR": "127.0.0.1:0",
	}
	for name, value := range overrides {
		values[name] = value
	}
	return values
}

func lookup(values map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, ok := values[name]
		return value, ok
	}
}

// AC-007-01
func TestAC_007_01_Usage(t *testing.T) {
	for _, args := range [][]string{nil, {"unknown"}, {"api", "extra"}} {
		var stdout, stderr bytes.Buffer
		code := run(context.Background(), args, lookup(nil), &stdout, &stderr)
		assert.NotZero(t, code, "%v", args)
		for _, role := range roles {
			assert.Contains(t, stderr.String(), role)
		}
	}
}

// AC-007-02
func TestAC_007_02_RoleStarts(t *testing.T) {
	for _, role := range roles {
		t.Run(role, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var stdout, stderr syncBuffer
			code := make(chan int, 1)
			go func() { code <- run(ctx, []string{role}, lookup(settings(nil)), &stdout, &stderr) }()

			response, err := http.Get("http://" + address(t, &stdout) + "/healthz")
			require.NoError(t, err)
			require.NoError(t, response.Body.Close())
			assert.Equal(t, http.StatusOK, response.StatusCode)

			started := stdout.entry("listening")
			assert.Equal(t, "aion", started["service"])
			assert.Equal(t, role, started["role"])

			cancel()
			assert.Equal(t, 0, <-code, stderr.String())
			assert.NotNil(t, stdout.entry("stopped"))
			assert.NotContains(t, stdout.String()+stderr.String(), "s3cr3t")
		})
	}
}

// AC-007-06
func TestAC_007_06_SignalsStopTheProcess(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "aion")
	build, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput()
	require.NoError(t, err, string(build))

	for _, signal := range []os.Signal{syscall.SIGTERM, syscall.SIGINT} {
		var output syncBuffer
		command := exec.Command(binary, "api")
		for name, value := range settings(nil) {
			command.Env = append(command.Env, name+"="+value)
		}
		command.Stdout, command.Stderr = &output, &output
		require.NoError(t, command.Start())
		t.Cleanup(func() { _ = command.Process.Kill() })
		address(t, &output)

		require.NoError(t, command.Process.Signal(signal))
		done := make(chan error, 1)
		go func() { done <- command.Wait() }()
		select {
		case err := <-done:
			assert.NoError(t, err, "%v: %s", signal, &output)
		case <-time.After(30 * time.Second):
			t.Fatalf("%v did not stop the process", signal)
		}
		assert.NotNil(t, output.entry("stopped"))
	}
}

// AC-007-07
func TestAC_007_07_StartFailures(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = busy.Close() }()

	cases := map[string]struct {
		overrides map[string]string
		names     string
	}{
		"no database":   {map[string]string{"AION_DATABASE_URL": ""}, "AION_DATABASE_URL"},
		"no redis":      {map[string]string{"AION_REDIS_URL": ""}, "AION_REDIS_URL"},
		"bad database":  {map[string]string{"AION_DATABASE_URL": "postgres://u:s3cr3t@[bad"}, "AION_DATABASE_URL"},
		"bad redis":     {map[string]string{"AION_REDIS_URL": "http://:s3cr3t@host"}, "AION_REDIS_URL"},
		"bad setting":   {map[string]string{"AION_SHUTDOWN_GRACE": "soon"}, "AION_SHUTDOWN_GRACE"},
		"address taken": {map[string]string{"AION_HTTP_ADDR": busy.Addr().String()}, busy.Addr().String()},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			code := run(ctx, []string{"api"}, lookup(settings(test.overrides)), &stdout, &stderr)
			assert.NotZero(t, code)
			assert.Contains(t, stderr.String(), test.names)
			assert.NotContains(t, stdout.String()+stderr.String(), "s3cr3t")
		})
	}
}
