// Package event defines the integration events the write side emits and the
// read side consumes. It is the only package both sides import.
package event

import (
	"encoding/json"
	"fmt"
	"time"
)

// Type names an event; it is stored in the outbox and used for routing.
type Type string

// Event types.
const (
	TypeMemberRegistered Type = "member.registered"
	TypeFeesPaid         Type = "member.fees_paid"
	TypeBookAdded        Type = "book.added"
	TypeBookLent         Type = "book.lent"
	TypeBookReturned     Type = "book.returned"
)

// Envelope carries one event with its metadata and JSON payload.
type Envelope struct {
	ID         string          `json:"id"`
	Type       Type            `json:"type"`
	OccurredAt time.Time       `json:"occurred_at"`
	Payload    json.RawMessage `json:"payload"`
}

// New wraps payload in an envelope.
func New(id string, t Type, at time.Time, payload any) (Envelope, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return Envelope{}, fmt.Errorf("event: marshal %s: %w", t, err)
	}
	return Envelope{ID: id, Type: t, OccurredAt: at, Payload: raw}, nil
}

// Decode unmarshals the payload into dst.
func (e Envelope) Decode(dst any) error {
	if err := json.Unmarshal(e.Payload, dst); err != nil {
		return fmt.Errorf("event: decode %s %s: %w", e.Type, e.ID, err)
	}
	return nil
}

// MemberRegistered is emitted when a member joins.
type MemberRegistered struct {
	MemberID string `json:"member_id"`
	Name     string `json:"name"`
}

// FeesPaid is emitted when a member pays overdue fees.
type FeesPaid struct {
	MemberID    string `json:"member_id"`
	AmountCents int64  `json:"amount_cents"`
}

// BookAdded is emitted when a copy enters the catalogue.
type BookAdded struct {
	BookID string `json:"book_id"`
	Title  string `json:"title"`
	Author string `json:"author"`
}

// BookLent is emitted when a loan opens.
type BookLent struct {
	LoanID     string    `json:"loan_id"`
	MemberID   string    `json:"member_id"`
	BookID     string    `json:"book_id"`
	BorrowedAt time.Time `json:"borrowed_at"`
	DueAt      time.Time `json:"due_at"`
}

// BookReturned is emitted when a loan closes; FeeCents is the overdue fee charged.
type BookReturned struct {
	LoanID     string    `json:"loan_id"`
	MemberID   string    `json:"member_id"`
	BookID     string    `json:"book_id"`
	ReturnedAt time.Time `json:"returned_at"`
	FeeCents   int64     `json:"fee_cents"`
}
