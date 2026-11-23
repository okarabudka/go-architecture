// Package query is the read side: it answers from the denormalised views
// and never touches the write model. Results can lag the last command by one
// outbox poll interval.
package query

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is returned for IDs the read model does not know (yet).
var ErrNotFound = errors.New("not found")

// Member is a member as the API shows it.
type Member struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	FeesOwedCents int64  `json:"fees_owed_cents"`
	ActiveLoans   int    `json:"active_loans"`
	TotalLoans    int    `json:"total_loans"`
}

// Book is a book as the API shows it.
type Book struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Author    string `json:"author"`
	Available bool   `json:"available"`
	TimesLent int    `json:"times_lent"`
}

// Loan is a loan with the book title copied in, so listing needs no join.
type Loan struct {
	ID         string     `json:"id"`
	MemberID   string     `json:"member_id"`
	BookID     string     `json:"book_id"`
	BookTitle  string     `json:"book_title"`
	BorrowedAt time.Time  `json:"borrowed_at"`
	DueAt      time.Time  `json:"due_at"`
	ReturnedAt *time.Time `json:"returned_at,omitempty"`
	FeeCents   int64      `json:"fee_cents"`
}

// Queries reads the views.
type Queries struct {
	pool *pgxpool.Pool
}

// New returns Queries on pool.
func New(pool *pgxpool.Pool) *Queries {
	return &Queries{pool: pool}
}

// Member returns one member.
func (q *Queries) Member(ctx context.Context, id string) (Member, error) {
	rows, err := q.pool.Query(ctx,
		`SELECT id, name, fees_owed_cents, active_loans, total_loans FROM member_view WHERE id = $1`, id)
	if err != nil {
		return Member{}, fmt.Errorf("query: member: %w", err)
	}
	m, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Member])
	return m, notFound("member", err)
}

// Book returns one book.
func (q *Queries) Book(ctx context.Context, id string) (Book, error) {
	rows, err := q.pool.Query(ctx,
		`SELECT id, title, author, available, times_lent FROM book_view WHERE id = $1`, id)
	if err != nil {
		return Book{}, fmt.Errorf("query: book: %w", err)
	}
	b, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Book])
	return b, notFound("book", err)
}

// MemberLoans lists a member's loans, newest first.
func (q *Queries) MemberLoans(ctx context.Context, memberID string) ([]Loan, error) {
	if _, err := q.Member(ctx, memberID); err != nil {
		return nil, err
	}
	rows, err := q.pool.Query(ctx, `
		SELECT id, member_id, book_id, book_title, borrowed_at, due_at, returned_at, fee_cents
		  FROM loan_view WHERE member_id = $1 ORDER BY borrowed_at DESC, id`, memberID)
	if err != nil {
		return nil, fmt.Errorf("query: loans: %w", err)
	}
	loans, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Loan])
	if err != nil {
		return nil, fmt.Errorf("query: loans: %w", err)
	}
	return loans, nil
}

func notFound(what string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("%w: %s", ErrNotFound, what)
	default:
		return fmt.Errorf("query: %s: %w", what, err)
	}
}
