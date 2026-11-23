// Package repository is the data access layer of the layered service: one
// method per query, no rules.
package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/okarabudka/go-architecture/internal/platform/postgres"
	"github.com/okarabudka/go-architecture/layered/internal/model"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Repository reads and writes members, books and loans.
type Repository struct {
	pool *pgxpool.Pool
	db   querier
}

// New returns a Repository on pool.
func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool, db: pool}
}

// InTx runs fn with a Repository bound to one transaction.
func (r *Repository) InTx(ctx context.Context, fn func(*Repository) error) error {
	return postgres.InTx(ctx, r.pool, func(tx pgx.Tx) error {
		return fn(&Repository{pool: r.pool, db: tx})
	})
}

// CreateMember inserts m.
func (r *Repository) CreateMember(ctx context.Context, m model.Member) error {
	_, err := r.db.Exec(ctx, `INSERT INTO members (id, name, fees_owed_cents) VALUES ($1, $2, $3)`,
		m.ID, m.Name, m.FeesOwedCents)
	return wrap("create member", err)
}

// GetMember returns the member with its number of open loans.
// lock takes a row lock until the end of the transaction.
func (r *Repository) GetMember(ctx context.Context, id string, lock bool) (model.Member, error) {
	q := `SELECT id, name, fees_owed_cents,
	             (SELECT count(*) FROM loans l WHERE l.member_id = m.id AND l.returned_at IS NULL)
	        FROM members m WHERE id = $1`
	if lock {
		q += " FOR UPDATE"
	}
	var m model.Member
	err := r.db.QueryRow(ctx, q, id).Scan(&m.ID, &m.Name, &m.FeesOwedCents, &m.ActiveLoans)
	return m, wrap("get member", err)
}

// UpdateMemberFees stores the fees a member owes.
func (r *Repository) UpdateMemberFees(ctx context.Context, id string, feesOwedCents int64) error {
	_, err := r.db.Exec(ctx, `UPDATE members SET fees_owed_cents = $2 WHERE id = $1`, id, feesOwedCents)
	return wrap("update member fees", err)
}

// CreateBook inserts b.
func (r *Repository) CreateBook(ctx context.Context, b model.Book) error {
	_, err := r.db.Exec(ctx, `INSERT INTO books (id, title, author, available) VALUES ($1, $2, $3, $4)`,
		b.ID, b.Title, b.Author, b.Available)
	return wrap("create book", err)
}

// GetBook returns a book; lock takes a row lock until the end of the transaction.
func (r *Repository) GetBook(ctx context.Context, id string, lock bool) (model.Book, error) {
	q := `SELECT id, title, author, available FROM books WHERE id = $1`
	if lock {
		q += " FOR UPDATE"
	}
	var b model.Book
	err := r.db.QueryRow(ctx, q, id).Scan(&b.ID, &b.Title, &b.Author, &b.Available)
	return b, wrap("get book", err)
}

// SetBookAvailable flips the availability flag.
func (r *Repository) SetBookAvailable(ctx context.Context, id string, available bool) error {
	_, err := r.db.Exec(ctx, `UPDATE books SET available = $2 WHERE id = $1`, id, available)
	return wrap("set book available", err)
}

// CreateLoan inserts l.
func (r *Repository) CreateLoan(ctx context.Context, l model.Loan) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO loans (id, member_id, book_id, borrowed_at, due_at) VALUES ($1, $2, $3, $4, $5)`,
		l.ID, l.MemberID, l.BookID, l.BorrowedAt, l.DueAt)
	return wrap("create loan", err)
}

const loanColumns = `id, member_id, book_id, borrowed_at, due_at, returned_at, fee_cents`

// GetLoan returns a loan; lock takes a row lock until the end of the transaction.
func (r *Repository) GetLoan(ctx context.Context, id string, lock bool) (model.Loan, error) {
	q := `SELECT ` + loanColumns + ` FROM loans WHERE id = $1`
	if lock {
		q += " FOR UPDATE"
	}
	rows, err := r.db.Query(ctx, q, id)
	if err != nil {
		return model.Loan{}, wrap("get loan", err)
	}
	l, err := pgx.CollectExactlyOneRow(rows, scanLoan)
	return l, wrap("get loan", err)
}

// CloseLoan stores the return time and fee.
func (r *Repository) CloseLoan(ctx context.Context, l model.Loan) error {
	_, err := r.db.Exec(ctx, `UPDATE loans SET returned_at = $2, fee_cents = $3 WHERE id = $1`,
		l.ID, l.ReturnedAt, l.FeeCents)
	return wrap("close loan", err)
}

// ListLoansByMember returns a member's loans, newest first.
func (r *Repository) ListLoansByMember(ctx context.Context, memberID string) ([]model.Loan, error) {
	rows, err := r.db.Query(ctx,
		`SELECT `+loanColumns+` FROM loans WHERE member_id = $1 ORDER BY borrowed_at DESC, id`, memberID)
	if err != nil {
		return nil, wrap("list loans", err)
	}
	loans, err := pgx.CollectRows(rows, scanLoan)
	return loans, wrap("list loans", err)
}

func scanLoan(row pgx.CollectableRow) (model.Loan, error) {
	var l model.Loan
	err := row.Scan(&l.ID, &l.MemberID, &l.BookID, &l.BorrowedAt, &l.DueAt, &l.ReturnedAt, &l.FeeCents)
	return l, err
}

func wrap(op string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	default:
		return fmt.Errorf("repository: %s: %w", op, err)
	}
}
