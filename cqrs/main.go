// Command cqrs runs the library service with separated commands and queries:
// commands write state and an outbox in one transaction, a relay publishes
// the outbox to an in-process bus, and a projector builds the read model.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/okarabudka/go-architecture/cqrs/internal/bus"
	"github.com/okarabudka/go-architecture/cqrs/internal/command"
	"github.com/okarabudka/go-architecture/cqrs/internal/command/pgstore"
	"github.com/okarabudka/go-architecture/cqrs/internal/event"
	"github.com/okarabudka/go-architecture/cqrs/internal/httpapi"
	"github.com/okarabudka/go-architecture/cqrs/internal/outbox"
	"github.com/okarabudka/go-architecture/cqrs/internal/projection"
	"github.com/okarabudka/go-architecture/cqrs/internal/query"
	"github.com/okarabudka/go-architecture/cqrs/migrations"
	"github.com/okarabudka/go-architecture/internal/platform/config"
	"github.com/okarabudka/go-architecture/internal/platform/postgres"
	"github.com/okarabudka/go-architecture/internal/platform/web"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "cqrs:", err)
		os.Exit(1)
	}
}

func run() error {
	env := config.NewLoader(os.LookupEnv)
	httpCfg := env.HTTP()
	databaseURL := env.Required("DATABASE_URL")
	pollInterval := env.Duration("OUTBOX_POLL_INTERVAL", 100*time.Millisecond)
	batchSize := env.Int("OUTBOX_BATCH_SIZE", 100)
	if err := env.Err(); err != nil {
		return fmt.Errorf("config: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := web.NewLogger(httpCfg.LogLevel).With("service", "cqrs")

	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool, migrations.FS); err != nil {
		return err
	}

	events := bus.New()
	events.Subscribe(func(ctx context.Context, e event.Envelope) error {
		log.InfoContext(ctx, "event", "id", e.ID, "type", e.Type)
		return nil
	})
	events.Subscribe(projection.New(pool).Handle)

	relay := outbox.NewRelay(pool, events, log, pollInterval, batchSize)
	var wg sync.WaitGroup
	wg.Go(func() { relay.Run(ctx) })

	newID := func() string { return uuid.Must(uuid.NewV7()).String() }
	commands := command.NewHandler(pgstore.New(pool), time.Now, newID)
	api := httpapi.New(commands, query.New(pool), log)
	err = web.Serve(ctx, log, httpCfg.Addr, api, httpCfg.ShutdownTimeout)
	stop() // also ends the relay when the server failed on its own
	wg.Wait()
	return err
}
