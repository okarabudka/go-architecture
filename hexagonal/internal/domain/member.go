package domain

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const maxTextLength = 200

// MemberID identifies a member.
type MemberID string

// Member can borrow books while they have no unpaid fees and fewer than
// MaxActiveLoans books at home.
type Member struct {
	id          MemberID
	name        string
	feesOwed    Cents
	activeLoans int
}

// NewMember registers a member.
func NewMember(id MemberID, name string) (*Member, error) {
	name, err := requireText("name", name)
	if err != nil {
		return nil, err
	}
	return &Member{id: id, name: name}, nil
}

// RestoreMember rebuilds a member from storage without re-running validation.
func RestoreMember(id MemberID, name string, feesOwed Cents, activeLoans int) *Member {
	return &Member{id: id, name: name, feesOwed: feesOwed, activeLoans: activeLoans}
}

// ID returns the member's identity.
func (m *Member) ID() MemberID { return m.id }

// Name returns the member's name.
func (m *Member) Name() string { return m.name }

// FeesOwed returns unpaid overdue fees.
func (m *Member) FeesOwed() Cents { return m.feesOwed }

// ActiveLoans returns how many books the member has at home.
func (m *Member) ActiveLoans() int { return m.activeLoans }

// Pay settles part or all of the fees owed.
func (m *Member) Pay(amount Cents) error {
	if amount > m.feesOwed {
		return ErrPaymentExceedsFees
	}
	m.feesOwed -= amount
	return nil
}

func (m *Member) checkCanBorrow() error {
	switch {
	case m.feesOwed > 0:
		return ErrFeesOutstanding
	case m.activeLoans >= MaxActiveLoans:
		return ErrLoanLimitReached
	}
	return nil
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
