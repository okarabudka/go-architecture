// Package bus is an in-process publish/subscribe bus. It stands in for a
// broker such as NATS or Kafka: the outbox relay publishes to it and the
// projector subscribes, so swapping in a real broker touches only main.go.
package bus

import (
	"context"
	"fmt"
	"sync"

	"github.com/okarabudka/go-architecture/cqrs/internal/event"
)

// Handler consumes an event. Returning an error makes the publisher retry
// the event later, so handlers must be idempotent.
type Handler func(ctx context.Context, e event.Envelope) error

// Bus delivers every event to all subscribers, synchronously and in order.
type Bus struct {
	mu       sync.RWMutex
	handlers []Handler
}

// New returns an empty Bus.
func New() *Bus { return &Bus{} }

// Subscribe registers h for all events.
func (b *Bus) Subscribe(h Handler) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.handlers = append(b.handlers, h)
}

// Publish delivers e and returns the first handler error.
func (b *Bus) Publish(ctx context.Context, e event.Envelope) error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for i, h := range b.handlers {
		if err := h(ctx, e); err != nil {
			return fmt.Errorf("bus: subscriber %d on %s %s: %w", i, e.Type, e.ID, err)
		}
	}
	return nil
}
