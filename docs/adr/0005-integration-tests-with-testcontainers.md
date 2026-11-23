# 5. Integration tests with testcontainers

Status: accepted

## Context

SQL, locking and transactions are where the styles' persistence code can go wrong, and an in-memory fake cannot prove
them. Tests must stay fast, parallel and free of shared state.

## Decision

- `internal/platform/pgtest` starts one PostgreSQL container per test binary with testcontainers-go and gives every
  test its own freshly migrated database, so tests run in parallel.
- Integration tests skip themselves with `go test -short`; `make test-unit` runs that set without Docker.
- The hexagonal store adapters share one contract suite (`storetest`), run against both the in-memory and the
  PostgreSQL adapter, including a concurrent-borrow test.
- Time is injected as a function, so overdue fees are tested without waiting.

## Consequences

- `make test` needs Docker; it runs the Go container with the Docker socket and host networking.
- The first run pulls the PostgreSQL and reaper images.
