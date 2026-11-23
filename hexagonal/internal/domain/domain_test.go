package domain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/okarabudka/go-architecture/hexagonal/internal/domain"
)

var t0 = time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)

func TestOverdueFee(t *testing.T) {
	due := t0
	tests := []struct {
		name     string
		returned time.Time
		want     domain.Cents
	}{
		{"early", due.Add(-time.Hour), 0},
		{"exactly on time", due, 0},
		{"one second late starts a day", due.Add(time.Second), 50},
		{"exactly one day late", due.Add(24 * time.Hour), 50},
		{"a day and a minute late", due.Add(24*time.Hour + time.Minute), 100},
		{"ten days late", due.Add(10 * 24 * time.Hour), 500},
		{"capped", due.Add(100 * 24 * time.Hour), domain.MaxFee},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := domain.OverdueFee(due, tt.returned); got != tt.want {
				t.Errorf("OverdueFee() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestNewMemberValidatesName(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{"trimmed", "  Ada Lovelace ", "Ada Lovelace", false},
		{"empty", "", "", true},
		{"blank", "   ", "", true},
		{"too long", strings.Repeat("ä", 201), "", true},
		{"max length counts runes", strings.Repeat("ä", 200), strings.Repeat("ä", 200), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := domain.NewMember("m1", tt.input)
			if tt.wantErr {
				if !errors.Is(err, domain.ErrInvalid) {
					t.Fatalf("err = %v, want ErrInvalid", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if m.Name() != tt.want {
				t.Errorf("Name() = %q, want %q", m.Name(), tt.want)
			}
		})
	}
}

func TestLend(t *testing.T) {
	tests := []struct {
		name    string
		member  *domain.Member
		book    *domain.Book
		wantErr error
	}{
		{"member in good standing", domain.RestoreMember("m", "Ada", 0, 2), domain.RestoreBook("b", "T", "A", false), nil},
		{"book on loan", domain.RestoreMember("m", "Ada", 0, 0), domain.RestoreBook("b", "T", "A", true), domain.ErrBookOnLoan},
		{"loan limit", domain.RestoreMember("m", "Ada", 0, domain.MaxActiveLoans), domain.RestoreBook("b", "T", "A", false), domain.ErrLoanLimitReached},
		{"unpaid fees", domain.RestoreMember("m", "Ada", 1, 0), domain.RestoreBook("b", "T", "A", false), domain.ErrFeesOutstanding},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loansBefore := tt.member.ActiveLoans()
			availableBefore := tt.book.Available()

			loan, err := domain.Lend("l", tt.member, tt.book, t0)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) || !errors.Is(err, domain.ErrConflict) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				if tt.member.ActiveLoans() != loansBefore || tt.book.Available() != availableBefore {
					t.Fatal("a rejected loan must not change member or book")
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if tt.book.Available() {
				t.Error("book still available after lending")
			}
			if tt.member.ActiveLoans() != loansBefore+1 {
				t.Errorf("ActiveLoans() = %d, want %d", tt.member.ActiveLoans(), loansBefore+1)
			}
			if !loan.DueAt().Equal(t0.Add(domain.LoanPeriod)) {
				t.Errorf("DueAt() = %v, want %v", loan.DueAt(), t0.Add(domain.LoanPeriod))
			}
		})
	}
}

func TestReturn(t *testing.T) {
	lendAt := t0
	tests := []struct {
		name     string
		returnAt time.Time
		wantFee  domain.Cents
	}{
		{"on time", lendAt.Add(domain.LoanPeriod), 0},
		{"three days late", lendAt.Add(domain.LoanPeriod + 3*24*time.Hour), 150},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := domain.RestoreMember("m", "Ada", 0, 0)
			b := domain.RestoreBook("b", "T", "A", false)
			loan, err := domain.Lend("l", m, b, lendAt)
			if err != nil {
				t.Fatal(err)
			}

			if err := domain.Return(loan, m, b, tt.returnAt); err != nil {
				t.Fatalf("Return() = %v", err)
			}

			if loan.Fee() != tt.wantFee || m.FeesOwed() != tt.wantFee {
				t.Errorf("fee = %d, owed = %d, want %d", loan.Fee(), m.FeesOwed(), tt.wantFee)
			}
			if !b.Available() || m.ActiveLoans() != 0 || loan.ReturnedAt() == nil {
				t.Error("return must free the book, decrement active loans and close the loan")
			}
			if err := domain.Return(loan, m, b, tt.returnAt); !errors.Is(err, domain.ErrLoanAlreadyClosed) {
				t.Errorf("second Return() = %v, want ErrLoanAlreadyClosed", err)
			}
		})
	}
}

func TestReturnRejectsForeignMember(t *testing.T) {
	m := domain.RestoreMember("m", "Ada", 0, 0)
	b := domain.RestoreBook("b", "T", "A", false)
	loan, err := domain.Lend("l", m, b, t0)
	if err != nil {
		t.Fatal(err)
	}

	other := domain.RestoreMember("x", "Bob", 0, 1)
	if err := domain.Return(loan, other, b, t0); !errors.Is(err, domain.ErrLoanMismatch) {
		t.Fatalf("Return() = %v, want ErrLoanMismatch", err)
	}
}

func TestPay(t *testing.T) {
	tests := []struct {
		name     string
		owed     domain.Cents
		pay      int64
		wantOwed domain.Cents
		wantErr  error
	}{
		{"partial", 300, 100, 200, nil},
		{"full", 300, 300, 0, nil},
		{"more than owed", 300, 301, 300, domain.ErrPaymentExceedsFees},
		{"zero", 300, 0, 300, domain.ErrInvalid},
		{"negative", 300, -5, 300, domain.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := domain.RestoreMember("m", "Ada", tt.owed, 0)

			amount, err := domain.NewPayment(tt.pay)
			if err == nil {
				err = m.Pay(amount)
			}

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if m.FeesOwed() != tt.wantOwed {
				t.Errorf("FeesOwed() = %d, want %d", m.FeesOwed(), tt.wantOwed)
			}
		})
	}
}
