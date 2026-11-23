// Package command is the write side: commands load the write model, apply
// the lending rules and record the state change together with an event.
// Commands return at most an ID; reading is the query side's job.
package command

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Error kinds the HTTP adapter maps to status codes.
var (
	ErrInvalid  = errors.New("invalid input")
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

// Lending policy.
const (
	LoanPeriod     = 14 * 24 * time.Hour
	MaxActiveLoans = 3
	FeePerDayCents = 50
	MaxFeeCents    = 2000
	maxTextLength  = 200
)

// Member is the write-model state of a member.
type Member struct {
	ID            string
	Name          string
	FeesOwedCents int64
	ActiveLoans   int
}

// Book is the write-model state of a single copy.
type Book struct {
	ID     string
	Title  string
	Author string
	OnLoan bool
}

// Loan is the write-model state of a loan.
type Loan struct {
	ID         string
	MemberID   string
	BookID     string
	BorrowedAt time.Time
	DueAt      time.Time
	ReturnedAt *time.Time
	FeeCents   int64
}

// lend checks the rules that span member and book and returns the changed
// state of both plus the new loan. Inputs are values, so a rejection leaves
// the caller's state untouched.
func lend(m Member, b Book, loanID string, now time.Time) (Member, Book, Loan, error) {
	switch {
	case m.FeesOwedCents > 0:
		return m, b, Loan{}, fmt.Errorf("%w: member owes %d cents in fees", ErrConflict, m.FeesOwedCents)
	case m.ActiveLoans >= MaxActiveLoans:
		return m, b, Loan{}, fmt.Errorf("%w: member already has %d books on loan", ErrConflict, MaxActiveLoans)
	case b.OnLoan:
		return m, b, Loan{}, fmt.Errorf("%w: book is already on loan", ErrConflict)
	}
	m.ActiveLoans++
	b.OnLoan = true
	return m, b, Loan{ID: loanID, MemberID: m.ID, BookID: b.ID, BorrowedAt: now, DueAt: now.Add(LoanPeriod)}, nil
}

// giveBack closes the loan and charges the overdue fee to the member.
func giveBack(l Loan, m Member, b Book, now time.Time) (Loan, Member, Book, error) {
	if l.ReturnedAt != nil {
		return l, m, b, fmt.Errorf("%w: loan is already returned", ErrConflict)
	}
	l.ReturnedAt = &now
	l.FeeCents = overdueFee(l.DueAt, now)
	m.ActiveLoans--
	m.FeesOwedCents += l.FeeCents
	b.OnLoan = false
	return l, m, b, nil
}

func pay(m Member, amountCents int64) (Member, error) {
	switch {
	case amountCents <= 0:
		return m, fmt.Errorf("%w: amount_cents must be positive", ErrInvalid)
	case amountCents > m.FeesOwedCents:
		return m, fmt.Errorf("%w: member owes only %d cents", ErrConflict, m.FeesOwedCents)
	}
	m.FeesOwedCents -= amountCents
	return m, nil
}

// overdueFee charges FeePerDayCents for every started day after due, up to MaxFeeCents.
func overdueFee(due, returned time.Time) int64 {
	late := returned.Sub(due)
	if late <= 0 {
		return 0
	}
	const day = 24 * time.Hour
	days := int64((late + day - 1) / day)
	return min(days*FeePerDayCents, MaxFeeCents)
}

func requireText(field, value string) (string, error) {
	value = strings.TrimSpace(value)
	switch {
	case value == "":
		return "", fmt.Errorf("%w: %s is required", ErrInvalid, field)
	case utf8.RuneCountInString(value) > maxTextLength:
		return "", fmt.Errorf("%w: %s is longer than %d characters", ErrInvalid, field, maxTextLength)
	}
	return value, nil
}
