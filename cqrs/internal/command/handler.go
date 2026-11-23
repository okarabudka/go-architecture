package command

import (
	"context"
	"fmt"
	"time"

	"github.com/okarabudka/go-architecture/cqrs/internal/event"
)

// Tx is the write model inside one transaction. Get methods lock the row
// and return an error wrapping ErrNotFound for unknown IDs. Append writes
// events to the outbox of the same transaction.
type Tx interface {
	Member(ctx context.Context, id string) (Member, error)
	SaveMember(ctx context.Context, m Member) error
	Book(ctx context.Context, id string) (Book, error)
	SaveBook(ctx context.Context, b Book) error
	Loan(ctx context.Context, id string) (Loan, error)
	SaveLoan(ctx context.Context, l Loan) error
	Append(ctx context.Context, events ...event.Envelope) error
}

// Store runs fn in a transaction: state changes and outbox events commit together or not at all.
type Store interface {
	Atomic(ctx context.Context, fn func(Tx) error) error
}

// Handler executes commands.
type Handler struct {
	store Store
	now   func() time.Time
	newID func() string
}

// NewHandler returns a Handler with a clock and an ID generator.
func NewHandler(store Store, now func() time.Time, newID func() string) *Handler {
	return &Handler{store: store, now: now, newID: newID}
}

// RegisterMember registers a member and returns the new ID.
func (h *Handler) RegisterMember(ctx context.Context, name string) (string, error) {
	name, err := requireText("name", name)
	if err != nil {
		return "", err
	}
	m := Member{ID: h.newID(), Name: name}
	err = h.store.Atomic(ctx, func(tx Tx) error {
		if err := tx.SaveMember(ctx, m); err != nil {
			return err
		}
		return h.emit(ctx, tx, event.TypeMemberRegistered, event.MemberRegistered{MemberID: m.ID, Name: m.Name})
	})
	if err != nil {
		return "", err
	}
	return m.ID, nil
}

// PayFees records a payment.
func (h *Handler) PayFees(ctx context.Context, memberID string, amountCents int64) error {
	return h.store.Atomic(ctx, func(tx Tx) error {
		m, err := tx.Member(ctx, memberID)
		if err != nil {
			return err
		}
		if m, err = pay(m, amountCents); err != nil {
			return err
		}
		if err := tx.SaveMember(ctx, m); err != nil {
			return err
		}
		return h.emit(ctx, tx, event.TypeFeesPaid, event.FeesPaid{MemberID: m.ID, AmountCents: amountCents})
	})
}

// AddBook adds a copy and returns the new ID.
func (h *Handler) AddBook(ctx context.Context, title, author string) (string, error) {
	title, err := requireText("title", title)
	if err != nil {
		return "", err
	}
	author, err = requireText("author", author)
	if err != nil {
		return "", err
	}
	b := Book{ID: h.newID(), Title: title, Author: author}
	err = h.store.Atomic(ctx, func(tx Tx) error {
		if err := tx.SaveBook(ctx, b); err != nil {
			return err
		}
		return h.emit(ctx, tx, event.TypeBookAdded, event.BookAdded{BookID: b.ID, Title: b.Title, Author: b.Author})
	})
	if err != nil {
		return "", err
	}
	return b.ID, nil
}

// Borrow opens a loan and returns its ID.
func (h *Handler) Borrow(ctx context.Context, memberID, bookID string) (string, error) {
	loanID := h.newID()
	err := h.store.Atomic(ctx, func(tx Tx) error {
		m, err := tx.Member(ctx, memberID)
		if err != nil {
			return err
		}
		b, err := tx.Book(ctx, bookID)
		if err != nil {
			return err
		}
		m, b, loan, err := lend(m, b, loanID, h.clock())
		if err != nil {
			return err
		}
		if err := saveAll(ctx, tx, m, b, loan); err != nil {
			return err
		}
		return h.emit(ctx, tx, event.TypeBookLent, event.BookLent{
			LoanID: loan.ID, MemberID: m.ID, BookID: b.ID, BorrowedAt: loan.BorrowedAt, DueAt: loan.DueAt,
		})
	})
	if err != nil {
		return "", err
	}
	return loanID, nil
}

// Return closes a loan and charges the overdue fee.
func (h *Handler) Return(ctx context.Context, loanID string) error {
	return h.store.Atomic(ctx, func(tx Tx) error {
		loan, err := tx.Loan(ctx, loanID)
		if err != nil {
			return err
		}
		m, err := tx.Member(ctx, loan.MemberID)
		if err != nil {
			return fmt.Errorf("member of loan %s: %w", loanID, err)
		}
		b, err := tx.Book(ctx, loan.BookID)
		if err != nil {
			return fmt.Errorf("book of loan %s: %w", loanID, err)
		}
		loan, m, b, err = giveBack(loan, m, b, h.clock())
		if err != nil {
			return err
		}
		if err := saveAll(ctx, tx, m, b, loan); err != nil {
			return err
		}
		return h.emit(ctx, tx, event.TypeBookReturned, event.BookReturned{
			LoanID: loan.ID, MemberID: m.ID, BookID: b.ID, ReturnedAt: *loan.ReturnedAt, FeeCents: loan.FeeCents,
		})
	})
}

func (h *Handler) emit(ctx context.Context, tx Tx, t event.Type, payload any) error {
	e, err := event.New(h.newID(), t, h.clock(), payload)
	if err != nil {
		return err
	}
	return tx.Append(ctx, e)
}

func (h *Handler) clock() time.Time {
	return h.now().UTC().Truncate(time.Microsecond)
}

func saveAll(ctx context.Context, tx Tx, m Member, b Book, l Loan) error {
	if err := tx.SaveMember(ctx, m); err != nil {
		return err
	}
	if err := tx.SaveBook(ctx, b); err != nil {
		return err
	}
	return tx.SaveLoan(ctx, l)
}
