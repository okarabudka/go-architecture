# 1. One domain, three styles, one module

Status: accepted

## Context

Architecture styles are easy to describe and hard to compare: most examples use a different domain for each style, or
a domain so small that every style looks the same. The repository should let a reader put the same use case side by
side in three styles and see what changes.

## Decision

- One domain, library loans, small enough to read in an evening but with real invariants: a copy is on one loan at a
  time, a member has at most three loans and no unpaid fees to borrow, a late return charges a capped fee. Borrowing and
  returning change two aggregates (member and book) and must be atomic.
- Three services with the same HTTP API: `layered/`, `hexagonal/`, `cqrs/`. Each has its own `internal/` tree, so Go's
  visibility rules stop one style from importing another.
- Only style-neutral plumbing is shared, in `internal/platform/`: env config, JSON and logging helpers, the HTTP server
  with graceful shutdown, pgx/goose helpers and the test database.
- The lending rules are written three times on purpose, once in the shape each style gives them.

## Consequences

- Duplication of the rules is the point of the repository, not an accident; a change to a rule touches three places.
- One `go.mod` keeps dependency updates, linting and CI in one place.
- A gRPC adapter for the hexagonal service was left out: it would show the same thing as the in-memory adapter (another
  adapter, no change to the core) at the cost of generated code.
