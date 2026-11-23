package domain

import (
	"fmt"
	"time"
)

// LoanID identifies a loan.
type LoanID string

// Loan records that a member has a book until it is returned.
type Loan struct {
	id         LoanID
	memberID   MemberID
	bookID     BookID
	borrowedAt time.Time
	dueAt      time.Time
	returnedAt *time.Time
	fee        Cents
}

// RestoreLoan rebuilds a loan from storage.
func RestoreLoan(id LoanID, memberID MemberID, bookID BookID, borrowedAt, dueAt time.Time, returnedAt *time.Time, fee Cents) *Loan {
	return &Loan{id: id, memberID: memberID, bookID: bookID, borrowedAt: borrowedAt, dueAt: dueAt, returnedAt: returnedAt, fee: fee}
}

// ID returns the loan's identity.
func (l *Loan) ID() LoanID { return l.id }

// MemberID returns the borrower.
func (l *Loan) MemberID() MemberID { return l.memberID }

// BookID returns the borrowed book.
func (l *Loan) BookID() BookID { return l.bookID }

// BorrowedAt returns when the loan started.
func (l *Loan) BorrowedAt() time.Time { return l.borrowedAt }

// DueAt returns when the book has to be back.
func (l *Loan) DueAt() time.Time { return l.dueAt }

// ReturnedAt returns when the book came back, or nil while it is out.
func (l *Loan) ReturnedAt() *time.Time { return l.returnedAt }

// Fee returns the overdue fee charged on return.
func (l *Loan) Fee() Cents { return l.fee }

// Lend is the use case that spans two aggregates: it checks the member and
// the book and changes both, so a caller must persist them atomically.
func Lend(id LoanID, m *Member, b *Book, now time.Time) (*Loan, error) {
	if err := m.checkCanBorrow(); err != nil {
		return nil, err
	}
	if b.onLoan {
		return nil, ErrBookOnLoan
	}
	b.onLoan = true
	m.activeLoans++
	return &Loan{id: id, memberID: m.id, bookID: b.id, borrowedAt: now, dueAt: now.Add(LoanPeriod)}, nil
}

// Return closes the loan, puts the book back and charges the overdue fee.
func Return(l *Loan, m *Member, b *Book, now time.Time) error {
	if l.returnedAt != nil {
		return ErrLoanAlreadyClosed
	}
	if l.memberID != m.id || l.bookID != b.id {
		return fmt.Errorf("domain: return %s: %w", l.id, ErrLoanMismatch)
	}
	l.returnedAt = &now
	l.fee = OverdueFee(l.dueAt, now)
	b.onLoan = false
	m.activeLoans--
	m.feesOwed += l.fee
	return nil
}
