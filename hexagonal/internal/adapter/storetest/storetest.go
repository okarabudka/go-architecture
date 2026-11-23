// Package storetest is a contract test suite every app.Store adapter must
// pass, so the in-memory adapter used in fast tests behaves like PostgreSQL.
package storetest

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/okarabudka/go-architecture/hexagonal/internal/app"
	"github.com/okarabudka/go-architecture/hexagonal/internal/domain"
)

// Run executes the suite; newStore returns an empty store for each subtest.
func Run(t *testing.T, newStore func(t *testing.T) app.Store) {
	t.Run("round trip", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		s := newStore(t)
		m, b, l := seed(t, s)

		gotM, err := s.Members().Get(ctx, m.ID())
		if err != nil || *gotM != *m {
			t.Fatalf("member = %+v, %v; want %+v", gotM, err, m)
		}
		gotB, err := s.Books().Get(ctx, b.ID())
		if err != nil || *gotB != *b {
			t.Fatalf("book = %+v, %v; want %+v", gotB, err, b)
		}
		gotL, err := s.Loans().Get(ctx, l.ID())
		if err != nil || gotL.ID() != l.ID() || !gotL.DueAt().Equal(l.DueAt()) || gotL.ReturnedAt() != nil {
			t.Fatalf("loan = %+v, %v; want %+v", gotL, err, l)
		}
	})

	t.Run("not found", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		s := newStore(t)
		id := uuid.NewString()

		if _, err := s.Members().Get(ctx, domain.MemberID(id)); !errors.Is(err, domain.ErrMemberNotFound) {
			t.Errorf("member: %v", err)
		}
		if _, err := s.Books().Get(ctx, domain.BookID(id)); !errors.Is(err, domain.ErrBookNotFound) {
			t.Errorf("book: %v", err)
		}
		if _, err := s.Loans().Get(ctx, domain.LoanID(id)); !errors.Is(err, domain.ErrLoanNotFound) {
			t.Errorf("loan: %v", err)
		}
	})

	t.Run("atomic rolls back on error", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		s := newStore(t)
		m, _, _ := seed(t, s)
		boom := errors.New("boom")

		err := s.Atomic(ctx, func(r app.Repositories) error {
			changed := domain.RestoreMember(m.ID(), "Changed", 999, 0)
			if err := r.Members().Save(ctx, changed); err != nil {
				return err
			}
			return boom
		})

		if !errors.Is(err, boom) {
			t.Fatalf("Atomic() = %v, want boom", err)
		}
		got, err := s.Members().Get(ctx, m.ID())
		if err != nil || *got != *m {
			t.Fatalf("member after rollback = %+v, %v; want %+v", got, err, m)
		}
	})

	t.Run("concurrent borrows lend a book once", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		s := newStore(t)
		lib := app.New(s, time.Now, uuid.NewString)
		book, err := lib.AddBook(ctx, "Dune", "Frank Herbert")
		if err != nil {
			t.Fatal(err)
		}
		const borrowers = 5
		memberIDs := make([]domain.MemberID, borrowers)
		for i := range memberIDs {
			m, err := lib.RegisterMember(ctx, "Reader")
			if err != nil {
				t.Fatal(err)
			}
			memberIDs[i] = m.ID()
		}

		errs := make(chan error, borrowers)
		var wg sync.WaitGroup
		for _, id := range memberIDs {
			wg.Go(func() {
				_, err := lib.Borrow(ctx, id, book.ID())
				errs <- err
			})
		}
		wg.Wait()
		close(errs)

		var lent int
		for err := range errs {
			switch {
			case err == nil:
				lent++
			case !errors.Is(err, domain.ErrBookOnLoan):
				t.Errorf("Borrow() = %v, want nil or ErrBookOnLoan", err)
			}
		}
		if lent != 1 {
			t.Fatalf("book lent %d times, want 1", lent)
		}
	})

	t.Run("loans by member, newest first", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		s := newStore(t)
		m, b, first := seed(t, s)
		returned := first.BorrowedAt().Add(time.Hour)
		closed := domain.RestoreLoan(first.ID(), m.ID(), b.ID(), first.BorrowedAt(), first.DueAt(), &returned, 0)
		second := domain.RestoreLoan(domain.LoanID(uuid.NewString()), m.ID(), b.ID(),
			first.BorrowedAt().Add(2*time.Hour), first.DueAt().Add(2*time.Hour), nil, 0)
		for _, l := range []*domain.Loan{closed, second} {
			if err := s.Loans().Save(ctx, l); err != nil {
				t.Fatal(err)
			}
		}

		got, err := s.Loans().ListByMember(ctx, m.ID())
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[0].ID() != second.ID() || got[1].ID() != first.ID() || got[1].ReturnedAt() == nil {
			t.Fatalf("ListByMember() = %+v", got)
		}
		other, err := s.Loans().ListByMember(ctx, domain.MemberID(uuid.NewString()))
		if err != nil || len(other) != 0 {
			t.Fatalf("ListByMember(other) = %+v, %v", other, err)
		}
	})
}

func seed(t *testing.T, s app.Store) (*domain.Member, *domain.Book, *domain.Loan) {
	t.Helper()
	ctx := context.Background()
	m, err := domain.NewMember(domain.MemberID(uuid.NewString()), "Ada")
	if err != nil {
		t.Fatal(err)
	}
	b, err := domain.NewBook(domain.BookID(uuid.NewString()), "Dune", "Frank Herbert")
	if err != nil {
		t.Fatal(err)
	}
	l, err := domain.Lend(domain.LoanID(uuid.NewString()), m, b, time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	err = s.Atomic(ctx, func(r app.Repositories) error {
		if err := r.Members().Save(ctx, m); err != nil {
			return err
		}
		if err := r.Books().Save(ctx, b); err != nil {
			return err
		}
		return r.Loans().Save(ctx, l)
	})
	if err != nil {
		t.Fatal(err)
	}
	return m, b, l
}
