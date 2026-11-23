// Package pgtest starts one PostgreSQL container per test binary and hands
// every test its own freshly migrated database, so tests can run in parallel.
package pgtest

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/okarabudka/go-architecture/internal/platform/postgres"
)

// Image is the PostgreSQL image used in tests; keep it in line with docker-compose.yml.
const Image = "postgres:17-alpine"

var (
	once     sync.Once
	adminURL string
	startErr error
	dbSeq    atomic.Int64
)

// New returns a pool connected to a new database with migrations applied.
// It skips the test in -short mode.
func New(t *testing.T, migrations fs.FS) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: needs Docker, skipped with -short")
	}
	ctx := t.Context()

	once.Do(func() {
		// The container lives as long as the test binary; the testcontainers reaper removes it afterwards.
		c, err := tcpostgres.Run(context.Background(), Image,
			tcpostgres.WithDatabase("postgres"),
			tcpostgres.WithUsername("test"),
			tcpostgres.WithPassword("test"),
			tcpostgres.BasicWaitStrategies(),
		)
		if err != nil {
			startErr = err
			return
		}
		adminURL, startErr = c.ConnectionString(context.Background(), "sslmode=disable")
	})
	if startErr != nil {
		t.Fatalf("pgtest: start container: %v", startErr)
	}

	admin, err := postgres.Open(ctx, adminURL)
	if err != nil {
		t.Fatalf("pgtest: %v", err)
	}
	defer admin.Close()

	name := fmt.Sprintf("test_%d", dbSeq.Add(1))
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("pgtest: create database: %v", err)
	}

	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatalf("pgtest: %v", err)
	}
	u.Path = "/" + name
	pool, err := postgres.Open(ctx, u.String())
	if err != nil {
		t.Fatalf("pgtest: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := postgres.Migrate(ctx, pool, migrations); err != nil {
		t.Fatalf("pgtest: %v", err)
	}
	return pool
}
