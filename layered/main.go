// Command layered runs the library service in the classic layered style:
// handler -> service -> repository.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/okarabudka/go-architecture/internal/platform/config"
	"github.com/okarabudka/go-architecture/internal/platform/postgres"
	"github.com/okarabudka/go-architecture/internal/platform/web"
	"github.com/okarabudka/go-architecture/layered/internal/handler"
	"github.com/okarabudka/go-architecture/layered/internal/repository"
	"github.com/okarabudka/go-architecture/layered/internal/service"
	"github.com/okarabudka/go-architecture/layered/migrations"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "layered:", err)
		os.Exit(1)
	}
}

func run() error {
	env := config.NewLoader(os.LookupEnv)
	httpCfg := env.HTTP()
	databaseURL := env.Required("DATABASE_URL")
	if err := env.Err(); err != nil {
		return fmt.Errorf("config: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := web.NewLogger(httpCfg.LogLevel).With("service", "layered")

	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool, migrations.FS); err != nil {
		return err
	}

	svc := service.New(repository.New(pool), time.Now)
	return web.Serve(ctx, log, httpCfg.Addr, handler.New(svc, log), httpCfg.ShutdownTimeout)
}
