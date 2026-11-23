# 3. Plain pgx, embedded goose migrations, one database per service

Status: accepted

## Context

Each style needs PostgreSQL access. Options were an ORM, sqlc-generated code or hand-written pgx queries. Migrations
can run from a separate container or from the service itself.

## Decision

- Hand-written SQL with pgx v5. The repositories are short, and in the hexagonal and CQRS services the mapping from rows
  to domain types is exactly the code an adapter is supposed to contain. sqlc would add a generation step and generated
  types that the domain must not see anyway.
- Rows that a use case changes are read with `SELECT ... FOR UPDATE` inside the transaction; a partial unique index
  (`one open loan per book`) is the last line of defence.
- Migrations are goose SQL files embedded with `embed.FS` and applied at startup through goose's provider API.
- One database per service (`layered`, `hexagonal`, `cqrs`), created by `deploy/postgres/init.sql`.

## Consequences

- No extra tooling; queries are visible where they are used.
- Applying migrations at startup is fine for one replica. With several replicas a migration job (or goose's session
  locking) would be the next step.
