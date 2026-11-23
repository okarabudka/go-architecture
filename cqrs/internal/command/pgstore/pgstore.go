// Package pgstore implements the command side's Store on PostgreSQL. State
// changes and outbox rows are written in the same transaction.
package pgstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/okarabudka/go-architecture/cqrs/internal/command"
	"github.com/okarabudka/go-architecture/cqrs/internal/event"
	"github.com/okarabudka/go-architecture/internal/platform/postgres"
)

// Store implements command.Store.
type Store struct {
	pool *pgxpool.Pool
}

var _ command.Store = (*Store)(nil)

// New returns a Store on pool.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Atomic runs fn in one transaction.
func (s *Store) Atomic(ctx context.Context, fn func(command.Tx) error) error {
	return postgres.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		return fn(txStore{tx: tx})
	})
}

type txStore struct {
	tx pgx.Tx
}

func (t txStore) Member(ctx context.Context, id string) (command.Member, error) {
	m := command.Member{ID: id}
	err := t.tx.QueryRow(ctx,
		`SELECT name, fees_owed_cents, active_loans FROM members WHERE id = $1 FOR UPDATE`, id).
		Scan(&m.Name, &m.FeesOwedCents, &m.ActiveLoans)
	return m, wrap("member", err)
}

func (t txStore) SaveMember(ctx context.Context, m command.Member) error {
	_, err := t.tx.Exec(ctx, `
		INSERT INTO members (id, name, fees_owed_cents, active_loans) VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE
		   SET name = excluded.name, fees_owed_cents = excluded.fees_owed_cents, active_loans = excluded.active_loans`,
		m.ID, m.Name, m.FeesOwedCents, m.ActiveLoans)
	return wrap("save member", err)
}

func (t txStore) Book(ctx context.Context, id string) (command.Book, error) {
	b := command.Book{ID: id}
	err := t.tx.QueryRow(ctx, `SELECT title, author, on_loan FROM books WHERE id = $1 FOR UPDATE`, id).
		Scan(&b.Title, &b.Author, &b.OnLoan)
	return b, wrap("book", err)
}

func (t txStore) SaveBook(ctx context.Context, b command.Book) error {
	_, err := t.tx.Exec(ctx, `
		INSERT INTO books (id, title, author, on_loan) VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE SET title = excluded.title, author = excluded.author, on_loan = excluded.on_loan`,
		b.ID, b.Title, b.Author, b.OnLoan)
	return wrap("save book", err)
}

func (t txStore) Loan(ctx context.Context, id string) (command.Loan, error) {
	l := command.Loan{ID: id}
	err := t.tx.QueryRow(ctx, `
		SELECT member_id, book_id, borrowed_at, due_at, returned_at, fee_cents
		  FROM loans WHERE id = $1 FOR UPDATE`, id).
		Scan(&l.MemberID, &l.BookID, &l.BorrowedAt, &l.DueAt, &l.ReturnedAt, &l.FeeCents)
	return l, wrap("loan", err)
}

func (t txStore) SaveLoan(ctx context.Context, l command.Loan) error {
	_, err := t.tx.Exec(ctx, `
		INSERT INTO loans (id, member_id, book_id, borrowed_at, due_at, returned_at, fee_cents)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (id) DO UPDATE SET returned_at = excluded.returned_at, fee_cents = excluded.fee_cents`,
		l.ID, l.MemberID, l.BookID, l.BorrowedAt, l.DueAt, l.ReturnedAt, l.FeeCents)
	return wrap("save loan", err)
}

func (t txStore) Append(ctx context.Context, events ...event.Envelope) error {
	for _, e := range events {
		_, err := t.tx.Exec(ctx,
			`INSERT INTO outbox (event_id, event_type, payload, occurred_at) VALUES ($1, $2, $3, $4)`,
			e.ID, string(e.Type), []byte(e.Payload), e.OccurredAt)
		if err != nil {
			return wrap("append to outbox", err)
		}
	}
	return nil
}

func wrap(what string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("%w: %s", command.ErrNotFound, what)
	default:
		return fmt.Errorf("pgstore: %s: %w", what, err)
	}
}
