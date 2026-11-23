package httpapi_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/okarabudka/go-architecture/cqrs/internal/command"
	"github.com/okarabudka/go-architecture/cqrs/internal/httpapi"
	"github.com/okarabudka/go-architecture/cqrs/internal/query"
)

// fakeCommands returns err from every command and records the last call.
type fakeCommands struct {
	err  error
	last string
}

func (f *fakeCommands) RegisterMember(_ context.Context, name string) (string, error) {
	f.last = "register " + name
	return "11111111-1111-1111-1111-111111111111", f.err
}

func (f *fakeCommands) PayFees(_ context.Context, id string, amount int64) error {
	f.last = fmt.Sprintf("pay %s %d", id, amount)
	return f.err
}

func (f *fakeCommands) AddBook(_ context.Context, title, author string) (string, error) {
	f.last = "add " + title + " by " + author
	return "22222222-2222-2222-2222-222222222222", f.err
}

func (f *fakeCommands) Borrow(_ context.Context, memberID, bookID string) (string, error) {
	f.last = "borrow " + bookID + " for " + memberID
	return "33333333-3333-3333-3333-333333333333", f.err
}

func (f *fakeCommands) Return(_ context.Context, id string) error {
	f.last = "return " + id
	return f.err
}

type fakeQueries struct{ err error }

func (f fakeQueries) Member(_ context.Context, id string) (query.Member, error) {
	return query.Member{ID: id, Name: "Ada"}, f.err
}

func (f fakeQueries) MemberLoans(context.Context, string) ([]query.Loan, error) {
	return []query.Loan{}, f.err
}

func (f fakeQueries) Book(_ context.Context, id string) (query.Book, error) {
	return query.Book{ID: id, Title: "Dune"}, f.err
}

func TestRoutes(t *testing.T) {
	id := uuid.NewString()
	tests := []struct {
		name, method, path, body string
		cmdErr, qryErr           error
		wantStatus               int
		wantBody, wantCall       string
	}{
		{name: "register", method: "POST", path: "/members", body: `{"name":"Ada"}`,
			wantStatus: 201, wantBody: `{"id":"11111111-1111-1111-1111-111111111111"}`, wantCall: "register Ada"},
		{name: "add book", method: "POST", path: "/books", body: `{"title":"Dune","author":"Herbert"}`,
			wantStatus: 201, wantCall: "add Dune by Herbert"},
		{name: "borrow", method: "POST", path: "/loans", body: `{"member_id":"` + id + `","book_id":"` + id + `"}`,
			wantStatus: 201, wantCall: "borrow " + id + " for " + id},
		{name: "return", method: "POST", path: "/loans/" + id + "/return", wantStatus: 204, wantCall: "return " + id},
		{name: "pay", method: "POST", path: "/members/" + id + "/payments", body: `{"amount_cents":50}`,
			wantStatus: 204, wantCall: "pay " + id + " 50"},
		{name: "get member", method: "GET", path: "/members/" + id, wantStatus: 200, wantBody: `"name":"Ada"`},
		{name: "member loans", method: "GET", path: "/members/" + id + "/loans", wantStatus: 200, wantBody: `[]`},
		{name: "get book", method: "GET", path: "/books/" + id, wantStatus: 200, wantBody: `"title":"Dune"`},

		{name: "invalid", method: "POST", path: "/members", body: `{"name":""}`,
			cmdErr: command.ErrInvalid, wantStatus: 400, wantCall: "register "},
		{name: "conflict", method: "POST", path: "/loans/" + id + "/return",
			cmdErr: command.ErrConflict, wantStatus: 409, wantCall: "return " + id},
		{name: "command not found", method: "POST", path: "/loans/" + id + "/return",
			cmdErr: command.ErrNotFound, wantStatus: 404, wantCall: "return " + id},
		{name: "query not found", method: "GET", path: "/books/" + id, qryErr: query.ErrNotFound, wantStatus: 404},
		{name: "unexpected error hides details", method: "GET", path: "/books/" + id,
			qryErr: fmt.Errorf("connection refused"), wantStatus: 500, wantBody: `{"error":"internal error"}`},
		{name: "malformed id", method: "GET", path: "/members/x", wantStatus: 404},
		{name: "malformed body", method: "POST", path: "/books", body: `[]`, wantStatus: 400},
		{name: "borrow with bad ids", method: "POST", path: "/loans", body: `{"member_id":"a","book_id":"b"}`, wantStatus: 400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := &fakeCommands{err: tt.cmdErr}
			h := httpapi.New(cmd, fakeQueries{err: tt.qryErr}, slog.New(slog.DiscardHandler))
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), tt.method, tt.path, strings.NewReader(tt.body))

			h.ServeHTTP(rec, req)

			body, _ := io.ReadAll(rec.Body)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, body)
			}
			if !strings.Contains(string(body), tt.wantBody) {
				t.Errorf("body = %s, want it to contain %s", body, tt.wantBody)
			}
			if cmd.last != tt.wantCall {
				t.Errorf("command = %q, want %q", cmd.last, tt.wantCall)
			}
		})
	}
}
