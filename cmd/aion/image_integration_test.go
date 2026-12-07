//go:build integration

package main

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/network"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	testImage = "aion-grid/aion:test"
	devImage  = "aion-grid/aion:dev"
	repoRoot  = "../.."
)

var (
	buildOnce  sync.Once
	buildError error
	buildLog   []byte
)

// builtImage builds the image once for the whole run.
func builtImage(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		command := exec.Command("docker", "build", "-f", "deploy/docker/aion.Dockerfile", "-t", testImage, ".")
		command.Dir = repoRoot
		buildLog, buildError = command.CombinedOutput()
	})
	require.NoError(t, buildError, string(buildLog))
	return testImage
}

func docker(t *testing.T, args ...string) []byte {
	t.Helper()
	output, err := exec.Command("docker", args...).CombinedOutput()
	require.NoError(t, err, string(output))
	return output
}

// start runs the image and returns the container, which has not necessarily stayed up.
func start(t *testing.T, request testcontainers.ContainerRequest) testcontainers.Container {
	t.Helper()
	request.Image = builtImage(t)
	container, err := testcontainers.GenericContainer(context.Background(), testcontainers.GenericContainerRequest{
		ContainerRequest: request, Started: true,
	})
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	return container
}

func output(t *testing.T, container testcontainers.Container) string {
	t.Helper()
	reader, err := container.Logs(context.Background())
	require.NoError(t, err)
	defer func() { _ = reader.Close() }()
	text, err := io.ReadAll(reader)
	require.NoError(t, err)
	return string(text)
}

func exitCode(t *testing.T, container testcontainers.Container) int {
	t.Helper()
	state, err := container.State(context.Background())
	require.NoError(t, err)
	return state.ExitCode
}

// AC-016-01
func TestAC_016_01_Image(t *testing.T) {
	var inspected []struct {
		Config struct {
			User        string
			Entrypoint  []string
			Cmd         []string
			Env         []string
			Healthcheck *struct{}
		}
	}
	require.NoError(t, json.Unmarshal(docker(t, "image", "inspect", builtImage(t)), &inspected))
	require.Len(t, inspected, 1)
	config := inspected[0].Config
	assert.Equal(t, "65532:65532", config.User)
	assert.Equal(t, []string{"/aion"}, config.Entrypoint)
	assert.Empty(t, config.Cmd, "no default role")
	assert.Nil(t, config.Healthcheck)
	for _, variable := range config.Env {
		assert.False(t, strings.HasPrefix(variable, "AION_"), variable)
	}
}

// AC-016-02
func TestAC_016_02_Usage(t *testing.T) {
	for _, args := range [][]string{nil, {"bogus"}} {
		container := start(t, testcontainers.ContainerRequest{
			Cmd: args, WaitingFor: wait.ForExit().WithExitTimeout(30 * time.Second),
		})
		assert.Equal(t, 2, exitCode(t, container), "%v", args)
		for _, role := range roles {
			assert.Contains(t, output(t, container), role)
		}
	}
}

// apiInImage runs the api role as the image is meant to run: read-only, without capabilities.
func apiInImage(t *testing.T) testcontainers.Container {
	t.Helper()
	return start(t, testcontainers.ContainerRequest{
		Cmd:          []string{"api"},
		ExposedPorts: []string{"8080/tcp"},
		Env: map[string]string{
			"AION_HTTP_ADDR":    "0.0.0.0:8080",
			"AION_DATABASE_URL": "postgres://aion:s3cr3t-db@127.0.0.1:1/aion?sslmode=disable",
			"AION_REDIS_URL":    "redis://:s3cr3t-redis@127.0.0.1:1/0",
		},
		HostConfigModifier: func(config *container.HostConfig) {
			config.ReadonlyRootfs = true
			config.CapDrop = []string{"ALL"}
			config.SecurityOpt = []string{"no-new-privileges"}
		},
		WaitingFor: wait.ForHTTP("/healthz").WithPort("8080/tcp").WithStartupTimeout(60 * time.Second),
	})
}

func statusOf(t *testing.T, container testcontainers.Container, path string) int {
	t.Helper()
	endpoint, err := container.PortEndpoint(context.Background(), "8080/tcp", "http")
	require.NoError(t, err)
	client := http.Client{Timeout: 10 * time.Second}
	response, err := client.Get(endpoint + path)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	return response.StatusCode
}

// AC-016-03
func TestAC_016_03_ReadOnlyWithoutCapabilities(t *testing.T) {
	container := apiInImage(t)
	assert.Equal(t, http.StatusOK, statusOf(t, container, "/healthz"))
	assert.Equal(t, http.StatusServiceUnavailable, statusOf(t, container, "/readyz"))
	assert.NotContains(t, output(t, container), "s3cr3t")
}

// AC-016-04
func TestAC_016_04_Sigterm(t *testing.T) {
	container := apiInImage(t)
	started := time.Now()
	timeout := 10 * time.Second
	require.NoError(t, container.Stop(context.Background(), &timeout))
	assert.Less(t, time.Since(started), 10*time.Second)
	assert.Equal(t, 0, exitCode(t, container))
	assert.Contains(t, output(t, container), `"msg":"stopped"`)
}

// AC-016-05
func TestAC_016_05_MigrateInImage(t *testing.T) {
	ctx := context.Background()
	net, err := network.New(ctx)
	require.NoError(t, err)
	testcontainers.CleanupNetwork(t, net)
	database, err := postgres.Run(ctx, "postgres:18.7-alpine",
		postgres.WithDatabase("aion"), postgres.WithUsername("aion"), postgres.WithPassword("pw"),
		postgres.BasicWaitStrategies(), network.WithNetwork([]string{"db"}, net))
	testcontainers.CleanupContainer(t, database)
	require.NoError(t, err)

	migration := start(t, testcontainers.ContainerRequest{
		Cmd:        []string{"migrate", "up"},
		Env:        map[string]string{"AION_DATABASE_URL": "postgres://aion:pw@db:5432/aion?sslmode=disable"},
		Networks:   []string{net.Name},
		WaitingFor: wait.ForExit().WithExitTimeout(60 * time.Second),
	})
	require.Equal(t, 0, exitCode(t, migration), output(t, migration))

	url, err := database.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	assert.Contains(t, createdTables(t, url), "tasks")
}

// AC-016-06
func TestAC_016_06_OnlyTheBinary(t *testing.T) {
	id := strings.TrimSpace(string(docker(t, "create", builtImage(t))))
	t.Cleanup(func() { _ = exec.Command("docker", "rm", id).Run() })
	exported, err := exec.Command("docker", "export", id).Output()
	require.NoError(t, err)

	var files []string
	reader := tar.NewReader(bytes.NewReader(exported))
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		name := strings.TrimPrefix(header.Name, "./")
		files = append(files, name)
		if header.Typeflag == tar.TypeReg && !strings.Contains(name, "/") {
			assert.Contains(t, []string{"aion", ".dockerenv"}, name, "the only files at the root")
		}
	}
	assert.Contains(t, files, "aion")
	for _, name := range files {
		assert.False(t, strings.HasSuffix(name, ".go"), name)
		for _, forbidden := range []string{".env", ".git", "docs", "specs", "internal", "cmd", "go.mod", "go.sum", "Makefile"} {
			assert.False(t, name == forbidden || strings.HasPrefix(name, forbidden+"/"), name)
		}
	}
}

// AC-016-09
func TestAC_016_09_MakeImages(t *testing.T) {
	_ = exec.Command("docker", "rmi", devImage).Run()
	command := exec.Command("make", "images")
	command.Dir = repoRoot
	built, err := command.CombinedOutput()
	require.NoError(t, err, string(built))
	docker(t, "image", "inspect", devImage)
}
