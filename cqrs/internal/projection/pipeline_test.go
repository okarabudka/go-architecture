package projection_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/okarabudka/go-architecture/cqrs/internal/bus"
	"github.com/okarabudka/go-architecture/cqrs/internal/command"
	"github.com/okarabudka/go-architecture/cqrs/internal/command/pgstore"
	"github.com/okarabudka/go-architecture/cqrs/internal/event"
	"github.com/okarabudka/go-architecture/cqrs/internal/outbox"
	"github.com/okarabudka/go-architecture/cqrs/internal/projection"
	"github.com/okarabudka/go-architecture/cqrs/internal/query"
	"github.com/okarabudka/go-architecture/cqrs/migrations"
	"github.com/okarabudka/go-architecture/internal/platform/pgtest"
)

type pipeline struct {
	pool      *pgxpool.Pool
	commands  *command.Handler
	relay     *outbox.Relay
	queries   *query.Queries
	projector *projection.Projector
	now       time.Time
}

// newPipeline wires the real command side, outbox, bus, projector and
// queries; the relay is driven by hand instead of by its ticker.
func newPipeline(t *testing.T) *pipeline {
	t.Helper()
	t.Parallel()
	p := &pipeline{pool: pgtest.New(t, migrations.FS), now: time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)}
	p.projector = projection.New(p.pool)
	events := bus.New()
	events.Subscribe(p.projector.Handle)
	p.relay = outbox.NewRelay(p.pool, events, slog.New(slog.DiscardHandler), time.Hour, 100)
	p.commands = command.NewHandler(pgstore.New(p.pool), func() time.Time { return p.now }, uuid.NewString)
	p.queries = query.New(p.pool)
	return p
}

func (p *pipeline) flush(t *testing.T) int {
	t.Helper()
	n, err := p.relay.PublishBatch(context.Background())
	if err != nil {
		t.Fatalf("PublishBatch() = %v", err)
	}
	return n
}

func TestCommandsReachTheReadModelThroughTheOutbox(t *testing.T) {
	ctx := context.Background()
	p := newPipeline(t)

	memberID, err := p.commands.RegisterMember(ctx, "Ada")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.queries.Member(ctx, memberID); err == nil {
		t.Fatal("read model shows the member before the outbox was published")
	}

	bookID, err := p.commands.AddBook(ctx, "Dune", "Frank Herbert")
	if err != nil {
		t.Fatal(err)
	}
	loanID, err := p.commands.Borrow(ctx, memberID, bookID)
	if err != nil {
		t.Fatal(err)
	}
	p.now = p.now.Add(command.LoanPeriod + 2*24*time.Hour)
	if err := p.commands.Return(ctx, loanID); err != nil {
		t.Fatal(err)
	}

	if n := p.flush(t); n != 4 {
		t.Fatalf("published %d events, want 4", n)
	}
	if n := p.flush(t); n != 0 {
		t.Fatalf("published %d events on the second run, want 0", n)
	}

	m, err := p.queries.Member(ctx, memberID)
	if err != nil {
		t.Fatal(err)
	}
	if m.FeesOwedCents != 100 || m.ActiveLoans != 0 || m.TotalLoans != 1 {
		t.Errorf("member view = %+v", m)
	}
	b, err := p.queries.Book(ctx, bookID)
	if err != nil || !b.Available || b.TimesLent != 1 {
		t.Errorf("book view = %+v, %v", b, err)
	}
	loans, err := p.queries.MemberLoans(ctx, memberID)
	if err != nil || len(loans) != 1 || loans[0].BookTitle != "Dune" || loans[0].FeeCents != 100 || loans[0].ReturnedAt == nil {
		t.Errorf("loan view = %+v, %v", loans, err)
	}
}

func TestRedeliveredEventIsAppliedOnce(t *testing.T) {
	ctx := context.Background()
	p := newPipeline(t)
	memberID, err := p.commands.RegisterMember(ctx, "Ada")
	if err != nil {
		t.Fatal(err)
	}
	bookID, err := p.commands.AddBook(ctx, "Dune", "Frank Herbert")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.commands.Borrow(ctx, memberID, bookID); err != nil {
		t.Fatal(err)
	}
	p.flush(t)

	var e event.Envelope
	var typ string
	err = p.pool.QueryRow(ctx,
		`SELECT event_id, event_type, payload, occurred_at FROM outbox WHERE event_type = $1`,
		string(event.TypeBookLent)).Scan(&e.ID, &typ, &e.Payload, &e.OccurredAt)
	if err != nil {
		t.Fatal(err)
	}
	e.Type = event.Type(typ)

	if err := p.projector.Handle(ctx, e); err != nil {
		t.Fatalf("Handle() on redelivery = %v", err)
	}

	m, err := p.queries.Member(ctx, memberID)
	if err != nil || m.ActiveLoans != 1 || m.TotalLoans != 1 {
		t.Fatalf("member view after redelivery = %+v, %v", m, err)
	}
}

func TestFailedPublishIsRetried(t *testing.T) {
	ctx := context.Background()
	p := newPipeline(t)
	memberID, err := p.commands.RegisterMember(ctx, "Ada")
	if err != nil {
		t.Fatal(err)
	}

	failing := outbox.NewRelay(p.pool, publisherFunc(func(context.Context, event.Envelope) error {
		return context.DeadlineExceeded
	}), slog.New(slog.DiscardHandler), time.Hour, 100)
	if n, err := failing.PublishBatch(ctx); err == nil || n != 0 {
		t.Fatalf("PublishBatch() with failing publisher = %d, %v", n, err)
	}

	if n := p.flush(t); n != 1 {
		t.Fatalf("retry published %d events, want 1", n)
	}
	if _, err := p.queries.Member(ctx, memberID); err != nil {
		t.Fatalf("member after retry: %v", err)
	}
}

func TestConcurrentBorrowsLendABookOnce(t *testing.T) {
	ctx := context.Background()
	p := newPipeline(t)
	bookID, err := p.commands.AddBook(ctx, "Dune", "Frank Herbert")
	if err != nil {
		t.Fatal(err)
	}

	const borrowers = 5
	errs := make(chan error, borrowers)
	var wg sync.WaitGroup
	for range borrowers {
		memberID, err := p.commands.RegisterMember(ctx, "Reader")
		if err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			_, err := p.commands.Borrow(ctx, memberID, bookID)
			errs <- err
		})
	}
	wg.Wait()
	close(errs)

	var lent int
	for err := range errs {
		switch {
		case err == nil:
			lent++
		case !errors.Is(err, command.ErrConflict):
			t.Errorf("Borrow() = %v", err)
		}
	}
	if lent != 1 {
		t.Fatalf("book lent %d times, want 1", lent)
	}
}

type publisherFunc func(context.Context, event.Envelope) error

func (f publisherFunc) Publish(ctx context.Context, e event.Envelope) error { return f(ctx, e) }
