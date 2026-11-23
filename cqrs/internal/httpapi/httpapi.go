// Package httpapi routes writes to the command handler and reads to the
// query side. The two never meet: POST answers with an ID at most, GET reads
// only the views.
package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/okarabudka/go-architecture/cqrs/internal/command"
	"github.com/okarabudka/go-architecture/cqrs/internal/query"
	"github.com/okarabudka/go-architecture/internal/platform/web"
)

// Commands is the write side as the API uses it.
type Commands interface {
	RegisterMember(ctx context.Context, name string) (string, error)
	PayFees(ctx context.Context, memberID string, amountCents int64) error
	AddBook(ctx context.Context, title, author string) (string, error)
	Borrow(ctx context.Context, memberID, bookID string) (string, error)
	Return(ctx context.Context, loanID string) error
}

// Queries is the read side as the API uses it.
type Queries interface {
	Member(ctx context.Context, id string) (query.Member, error)
	MemberLoans(ctx context.Context, memberID string) ([]query.Loan, error)
	Book(ctx context.Context, id string) (query.Book, error)
}

type created struct {
	ID string `json:"id"`
}

type api struct {
	cmd Commands
	qry Queries
	log *slog.Logger
}

// New returns the router.
func New(cmd Commands, qry Queries, log *slog.Logger) http.Handler {
	a := &api{cmd: cmd, qry: qry, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", web.Health)

	mux.HandleFunc("POST /members", a.registerMember)
	mux.HandleFunc("POST /members/{id}/payments", a.payFees)
	mux.HandleFunc("POST /books", a.addBook)
	mux.HandleFunc("POST /loans", a.borrow)
	mux.HandleFunc("POST /loans/{id}/return", a.returnBook)

	mux.HandleFunc("GET /members/{id}", a.getMember)
	mux.HandleFunc("GET /members/{id}/loans", a.memberLoans)
	mux.HandleFunc("GET /books/{id}", a.getBook)
	return web.Middleware(log, mux)
}

func (a *api) registerMember(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	id, err := a.cmd.RegisterMember(r.Context(), req.Name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/members/"+id)
	web.JSON(w, http.StatusCreated, created{ID: id})
}

func (a *api) payFees(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req struct {
		AmountCents int64 `json:"amount_cents"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := a.cmd.PayFees(r.Context(), id, req.AmountCents); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) addBook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title  string `json:"title"`
		Author string `json:"author"`
	}
	if !decode(w, r, &req) {
		return
	}
	id, err := a.cmd.AddBook(r.Context(), req.Title, req.Author)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/books/"+id)
	web.JSON(w, http.StatusCreated, created{ID: id})
}

func (a *api) borrow(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MemberID string `json:"member_id"`
		BookID   string `json:"book_id"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !web.ValidID(req.MemberID) || !web.ValidID(req.BookID) {
		web.Error(w, http.StatusBadRequest, "member_id and book_id must be UUIDs")
		return
	}
	id, err := a.cmd.Borrow(r.Context(), req.MemberID, req.BookID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	web.JSON(w, http.StatusCreated, created{ID: id})
}

func (a *api) returnBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := a.cmd.Return(r.Context(), id); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) getMember(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	m, err := a.qry.Member(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, m)
}

func (a *api) memberLoans(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	loans, err := a.qry.MemberLoans(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, loans)
}

func (a *api) getBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	b, err := a.qry.Book(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, b)
}

func (a *api) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, command.ErrInvalid):
		web.Error(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, command.ErrNotFound), errors.Is(err, query.ErrNotFound):
		web.Error(w, http.StatusNotFound, err.Error())
	case errors.Is(err, command.ErrConflict):
		web.Error(w, http.StatusConflict, err.Error())
	default:
		a.log.ErrorContext(r.Context(), "request failed", "error", err)
		web.Error(w, http.StatusInternalServerError, "internal error")
	}
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := web.Decode(w, r, dst); err != nil {
		web.Error(w, http.StatusBadRequest, err.Error())
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !web.ValidID(id) {
		web.Error(w, http.StatusNotFound, "not found")
		return "", false
	}
	return id, true
}
