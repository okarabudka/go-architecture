package postgres_test

import (
	"testing"

	"github.com/okarabudka/go-architecture/hexagonal/internal/adapter/postgres"
	"github.com/okarabudka/go-architecture/hexagonal/internal/adapter/storetest"
	"github.com/okarabudka/go-architecture/hexagonal/internal/app"
	"github.com/okarabudka/go-architecture/hexagonal/migrations"
	"github.com/okarabudka/go-architecture/internal/platform/pgtest"
)

func TestStoreContract(t *testing.T) {
	storetest.Run(t, func(t *testing.T) app.Store {
		return postgres.New(pgtest.New(t, migrations.FS))
	})
}
