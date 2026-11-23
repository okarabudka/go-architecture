// Package handler is the presentation layer of the layered style: it decodes
// requests, calls the service and encodes the model as JSON.
package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/okarabudka/go-architecture/internal/platform/web"
	"github.com/okarabudka/go-architecture/layered/internal/service"
)

// Handler serves the library API.
type Handler struct {
	svc *service.Library
	log *slog.Logger
}

// New returns the router with all routes.
func New(svc *service.Library, log *slog.Logger) http.Handler {
	h := &Handler{svc: svc, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", web.Health)
	mux.HandleFunc("POST /members", h.registerMember)
	mux.HandleFunc("GET /members/{id}", h.getMember)
	mux.HandleFunc("GET /members/{id}/loans", h.memberLoans)
	mux.HandleFunc("POST /members/{id}/payments", h.payFees)
	mux.HandleFunc("POST /books", h.addBook)
	mux.HandleFunc("GET /books/{id}", h.getBook)
	mux.HandleFunc("POST /loans", h.borrow)
	mux.HandleFunc("POST /loans/{id}/return", h.returnBook)
	return web.Middleware(log, mux)
}

func (h *Handler) registerMember(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := web.Decode(w, r, &req); err != nil {
		web.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	m, err := h.svc.RegisterMember(r.Context(), req.Name)
	h.respond(w, r, http.StatusCreated, m, err)
}

func (h *Handler) getMember(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	m, err := h.svc.Member(r.Context(), id)
	h.respond(w, r, http.StatusOK, m, err)
}

func (h *Handler) memberLoans(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	loans, err := h.svc.MemberLoans(r.Context(), id)
	h.respond(w, r, http.StatusOK, loans, err)
}

func (h *Handler) payFees(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req struct {
		AmountCents int64 `json:"amount_cents"`
	}
	if err := web.Decode(w, r, &req); err != nil {
		web.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	m, err := h.svc.PayFees(r.Context(), id, req.AmountCents)
	h.respond(w, r, http.StatusOK, m, err)
}

func (h *Handler) addBook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title  string `json:"title"`
		Author string `json:"author"`
	}
	if err := web.Decode(w, r, &req); err != nil {
		web.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	b, err := h.svc.AddBook(r.Context(), req.Title, req.Author)
	h.respond(w, r, http.StatusCreated, b, err)
}

func (h *Handler) getBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	b, err := h.svc.Book(r.Context(), id)
	h.respond(w, r, http.StatusOK, b, err)
}

func (h *Handler) borrow(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MemberID string `json:"member_id"`
		BookID   string `json:"book_id"`
	}
	if err := web.Decode(w, r, &req); err != nil {
		web.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	if !web.ValidID(req.MemberID) || !web.ValidID(req.BookID) {
		web.Error(w, http.StatusBadRequest, "member_id and book_id must be UUIDs")
		return
	}
	loan, err := h.svc.Borrow(r.Context(), req.MemberID, req.BookID)
	h.respond(w, r, http.StatusCreated, loan, err)
}

func (h *Handler) returnBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	loan, err := h.svc.Return(r.Context(), id)
	h.respond(w, r, http.StatusOK, loan, err)
}

func (h *Handler) respond(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	switch {
	case err == nil:
		web.JSON(w, status, body)
	case errors.Is(err, service.ErrInvalid):
		web.Error(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrNotFound):
		web.Error(w, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrConflict):
		web.Error(w, http.StatusConflict, err.Error())
	default:
		h.log.ErrorContext(r.Context(), "request failed", "error", err)
		web.Error(w, http.StatusInternalServerError, "internal error")
	}
}

func pathID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !web.ValidID(id) {
		web.Error(w, http.StatusNotFound, "not found")
		return "", false
	}
	return id, true
}
