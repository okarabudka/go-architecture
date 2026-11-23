package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/okarabudka/go-architecture/hexagonal/internal/adapter/memory"
	"github.com/okarabudka/go-architecture/hexagonal/internal/app"
	"github.com/okarabudka/go-architecture/hexagonal/internal/domain"
)

// fakeClock is a manually advanced clock, so overdue fees need no real waiting.
type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time          { return c.now }
func (c *fakeClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

func newLibrary(t *testing.T) (*app.Library, *fakeClock) {
	t.Helper()
	clock := &fakeClock{now: time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)}
	return app.New(memory.New(), clock.Now, uuid.NewString), clock
}

func setup(t *testing.T, lib *app.Library) (*domain.Member, *domain.Book) {
	t.Helper()
	ctx := context.Background()
	m, err := lib.RegisterMember(ctx, "Ada")
	if err != nil {
		t.Fatal(err)
	}
	b, err := lib.AddBook(ctx, "Dune", "Frank Herbert")
	if err != nil {
		t.Fatal(err)
	}
	return m, b
}

func TestBorrowAndReturnOnTime(t *testing.T) {
	ctx := context.Background()
	lib, clock := newLibrary(t)
	m, b := setup(t, lib)

	loan, err := lib.Borrow(ctx, m.ID(), b.ID())
	if err != nil {
		t.Fatalf("Borrow() = %v", err)
	}
	if book, _ := lib.Book(ctx, b.ID()); book.Available() {
		t.Error("book available while on loan")
	}
	if member, _ := lib.Member(ctx, m.ID()); member.ActiveLoans() != 1 {
		t.Errorf("ActiveLoans() = %d, want 1", member.ActiveLoans())
	}

	clock.Advance(domain.LoanPeriod)
	returned, err := lib.Return(ctx, loan.ID())
	if err != nil {
		t.Fatalf("Return() = %v", err)
	}
	if returned.Fee() != 0 {
		t.Errorf("Fee() = %d, want 0", returned.Fee())
	}
	if book, _ := lib.Book(ctx, b.ID()); !book.Available() {
		t.Error("book not available after return")
	}
}

func TestLateReturnBlocksBorrowingUntilPaid(t *testing.T) {
	ctx := context.Background()
	lib, clock := newLibrary(t)
	m, b := setup(t, lib)
	loan, err := lib.Borrow(ctx, m.ID(), b.ID())
	if err != nil {
		t.Fatal(err)
	}

	clock.Advance(domain.LoanPeriod + 2*24*time.Hour)
	if _, err := lib.Return(ctx, loan.ID()); err != nil {
		t.Fatal(err)
	}
	member, err := lib.Member(ctx, m.ID())
	if err != nil || member.FeesOwed() != 100 {
		t.Fatalf("FeesOwed() = %d, %v; want 100", member.FeesOwed(), err)
	}

	if _, err := lib.Borrow(ctx, m.ID(), b.ID()); !errors.Is(err, domain.ErrFeesOutstanding) {
		t.Fatalf("Borrow() with unpaid fees = %v, want ErrFeesOutstanding", err)
	}
	if _, err := lib.PayFees(ctx, m.ID(), 100); err != nil {
		t.Fatalf("PayFees() = %v", err)
	}
	if _, err := lib.Borrow(ctx, m.ID(), b.ID()); err != nil {
		t.Fatalf("Borrow() after paying = %v", err)
	}
}

func TestUseCaseErrors(t *testing.T) {
	ctx := context.Background()
	lib, _ := newLibrary(t)
	m, b := setup(t, lib)
	loan, err := lib.Borrow(ctx, m.ID(), b.ID())
	if err != nil {
		t.Fatal(err)
	}
	unknown := uuid.NewString()

	tests := []struct {
		name string
		call func() error
		want error
	}{
		{"borrow unknown member", func() error {
			_, err := lib.Borrow(ctx, domain.MemberID(unknown), b.ID())
			return err
		}, domain.ErrMemberNotFound},
		{"borrow unknown book", func() error {
			_, err := lib.Borrow(ctx, m.ID(), domain.BookID(unknown))
			return err
		}, domain.ErrBookNotFound},
		{"borrow book on loan", func() error {
			other, err := lib.RegisterMember(ctx, "Bob")
			if err != nil {
				return err
			}
			_, err = lib.Borrow(ctx, other.ID(), b.ID())
			return err
		}, domain.ErrBookOnLoan},
		{"return unknown loan", func() error {
			_, err := lib.Return(ctx, domain.LoanID(unknown))
			return err
		}, domain.ErrLoanNotFound},
		{"return twice", func() error {
			if _, err := lib.Return(ctx, loan.ID()); err != nil {
				return err
			}
			_, err := lib.Return(ctx, loan.ID())
			return err
		}, domain.ErrLoanAlreadyClosed},
		{"pay without fees", func() error {
			_, err := lib.PayFees(ctx, m.ID(), 1)
			return err
		}, domain.ErrPaymentExceedsFees},
		{"register without name", func() error {
			_, err := lib.RegisterMember(ctx, " ")
			return err
		}, domain.ErrInvalid},
		{"loans of unknown member", func() error {
			_, err := lib.MemberLoans(ctx, domain.MemberID(unknown))
			return err
		}, domain.ErrMemberNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestLoanLimit(t *testing.T) {
	ctx := context.Background()
	lib, _ := newLibrary(t)
	m, _ := setup(t, lib)

	for i := range domain.MaxActiveLoans + 1 {
		b, err := lib.AddBook(ctx, "Book", "Author")
		if err != nil {
			t.Fatal(err)
		}
		_, err = lib.Borrow(ctx, m.ID(), b.ID())
		if i < domain.MaxActiveLoans && err != nil {
			t.Fatalf("Borrow() #%d = %v", i+1, err)
		}
		if i == domain.MaxActiveLoans && !errors.Is(err, domain.ErrLoanLimitReached) {
			t.Fatalf("Borrow() over the limit = %v, want ErrLoanLimitReached", err)
		}
	}
}
