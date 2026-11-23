# 2. Standard library HTTP, slog and environment configuration

Status: accepted

## Context

The styles should differ in structure, not in frameworks. A router or config library would add API surface that has
nothing to do with the comparison.

## Decision

- Routing with `net/http` method and wildcard patterns (`POST /loans/{id}/return`), logging with `log/slog` (JSON to
  stdout), shutdown with `signal.NotifyContext` and `http.Server.Shutdown`.
- Configuration only from environment variables through a small typed loader that collects every problem and reports
  them together. No config files: the services run in containers, and twelve-factor style env is what Compose and
  Kubernetes provide.
- Go 1.27, the current release. Go 1.25 is out of support, and the current versions of pgx's, goose's and
  testcontainers' dependencies require Go 1.26 or newer.

## Consequences

- No third-party HTTP or config dependencies. The only runtime dependencies are pgx, goose and uuid.
- Path parameters are validated by hand (`web.ValidID`); malformed IDs answer 404 before reaching the database.
