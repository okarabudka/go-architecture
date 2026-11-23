// Package memory is a driven adapter that implements app.Store in process
// memory. It backs fast tests and STORAGE=memory runs.
package memory

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/okarabudka/go-architecture/hexagonal/internal/app"
	"github.com/okarabudka/go-architecture/hexagonal/internal/domain"
)

// Store implements app.Store. Entities are stored by value, so callers
// never share pointers with the store.
type Store struct {
	mu   sync.RWMutex
	data data
}

var _ app.Store = (*Store)(nil)

// New returns an empty Store.
func New() *Store {
	return &Store{data: data{
		members: map[domain.MemberID]domain.Member{},
		books:   map[domain.BookID]domain.Book{},
		loans:   map[domain.LoanID]domain.Loan{},
	}}
}

// Members returns the member repository outside a unit of work.
func (s *Store) Members() app.Members { return lockedMembers{s} }

// Books returns the book repository outside a unit of work.
func (s *Store) Books() app.Books { return lockedBooks{s} }

// Loans returns the loan repository outside a unit of work.
func (s *Store) Loans() app.Loans { return lockedLoans{s} }

// Atomic serialises units of work and applies fn's changes only if it succeeds.
func (s *Store) Atomic(_ context.Context, fn func(app.Repositories) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	work := s.data.clone()
	if err := fn(&work); err != nil {
		return err
	}
	s.data = work
	return nil
}

type data struct {
	members map[domain.MemberID]domain.Member
	books   map[domain.BookID]domain.Book
	loans   map[domain.LoanID]domain.Loan
}

func (d *data) clone() data {
	return data{members: maps.Clone(d.members), books: maps.Clone(d.books), loans: maps.Clone(d.loans)}
}

func (d *data) Members() app.Members { return members{d} }
func (d *data) Books() app.Books     { return books{d} }
func (d *data) Loans() app.Loans     { return loans{d} }

type members struct{ d *data }

func (r members) Get(_ context.Context, id domain.MemberID) (*domain.Member, error) {
	m, ok := r.d.members[id]
	if !ok {
		return nil, domain.ErrMemberNotFound
	}
	return &m, nil
}

func (r members) Save(_ context.Context, m *domain.Member) error {
	r.d.members[m.ID()] = *m
	return nil
}

type books struct{ d *data }

func (r books) Get(_ context.Context, id domain.BookID) (*domain.Book, error) {
	b, ok := r.d.books[id]
	if !ok {
		return nil, domain.ErrBookNotFound
	}
	return &b, nil
}

func (r books) Save(_ context.Context, b *domain.Book) error {
	r.d.books[b.ID()] = *b
	return nil
}

type loans struct{ d *data }

func (r loans) Get(_ context.Context, id domain.LoanID) (*domain.Loan, error) {
	l, ok := r.d.loans[id]
	if !ok {
		return nil, domain.ErrLoanNotFound
	}
	return &l, nil
}

func (r loans) Save(_ context.Context, l *domain.Loan) error {
	r.d.loans[l.ID()] = *l
	return nil
}

func (r loans) ListByMember(_ context.Context, id domain.MemberID) ([]*domain.Loan, error) {
	var list []*domain.Loan
	for _, l := range r.d.loans {
		if l.MemberID() == id {
			list = append(list, &l)
		}
	}
	slices.SortFunc(list, func(a, b *domain.Loan) int {
		if c := b.BorrowedAt().Compare(a.BorrowedAt()); c != 0 {
			return c
		}
		return cmp.Compare(a.ID(), b.ID())
	})
	return list, nil
}

// The locked* types guard single calls made outside Atomic.

type lockedMembers struct{ s *Store }

func (r lockedMembers) Get(ctx context.Context, id domain.MemberID) (*domain.Member, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	return r.s.data.Members().Get(ctx, id)
}

func (r lockedMembers) Save(ctx context.Context, m *domain.Member) error {
	return r.s.Atomic(ctx, func(repos app.Repositories) error { return repos.Members().Save(ctx, m) })
}

type lockedBooks struct{ s *Store }

func (r lockedBooks) Get(ctx context.Context, id domain.BookID) (*domain.Book, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	return r.s.data.Books().Get(ctx, id)
}

func (r lockedBooks) Save(ctx context.Context, b *domain.Book) error {
	return r.s.Atomic(ctx, func(repos app.Repositories) error { return repos.Books().Save(ctx, b) })
}

type lockedLoans struct{ s *Store }

func (r lockedLoans) Get(ctx context.Context, id domain.LoanID) (*domain.Loan, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	return r.s.data.Loans().Get(ctx, id)
}

func (r lockedLoans) Save(ctx context.Context, l *domain.Loan) error {
	return r.s.Atomic(ctx, func(repos app.Repositories) error { return repos.Loans().Save(ctx, l) })
}

func (r lockedLoans) ListByMember(ctx context.Context, id domain.MemberID) ([]*domain.Loan, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	return r.s.data.Loans().ListByMember(ctx, id)
}
