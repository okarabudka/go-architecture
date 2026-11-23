// Package projection builds the read model from events. Each event is
// applied in its own transaction together with a processed_events row, so a
// redelivered event changes nothing.
package projection

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/okarabudka/go-architecture/cqrs/internal/event"
	"github.com/okarabudka/go-architecture/internal/platform/postgres"
)

// Projector updates member_view, book_view and loan_view.
type Projector struct {
	pool *pgxpool.Pool
}

// New returns a Projector writing to pool.
func New(pool *pgxpool.Pool) *Projector {
	return &Projector{pool: pool}
}

// Handle applies e once; it has the signature of bus.Handler.
func (p *Projector) Handle(ctx context.Context, e event.Envelope) error {
	return postgres.InTx(ctx, p.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`INSERT INTO processed_events (event_id) VALUES ($1) ON CONFLICT DO NOTHING`, e.ID)
		if err != nil {
			return fmt.Errorf("projection: mark %s: %w", e.ID, err)
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		if err := apply(ctx, tx, e); err != nil {
			return fmt.Errorf("projection: apply %s %s: %w", e.Type, e.ID, err)
		}
		return nil
	})
}

func apply(ctx context.Context, tx pgx.Tx, e event.Envelope) error {
	switch e.Type {
	case event.TypeMemberRegistered:
		var p event.MemberRegistered
		if err := e.Decode(&p); err != nil {
			return err
		}
		return exec(ctx, tx, `
			INSERT INTO member_view (id, name, fees_owed_cents, active_loans, total_loans)
			VALUES ($1, $2, 0, 0, 0)`, p.MemberID, p.Name)

	case event.TypeFeesPaid:
		var p event.FeesPaid
		if err := e.Decode(&p); err != nil {
			return err
		}
		return exec(ctx, tx, `UPDATE member_view SET fees_owed_cents = fees_owed_cents - $2 WHERE id = $1`,
			p.MemberID, p.AmountCents)

	case event.TypeBookAdded:
		var p event.BookAdded
		if err := e.Decode(&p); err != nil {
			return err
		}
		return exec(ctx, tx, `
			INSERT INTO book_view (id, title, author, available, times_lent) VALUES ($1, $2, $3, true, 0)`,
			p.BookID, p.Title, p.Author)

	case event.TypeBookLent:
		var p event.BookLent
		if err := e.Decode(&p); err != nil {
			return err
		}
		if err := exec(ctx, tx, `
			INSERT INTO loan_view (id, member_id, book_id, book_title, borrowed_at, due_at, fee_cents)
			SELECT $1, $2, $3, title, $4, $5, 0 FROM book_view WHERE id = $3`,
			p.LoanID, p.MemberID, p.BookID, p.BorrowedAt, p.DueAt); err != nil {
			return err
		}
		if err := exec(ctx, tx, `
			UPDATE member_view SET active_loans = active_loans + 1, total_loans = total_loans + 1 WHERE id = $1`,
			p.MemberID); err != nil {
			return err
		}
		return exec(ctx, tx, `UPDATE book_view SET available = false, times_lent = times_lent + 1 WHERE id = $1`,
			p.BookID)

	case event.TypeBookReturned:
		var p event.BookReturned
		if err := e.Decode(&p); err != nil {
			return err
		}
		if err := exec(ctx, tx, `UPDATE loan_view SET returned_at = $2, fee_cents = $3 WHERE id = $1`,
			p.LoanID, p.ReturnedAt, p.FeeCents); err != nil {
			return err
		}
		if err := exec(ctx, tx, `
			UPDATE member_view SET active_loans = active_loans - 1, fees_owed_cents = fees_owed_cents + $2
			 WHERE id = $1`, p.MemberID, p.FeeCents); err != nil {
			return err
		}
		return exec(ctx, tx, `UPDATE book_view SET available = true WHERE id = $1`, p.BookID)
	}
	// Unknown types are skipped so the write side can add events before the read side uses them.
	return nil
}

var errNoRow = errors.New("no row matched")

// exec runs one statement and fails if it touched no row: the event refers
// to something the read model has not seen, and retrying later may fix it.
func exec(ctx context.Context, tx pgx.Tx, sql string, args ...any) error {
	tag, err := tx.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNoRow
	}
	return nil
}
