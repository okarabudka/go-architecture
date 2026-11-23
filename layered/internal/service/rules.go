package service

import (
	"fmt"
	"strings"
	"time"

	"github.com/okarabudka/go-architecture/layered/internal/model"
)

// Lending rules. In the layered style they are part of the service layer.
const (
	LoanPeriod       = 14 * 24 * time.Hour
	MaxActiveLoans   = 3
	FeePerDayCents   = 50
	MaxFeeCents      = 2000
	maxTextLength    = 200
	hoursInFeePeriod = 24 * time.Hour
)

func requireText(field, value string) (string, error) {
	value = strings.TrimSpace(value)
	switch {
	case value == "":
		return "", fmt.Errorf("%w: %s is required", ErrInvalid, field)
	case len([]rune(value)) > maxTextLength:
		return "", fmt.Errorf("%w: %s is longer than %d characters", ErrInvalid, field, maxTextLength)
	}
	return value, nil
}

func checkCanBorrow(m model.Member, b model.Book) error {
	switch {
	case m.FeesOwedCents > 0:
		return fmt.Errorf("%w: member owes %d cents in fees", ErrConflict, m.FeesOwedCents)
	case m.ActiveLoans >= MaxActiveLoans:
		return fmt.Errorf("%w: member already has %d books on loan", ErrConflict, MaxActiveLoans)
	case !b.Available:
		return fmt.Errorf("%w: book is already on loan", ErrConflict)
	}
	return nil
}

// overdueFee charges FeePerDayCents for every started day after due, up to MaxFeeCents.
func overdueFee(due, returned time.Time) int64 {
	late := returned.Sub(due)
	if late <= 0 {
		return 0
	}
	days := int64((late + hoursInFeePeriod - 1) / hoursInFeePeriod)
	return min(days*FeePerDayCents, MaxFeeCents)
}
