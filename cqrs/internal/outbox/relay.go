// Package outbox publishes the events the command side wrote to the outbox
// table. Delivery is at least once: an event is marked published only after
// the publisher accepted it.
package outbox

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/okarabudka/go-architecture/cqrs/internal/event"
	"github.com/okarabudka/go-architecture/internal/platform/postgres"
)

// Publisher hands an event to the outside world.
type Publisher interface {
	Publish(ctx context.Context, e event.Envelope) error
}

// Relay polls the outbox and publishes new events in insertion order.
type Relay struct {
	pool      *pgxpool.Pool
	publisher Publisher
	log       *slog.Logger
	interval  time.Duration
	batchSize int
}

// NewRelay returns a Relay that polls every interval for up to batchSize events.
func NewRelay(pool *pgxpool.Pool, publisher Publisher, log *slog.Logger, interval time.Duration, batchSize int) *Relay {
	return &Relay{pool: pool, publisher: publisher, log: log, interval: interval, batchSize: batchSize}
}

// Run publishes until ctx is cancelled. Failures are logged and retried on
// the next tick; a full batch is followed immediately by the next one.
func (r *Relay) Run(ctx context.Context) {
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		n, err := r.PublishBatch(ctx)
		if err != nil && ctx.Err() == nil {
			r.log.ErrorContext(ctx, "outbox relay failed", "error", err)
		}
		if n == r.batchSize && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// PublishBatch publishes up to batchSize unpublished events and returns how
// many it published. It stops at the first failure and keeps the progress
// made so far. SKIP LOCKED lets several relays share the table, at the cost
// of global ordering between them.
func (r *Relay) PublishBatch(ctx context.Context) (int, error) {
	var published int
	var publishErr error
	err := postgres.InTx(ctx, r.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, event_id, event_type, payload, occurred_at FROM outbox
			 WHERE published_at IS NULL ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED`, r.batchSize)
		if err != nil {
			return fmt.Errorf("outbox: select: %w", err)
		}
		type row struct {
			id int64
			e  event.Envelope
		}
		batch, err := pgx.CollectRows(rows, func(cr pgx.CollectableRow) (row, error) {
			var x row
			var typ string
			err := cr.Scan(&x.id, &x.e.ID, &typ, &x.e.Payload, &x.e.OccurredAt)
			x.e.Type = event.Type(typ)
			return x, err
		})
		if err != nil {
			return fmt.Errorf("outbox: scan: %w", err)
		}

		done := make([]int64, 0, len(batch))
		for _, x := range batch {
			if publishErr = r.publisher.Publish(ctx, x.e); publishErr != nil {
				break
			}
			done = append(done, x.id)
		}
		if len(done) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE outbox SET published_at = now() WHERE id = ANY($1)`, done); err != nil {
				return fmt.Errorf("outbox: mark published: %w", err)
			}
		}
		published = len(done)
		return nil
	})
	if err != nil {
		return 0, err
	}
	if publishErr != nil {
		return published, fmt.Errorf("outbox: publish: %w", publishErr)
	}
	return published, nil
}
