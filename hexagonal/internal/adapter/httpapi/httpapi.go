// Package httpapi is the driving adapter: it translates HTTP requests into
// use case calls and domain results into JSON. The JSON shapes live here,
// not on the domain types.
package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/okarabudka/go-architecture/hexagonal/internal/app"
	"github.com/okarabudka/go-architecture/hexagonal/internal/domain"
	"github.com/okarabudka/go-architecture/internal/platform/web"
)

type memberJSON struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	FeesOwedCents int64  `json:"fees_owed_cents"`
	ActiveLoans   int    `json:"active_loans"`
}

type bookJSON struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Author    string `json:"author"`
	Available bool   `json:"available"`
}

type loanJSON struct {
	ID         string     `json:"id"`
	MemberID   string     `json:"member_id"`
	BookID     string     `json:"book_id"`
	BorrowedAt time.Time  `json:"borrowed_at"`
	DueAt      time.Time  `json:"due_at"`
	ReturnedAt *time.Time `json:"returned_at,omitempty"`
	FeeCents   int64      `json:"fee_cents"`
}

func toMember(m *domain.Member) memberJSON {
	return memberJSON{ID: string(m.ID()), Name: m.Name(), FeesOwedCents: int64(m.FeesOwed()), ActiveLoans: m.ActiveLoans()}
}

func toBook(b *domain.Book) bookJSON {
	return bookJSON{ID: string(b.ID()), Title: b.Title(), Author: b.Author(), Available: b.Available()}
}

func toLoan(l *domain.Loan) loanJSON {
	return loanJSON{
		ID: string(l.ID()), MemberID: string(l.MemberID()), BookID: string(l.BookID()),
		BorrowedAt: l.BorrowedAt(), DueAt: l.DueAt(), ReturnedAt: l.ReturnedAt(), FeeCents: int64(l.Fee()),
	}
}

type api struct {
	lib *app.Library
	log *slog.Logger
}

// New returns the router. The adapter calls the use cases directly: an
// interface in between would add nothing, since tests drive it with the
// in-memory store.
func New(lib *app.Library, log *slog.Logger) http.Handler {
	a := &api{lib: lib, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", web.Health)
	mux.HandleFunc("POST /members", a.registerMember)
	mux.HandleFunc("GET /members/{id}", a.getMember)
	mux.HandleFunc("GET /members/{id}/loans", a.memberLoans)
	mux.HandleFunc("POST /members/{id}/payments", a.payFees)
	mux.HandleFunc("POST /books", a.addBook)
	mux.HandleFunc("GET /books/{id}", a.getBook)
	mux.HandleFunc("POST /loans", a.borrow)
	mux.HandleFunc("POST /loans/{id}/return", a.returnBook)
	return web.Middleware(log, mux)
}

func (a *api) registerMember(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	m, err := a.lib.RegisterMember(r.Context(), req.Name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	web.JSON(w, http.StatusCreated, toMember(m))
}

func (a *api) getMember(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	m, err := a.lib.Member(r.Context(), domain.MemberID(id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, toMember(m))
}

func (a *api) memberLoans(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	loans, err := a.lib.MemberLoans(r.Context(), domain.MemberID(id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]loanJSON, 0, len(loans))
	for _, l := range loans {
		out = append(out, toLoan(l))
	}
	web.JSON(w, http.StatusOK, out)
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
	m, err := a.lib.PayFees(r.Context(), domain.MemberID(id), req.AmountCents)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, toMember(m))
}

func (a *api) addBook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title  string `json:"title"`
		Author string `json:"author"`
	}
	if !decode(w, r, &req) {
		return
	}
	b, err := a.lib.AddBook(r.Context(), req.Title, req.Author)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	web.JSON(w, http.StatusCreated, toBook(b))
}

func (a *api) getBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	b, err := a.lib.Book(r.Context(), domain.BookID(id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, toBook(b))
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
	loan, err := a.lib.Borrow(r.Context(), domain.MemberID(req.MemberID), domain.BookID(req.BookID))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	web.JSON(w, http.StatusCreated, toLoan(loan))
}

func (a *api) returnBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	loan, err := a.lib.Return(r.Context(), domain.LoanID(id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, toLoan(loan))
}

// fail maps domain error kinds to status codes.
func (a *api) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, domain.ErrInvalid):
		web.Error(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, domain.ErrNotFound):
		web.Error(w, http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrConflict):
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
