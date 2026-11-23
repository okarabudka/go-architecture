package command_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"testing"
	"time"

	"github.com/okarabudka/go-architecture/cqrs/internal/command"
	"github.com/okarabudka/go-architecture/cqrs/internal/event"
)

// fakeStore keeps the write model in maps and applies a unit of work only
// when it succeeds, like a database transaction.
type fakeStore struct {
	members map[string]command.Member
	books   map[string]command.Book
	loans   map[string]command.Loan
	outbox  []event.Envelope
}

func newFakeStore() *fakeStore {
	return &fakeStore{members: map[string]command.Member{}, books: map[string]command.Book{}, loans: map[string]command.Loan{}}
}

func (s *fakeStore) Atomic(_ context.Context, fn func(command.Tx) error) error {
	tx := &fakeTx{
		members: maps.Clone(s.members), books: maps.Clone(s.books), loans: maps.Clone(s.loans),
	}
	if err := fn(tx); err != nil {
		return err
	}
	s.members, s.books, s.loans = tx.members, tx.books, tx.loans
	s.outbox = append(s.outbox, tx.outbox...)
	return nil
}

type fakeTx struct {
	members map[string]command.Member
	books   map[string]command.Book
	loans   map[string]command.Loan
	outbox  []event.Envelope
}

func get[T any](m map[string]T, id, what string) (T, error) {
	v, ok := m[id]
	if !ok {
		return v, fmt.Errorf("%w: %s", command.ErrNotFound, what)
	}
	return v, nil
}

func (t *fakeTx) Member(_ context.Context, id string) (command.Member, error) {
	return get(t.members, id, "member")
}
func (t *fakeTx) SaveMember(_ context.Context, m command.Member) error {
	t.members[m.ID] = m
	return nil
}
func (t *fakeTx) Book(_ context.Context, id string) (command.Book, error) {
	return get(t.books, id, "book")
}
func (t *fakeTx) SaveBook(_ context.Context, b command.Book) error { t.books[b.ID] = b; return nil }
func (t *fakeTx) Loan(_ context.Context, id string) (command.Loan, error) {
	return get(t.loans, id, "loan")
}
func (t *fakeTx) SaveLoan(_ context.Context, l command.Loan) error { t.loans[l.ID] = l; return nil }
func (t *fakeTx) Append(_ context.Context, events ...event.Envelope) error {
	t.outbox = append(t.outbox, events...)
	return nil
}

type fixture struct {
	store *fakeStore
	now   time.Time
	h     *command.Handler
}

func newFixture() *fixture {
	f := &fixture{store: newFakeStore(), now: time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)}
	var seq int
	newID := func() string { seq++; return "id-" + strconv.Itoa(seq) }
	f.h = command.NewHandler(f.store, func() time.Time { return f.now }, newID)
	return f
}

func (f *fixture) eventTypes() []event.Type {
	types := make([]event.Type, 0, len(f.store.outbox))
	for _, e := range f.store.outbox {
		types = append(types, e.Type)
	}
	return types
}

func TestCommandsEmitEvents(t *testing.T) {
	ctx := context.Background()
	f := newFixture()

	memberID, err := f.h.RegisterMember(ctx, "Ada")
	if err != nil {
		t.Fatal(err)
	}
	bookID, err := f.h.AddBook(ctx, "Dune", "Frank Herbert")
	if err != nil {
		t.Fatal(err)
	}
	loanID, err := f.h.Borrow(ctx, memberID, bookID)
	if err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(command.LoanPeriod + 24*time.Hour)
	if err := f.h.Return(ctx, loanID); err != nil {
		t.Fatal(err)
	}
	if err := f.h.PayFees(ctx, memberID, 50); err != nil {
		t.Fatal(err)
	}

	want := []event.Type{
		event.TypeMemberRegistered, event.TypeBookAdded, event.TypeBookLent, event.TypeBookReturned, event.TypeFeesPaid,
	}
	if got := f.eventTypes(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
	var returned event.BookReturned
	if err := f.store.outbox[3].Decode(&returned); err != nil {
		t.Fatal(err)
	}
	if returned.FeeCents != 50 || returned.LoanID != loanID {
		t.Errorf("BookReturned = %+v, want fee 50 for %s", returned, loanID)
	}
	if m := f.store.members[memberID]; m.FeesOwedCents != 0 || m.ActiveLoans != 0 {
		t.Errorf("member = %+v, want no fees and no loans", m)
	}
}

func TestRejectedCommandChangesNothing(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	ada, _ := f.h.RegisterMember(ctx, "Ada")
	bob, _ := f.h.RegisterMember(ctx, "Bob")
	book, _ := f.h.AddBook(ctx, "Dune", "Frank Herbert")
	if _, err := f.h.Borrow(ctx, ada, book); err != nil {
		t.Fatal(err)
	}
	eventsBefore := len(f.store.outbox)
	bobBefore := f.store.members[bob]

	_, err := f.h.Borrow(ctx, bob, book)

	if !errors.Is(err, command.ErrConflict) {
		t.Fatalf("Borrow() = %v, want ErrConflict", err)
	}
	if len(f.store.outbox) != eventsBefore || f.store.members[bob] != bobBefore {
		t.Fatal("a rejected command must neither change state nor emit events")
	}
}

func TestCommandErrors(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	member, _ := f.h.RegisterMember(ctx, "Ada")

	tests := []struct {
		name string
		call func() error
		want error
	}{
		{"empty name", func() error { _, err := f.h.RegisterMember(ctx, ""); return err }, command.ErrInvalid},
		{"empty title", func() error { _, err := f.h.AddBook(ctx, "", "A"); return err }, command.ErrInvalid},
		{"unknown book", func() error { _, err := f.h.Borrow(ctx, member, "nope"); return err }, command.ErrNotFound},
		{"unknown member", func() error { _, err := f.h.Borrow(ctx, "nope", "nope"); return err }, command.ErrNotFound},
		{"unknown loan", func() error { return f.h.Return(ctx, "nope") }, command.ErrNotFound},
		{"overpay", func() error { return f.h.PayFees(ctx, member, 1) }, command.ErrConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
		})
	}
}
