-- +goose Up

-- Write model: the state commands load, check and change.
CREATE TABLE members (
    id              uuid PRIMARY KEY,
    name            text   NOT NULL,
    fees_owed_cents bigint NOT NULL CHECK (fees_owed_cents >= 0),
    active_loans    int    NOT NULL CHECK (active_loans >= 0)
);

CREATE TABLE books (
    id      uuid PRIMARY KEY,
    title   text    NOT NULL,
    author  text    NOT NULL,
    on_loan boolean NOT NULL
);

CREATE TABLE loans (
    id          uuid PRIMARY KEY,
    member_id   uuid        NOT NULL REFERENCES members (id),
    book_id     uuid        NOT NULL REFERENCES books (id),
    borrowed_at timestamptz NOT NULL,
    due_at      timestamptz NOT NULL,
    returned_at timestamptz,
    fee_cents   bigint      NOT NULL CHECK (fee_cents >= 0)
);

CREATE UNIQUE INDEX loans_one_open_loan_per_book ON loans (book_id) WHERE returned_at IS NULL;

-- Transactional outbox: events are written in the same transaction as the
-- state change and published afterwards by the relay.
CREATE TABLE outbox (
    id           bigserial PRIMARY KEY,
    event_id     uuid        NOT NULL UNIQUE,
    event_type   text        NOT NULL,
    payload      jsonb       NOT NULL,
    occurred_at  timestamptz NOT NULL,
    published_at timestamptz
);

CREATE INDEX outbox_unpublished_idx ON outbox (id) WHERE published_at IS NULL;

-- Read model: denormalised views shaped for the queries, built only from events.
CREATE TABLE member_view (
    id              uuid PRIMARY KEY,
    name            text   NOT NULL,
    fees_owed_cents bigint NOT NULL,
    active_loans    int    NOT NULL,
    total_loans     int    NOT NULL
);

CREATE TABLE book_view (
    id          uuid PRIMARY KEY,
    title       text    NOT NULL,
    author      text    NOT NULL,
    available   boolean NOT NULL,
    times_lent  int     NOT NULL
);

CREATE TABLE loan_view (
    id          uuid PRIMARY KEY,
    member_id   uuid        NOT NULL,
    book_id     uuid        NOT NULL,
    book_title  text        NOT NULL,
    borrowed_at timestamptz NOT NULL,
    due_at      timestamptz NOT NULL,
    returned_at timestamptz,
    fee_cents   bigint      NOT NULL
);

CREATE INDEX loan_view_member_id_idx ON loan_view (member_id, borrowed_at);

-- Delivery is at least once; the projector skips events it has already applied.
CREATE TABLE processed_events (
    event_id     uuid PRIMARY KEY,
    processed_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE processed_events;
DROP TABLE loan_view;
DROP TABLE book_view;
DROP TABLE member_view;
DROP TABLE outbox;
DROP TABLE loans;
DROP TABLE books;
DROP TABLE members;
