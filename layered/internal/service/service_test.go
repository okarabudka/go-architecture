package service_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/okarabudka/go-architecture/internal/platform/pgtest"
	"github.com/okarabudka/go-architecture/layered/internal/repository"
	"github.com/okarabudka/go-architecture/layered/internal/service"
	"github.com/okarabudka/go-architecture/layered/migrations"
)

// In the layered style the service calls a concrete repository, so its
// tests need a database.

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newService(t *testing.T) (*service.Library, *clock) {
	t.Helper()
	t.Parallel()
	c := &clock{now: time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)}
	return service.New(repository.New(pgtest.New(t, migrations.FS)), c.Now), c
}

func TestLateReturnChargesFeeAndBlocksBorrowing(t *testing.T) {
	ctx := context.Background()
	svc, c := newService(t)
	m, err := svc.RegisterMember(ctx, "Ada")
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.AddBook(ctx, "Dune", "Frank Herbert")
	if err != nil {
		t.Fatal(err)
	}

	loan, err := svc.Borrow(ctx, m.ID, b.ID)
	if err != nil {
		t.Fatalf("Borrow() = %v", err)
	}
	c.Advance(service.LoanPeriod + 3*24*time.Hour)
	returned, err := svc.Return(ctx, loan.ID)
	if err != nil {
		t.Fatalf("Return() = %v", err)
	}
	if returned.FeeCents != 150 {
		t.Fatalf("FeeCents = %d, want 150", returned.FeeCents)
	}

	if _, err := svc.Borrow(ctx, m.ID, b.ID); !errors.Is(err, service.ErrConflict) {
		t.Fatalf("Borrow() with fees = %v, want ErrConflict", err)
	}
	if m, err = svc.PayFees(ctx, m.ID, 150); err != nil || m.FeesOwedCents != 0 {
		t.Fatalf("PayFees() = %+v, %v", m, err)
	}
	if _, err := svc.Borrow(ctx, m.ID, b.ID); err != nil {
		t.Fatalf("Borrow() after paying = %v", err)
	}

	loans, err := svc.MemberLoans(ctx, m.ID)
	if err != nil || len(loans) != 2 || loans[0].ReturnedAt != nil || loans[1].FeeCents != 150 {
		t.Fatalf("MemberLoans() = %+v, %v", loans, err)
	}
	if got, _ := svc.Member(ctx, m.ID); got.ActiveLoans != 1 {
		t.Errorf("ActiveLoans = %d, want 1", got.ActiveLoans)
	}
}

func TestServiceErrors(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	m, _ := svc.RegisterMember(ctx, "Ada")
	b, _ := svc.AddBook(ctx, "Dune", "Frank Herbert")
	loan, err := svc.Borrow(ctx, m.ID, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	unknown := uuid.NewString()

	tests := []struct {
		name string
		call func() error
		want error
	}{
		{"unknown member", func() error { _, err := svc.Member(ctx, unknown); return err }, service.ErrNotFound},
		{"unknown book", func() error { _, err := svc.Borrow(ctx, m.ID, unknown); return err }, service.ErrNotFound},
		{"book on loan", func() error {
			other, err := svc.RegisterMember(ctx, "Bob")
			if err != nil {
				return err
			}
			_, err = svc.Borrow(ctx, other.ID, b.ID)
			return err
		}, service.ErrConflict},
		{"return twice", func() error {
			if _, err := svc.Return(ctx, loan.ID); err != nil {
				return err
			}
			_, err := svc.Return(ctx, loan.ID)
			return err
		}, service.ErrConflict},
		{"overpay", func() error { _, err := svc.PayFees(ctx, m.ID, 1); return err }, service.ErrConflict},
		{"blank title", func() error { _, err := svc.AddBook(ctx, " ", "A"); return err }, service.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestConcurrentBorrowsLendABookOnce(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	b, err := svc.AddBook(ctx, "Dune", "Frank Herbert")
	if err != nil {
		t.Fatal(err)
	}

	const borrowers = 5
	errs := make(chan error, borrowers)
	var wg sync.WaitGroup
	for range borrowers {
		m, err := svc.RegisterMember(ctx, "Reader")
		if err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			_, err := svc.Borrow(ctx, m.ID, b.ID)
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
		case !errors.Is(err, service.ErrConflict):
			t.Errorf("Borrow() = %v", err)
		}
	}
	if lent != 1 {
		t.Fatalf("book lent %d times, want 1", lent)
	}
}
