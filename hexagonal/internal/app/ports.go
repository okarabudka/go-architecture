// Package app holds the use cases of the hexagonal service and the ports
// (interfaces) they need. Adapters implement the ports; the use cases never
// see SQL or HTTP.
package app

import (
	"context"

	"github.com/okarabudka/go-architecture/hexagonal/internal/domain"
)

// Members stores members. Get returns domain.ErrNotFound for unknown IDs.
type Members interface {
	Get(ctx context.Context, id domain.MemberID) (*domain.Member, error)
	Save(ctx context.Context, m *domain.Member) error
}

// Books stores books. Get returns domain.ErrNotFound for unknown IDs.
type Books interface {
	Get(ctx context.Context, id domain.BookID) (*domain.Book, error)
	Save(ctx context.Context, b *domain.Book) error
}

// Loans stores loans. Get returns domain.ErrNotFound for unknown IDs.
type Loans interface {
	Get(ctx context.Context, id domain.LoanID) (*domain.Loan, error)
	Save(ctx context.Context, l *domain.Loan) error
	ListByMember(ctx context.Context, id domain.MemberID) ([]*domain.Loan, error)
}

// Repositories groups the stores one unit of work operates on.
type Repositories interface {
	Members() Members
	Books() Books
	Loans() Loans
}

// Store is the driven port for persistence. Atomic runs fn so that either
// all of its saves happen or none, and entities read inside fn cannot be
// changed concurrently until it returns.
type Store interface {
	Repositories
	Atomic(ctx context.Context, fn func(Repositories) error) error
}
