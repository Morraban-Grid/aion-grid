//go:build integration

package smtpadapter_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	smtpadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/smtp"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

type address struct{ Address string }

type received struct {
	ID, MessageID, Subject, Text, HTML string
	From                               address
	To                                 []address
}

// mailpit starts the mail server of make dev-deps and returns its SMTP address and its API.
func mailpit(t *testing.T) (smtp, api string) {
	t.Helper()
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
	smtp, err = container.PortEndpoint(ctx, "1025/tcp", "")
	require.NoError(t, err)
	api, err = container.PortEndpoint(ctx, "8025/tcp", "http")
	require.NoError(t, err)
	return smtp, api
}

func read(t *testing.T, url string, into any) {
	t.Helper()
	response, err := http.Get(url) //nolint:noctx // a test
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.NoError(t, json.NewDecoder(response.Body).Decode(into))
}

// lines undoes the line ends of mail.
func lines(text string) string {
	return strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
}

// AC-022-03, AC-022-04, AC-022-05, AC-022-08
func TestAC_022_03_04_05_08_Mailpit(t *testing.T) {
	smtp, api := mailpit(t)
	mailer := smtpadapter.New(smtp, "aion@aion.localhost")
	long := strings.Repeat("word ", 400) + "ñandú €\n.\n..dots\n=3D equals\nend"
	sent := []domain.Message{
		{ID: "<plain@aion>", To: []string{"a@example.com", "b@example.com"}, Subject: "Informe número 1 — ✓ " + strings.Repeat("x", 150), Text: long},
		{ID: "<both@aion>", To: []string{"a@example.com"}, Subject: "Both", Text: "text version", HTML: "<p>versión <b>HTML</b> " + strings.Repeat("y", 2000) + "</p>"},
		{ID: "<both@aion>", To: []string{"a@example.com"}, Subject: "Both", Text: "again"},
	}
	for _, message := range sent {
		require.NoError(t, mailer.Send(context.Background(), message))
	}

	var list struct{ Messages []received }
	read(t, api+"/api/v1/messages", &list)
	require.Len(t, list.Messages, 3, "one message for each send")
	var got []received
	for i := len(list.Messages) - 1; i >= 0; i-- { // newest first
		var message received
		read(t, api+"/api/v1/message/"+list.Messages[i].ID, &message)
		got = append(got, message)
	}

	assert.Equal(t, "plain@aion", got[0].MessageID)
	assert.Equal(t, "aion@aion.localhost", got[0].From.Address)
	assert.Equal(t, []address{{"a@example.com"}, {"b@example.com"}}, got[0].To)
	assert.Equal(t, sent[0].Subject, got[0].Subject)
	assert.Equal(t, long, lines(got[0].Text))
	assert.Empty(t, got[0].HTML)
	assert.Equal(t, "text version", lines(got[1].Text))
	assert.Equal(t, sent[1].HTML, lines(got[1].HTML))
	assert.Equal(t, got[1].MessageID, got[2].MessageID)
}
