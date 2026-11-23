# 4. CQRS with a state-stored write model, a transactional outbox and an in-process bus

Status: accepted

## Context

CQRS separates the model that enforces rules from the model that answers reads. The read model is built from events,
which raises two questions: how to publish events reliably, and what carries them.

## Decision

- The write model stores current state in tables, not an event log: no event sourcing. Events are integration events
  derived from each state change.
- Every command writes its state change and its event to the `outbox` table in one transaction, so an event exists if
  and only if the change committed.
- A relay polls the outbox (`FOR UPDATE SKIP LOCKED`, in id order), publishes each event and marks it published.
  Delivery is at least once.
- The bus is in-process (`cqrs/internal/bus`). It stands where NATS or Kafka would; the relay and the projector only see
  the `Publisher` interface and a handler function.
- The projector applies each event in its own transaction together with a `processed_events` row, so redelivered
  events are skipped.
- Commands answer with an ID or `204 No Content`; all reads come from the views.

## Consequences

- Reads lag writes by about one poll interval (`OUTBOX_POLL_INTERVAL`, 100 ms by default). A client that writes and
  then reads must tolerate a short 404 or stale value; the smoke test retries.
- The read model can be rebuilt by truncating the views and `processed_events` and resetting `published_at`.
- Read and write model share one database to keep the setup small; moving the views elsewhere changes only the
  projector and the queries.
- A broker was not added: it would show the same pattern with more moving parts in `make up`.
