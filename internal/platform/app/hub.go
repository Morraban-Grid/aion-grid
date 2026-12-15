package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
	"github.com/Morraban-Grid/aion-grid/internal/platform/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Message is an event that a client receives: its type and its JSON.
type Message struct {
	Type domain.EventType
	Data []byte
}

// HubSettings are the limits of the hub (ADR-0124).
type HubSettings struct {
	// MaxClients is how many streams the hub serves at the same time.
	MaxClients int
	// Buffer is how many events wait for a client; a client that is behind by more is closed.
	Buffer int
	// BackoffMin and BackoffMax are the waits between the attempts to subscribe again.
	BackoffMin, BackoffMax time.Duration
}

// Hub has the one subscription of an API instance and gives each event to all the clients (ADR-0124).
type Hub struct {
	subscriber ports.EventSubscriber
	clock      kernel.Clock
	settings   HubSettings
	log        *slog.Logger

	mu      sync.Mutex
	clients map[*Client]struct{}
	closed  bool
}

// NewHub returns a hub. Run it for the events to flow.
func NewHub(subscriber ports.EventSubscriber, clock kernel.Clock, settings HubSettings, log *slog.Logger) *Hub {
	return &Hub{subscriber: subscriber, clock: clock, settings: settings, log: log, clients: map[*Client]struct{}{}}
}

// Client is one open stream.
type Client struct {
	hub      *Hub
	messages chan Message
	once     sync.Once
}

// Messages are the events of the client. The channel is closed when the stream must end.
func (c *Client) Messages() <-chan Message { return c.messages }

// Leave frees the slot of the client. It may be called more than once.
func (c *Client) Leave() {
	c.hub.mu.Lock()
	defer c.hub.mu.Unlock()
	c.hub.remove(c)
}

// remove must be called with the lock held.
func (h *Hub) remove(c *Client) {
	delete(h.clients, c)
	c.once.Do(func() { close(c.messages) })
}

// Join adds a client. It is unavailable (503) when the hub is full or closed.
func (h *Hub) Join() (*Client, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || len(h.clients) >= h.settings.MaxClients {
		return nil, kernel.NewError(kernel.KindUnavailable, "Too many open event streams. Try again later.")
	}
	client := &Client{hub: h, messages: make(chan Message, h.settings.Buffer)}
	h.clients[client] = struct{}{}
	return client, nil
}

// Close ends every stream and refuses new ones.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for client := range h.clients {
		h.remove(client)
	}
}

// broadcast gives the message to every client without waiting for any. A client whose buffer is full is
// closed, so the others never wait for it.
func (h *Hub) broadcast(message Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for client := range h.clients {
		select {
		case client.messages <- message:
		default:
			h.log.Info("sse client dropped: slow")
			h.remove(client)
		}
	}
}

// Run keeps the subscription until ctx ends, and subscribes again with a growing wait when it is lost. When
// the subscription works again after a loss, the clients get stream.reset, as events may be missing. At the
// end it closes every stream.
func (h *Hub) Run(ctx context.Context) error {
	defer h.Close()
	wait := h.settings.BackoffMin
	lost := false
	for ctx.Err() == nil {
		subscription, err := h.subscriber.Subscribe(ctx)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			if !lost {
				h.log.Warn("events subscription lost", "error", err.Error())
			}
			lost = true
			h.sleep(ctx, wait)
			wait = min(wait*2, h.settings.BackoffMax)
			continue
		}
		wait = h.settings.BackoffMin
		if lost {
			h.log.Info("events subscription restored")
			h.reset()
		}
		h.forward(ctx, subscription)
		_ = subscription.Close()
		if ctx.Err() == nil {
			h.log.Warn("events subscription lost")
			lost = true
		}
	}
	return nil
}

func (h *Hub) forward(ctx context.Context, subscription ports.Subscription) {
	for {
		select {
		case <-ctx.Done():
			return
		case payload, ok := <-subscription.Messages():
			if !ok {
				return
			}
			kind, valid := domain.TypeOf(payload)
			if !valid {
				continue
			}
			h.broadcast(Message{Type: kind, Data: payload})
		}
	}
}

func (h *Hub) reset() {
	payload, err := domain.StreamReset(h.clock.Now()).Encode()
	if err != nil {
		return
	}
	h.broadcast(Message{Type: domain.EventStreamReset, Data: payload})
}

func (h *Hub) sleep(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
