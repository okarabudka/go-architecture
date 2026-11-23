// Package domain holds the library's entities and lending rules. It imports
// only the standard library: no HTTP, SQL or JSON.
package domain

import (
	"errors"
	"fmt"
)

// Error kinds. Concrete errors wrap one of them, so adapters can map a kind
// to a status code without knowing every rule.
var (
	ErrInvalid  = errors.New("invalid input")
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

// Lookups that found nothing.
var (
	ErrMemberNotFound = fmt.Errorf("%w: member", ErrNotFound)
	ErrBookNotFound   = fmt.Errorf("%w: book", ErrNotFound)
	ErrLoanNotFound   = fmt.Errorf("%w: loan", ErrNotFound)
)

// Rule violations.
var (
	ErrBookOnLoan         = fmt.Errorf("%w: book is already on loan", ErrConflict)
	ErrLoanLimitReached   = fmt.Errorf("%w: member already has %d books on loan", ErrConflict, MaxActiveLoans)
	ErrFeesOutstanding    = fmt.Errorf("%w: member has unpaid fees", ErrConflict)
	ErrLoanAlreadyClosed  = fmt.Errorf("%w: loan is already returned", ErrConflict)
	ErrPaymentExceedsFees = fmt.Errorf("%w: payment exceeds the fees owed", ErrConflict)
	ErrLoanMismatch       = errors.New("loan does not belong to the given member and book")
)
