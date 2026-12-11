//go:build integration

package main

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"
	"uuid"

	lpdf "github.com/ledongthuc/pdf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/Morraban-Grid/aion-grid/internal/execution"
	s3adapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/s3"
)

const (
	reportAccessKey = "report-access"
	reportSecretKey = "report-secret-key"
	reportBucket    = "aion-files"
)

// seaweed starts SeaweedFS as make dev-deps does and returns its address.
func seaweed(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "chrislusf/seaweedfs:4.56",
			Cmd:          []string{"mini", "-dir=/data", "-bucket=" + reportBucket, "-admin.ui=false", "-webdav=false"},
			Env:          map[string]string{"AWS_ACCESS_KEY_ID": reportAccessKey, "AWS_SECRET_ACCESS_KEY": reportSecretKey},
			ExposedPorts: []string{"8333/tcp"},
			WaitingFor:   wait.ForListeningPort("8333/tcp").WithStartupTimeout(2 * time.Minute),
		},
		Started: true,
	})
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	endpoint, err := container.PortEndpoint(ctx, "8333/tcp", "http")
	require.NoError(t, err)
	// The bucket is created after the port opens.
	probe, err := s3adapter.New(s3adapter.Options{Endpoint: endpoint, AccessKey: reportAccessKey,
		SecretKey: reportSecretKey, Bucket: reportBucket, MaxFile: 1 << 20})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		_, err := probe.Put(ctx, execution.File{TaskID: uuid.New(), Name: "ready", Size: 2, Content: strings.NewReader("ok")})
		return err == nil
	}, time.Minute, 500*time.Millisecond)
	return endpoint
}

func storageSettingsFor(endpoint string, extra map[string]string) map[string]string {
	values := map[string]string{
		endpointName: endpoint, accessName: reportAccessKey, secretName: reportSecretKey,
	}
	for name, value := range extra {
		values[name] = value
	}
	return values
}

// AC-023-03, AC-023-07, AC-023-08
func TestAC_023_ReportFromTheAPIToTheStorage(t *testing.T) {
	endpoint := seaweed(t)
	rig := newRelayRig(t)
	values := rig.values(storageSettingsFor(endpoint, nil))
	api, apiLogs := startAPI(t, values)
	schedulerLogs, _ := startRole(t, "scheduler", values)
	workerLogs := quickWorker(t, rig, storageSettingsFor(endpoint, nil))

	status, body := fetch(t, api, "/api/v1/task-types")
	require.Equal(t, 200, status, body)
	assert.Contains(t, body, `"report.pdf"`)
	status, body = submit(t, api, `{"type":"report.pdf","payload":{"title":"x","sections":[]}}`, "bad-report")
	assert.Equal(t, 422, status, body)

	status, body = submit(t, api, `{"type":"report.pdf","payload":{"title":"Private title","sections":[
		{"heading":"Private heading","paragraphs":["Private paragraph with ñ and Ω"]},
		{"table":{"columns":["a","b"],"rows":[["1","2"],["3","4"]]}}]}}`, "report")
	require.Equal(t, 202, status, body)
	id, err := uuid.Parse(decode(t, body).ID)
	require.NoError(t, err)
	rig.waitFor(t, id, "succeeded")
	reference := "s3://" + reportBucket + "/" + id.String() + "/report.pdf"
	result := rig.result(t, id)
	assert.Contains(t, result, `"file": "`+reference+`"`)
	assert.Contains(t, result, `"pages": 1`)

	storage, err := s3adapter.New(s3adapter.Options{Endpoint: endpoint, AccessKey: reportAccessKey,
		SecretKey: reportSecretKey, Bucket: reportBucket, MaxFile: 1 << 20})
	require.NoError(t, err)
	object, err := storage.Get(context.Background(), reference)
	require.NoError(t, err)
	defer func() { _ = object.Content.Close() }()
	content, err := io.ReadAll(object.Content)
	require.NoError(t, err)
	assert.Equal(t, "application/pdf", object.ContentType)
	reader, err := lpdf.NewReader(bytes.NewReader(content), int64(len(content)))
	require.NoError(t, err)
	require.Equal(t, 1, reader.NumPage())
	text, err := reader.Page(1).GetPlainText(nil)
	require.NoError(t, err)
	assert.Contains(t, text, "Private title")
	assert.Contains(t, text, "ñ")

	for _, logs := range []*syncBuffer{apiLogs, schedulerLogs, workerLogs} {
		for _, hidden := range []string{"Private title", "Private heading", "Private paragraph"} {
			assert.NotContains(t, logs.String(), hidden)
		}
	}
	assert.NotContains(t, rig.lastError(t, id), "Private")
}

// AC-023-07: a PDF over AION_MAX_FILE ends the task without retries.
func TestAC_023_07_FileTooLarge(t *testing.T) {
	endpoint := seaweed(t)
	rig := newRelayRig(t)
	values := rig.values(storageSettingsFor(endpoint, map[string]string{"AION_MAX_FILE": "1KiB"}))
	api, _ := startAPI(t, values)
	startRole(t, "scheduler", values)
	quickWorker(t, rig, storageSettingsFor(endpoint, map[string]string{"AION_MAX_FILE": "1KiB"}))

	status, body := submit(t, api, `{"type":"report.pdf","payload":{"title":"Private title","sections":[{"paragraphs":["p"]}]}}`, "large")
	require.Equal(t, 202, status, body)
	id, err := uuid.Parse(decode(t, body).ID)
	require.NoError(t, err)
	rig.waitFor(t, id, "failed")
	assert.Equal(t, "1", rig.text(t, `select count(*)::text from executions where task_id = $1`, id))
	assert.NotContains(t, rig.lastError(t, id), "Private")
}
