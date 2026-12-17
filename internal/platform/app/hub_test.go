package app_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/platform/app"
	"github.com/Morraban-Grid/aion-grid/internal/platform/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel/kerneltest"
)

type fakeSubscription struct {
	messages chan []byte
	once     sync.Once
}

func (s *fakeSubscription) Messages() <-chan []byte { return s.messages }
func (s *fakeSubscription) Close() error            { s.once.Do(func() { close(s.messages) }); return nil }

// fakeSubscriber hands out one subscription at a time; a failure can be set.
type fakeSubscriber struct {
	mu       sync.Mutex
	current  *fakeSubscription
	fail     error
	attempts atomic.Int32
}

func (f *fakeSubscriber) Subscribe(context.Context) (ports.Subscription, error) {
	f.attempts.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return nil, f.fail
	}
	f.current = &fakeSubscription{messages: make(chan []byte, 256)}
	return f.current, nil
}

func (f *fakeSubscriber) send(payload string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.current.messages <- []byte(payload)
}

func (f *fakeSubscriber) lose() {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = f.current.Close()
}

func (f *fakeSubscriber) hasSubscription() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current != nil
}

func message(kind string) string { return `{"type":"` + kind + `","at":"x","data":{}}` }

func startHub(t *testing.T, sub ports.EventSubscriber, max int) *app.Hub {
	t.Helper()
	hub := app.NewHub(sub, kerneltest.NewClock(time.Now()), app.HubSettings{
		MaxClients: max, Buffer: 4, BackoffMin: 5 * time.Millisecond, BackoffMax: 20 * time.Millisecond,
	}, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = hub.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return hub
}

func next(t *testing.T, client *app.Client) app.Message {
	t.Helper()
	select {
	case m, ok := <-client.Messages():
		require.True(t, ok, "the stream was closed")
		return m
	case <-time.After(5 * time.Second):
		require.FailNow(t, "no message")
	}
	return app.Message{}
}

func closed(client *app.Client) bool {
	for {
		select {
		case _, ok := <-client.Messages():
			if !ok {
				return true
			}
		case <-time.After(2 * time.Second):
			return false
		}
	}
}

// AC-034-06, AC-034-08
func TestAC_034_06_08_EveryClientGetsEveryEventInOrder(t *testing.T) {
	sub := &fakeSubscriber{}
	hub := startHub(t, sub, 10)
	require.Eventually(t, sub.hasSubscription, 5*time.Second, time.Millisecond)
	one, err := hub.Join()
	require.NoError(t, err)
	two, err := hub.Join()
	require.NoError(t, err)

	sub.send(message("worker.updated"))
	sub.send(message("queue.stats"))

	for _, client := range []*app.Client{one, two} {
		first, second := next(t, client), next(t, client)
		assert.Equal(t, "worker.updated", string(first.Type))
		assert.JSONEq(t, message("worker.updated"), string(first.Data))
		assert.Equal(t, "queue.stats", string(second.Type))
	}
}

// AC-034-06
func TestAC_034_06_AClientDoesNotGetWhatCameBeforeItJoined(t *testing.T) {
	sub := &fakeSubscriber{}
	hub := startHub(t, sub, 10)
	require.Eventually(t, sub.hasSubscription, 5*time.Second, time.Millisecond)
	sub.send(message("worker.updated"))
	require.Eventually(t, func() bool { return len(sub.current.messages) == 0 }, 5*time.Second, time.Millisecond)
	time.Sleep(20 * time.Millisecond)

	client, err := hub.Join()
	require.NoError(t, err)
	sub.send(message("queue.stats"))

	assert.Equal(t, "queue.stats", string(next(t, client).Type))
}

func TestAC_034_06_AMessageThatIsNotAnEventIsDropped(t *testing.T) {
	sub := &fakeSubscriber{}
	hub := startHub(t, sub, 10)
	require.Eventually(t, sub.hasSubscription, 5*time.Second, time.Millisecond)
	client, err := hub.Join()
	require.NoError(t, err)

	sub.send("garbage")
	sub.send(message("queue.stats"))

	assert.Equal(t, "queue.stats", string(next(t, client).Type))
}

// AC-034-09
func TestAC_034_09_ASlowClientIsClosedAndTheOthersKeepGoing(t *testing.T) {
	sub := &fakeSubscriber{}
	hub := startHub(t, sub, 10)
	require.Eventually(t, sub.hasSubscription, 5*time.Second, time.Millisecond)
	slow, err := hub.Join()
	require.NoError(t, err)
	fast, err := hub.Join()
	require.NoError(t, err)

	for range 20 { // the buffer of the test is 4
		sub.send(message("queue.stats"))
		next(t, fast)
	}

	assert.True(t, closed(slow), "the client that does not read is closed")
	sub.send(message("worker.updated"))
	assert.Equal(t, "worker.updated", string(next(t, fast).Type))
}

// AC-034-10
func TestAC_034_10_TheLimitOfClientsAndTheSlotThatIsFreed(t *testing.T) {
	hub := startHub(t, &fakeSubscriber{}, 2)
	one, err := hub.Join()
	require.NoError(t, err)
	_, err = hub.Join()
	require.NoError(t, err)

	_, err = hub.Join()
	require.Error(t, err)
	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err))

	one.Leave()
	one.Leave() // twice is harmless
	again, err := hub.Join()
	require.NoError(t, err)
	assert.NotNil(t, again)
	_, err = hub.Join()
	assert.Error(t, err, "the slot of the client that left was taken once")
}

// AC-034-12
func TestAC_034_12_CloseEndsEveryStreamAndRefusesNewOnes(t *testing.T) {
	hub := startHub(t, &fakeSubscriber{}, 10)
	one, err := hub.Join()
	require.NoError(t, err)

	hub.Close()

	assert.True(t, closed(one))
	_, err = hub.Join()
	assert.Error(t, err)
}

// AC-034-12
func TestAC_034_12_TheEndOfRunClosesTheStreams(t *testing.T) {
	sub := &fakeSubscriber{}
	hub := app.NewHub(sub, kerneltest.NewClock(time.Now()), app.HubSettings{
		MaxClients: 2, Buffer: 4, BackoffMin: time.Millisecond, BackoffMax: time.Millisecond,
	}, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = hub.Run(ctx); close(done) }()
	client, err := hub.Join()
	require.NoError(t, err)

	cancel()
	<-done

	assert.True(t, closed(client))
}

// AC-034-13
func TestAC_034_13_ALostSubscriptionIsRestoredAndTheClientsAreToldToReset(t *testing.T) {
	sub := &fakeSubscriber{}
	hub := startHub(t, sub, 10)
	require.Eventually(t, sub.hasSubscription, 5*time.Second, time.Millisecond)
	client, err := hub.Join()
	require.NoError(t, err)

	sub.mu.Lock()
	sub.fail = errors.New("redis is down")
	sub.mu.Unlock()
	sub.lose()
	require.Eventually(t, func() bool { return sub.attempts.Load() >= 4 }, 5*time.Second, time.Millisecond,
		"the hub tries again by itself")
	sub.mu.Lock()
	sub.fail = nil
	sub.mu.Unlock()

	assert.Equal(t, "stream.reset", string(next(t, client).Type))
	require.Eventually(t, func() bool {
		sub.mu.Lock()
		defer sub.mu.Unlock()
		return sub.current != nil && len(sub.current.messages) == 0 && !isClosed(sub.current)
	}, 5*time.Second, time.Millisecond)
	sub.send(message("queue.stats"))
	assert.Equal(t, "queue.stats", string(next(t, client).Type), "the stream is still open")
}

func isClosed(s *fakeSubscription) bool {
	select {
	case _, ok := <-s.messages:
		return !ok
	default:
		return false
	}
}
