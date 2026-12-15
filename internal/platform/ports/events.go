package ports

import "context"

// EventPublisher sends an encoded event to every API instance (ADR-0123).
type EventPublisher interface {
	Publish(ctx context.Context, payload []byte) error
}

// Subscription is the stream of encoded events that one subscription gets. Messages is closed when the
// subscription ends or is lost.
type Subscription interface {
	Messages() <-chan []byte
	Close() error
}

// EventSubscriber subscribes to the events of all the processes. It returns once the subscription works.
type EventSubscriber interface {
	Subscribe(ctx context.Context) (Subscription, error)
}
