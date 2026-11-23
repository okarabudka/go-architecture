package command

import (
	"errors"
	"testing"
	"time"
)

var t0 = time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)

func TestOverdueFee(t *testing.T) {
	tests := []struct {
		name string
		late time.Duration
		want int64
	}{
		{"early", -time.Hour, 0},
		{"on time", 0, 0},
		{"one second late", time.Second, 50},
		{"one day late", 24 * time.Hour, 50},
		{"a day and a second", 24*time.Hour + time.Second, 100},
		{"capped", 1000 * 24 * time.Hour, MaxFeeCents},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := overdueFee(t0, t0.Add(tt.late)); got != tt.want {
				t.Errorf("overdueFee() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestLend(t *testing.T) {
	tests := []struct {
		name    string
		member  Member
		book    Book
		wantErr error
	}{
		{"allowed", Member{ID: "m", ActiveLoans: MaxActiveLoans - 1}, Book{ID: "b"}, nil},
		{"unpaid fees", Member{ID: "m", FeesOwedCents: 50}, Book{ID: "b"}, ErrConflict},
		{"loan limit", Member{ID: "m", ActiveLoans: MaxActiveLoans}, Book{ID: "b"}, ErrConflict},
		{"book on loan", Member{ID: "m"}, Book{ID: "b", OnLoan: true}, ErrConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, b, loan, err := lend(tt.member, tt.book, "l", t0)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if !b.OnLoan || m.ActiveLoans != tt.member.ActiveLoans+1 || !loan.DueAt.Equal(t0.Add(LoanPeriod)) {
				t.Fatalf("lend() = %+v, %+v, %+v", m, b, loan)
			}
		})
	}
}

func TestGiveBack(t *testing.T) {
	m, b, loan, err := lend(Member{ID: "m"}, Book{ID: "b"}, "l", t0)
	if err != nil {
		t.Fatal(err)
	}

	loan, m, b, err = giveBack(loan, m, b, loan.DueAt.Add(3*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if loan.FeeCents != 150 || m.FeesOwedCents != 150 || m.ActiveLoans != 0 || b.OnLoan || loan.ReturnedAt == nil {
		t.Fatalf("giveBack() = %+v, %+v, %+v", loan, m, b)
	}
	if _, _, _, err := giveBack(loan, m, b, t0); !errors.Is(err, ErrConflict) {
		t.Fatalf("second giveBack() = %v, want ErrConflict", err)
	}
}

func TestPay(t *testing.T) {
	tests := []struct {
		name     string
		owed     int64
		amount   int64
		wantOwed int64
		wantErr  error
	}{
		{"partial", 300, 100, 200, nil},
		{"all", 300, 300, 0, nil},
		{"too much", 300, 301, 300, ErrConflict},
		{"zero", 300, 0, 300, ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := pay(Member{ID: "m", FeesOwedCents: tt.owed}, tt.amount)
			if !errors.Is(err, tt.wantErr) || m.FeesOwedCents != tt.wantOwed {
				t.Fatalf("pay() = %+v, %v; want owed %d, err %v", m, err, tt.wantOwed, tt.wantErr)
			}
		})
	}
}
