package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/okarabudka/go-architecture/layered/internal/model"
)

func TestOverdueFee(t *testing.T) {
	due := time.Date(2026, 3, 15, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		returned time.Time
		want     int64
	}{
		{"early", due.Add(-time.Hour), 0},
		{"on time", due, 0},
		{"one second late", due.Add(time.Second), 50},
		{"two days late", due.Add(48 * time.Hour), 100},
		{"capped", due.Add(365 * 24 * time.Hour), MaxFeeCents},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := overdueFee(due, tt.returned); got != tt.want {
				t.Errorf("overdueFee() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestCheckCanBorrow(t *testing.T) {
	available := model.Book{Available: true}
	tests := []struct {
		name    string
		member  model.Member
		book    model.Book
		wantErr bool
	}{
		{"allowed", model.Member{ActiveLoans: MaxActiveLoans - 1}, available, false},
		{"unpaid fees", model.Member{FeesOwedCents: 1}, available, true},
		{"loan limit", model.Member{ActiveLoans: MaxActiveLoans}, available, true},
		{"book on loan", model.Member{}, model.Book{Available: false}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkCanBorrow(tt.member, tt.book)
			if tt.wantErr != errors.Is(err, ErrConflict) {
				t.Fatalf("checkCanBorrow() = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestRequireText(t *testing.T) {
	tests := []struct {
		name, input, want string
		wantErr           bool
	}{
		{"trimmed", " Dune ", "Dune", false},
		{"empty", "  ", "", true},
		{"too long", strings.Repeat("x", maxTextLength+1), "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := requireText("title", tt.input)
			if tt.wantErr != errors.Is(err, ErrInvalid) || got != tt.want {
				t.Fatalf("requireText() = %q, %v", got, err)
			}
		})
	}
}
