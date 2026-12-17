package redis

import (
	"context"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/Morraban-Grid/aion-grid/internal/platform/ports"
)

// Channel is the Redis channel of the events (ADR-0123).
const Channel = "aion:events"

// subscribeTimeout is how long to wait for Redis to confirm the subscription.
const subscribeTimeout = 3 * time.Second

// EventPublisher publishes events to the channel.
type EventPublisher struct{ client *goredis.Client }

// NewEventPublisher returns a publisher that uses the client.
func NewEventPublisher(client *goredis.Client) EventPublisher { return EventPublisher{client: client} }

// Publish sends the payload to the channel.
func (p EventPublisher) Publish(ctx context.Context, payload []byte) error {
	if err := p.client.Publish(ctx, Channel, payload).Err(); err != nil {
		return fmt.Errorf("publish event: %w", err)
	}
	return nil
}

// EventSubscriber subscribes to the channel.
type EventSubscriber struct{ client *goredis.Client }

// NewEventSubscriber returns a subscriber that uses the client.
func NewEventSubscriber(client *goredis.Client) EventSubscriber {
	return EventSubscriber{client: client}
}

type subscription struct {
	pubsub   *goredis.PubSub
	messages chan []byte
}

// Subscribe returns when Redis confirms the subscription. The messages channel is closed when the connection
// is lost, so that the caller decides how to subscribe again (ADR-0124).
func (s EventSubscriber) Subscribe(ctx context.Context) (ports.Subscription, error) {
	pubsub := s.client.Subscribe(ctx, Channel)
	confirm, cancel := context.WithTimeout(ctx, subscribeTimeout)
	defer cancel()
	if _, err := pubsub.Receive(confirm); err != nil {
		_ = pubsub.Close()
		return nil, fmt.Errorf("subscribe to events: %w", err)
	}
	sub := &subscription{pubsub: pubsub, messages: make(chan []byte, 64)}
	go sub.read(ctx)
	return sub, nil
}

func (s *subscription) read(ctx context.Context) {
	defer close(s.messages)
	for {
		message, err := s.pubsub.ReceiveMessage(ctx)
		if err != nil {
			return // closed, cancelled or the connection is lost
		}
		select {
		case s.messages <- []byte(message.Payload):
		case <-ctx.Done():
			return
		}
	}
}

func (s *subscription) Messages() <-chan []byte { return s.messages }
func (s *subscription) Close() error            { return s.pubsub.Close() }
