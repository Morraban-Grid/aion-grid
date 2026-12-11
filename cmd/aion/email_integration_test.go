//go:build integration

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// AC-022-01, AC-022-02, AC-022-03, AC-022-09, AC-022-10
func TestAC_022_EmailFromTheAPIToTheMailbox(t *testing.T) {
	ctx := context.Background()
	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "axllent/mailpit:v1.34.1",
			ExposedPorts: []string{"1025/tcp", "8025/tcp"},
			WaitingFor: wait.ForAll(wait.ForListeningPort("1025/tcp"), wait.ForHTTP("/api/v1/messages").WithPort("8025/tcp")).
				WithDeadline(2 * time.Minute),
		},
		Started: true,
	})
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	smtp, err := container.PortEndpoint(ctx, "1025/tcp", "")
	require.NoError(t, err)
	mailbox, err := container.PortEndpoint(ctx, "8025/tcp", "http")
	require.NoError(t, err)

	rig := newRelayRig(t)
	values := rig.values(map[string]string{"AION_SMTP_ADDR": smtp})
	api, apiLogs := startAPI(t, values)
	schedulerLogs, _ := startRole(t, "scheduler", values)
	workerLogs := quickWorker(t, rig, map[string]string{"AION_SMTP_ADDR": smtp})

	status, body := fetch(t, api, "/api/v1/task-types")
	require.Equal(t, 200, status, body)
	assert.Contains(t, body, `"email.send"`)
	status, body = submit(t, api, `{"type":"email.send","payload":{"to":["someone@example.com"],"subject":"x\ny","text":"t"}}`, "bad-email")
	assert.Equal(t, 422, status, body)

	status, body = submit(t, api,
		`{"type":"email.send","payload":{"to":["someone@example.com"],"subject":"private subject","text":"private body"}}`, "email")
	require.Equal(t, 202, status, body)
	id, err := uuid.Parse(decode(t, body).ID)
	require.NoError(t, err)
	rig.waitFor(t, id, "succeeded")
	assert.JSONEq(t, `{"message_id":"<`+id.String()+`@aion>","recipients":1}`, rig.result(t, id))

	response, err := http.Get(mailbox + "/api/v1/messages") //nolint:noctx // a test
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	var list struct {
		Messages []struct{ Subject, MessageID string }
	}
	require.NoError(t, json.NewDecoder(response.Body).Decode(&list))
	require.Len(t, list.Messages, 1)
	assert.Equal(t, "private subject", list.Messages[0].Subject)
	assert.Equal(t, id.String()+"@aion", list.Messages[0].MessageID)

	for _, logs := range []*syncBuffer{apiLogs, schedulerLogs, workerLogs} {
		for _, hidden := range []string{"someone@", "private subject", "private body"} {
			assert.NotContains(t, logs.String(), hidden)
		}
	}
}
