//go:build integration

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/Morraban-Grid/aion-grid/internal/shared/database"
)

// sseEvent is one message of a stream.
type sseEvent struct {
	Name string
	Data string
}

func (e sseEvent) payload(t *testing.T) (kind string, data map[string]any) {
	t.Helper()
	var body struct {
		Type string         `json:"type"`
		At   string         `json:"at"`
		Data map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(e.Data), &body), e.Data)
	_, err := time.Parse(time.RFC3339Nano, body.At)
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(body.At, "Z"), "UTC")
	assert.Equal(t, e.Name, body.Type, "the SSE event is the type")
	return body.Type, body.Data
}

// sseStream is an open GET /events.
type sseStream struct {
	response *http.Response
	events   chan sseEvent
	comments chan string
	cancel   context.CancelFunc
}

func openStreamAs(t *testing.T, base, scopes string) *sseStream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/events", nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer "+tokenWith(t, testClient, scopes, nil))
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	stream := &sseStream{response: response, events: make(chan sseEvent, 1024), comments: make(chan string, 64), cancel: cancel}
	t.Cleanup(func() { cancel(); _ = response.Body.Close() })
	if response.StatusCode != http.StatusOK {
		return stream
	}
	go func() {
		defer close(stream.events)
		scanner := bufio.NewScanner(response.Body)
		var current sseEvent
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case line == "":
				if current.Name != "" {
					stream.events <- current
				}
				current = sseEvent{}
			case strings.HasPrefix(line, ": "):
				stream.comments <- strings.TrimPrefix(line, ": ")
			case strings.HasPrefix(line, "event: "):
				current.Name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				current.Data = strings.TrimPrefix(line, "data: ")
			}
		}
	}()
	return stream
}

func openStream(t *testing.T, base string) *sseStream { return openStreamAs(t, base, "events:read") }

// next returns the next event that the filter accepts, and skips the others.
func (s *sseStream) next(t *testing.T, accept func(kind string, data map[string]any) bool) (string, map[string]any) {
	t.Helper()
	deadline := time.After(20 * time.Second)
	for {
		select {
		case event, ok := <-s.events:
			require.True(t, ok, "the stream ended")
			kind, data := event.payload(t)
			if accept(kind, data) {
				return kind, data
			}
		case <-deadline:
			require.FailNow(t, "the event did not come")
		}
	}
}

func ofType(kind string) func(string, map[string]any) bool {
	return func(got string, _ map[string]any) bool { return got == kind }
}

// quiet checks that nothing of the type comes in the given time.
func (s *sseStream) quiet(t *testing.T, kind string, wait time.Duration) {
	t.Helper()
	timeout := time.After(wait)
	for {
		select {
		case event, ok := <-s.events:
			if !ok {
				return
			}
			assert.NotEqual(t, kind, event.Name, "unexpected %s: %s", event.Name, event.Data)
		case <-timeout:
			return
		}
	}
}

// publishUntilSeen publishes on the channel until the stream shows it, as the subscription of the hub may
// be a few milliseconds late.
func (r relayRig) publishUntilSeen(t *testing.T, stream *sseStream, kind string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		require.NoError(t, r.redis.Publish(context.Background(), "aion:events",
			`{"type":"`+kind+`","at":"2026-12-14T10:00:00Z","data":{}}`).Err())
		select {
		case event := <-stream.events:
			if event.Name == kind {
				return
			}
		case <-time.After(100 * time.Millisecond):
		}
	}
	require.FailNow(t, "the stream never showed the event")
}

// AC-034-01, AC-034-02, AC-034-06, AC-034-11, AC-034-14
func TestAC_034_01_02_06_14_ASubmittedTaskIsAnEvent(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	stream := openStream(t, api)
	assert.Equal(t, "text/event-stream", stream.response.Header.Get("Content-Type"))
	assert.Equal(t, "no-cache", stream.response.Header.Get("Cache-Control"))
	rig.publishUntilSeen(t, stream, "queue.stats") // the hub is subscribed

	pubsub := rig.redis.Subscribe(context.Background(), "aion:events")
	t.Cleanup(func() { _ = pubsub.Close() })
	_, err := pubsub.Receive(context.Background())
	require.NoError(t, err)

	status, body := submit(t, api, `{"type":"chaos.run","payload":{"sleep_ms":1,"note":"secret-payload"}}`, "")
	require.Equal(t, 201, status, body)
	var created struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &created))

	kind, data := stream.next(t, ofType("task.status_changed"))
	assert.Equal(t, "task.status_changed", kind)
	assert.Equal(t, map[string]any{"task_id": created.ID, "from": "", "to": "pending"}, data)

	// The same JSON went to the channel (AC-034-01).
	message, err := pubsub.ReceiveMessage(context.Background())
	require.NoError(t, err)
	var channelEvent map[string]any
	require.NoError(t, json.Unmarshal([]byte(message.Payload), &channelEvent))
	assert.Equal(t, "task.status_changed", channelEvent["type"])
	assert.NotContains(t, message.Payload, "secret-payload")
	assert.NotContains(t, message.Payload, testClient)
}

// AC-034-02: nothing is published for a transaction that rolls back, and the event comes after the commit.
func TestAC_034_02_AfterCommitRunsOnlyWhenTheTransactionCommits(t *testing.T) {
	rig := newRelayRig(t)
	ctx := context.Background()

	var ran []string
	err := database.InTransaction(ctx, rig.pool, func(ctx context.Context) error {
		database.AfterCommit(ctx, func() { ran = append(ran, "rolled back") })
		return assert.AnError
	})
	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, ran)

	var seen int
	err = database.InTransaction(ctx, rig.pool, func(ctx context.Context) error {
		if _, err := database.Conn(ctx, rig.pool).Exec(ctx, `create temp table t034 (a int)`); err != nil {
			return err
		}
		// A nested call joins the transaction, and its hook waits for the outer commit.
		return database.InTransaction(ctx, rig.pool, func(ctx context.Context) error {
			database.AfterCommit(ctx, func() { ran = append(ran, "committed"); seen = len(ran) })
			assert.Empty(t, ran, "the hook does not run inside the transaction")
			return nil
		})
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"committed"}, ran)
	assert.Equal(t, 1, seen)
}

// AC-034-03
func TestAC_034_03_AWorkerThatStartsAndStopsIsAnEvent(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	stream := openStream(t, api)
	rig.publishUntilSeen(t, stream, "queue.stats")

	stop := startWorker(t, rig)
	_, data := stream.next(t, ofType("worker.updated"))
	assert.Equal(t, "active", data["status"])
	workerID := data["worker_id"]
	assert.Len(t, data, 2)

	// Heartbeats that keep the status are silent.
	stream.quiet(t, "worker.updated", time.Second)

	require.Equal(t, 0, stop())
	_, data = stream.next(t, func(kind string, data map[string]any) bool {
		return kind == "worker.updated" && data["status"] == "stopped"
	})
	assert.Equal(t, workerID, data["worker_id"])
}

// AC-034-04
func TestAC_034_04_TheSchedulerPublishesTheQueuesThatChange(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	stream := openStream(t, api)
	rig.publishUntilSeen(t, stream, "worker.updated")

	startRole(t, "scheduler", rig.values(map[string]string{"AION_EVENTS_QUEUE_POLL": "100ms"}))
	seen := map[string]map[string]any{}
	for len(seen) < 8 {
		_, data := stream.next(t, ofType("queue.stats"))
		seen[data["name"].(string)] = data
	}
	assert.Len(t, seen, 8)
	// The same fields as an item of GET /queues.
	status, body := queueCall(t, api, http.MethodGet, "", "queues:read")
	require.Equal(t, 200, status, body)
	var list struct {
		Items []map[string]any `json:"items"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &list))
	for _, item := range list.Items {
		delete(item, "latency_seconds")
		got := seen[item["name"].(string)]
		delete(got, "latency_seconds")
		assert.Equal(t, item, got)
	}

	stream.quiet(t, "queue.stats", time.Second) // nothing changed: nothing is published
	changeQueue(t, api, "go.low", "pause")
	_, data := stream.next(t, func(kind string, data map[string]any) bool {
		return kind == "queue.stats" && data["name"] == "go.low"
	})
	assert.Equal(t, true, data["paused"])
}

// AC-034-05
func TestAC_034_05_ARedisThatFailsDoesNotFailTheOperation(t *testing.T) {
	rig := newRelayRig(t)
	options, err := goredis.ParseURL(rig.redisURL)
	require.NoError(t, err)
	front := newProxy(t, options.Addr) // it is down: every connection is refused
	logs, _ := startRole(t, "api", rig.values(map[string]string{
		"AION_REDIS_URL": "redis://" + front.listener.Addr().String() + "/0",
	}))
	base := "http://" + address(t, logs)

	status, body := submit(t, base, `{"type":"chaos.run","payload":{"sleep_ms":1,"note":"secret-payload"}}`, "")

	assert.Equal(t, 201, status, body)
	require.Eventually(t, func() bool { return logs.entry("event publish failed") != nil }, 10*time.Second, 20*time.Millisecond, "%s", logs)
	assert.NotContains(t, logs.String(), "secret-payload")
	assert.Equal(t, "task.status_changed", logs.entry("event publish failed")["type"])
}

// AC-034-06, AC-034-07
func TestAC_034_06_07_ANewClientGetsOnlyWhatComesAfterAndHeartbeats(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(map[string]string{"AION_SSE_HEARTBEAT": "200ms"}))
	first := openStream(t, api)
	rig.publishUntilSeen(t, first, "queue.stats")

	late := openStream(t, api)
	select {
	case comment := <-late.comments:
		assert.Equal(t, "heartbeat", comment)
	case <-time.After(10 * time.Second):
		require.FailNow(t, "no heartbeat")
	}
	select {
	case event := <-late.events:
		require.FailNow(t, "an old event came", event.Data)
	default:
	}
}

// AC-034-08: the clients of two API instances get every event.
func TestAC_034_08_EveryClientOfEveryInstanceGetsTheEvent(t *testing.T) {
	rig := newRelayRig(t)
	one, _ := startAPI(t, rig.values(nil))
	two, _ := startAPI(t, rig.values(nil))
	streams := []*sseStream{openStream(t, one), openStream(t, one), openStream(t, two)}
	rig.publishUntilSeen(t, streams[0], "queue.stats")
	rig.publishUntilSeen(t, streams[2], "queue.stats")
	for _, stream := range streams {
		stream.cancelDrain()
	}
	for range 3 {
		require.NoError(t, rig.redis.Publish(context.Background(), "aion:events",
			`{"type":"worker.updated","at":"2026-12-14T10:00:00Z","data":{"worker_id":"w","status":"lost"}}`).Err())
	}
	for _, stream := range streams {
		stream.next(t, ofType("worker.updated"))
	}
}

// cancelDrain discards what is already in the stream.
func (s *sseStream) cancelDrain() {
	for {
		select {
		case <-s.events:
		case <-time.After(300 * time.Millisecond):
			return
		}
	}
}

// AC-034-10
func TestAC_034_10_TheLimitOfStreams(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(map[string]string{"AION_SSE_MAX_CLIENTS": "2"}))
	first := openStream(t, api)
	openStream(t, api)

	status, body := dlqCall(t, http.MethodGet, api, "/events", "events:read", "")
	assert.Equal(t, 503, status, body)
	assert.Contains(t, body, "urn:aion:problem:unavailable")
	rig.publishUntilSeen(t, first, "queue.stats") // the open streams work

	first.cancel()
	require.Eventually(t, func() bool {
		stream := openStream(t, api)
		defer stream.cancel()
		return stream.response.StatusCode == 200
	}, 10*time.Second, 100*time.Millisecond)
}

// AC-034-11
func TestAC_034_11_TheStreamNeedsTheScope(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))

	assert.Equal(t, 403, openStreamAs(t, api, "tasks:read").response.StatusCode)
	assert.Equal(t, 403, openStreamAs(t, api, "queues:read workers:read").response.StatusCode)
	status, _, _ := getAs(t, api, "/api/v1/events", "")
	assert.Equal(t, 401, status)
	assert.Equal(t, 200, openStream(t, api).response.StatusCode)
}

// AC-034-12
func TestAC_034_12_TheStopEndsTheStreams(t *testing.T) {
	rig := newRelayRig(t)
	logs, stop := startRole(t, "api", rig.values(map[string]string{"AION_SHUTDOWN_GRACE": "20s"}))
	stream := openStream(t, "http://"+address(t, logs))
	rig.publishUntilSeen(t, stream, "queue.stats")

	started := time.Now()
	assert.Equal(t, 0, stop())
	assert.Less(t, time.Since(started), 10*time.Second, "the grace of 20 s was not needed")
	select {
	case _, ok := <-stream.events:
		assert.False(t, ok, "the stream ended")
	case <-time.After(5 * time.Second):
		require.FailNow(t, "the stream is still open")
	}
}

// AC-034-13
func TestAC_034_13_ALostSubscriptionIsRestoredAndTheClientsAreToldToReset(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	stream := openStream(t, api)
	rig.publishUntilSeen(t, stream, "queue.stats")

	require.NoError(t, rig.redis.Do(context.Background(), "CLIENT", "KILL", "TYPE", "pubsub").Err())

	stream.next(t, ofType("stream.reset"))
	rig.publishUntilSeen(t, stream, "worker.updated") // the same stream works again
}

// AC-034-15
func TestAC_034_15_TheContractDescribesTheStream(t *testing.T) {
	raw, err := os.ReadFile("../../api/openapi.yaml")
	require.NoError(t, err)
	var document struct {
		Paths map[string]map[string]struct {
			Responses map[string]struct {
				Content map[string]any `yaml:"content"`
			} `yaml:"responses"`
		} `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &document))
	assert.Contains(t, document.Paths["/events"]["get"].Responses["200"].Content, "text/event-stream")
	source, err := os.ReadFile("contract_integration_test.go")
	require.NoError(t, err)
	assert.Contains(t, string(source), `"--exclude-path", "/events"`, "only that operation is skipped")
}
