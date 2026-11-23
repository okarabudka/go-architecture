package domain

import (
	"fmt"
	"time"
)

// Cents is an amount of money in the smallest currency unit.
type Cents int64

// Lending policy.
const (
	LoanPeriod     = 14 * 24 * time.Hour
	MaxActiveLoans = 3
	FeePerDay      = Cents(50)
	MaxFee         = Cents(2000)
)

// OverdueFee charges FeePerDay for every started day after due, capped at MaxFee.
func OverdueFee(due, returned time.Time) Cents {
	late := returned.Sub(due)
	if late <= 0 {
		return 0
	}
	const day = 24 * time.Hour
	days := Cents((late + day - 1) / day)
	return min(days*FeePerDay, MaxFee)
}

// NewPayment validates an amount a member pays.
func NewPayment(amount int64) (Cents, error) {
	if amount <= 0 {
		return 0, fmt.Errorf("%w: amount must be positive", ErrInvalid)
	}
	return Cents(amount), nil
}
