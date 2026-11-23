# go-architecture

[![CI](https://github.com/okarabudka/go-architecture/actions/workflows/ci.yml/badge.svg)](https://github.com/okarabudka/go-architecture/actions/workflows/ci.yml)

One small business domain, library loans, implemented three times in Go: as a classic **layered** service, as a
**hexagonal** (ports and adapters) service and as a **CQRS** service with a transactional outbox. All three expose the
same HTTP API, run side by side against PostgreSQL and are tested the way each style allows, so you can compare them
use case by use case.

## Why it exists

It started in May 2024 as a Go learning project by a PHP backend developer: one Echo endpoint in a
`cmd`/`internal` layout. It has since been rebuilt to answer a question that comes up in every new service: which
structure is worth its cost here? Descriptions of architecture styles are easy to find; the same non-trivial use case
written in each of them, with tests, is not. This repository is that comparison, kept small enough to read in an
evening.

## The domain

A library lends single physical copies of books to members.

- A book is either on the shelf or on exactly one open loan.
- A member may borrow while they have fewer than **3** books at home and **no unpaid fees**.
- A loan lasts **14 days**. A late return costs **50 cents per started day**, capped at **20.00**, added to the
  member's fees.
- Members pay fees in part or in full, never more than they owe.

Borrowing and returning each change two aggregates, the member and the book, plus the loan, and must be atomic: two
members borrowing the last copy at the same moment must not both get it. Every implementation has a test for exactly
that race against PostgreSQL.

### API

The same routes in every service. IDs are UUIDs, money is in cents, errors are `{"error": "..."}`.

| Method | Path                       | Body                                | Layered / hexagonal | CQRS                  |
|--------|----------------------------|-------------------------------------|---------------------|-----------------------|
| `POST` | `/members`                 | `{"name": "..."}`                   | 201 member          | 201 `{"id"}`          |
| `GET`  | `/members/{id}`            |                                     | 200 member          | 200 member view       |
| `GET`  | `/members/{id}/loans`      |                                     | 200 loans           | 200 loan views        |
| `POST` | `/members/{id}/payments`   | `{"amount_cents": 50}`              | 200 member          | 204                   |
| `POST` | `/books`                   | `{"title": "...", "author": "..."}` | 201 book            | 201 `{"id"}`          |
| `GET`  | `/books/{id}`              |                                     | 200 book            | 200 book view         |
| `POST` | `/loans`                   | `{"member_id": "...", "book_id": "..."}` | 201 loan       | 201 `{"id"}`          |
| `POST` | `/loans/{id}/return`       |                                     | 200 loan with fee   | 204                   |
| `GET`  | `/healthz`                 |                                     | 200                 | 200                   |

Status codes: 400 invalid input, 404 unknown ID (or a malformed one in the path), 409 a rule says no (book on loan, loan limit, unpaid
fees, already returned, overpayment).

## The styles compared

|                              | Layered                                                        | Hexagonal                                                                 | CQRS                                                                                     |
|------------------------------|----------------------------------------------------------------|---------------------------------------------------------------------------|------------------------------------------------------------------------------------------|
| **Dependency direction**     | Top down: handler → service → repository → database            | Inward: adapters → use cases → domain; the domain imports only the stdlib | Commands → write model + outbox; events → projector → views; queries → views only        |
| **Where the rules live**     | In the service, as functions over plain structs                | In domain entities with unexported fields (`Member`, `Book`, `Lend`)      | In the command package, as pure functions from state to new state                        |
| **Persistence boundary**     | The service calls the concrete repository                      | `app.Store` port, implemented by PostgreSQL and in-memory adapters        | `command.Store` port for writes; queries read SQL views directly                         |
| **Testability**              | Rules unit-tested; service and handler tests need PostgreSQL   | Domain and use cases tested in memory; one contract suite for both stores | Rules and command handlers with fakes; HTTP with fakes; the pipeline against PostgreSQL   |
| **Choose it when**           | CRUD-heavy services, small teams, rules that fit in a function | Rules worth protecting, several entry points or stores, long-lived code   | Reads and writes with different shapes or load, other services need the events           |
| **Trade-offs**               | Rules drift into handlers and SQL; models serve every layer    | More types and mapping code; indirection a CRUD service does not need     | Eventual consistency, an outbox and projector to operate, more moving parts per feature  |

What to look at first: the borrow use case in each style.

- Layered: [`layered/internal/service/service.go`](layered/internal/service/service.go), `Borrow`
- Hexagonal: [`hexagonal/internal/app/library.go`](hexagonal/internal/app/library.go), `Borrow`, and
  [`hexagonal/internal/domain/loan.go`](hexagonal/internal/domain/loan.go), `Lend`
- CQRS: [`cqrs/internal/command/handler.go`](cqrs/internal/command/handler.go), `Borrow`, and
  [`cqrs/internal/projection/projection.go`](cqrs/internal/projection/projection.go)

### Layered

```mermaid
flowchart TD
    client([HTTP client]) --> handler["handler<br/>decode request, encode JSON"]
    handler --> service["service<br/>validation and lending rules"]
    service --> repository["repository<br/>one method per query"]
    repository --> db[(PostgreSQL)]
    model["model<br/>plain structs with JSON tags"] -.- handler
    model -.- service
    model -.- repository
```

Each layer calls the one below it and nothing else. The `model` structs carry JSON tags and map one to one to columns,
so one change to a field can touch every layer. The service opens a transaction through the repository, locks the
member and the book, checks the rules and writes the loan. It is the fastest of the three to write and to read, and the
one where business rules leak most easily into handlers or SQL.

### Hexagonal

```mermaid
flowchart LR
    subgraph core [application core]
        direction TB
        app["app<br/>use cases + ports"] --> domain["domain<br/>entities and rules, stdlib only"]
    end
    http["adapter/httpapi<br/>driving"] --> app
    pg["adapter/postgres"] -. implements app.Store .-> app
    mem["adapter/memory"] -. implements app.Store .-> app
    main["main.go<br/>composition root"] --> http
    main --> pg
    main --> mem
```

The domain knows nothing about HTTP, SQL or JSON; entities keep their fields unexported and change only through
methods, so an invalid state cannot be built from outside. Use cases load entities through the `app.Store` port, let
the domain decide and save the result in one `Atomic` unit of work. `STORAGE=memory` swaps the PostgreSQL adapter for
the in-memory one without touching the core; Compose runs both variants (ports 8082 and 8084).

### CQRS

```mermaid
flowchart LR
    client([HTTP client])
    client -- POST --> commands["command handler<br/>rules"]
    commands -- "one transaction" --> write[("write tables<br/>+ outbox")]
    relay["outbox relay<br/>polls, at least once"] -- reads --> write
    relay --> bus["in-process bus"]
    bus --> projector["projector<br/>idempotent"]
    projector --> views[("member_view<br/>book_view<br/>loan_view")]
    client -- GET --> queries
    queries --> views
```

Commands load the write model, apply the rules and store the new state together with an event in the outbox, in one
transaction. A relay publishes the outbox to an in-process bus, standing in for NATS or Kafka, and a projector builds
denormalised views: loans carry the book title, members and books carry counters the write side does not keep.
Commands answer with an ID or 204; reads lag by about one poll interval (100 ms). See
[ADR 4](docs/adr/0004-cqrs-with-outbox-and-in-process-bus.md).

## How to use it

Requirements: Docker and make. Go is only needed to run a service without Docker.

```bash
make up      # builds the images, starts PostgreSQL and every service, waits until they run
make smoke   # runs the same lending scenario against every service with curl
make down
```

| Service                     | Port | Storage                 |
|-----------------------------|------|-------------------------|
| layered                     | 8081 | PostgreSQL, `layered`   |
| hexagonal                   | 8082 | PostgreSQL, `hexagonal` |
| cqrs                        | 8083 | PostgreSQL, `cqrs`      |
| hexagonal with `STORAGE=memory` | 8084 | in memory           |

Ports can be changed in `.env` (see `.env.example`). Run `make help` for all targets.

### Try it with curl

Pick a service and run the scenario; it works the same way against every port. Against CQRS (8083), a `GET`
right after a command can lag by one outbox poll (about 100 ms).

```bash
BASE=http://localhost:8081   # 8082 hexagonal, 8083 cqrs, 8084 hexagonal in memory

MEMBER=$(curl -s -X POST $BASE/members -d '{"name":"Ada Lovelace"}' | sed 's/.*"id":"\([^"]*\)".*/\1/')
BOOK=$(curl -s -X POST $BASE/books -d '{"title":"Dune","author":"Frank Herbert"}' | sed 's/.*"id":"\([^"]*\)".*/\1/')
LOAN=$(curl -s -X POST $BASE/loans -d "{\"member_id\":\"$MEMBER\",\"book_id\":\"$BOOK\"}" | sed 's/.*"id":"\([^"]*\)".*/\1/')

curl -s -X POST $BASE/loans -d "{\"member_id\":\"$MEMBER\",\"book_id\":\"$BOOK\"}"   # 409: already on loan
curl -s -X POST $BASE/loans/$LOAN/return
curl -s $BASE/members/$MEMBER/loans
curl -s -X POST $BASE/members/$MEMBER/payments -d '{"amount_cents":10}'          # 409: nothing owed
```

Against the hexagonal service (IDs shortened):

```text
$ curl -s -X POST localhost:8082/members -d '{"name":"Ada Lovelace"}'
{"id":"01a2097a-7400-…","name":"Ada Lovelace","fees_owed_cents":0,"active_loans":0}

$ curl -s -X POST localhost:8082/loans -d '{"member_id":"01a2097a-7400-…","book_id":"01a2097a-7412-…"}'
{"id":"01a2097a-741d-…","member_id":"01a2097a-7400-…","book_id":"01a2097a-7412-…","borrowed_at":"2026-11-23T17:35:49.789205Z","due_at":"2026-12-07T17:35:49.789205Z","fee_cents":0}

$ curl -s -X POST localhost:8082/loans -d '{"member_id":"01a2097a-7400-…","book_id":"01a2097a-7412-…"}'
{"error":"conflict: book is already on loan"}
```

The same steps against the CQRS service return only IDs from commands and richer views from queries:

```text
$ curl -s -X POST localhost:8083/members -d '{"name":"Ada Lovelace"}'
{"id":"01a2097a-7578-…"}

$ curl -s -i -X POST localhost:8083/loans/01a2097a-758e-…/return | head -1
HTTP/1.1 204 No Content

$ curl -s localhost:8083/members/01a2097a-7578-…
{"id":"01a2097a-7578-…","name":"Ada Lovelace","fees_owed_cents":0,"active_loans":0,"total_loans":1}

$ curl -s localhost:8083/members/01a2097a-7578-…/loans
[{"id":"01a2097a-758e-…","member_id":"01a2097a-7578-…","book_id":"01a2097a-7583-…","book_title":"Dune","borrowed_at":"2026-11-23T17:35:50.158872Z","due_at":"2026-12-07T17:35:50.158872Z","returned_at":"2026-11-23T17:35:50.181922Z","fee_cents":0}]
```

Overdue fees need a loan that is 14 days old, so they are shown in the tests, which move a fake clock, rather than with
curl.

### Run without Docker

Requirements: Go 1.27 and a PostgreSQL database per service.

```bash
DATABASE_URL=postgres://user:pass@localhost:5432/layered go run ./layered
STORAGE=memory HTTP_ADDR=:8084 go run ./hexagonal
```

### Configuration

| Variable               | Services          | Default    | Meaning                                         |
|------------------------|-------------------|------------|-------------------------------------------------|
| `HTTP_ADDR`            | all               | `:8080`    | listen address                                  |
| `LOG_LEVEL`            | all               | `info`     | `debug`, `info`, `warn` or `error`              |
| `SHUTDOWN_TIMEOUT`     | all               | `10s`      | how long open requests may finish on `SIGTERM`  |
| `DATABASE_URL`         | all with Postgres | required   | PostgreSQL connection string                    |
| `STORAGE`              | hexagonal         | `postgres` | `postgres` or `memory`                          |
| `OUTBOX_POLL_INTERVAL` | cqrs              | `100ms`    | how often the relay polls the outbox            |
| `OUTBOX_BATCH_SIZE`    | cqrs              | `100`      | events published per poll                       |

Every service applies its migrations on startup and logs one JSON line per request.

## Testing

```bash
make test        # all tests with -race, PostgreSQL via testcontainers (needs Docker)
make test-unit   # only the tests that need no Docker (go test -short)
make lint        # go vet and golangci-lint
```

| Style      | Rules                         | Use cases                                   | HTTP                                  | PostgreSQL                                         |
|------------|-------------------------------|---------------------------------------------|---------------------------------------|----------------------------------------------------|
| Layered    | table tests of rule functions | service tests against PostgreSQL            | `httptest` over the full stack        | service and handler tests, concurrent borrows     |
| Hexagonal  | table tests of the domain     | use cases with the in-memory store, fake clock | `httptest` with the in-memory store | contract suite shared with the in-memory adapter, concurrent borrows |
| CQRS       | table tests of the decisions  | command handler with a fake store           | `httptest` with fake commands/queries | command → outbox → bus → projector → query, redelivery, retry after a failed publish |

The table is the comparison in short: the further the rules are from the database, the more of them can be tested
without one. Integration tests give every test its own database in one container per package, so they run in
parallel. CI runs vet, golangci-lint, the race-enabled tests, a Compose smoke test against all services and a gitleaks
scan; Dependabot keeps modules, actions and base images current.

## Repository layout

```
layered/                     main.go, migrations, internal/{handler,service,repository,model}
hexagonal/                   main.go, migrations, internal/domain, internal/app,
                             internal/adapter/{httpapi,postgres,memory,storetest}
cqrs/                        main.go, migrations, internal/{command,command/pgstore,event,outbox,bus,projection,query,httpapi}
internal/platform/           shared plumbing: config, web (JSON, logging, server), postgres, pgtest
deploy/postgres/init.sql     one database per service
docs/adr/                    architecture decision records
scripts/smoke.sh             curl scenario used by make smoke and CI
Dockerfile                   one multi-stage, distroless image, SERVICE build argument
```

## Decisions

1. [One domain, three styles, one module](docs/adr/0001-one-domain-three-styles.md)
2. [Standard library HTTP, slog and environment configuration](docs/adr/0002-standard-library-http-and-env-config.md)
3. [Plain pgx, embedded goose migrations, one database per service](docs/adr/0003-plain-pgx-and-embedded-migrations.md)
4. [CQRS with a state-stored write model, a transactional outbox and an in-process bus](docs/adr/0004-cqrs-with-outbox-and-in-process-bus.md)
5. [Integration tests with testcontainers](docs/adr/0005-integration-tests-with-testcontainers.md)

## Status

Maintained.

## License

MIT, see [LICENSE](LICENSE).
