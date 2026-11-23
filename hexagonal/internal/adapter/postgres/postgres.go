// Package postgres is the driven adapter that implements app.Store with pgx.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/okarabudka/go-architecture/hexagonal/internal/app"
	"github.com/okarabudka/go-architecture/hexagonal/internal/domain"
	"github.com/okarabudka/go-architecture/internal/platform/postgres"
)

type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Store implements app.Store.
type Store struct {
	pool *pgxpool.Pool
	repos
}

var _ app.Store = (*Store)(nil)

// New returns a Store on pool.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, repos: repos{db: pool}}
}

// Atomic runs fn in a transaction; every Get inside it locks the row.
func (s *Store) Atomic(ctx context.Context, fn func(app.Repositories) error) error {
	return postgres.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		return fn(repos{db: tx, lock: true})
	})
}

type repos struct {
	db   querier
	lock bool
}

func (r repos) Members() app.Members { return members(r) }
func (r repos) Books() app.Books     { return books(r) }
func (r repos) Loans() app.Loans     { return loans(r) }

func (r repos) forUpdate(q string) string {
	if r.lock {
		return q + " FOR UPDATE"
	}
	return q
}

type members repos

func (r members) Get(ctx context.Context, id domain.MemberID) (*domain.Member, error) {
	var (
		name   string
		fees   int64
		active int
	)
	err := r.db.QueryRow(ctx, repos(r).forUpdate(
		`SELECT name, fees_owed_cents, active_loans FROM members WHERE id = $1`), id).
		Scan(&name, &fees, &active)
	if err != nil {
		return nil, wrap("get member", err, domain.ErrMemberNotFound)
	}
	return domain.RestoreMember(id, name, domain.Cents(fees), active), nil
}

func (r members) Save(ctx context.Context, m *domain.Member) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO members (id, name, fees_owed_cents, active_loans) VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE
		   SET name = excluded.name, fees_owed_cents = excluded.fees_owed_cents, active_loans = excluded.active_loans`,
		m.ID(), m.Name(), int64(m.FeesOwed()), m.ActiveLoans())
	return wrap("save member", err, nil)
}

type books repos

func (r books) Get(ctx context.Context, id domain.BookID) (*domain.Book, error) {
	var (
		title, author string
		onLoan        bool
	)
	err := r.db.QueryRow(ctx, repos(r).forUpdate(
		`SELECT title, author, on_loan FROM books WHERE id = $1`), id).
		Scan(&title, &author, &onLoan)
	if err != nil {
		return nil, wrap("get book", err, domain.ErrBookNotFound)
	}
	return domain.RestoreBook(id, title, author, onLoan), nil
}

func (r books) Save(ctx context.Context, b *domain.Book) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO books (id, title, author, on_loan) VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE SET title = excluded.title, author = excluded.author, on_loan = excluded.on_loan`,
		b.ID(), b.Title(), b.Author(), !b.Available())
	return wrap("save book", err, nil)
}

type loans repos

const loanColumns = `id, member_id, book_id, borrowed_at, due_at, returned_at, fee_cents`

func (r loans) Get(ctx context.Context, id domain.LoanID) (*domain.Loan, error) {
	rows, err := r.db.Query(ctx, repos(r).forUpdate(`SELECT `+loanColumns+` FROM loans WHERE id = $1`), id)
	if err != nil {
		return nil, wrap("get loan", err, domain.ErrLoanNotFound)
	}
	l, err := pgx.CollectExactlyOneRow(rows, scanLoan)
	return l, wrap("get loan", err, domain.ErrLoanNotFound)
}

func (r loans) Save(ctx context.Context, l *domain.Loan) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO loans (`+loanColumns+`) VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (id) DO UPDATE SET returned_at = excluded.returned_at, fee_cents = excluded.fee_cents`,
		l.ID(), l.MemberID(), l.BookID(), l.BorrowedAt(), l.DueAt(), l.ReturnedAt(), int64(l.Fee()))
	return wrap("save loan", err, nil)
}

func (r loans) ListByMember(ctx context.Context, id domain.MemberID) ([]*domain.Loan, error) {
	rows, err := r.db.Query(ctx,
		`SELECT `+loanColumns+` FROM loans WHERE member_id = $1 ORDER BY borrowed_at DESC, id`, id)
	if err != nil {
		return nil, wrap("list loans", err, nil)
	}
	list, err := pgx.CollectRows(rows, scanLoan)
	return list, wrap("list loans", err, nil)
}

func scanLoan(row pgx.CollectableRow) (*domain.Loan, error) {
	var (
		id, memberID, bookID string
		borrowedAt, dueAt    time.Time
		returnedAt           *time.Time
		fee                  int64
	)
	if err := row.Scan(&id, &memberID, &bookID, &borrowedAt, &dueAt, &returnedAt, &fee); err != nil {
		return nil, err
	}
	return domain.RestoreLoan(domain.LoanID(id), domain.MemberID(memberID), domain.BookID(bookID),
		borrowedAt, dueAt, returnedAt, domain.Cents(fee)), nil
}

// wrap maps pgx.ErrNoRows to notFound and adds context to everything else.
func wrap(op string, err, notFound error) error {
	switch {
	case err == nil:
		return nil
	case notFound != nil && errors.Is(err, pgx.ErrNoRows):
		return notFound
	default:
		return fmt.Errorf("postgres: %s: %w", op, err)
	}
}
