//go:build integration

package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

const schemathesisImage = "schemathesis/schemathesis:4.35.0" +
	"@sha256:ea0be63919ce3aec1fb4b1a3d26e20981af9696271b71cf23f37e3a7acd7339e"

// schemathesis checks the API listening at address against the contract and returns the exit code
// and the report.
func schemathesis(t *testing.T, address string) (int, string) {
	t.Helper()
	token := fullToken(t)
	_, portText, err := net.SplitHostPort(address)
	require.NoError(t, err)
	port, err := strconv.Atoi(portText)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:           schemathesisImage,
			HostAccessPorts: []int{port},
			Files: []testcontainers.ContainerFile{{
				HostFilePath:      "../../api/openapi.yaml",
				ContainerFilePath: "/tmp/openapi.yaml",
				FileMode:          0o644,
			}, {
				HostFilePath:      "../../api/schemathesis.toml",
				ContainerFilePath: "/tmp/schemathesis.toml",
				FileMode:          0o644,
			}},
			Cmd: []string{
				"--config-file", "/tmp/schemathesis.toml",
				"run", "/tmp/openapi.yaml",
				"--url", "http://" + testcontainers.HostInternal + ":" + portText + "/api/v1",
				"--checks", "all",
				// The stream of events never ends, so it cannot be tested like the others (AC-034-15).
				"--exclude-path", "/events",
				"--header", "Authorization: Bearer " + token,
			},
			WaitingFor: wait.ForExit(),
		},
		Started: true,
	})
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)

	logs, err := container.Logs(ctx)
	require.NoError(t, err)
	defer func() { _ = logs.Close() }()
	report, err := io.ReadAll(logs)
	require.NoError(t, err)
	state, err := container.State(ctx)
	require.NoError(t, err)
	return state.ExitCode, string(report)
}

// AC-011-09
func TestAC_011_09_Contract(t *testing.T) {
	t.Run("the api role follows the contract", func(t *testing.T) {
		// The queues are read from Redis (spec 033), so the API has one, and a rate limit that the fuzzing does not reach.
		url := emptyDatabase(t)
		runMigrate(t, url, "up")
		pool, err := pgxpool.New(context.Background(), url)
		require.NoError(t, err)
		t.Cleanup(pool.Close)
		// A Hydra that knows no challenge, so that the /auth routes answer as with a made-up one (041).
		hydra := httptest.NewServer(http.NotFoundHandler())
		t.Cleanup(hydra.Close)
		base, _ := startAPI(t, settings(map[string]string{
			"AION_HYDRA_ADMIN_URL": hydra.URL,
			"AION_DATABASE_URL":    url, "AION_REDIS_URL": emptyRedis(t), "AION_RATE_LIMIT_CLIENT": "100000:100000",
		}))
		status, body := submit(t, base, chaosTask, "")
		require.Equal(t, 202, status, body)
		_, err = pool.Exec(context.Background(), `insert into executions (id, task_id, attempt_number, worker_id,
			started_at) values (gen_random_uuid(), $1, 1, gen_random_uuid(), now())`, decode(t, body).ID)
		require.NoError(t, err)

		exit, report := schemathesis(t, strings.TrimPrefix(base, "http://"))
		t.Log(report)
		assert.Equal(t, 0, exit)
		assert.Regexp(t, `Tested: [1-9]`, report, "no operation was tested")
	})

	t.Run("an api that answers differently is rejected", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"items":[{"name":1}]}`))
		}))
		defer server.Close()

		exit, report := schemathesis(t, server.Listener.Addr().String())
		t.Log(report)
		assert.Equal(t, 1, exit)
	})
}
