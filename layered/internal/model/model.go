// Package model holds the data structures every layer passes around. In the
// layered style they are plain records: the JSON tags serve the handler, the
// fields map one to one to table columns, and the rules live in the service.
package model

import "time"

// Member is a library member.
type Member struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	FeesOwedCents int64  `json:"fees_owed_cents"`
	ActiveLoans   int    `json:"active_loans"`
}

// Book is a single physical copy.
type Book struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Author    string `json:"author"`
	Available bool   `json:"available"`
}

// Loan records that a member borrowed a book.
type Loan struct {
	ID         string     `json:"id"`
	MemberID   string     `json:"member_id"`
	BookID     string     `json:"book_id"`
	BorrowedAt time.Time  `json:"borrowed_at"`
	DueAt      time.Time  `json:"due_at"`
	ReturnedAt *time.Time `json:"returned_at,omitempty"`
	FeeCents   int64      `json:"fee_cents"`
}
