// Package service is the business layer of the layered style: it validates
// input, enforces the lending rules and calls the repository.
package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/okarabudka/go-architecture/layered/internal/model"
	"github.com/okarabudka/go-architecture/layered/internal/repository"
)

// Errors the handler maps to HTTP status codes.
var (
	ErrInvalid  = errors.New("invalid input")
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

// Library implements every use case of the layered service.
type Library struct {
	repo *repository.Repository
	now  func() time.Time
}

// New returns a Library; now is the clock, time.Now in production.
func New(repo *repository.Repository, now func() time.Time) *Library {
	return &Library{repo: repo, now: now}
}

// RegisterMember creates a member without fees or loans.
func (s *Library) RegisterMember(ctx context.Context, name string) (model.Member, error) {
	name, err := requireText("name", name)
	if err != nil {
		return model.Member{}, err
	}
	m := model.Member{ID: newID(), Name: name}
	if err := s.repo.CreateMember(ctx, m); err != nil {
		return model.Member{}, err
	}
	return m, nil
}

// Member returns a member.
func (s *Library) Member(ctx context.Context, id string) (model.Member, error) {
	m, err := s.repo.GetMember(ctx, id, false)
	return m, notFound(err, "member")
}

// PayFees reduces the fees a member owes; paying more than owed is rejected.
func (s *Library) PayFees(ctx context.Context, memberID string, amountCents int64) (model.Member, error) {
	if amountCents <= 0 {
		return model.Member{}, fmt.Errorf("%w: amount_cents must be positive", ErrInvalid)
	}
	var m model.Member
	err := s.repo.InTx(ctx, func(repo *repository.Repository) error {
		var err error
		if m, err = repo.GetMember(ctx, memberID, true); err != nil {
			return notFound(err, "member")
		}
		if amountCents > m.FeesOwedCents {
			return fmt.Errorf("%w: member owes only %d cents", ErrConflict, m.FeesOwedCents)
		}
		m.FeesOwedCents -= amountCents
		return repo.UpdateMemberFees(ctx, m.ID, m.FeesOwedCents)
	})
	return m, err
}

// AddBook adds an available copy to the catalogue.
func (s *Library) AddBook(ctx context.Context, title, author string) (model.Book, error) {
	title, err := requireText("title", title)
	if err != nil {
		return model.Book{}, err
	}
	author, err = requireText("author", author)
	if err != nil {
		return model.Book{}, err
	}
	b := model.Book{ID: newID(), Title: title, Author: author, Available: true}
	if err := s.repo.CreateBook(ctx, b); err != nil {
		return model.Book{}, err
	}
	return b, nil
}

// Book returns a book.
func (s *Library) Book(ctx context.Context, id string) (model.Book, error) {
	b, err := s.repo.GetBook(ctx, id, false)
	return b, notFound(err, "book")
}

// Borrow lends a book to a member. It changes two records, the member's
// loans and the book's availability, in one transaction with both rows locked.
func (s *Library) Borrow(ctx context.Context, memberID, bookID string) (model.Loan, error) {
	var loan model.Loan
	err := s.repo.InTx(ctx, func(repo *repository.Repository) error {
		m, err := repo.GetMember(ctx, memberID, true)
		if err != nil {
			return notFound(err, "member")
		}
		b, err := repo.GetBook(ctx, bookID, true)
		if err != nil {
			return notFound(err, "book")
		}
		if err := checkCanBorrow(m, b); err != nil {
			return err
		}

		now := s.clock()
		loan = model.Loan{ID: newID(), MemberID: m.ID, BookID: b.ID, BorrowedAt: now, DueAt: now.Add(LoanPeriod)}
		if err := repo.CreateLoan(ctx, loan); err != nil {
			return err
		}
		return repo.SetBookAvailable(ctx, b.ID, false)
	})
	return loan, err
}

// Return closes a loan, frees the book and charges the overdue fee to the member.
func (s *Library) Return(ctx context.Context, loanID string) (model.Loan, error) {
	var loan model.Loan
	err := s.repo.InTx(ctx, func(repo *repository.Repository) error {
		var err error
		if loan, err = repo.GetLoan(ctx, loanID, true); err != nil {
			return notFound(err, "loan")
		}
		if loan.ReturnedAt != nil {
			return fmt.Errorf("%w: loan is already returned", ErrConflict)
		}
		m, err := repo.GetMember(ctx, loan.MemberID, true)
		if err != nil {
			return err
		}

		now := s.clock()
		loan.ReturnedAt = &now
		loan.FeeCents = overdueFee(loan.DueAt, now)
		if err := repo.CloseLoan(ctx, loan); err != nil {
			return err
		}
		if err := repo.SetBookAvailable(ctx, loan.BookID, true); err != nil {
			return err
		}
		return repo.UpdateMemberFees(ctx, m.ID, m.FeesOwedCents+loan.FeeCents)
	})
	return loan, err
}

// MemberLoans lists a member's loans, newest first.
func (s *Library) MemberLoans(ctx context.Context, memberID string) ([]model.Loan, error) {
	if _, err := s.Member(ctx, memberID); err != nil {
		return nil, err
	}
	return s.repo.ListLoansByMember(ctx, memberID)
}

// clock returns the current time at the precision PostgreSQL stores.
func (s *Library) clock() time.Time {
	return s.now().UTC().Truncate(time.Microsecond)
}

func newID() string {
	return uuid.Must(uuid.NewV7()).String()
}

func notFound(err error, what string) error {
	if errors.Is(err, repository.ErrNotFound) {
		return fmt.Errorf("%w: %s", ErrNotFound, what)
	}
	return err
}
