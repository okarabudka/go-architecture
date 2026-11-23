-- +goose Up
CREATE TABLE members (
    id              uuid PRIMARY KEY,
    name            text   NOT NULL,
    fees_owed_cents bigint NOT NULL DEFAULT 0 CHECK (fees_owed_cents >= 0)
);

CREATE TABLE books (
    id        uuid PRIMARY KEY,
    title     text    NOT NULL,
    author    text    NOT NULL,
    available boolean NOT NULL DEFAULT true
);

CREATE TABLE loans (
    id          uuid PRIMARY KEY,
    member_id   uuid        NOT NULL REFERENCES members (id),
    book_id     uuid        NOT NULL REFERENCES books (id),
    borrowed_at timestamptz NOT NULL,
    due_at      timestamptz NOT NULL,
    returned_at timestamptz,
    fee_cents   bigint      NOT NULL DEFAULT 0 CHECK (fee_cents >= 0)
);

CREATE INDEX loans_member_id_idx ON loans (member_id, borrowed_at);
-- Last line of defence: a book can be on one open loan only.
CREATE UNIQUE INDEX loans_one_open_loan_per_book ON loans (book_id) WHERE returned_at IS NULL;

-- +goose Down
DROP TABLE loans;
DROP TABLE books;
DROP TABLE members;
