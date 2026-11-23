// Command hexagonal runs the library service in the ports-and-adapters
// style. STORAGE=postgres (default) or STORAGE=memory selects the driven adapter.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/okarabudka/go-architecture/hexagonal/internal/adapter/httpapi"
	"github.com/okarabudka/go-architecture/hexagonal/internal/adapter/memory"
	pgadapter "github.com/okarabudka/go-architecture/hexagonal/internal/adapter/postgres"
	"github.com/okarabudka/go-architecture/hexagonal/internal/app"
	"github.com/okarabudka/go-architecture/hexagonal/migrations"
	"github.com/okarabudka/go-architecture/internal/platform/config"
	"github.com/okarabudka/go-architecture/internal/platform/postgres"
	"github.com/okarabudka/go-architecture/internal/platform/web"
)

const (
	storagePostgres = "postgres"
	storageMemory   = "memory"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "hexagonal:", err)
		os.Exit(1)
	}
}

func run() error {
	env := config.NewLoader(os.LookupEnv)
	httpCfg := env.HTTP()
	storage := env.OneOf("STORAGE", storagePostgres, storagePostgres, storageMemory)
	var databaseURL string
	if storage == storagePostgres {
		databaseURL = env.Required("DATABASE_URL")
	}
	if err := env.Err(); err != nil {
		return fmt.Errorf("config: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := web.NewLogger(httpCfg.LogLevel).With("service", "hexagonal", "storage", storage)

	// The composition root is the only place that knows every adapter.
	var store app.Store = memory.New()
	if storage == storagePostgres {
		pool, err := postgres.Open(ctx, databaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		if err := postgres.Migrate(ctx, pool, migrations.FS); err != nil {
			return err
		}
		store = pgadapter.New(pool)
	}

	lib := app.New(store, time.Now, func() string { return uuid.Must(uuid.NewV7()).String() })
	return web.Serve(ctx, log, httpCfg.Addr, httpapi.New(lib, log), httpCfg.ShutdownTimeout)
}
