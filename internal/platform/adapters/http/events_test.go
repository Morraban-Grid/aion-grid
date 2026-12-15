package httpadapter_test

import (
	"bufio"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	httpadapter "github.com/Morraban-Grid/aion-grid/internal/platform/adapters/http"
	"github.com/Morraban-Grid/aion-grid/internal/platform/app"
	"github.com/Morraban-Grid/aion-grid/internal/platform/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel/kerneltest"
)

type feed struct {
	messages chan []byte
	ready    chan struct{}
	once     sync.Once
}

func newFeed() *feed { return &feed{messages: make(chan []byte, 16), ready: make(chan struct{})} }

func (f *feed) Subscribe(context.Context) (ports.Subscription, error) {
	f.once.Do(func() { close(f.ready) })
	return f, nil
}
func (f *feed) Messages() <-chan []byte { return f.messages }
func (f *feed) Close() error            { return nil }

func serveEvents(t *testing.T, max int, heartbeat time.Duration) (*httptest.Server, *app.Hub, *feed) {
	t.Helper()
	source := newFeed()
	hub := app.NewHub(source, kerneltest.NewClock(time.Now()), app.HubSettings{
		MaxClients: max, Buffer: 8, BackoffMin: time.Millisecond, BackoffMax: time.Millisecond,
	}, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = hub.Run(ctx) }()
	<-source.ready
	t.Cleanup(cancel)
	streamer := httpadapter.NewStreamer(hub, heartbeat)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response, err := streamer.StreamEvents(r.Context(), api.StreamEventsRequestObject{})
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_ = response.VisitStreamEventsResponse(w)
	}))
	t.Cleanup(server.Close)
	return server, hub, source
}

func open(t *testing.T, server *httptest.Server) (*http.Response, *bufio.Reader, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	require.NoError(t, err)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	t.Cleanup(func() { cancel(); _ = response.Body.Close() })
	return response, bufio.NewReader(response.Body), cancel
}

func line(t *testing.T, reader *bufio.Reader) string {
	t.Helper()
	text, err := reader.ReadString('\n')
	require.NoError(t, err)
	return strings.TrimRight(text, "\n")
}

// AC-034-06, AC-034-01
func TestAC_034_06_01_TheStreamHasTheHeadersAndTheFramesOfSSE(t *testing.T) {
	server, _, source := serveEvents(t, 10, time.Hour)
	response, reader, _ := open(t, server)
	assert.Equal(t, 200, response.StatusCode)
	assert.Equal(t, "text/event-stream", response.Header.Get("Content-Type"))
	assert.Equal(t, "no-cache", response.Header.Get("Cache-Control"))
	assert.Equal(t, "no", response.Header.Get("X-Accel-Buffering"))

	require.Eventually(t, func() bool {
		source.messages <- []byte(`{"type":"worker.updated","at":"t","data":{"worker_id":"w","status":"lost"}}`)
		return len(source.messages) == 0
	}, 5*time.Second, 10*time.Millisecond)

	assert.Equal(t, "event: worker.updated", line(t, reader))
	assert.Equal(t, `data: {"type":"worker.updated","at":"t","data":{"worker_id":"w","status":"lost"}}`, line(t, reader))
	assert.Equal(t, "", line(t, reader))
}

// AC-034-07
func TestAC_034_07_ASilentStreamSendsAHeartbeat(t *testing.T) {
	server, _, _ := serveEvents(t, 10, 30*time.Millisecond)
	_, reader, _ := open(t, server)

	assert.Equal(t, ": heartbeat", line(t, reader))
	assert.Equal(t, "", line(t, reader))
	assert.Equal(t, ": heartbeat", line(t, reader))
}

// AC-034-10
func TestAC_034_10_TheRequestAfterTheLimitIs503AndAClosedStreamFreesItsSlot(t *testing.T) {
	server, hub, _ := serveEvents(t, 1, time.Hour)
	_, _, closeFirst := open(t, server)

	second, err := http.Get(server.URL)
	require.NoError(t, err)
	_ = second.Body.Close()
	assert.Equal(t, http.StatusServiceUnavailable, second.StatusCode)

	// AC-034-12: the client goes away and the slot is free.
	closeFirst()
	require.Eventually(t, func() bool {
		client, err := hub.Join()
		if err != nil {
			return false
		}
		client.Leave()
		return true
	}, 5*time.Second, 10*time.Millisecond)
}

// AC-034-12
func TestAC_034_12_TheHubThatClosesEndsTheResponse(t *testing.T) {
	server, hub, _ := serveEvents(t, 10, time.Hour)
	_, reader, _ := open(t, server)

	hub.Close()

	_, err := reader.ReadString('\n')
	assert.Error(t, err, "the body ends")
}

// AC-034-11
func TestAC_034_11_TheRouteNeedsTheScope(t *testing.T) {
	scopes := httpadapter.Scopes()
	require.Len(t, scopes, 1)
	assert.Equal(t, "GET", scopes[0].Method)
	assert.Equal(t, "/api/v1/events", scopes[0].Path)
	assert.Equal(t, "events:read", scopes[0].Scope)
}

func TestTheErrorOfTheHubIsUnavailable(t *testing.T) {
	_, hub, _ := serveEvents(t, 0, time.Hour)
	_, err := hub.Join()
	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err))
}
