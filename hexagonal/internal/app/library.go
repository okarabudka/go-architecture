package app

import (
	"context"
	"fmt"
	"time"

	"github.com/okarabudka/go-architecture/hexagonal/internal/domain"
)

// Library is the application service: each method is one use case that
// loads entities through the ports, lets the domain decide and saves the result.
type Library struct {
	store Store
	now   func() time.Time
	newID func() string
}

// New wires the use cases to a store, a clock and an ID generator.
func New(store Store, now func() time.Time, newID func() string) *Library {
	return &Library{store: store, now: now, newID: newID}
}

// RegisterMember creates a member.
func (l *Library) RegisterMember(ctx context.Context, name string) (*domain.Member, error) {
	m, err := domain.NewMember(domain.MemberID(l.newID()), name)
	if err != nil {
		return nil, err
	}
	if err := l.store.Members().Save(ctx, m); err != nil {
		return nil, err
	}
	return m, nil
}

// Member returns a member.
func (l *Library) Member(ctx context.Context, id domain.MemberID) (*domain.Member, error) {
	return l.store.Members().Get(ctx, id)
}

// PayFees settles fees a member owes.
func (l *Library) PayFees(ctx context.Context, id domain.MemberID, amount int64) (*domain.Member, error) {
	payment, err := domain.NewPayment(amount)
	if err != nil {
		return nil, err
	}
	var m *domain.Member
	err = l.store.Atomic(ctx, func(r Repositories) error {
		if m, err = r.Members().Get(ctx, id); err != nil {
			return err
		}
		if err := m.Pay(payment); err != nil {
			return err
		}
		return r.Members().Save(ctx, m)
	})
	return m, err
}

// AddBook adds a copy to the catalogue.
func (l *Library) AddBook(ctx context.Context, title, author string) (*domain.Book, error) {
	b, err := domain.NewBook(domain.BookID(l.newID()), title, author)
	if err != nil {
		return nil, err
	}
	if err := l.store.Books().Save(ctx, b); err != nil {
		return nil, err
	}
	return b, nil
}

// Book returns a book.
func (l *Library) Book(ctx context.Context, id domain.BookID) (*domain.Book, error) {
	return l.store.Books().Get(ctx, id)
}

// Borrow lends a book to a member: two aggregates change in one unit of work.
func (l *Library) Borrow(ctx context.Context, memberID domain.MemberID, bookID domain.BookID) (*domain.Loan, error) {
	var loan *domain.Loan
	err := l.store.Atomic(ctx, func(r Repositories) error {
		m, err := r.Members().Get(ctx, memberID)
		if err != nil {
			return err
		}
		b, err := r.Books().Get(ctx, bookID)
		if err != nil {
			return err
		}
		if loan, err = domain.Lend(domain.LoanID(l.newID()), m, b, l.clock()); err != nil {
			return err
		}
		return saveAll(ctx, r, m, b, loan)
	})
	return loan, err
}

// Return closes a loan and charges the overdue fee.
func (l *Library) Return(ctx context.Context, id domain.LoanID) (*domain.Loan, error) {
	var loan *domain.Loan
	err := l.store.Atomic(ctx, func(r Repositories) error {
		var err error
		if loan, err = r.Loans().Get(ctx, id); err != nil {
			return err
		}
		m, err := r.Members().Get(ctx, loan.MemberID())
		if err != nil {
			return fmt.Errorf("member of loan %s: %w", id, err)
		}
		b, err := r.Books().Get(ctx, loan.BookID())
		if err != nil {
			return fmt.Errorf("book of loan %s: %w", id, err)
		}
		if err := domain.Return(loan, m, b, l.clock()); err != nil {
			return err
		}
		return saveAll(ctx, r, m, b, loan)
	})
	return loan, err
}

// MemberLoans lists a member's loans, newest first.
func (l *Library) MemberLoans(ctx context.Context, id domain.MemberID) ([]*domain.Loan, error) {
	if _, err := l.store.Members().Get(ctx, id); err != nil {
		return nil, err
	}
	return l.store.Loans().ListByMember(ctx, id)
}

func (l *Library) clock() time.Time {
	return l.now().UTC().Truncate(time.Microsecond)
}

func saveAll(ctx context.Context, r Repositories, m *domain.Member, b *domain.Book, loan *domain.Loan) error {
	if err := r.Members().Save(ctx, m); err != nil {
		return err
	}
	if err := r.Books().Save(ctx, b); err != nil {
		return err
	}
	return r.Loans().Save(ctx, loan)
}
