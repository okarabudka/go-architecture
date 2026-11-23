package memory_test

import (
	"testing"

	"github.com/okarabudka/go-architecture/hexagonal/internal/adapter/memory"
	"github.com/okarabudka/go-architecture/hexagonal/internal/adapter/storetest"
	"github.com/okarabudka/go-architecture/hexagonal/internal/app"
)

func TestStoreContract(t *testing.T) {
	storetest.Run(t, func(*testing.T) app.Store { return memory.New() })
}
