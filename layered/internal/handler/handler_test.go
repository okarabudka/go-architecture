package handler_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/okarabudka/go-architecture/internal/platform/pgtest"
	"github.com/okarabudka/go-architecture/layered/internal/handler"
	"github.com/okarabudka/go-architecture/layered/internal/repository"
	"github.com/okarabudka/go-architecture/layered/internal/service"
	"github.com/okarabudka/go-architecture/layered/migrations"
)

// The handler depends on the concrete service, which depends on the
// concrete repository: an HTTP test of the layered style is a full-stack test.
func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	now := func() time.Time { return time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC) }
	svc := service.New(repository.New(pgtest.New(t, migrations.FS)), now)
	srv := httptest.NewServer(handler.New(svc, slog.New(slog.DiscardHandler)))
	t.Cleanup(srv.Close)
	return srv
}

func do(t *testing.T, srv *httptest.Server, method, path, body string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if len(raw) > 0 && raw[0] == '{' {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode %s: %v", raw, err)
		}
	}
	return resp.StatusCode, out
}

func TestAPI(t *testing.T) {
	t.Parallel()
	srv := newServer(t)

	_, member := do(t, srv, http.MethodPost, "/members", `{"name":"Ada"}`)
	_, book := do(t, srv, http.MethodPost, "/books", `{"title":"Dune","author":"Frank Herbert"}`)
	memberID, _ := member["id"].(string)
	bookID, _ := book["id"].(string)
	borrow := `{"member_id":"` + memberID + `","book_id":"` + bookID + `"}`
	status, loan := do(t, srv, http.MethodPost, "/loans", borrow)
	if status != http.StatusCreated || loan["due_at"] != "2026-03-15T10:00:00Z" {
		t.Fatalf("POST /loans = %d %v", status, loan)
	}
	loanID, _ := loan["id"].(string)
	unknown := uuid.NewString()

	tests := []struct {
		name, method, path, body string
		want                     int
	}{
		{"health", http.MethodGet, "/healthz", "", http.StatusOK},
		{"get member", http.MethodGet, "/members/" + memberID, "", http.StatusOK},
		{"get book", http.MethodGet, "/books/" + bookID, "", http.StatusOK},
		{"member loans", http.MethodGet, "/members/" + memberID + "/loans", "", http.StatusOK},
		{"book already on loan", http.MethodPost, "/loans", borrow, http.StatusConflict},
		{"return", http.MethodPost, "/loans/" + loanID + "/return", "", http.StatusOK},
		{"return again", http.MethodPost, "/loans/" + loanID + "/return", "", http.StatusConflict},
		{"malformed JSON", http.MethodPost, "/books", `{`, http.StatusBadRequest},
		{"empty name", http.MethodPost, "/members", `{"name":" "}`, http.StatusBadRequest},
		{"bad borrow ids", http.MethodPost, "/loans", `{"member_id":"1","book_id":"2"}`, http.StatusBadRequest},
		{"malformed id", http.MethodGet, "/books/abc", "", http.StatusNotFound},
		{"unknown member", http.MethodGet, "/members/" + unknown, "", http.StatusNotFound},
		{"unknown loan", http.MethodPost, "/loans/" + unknown + "/return", "", http.StatusNotFound},
		{"overpay", http.MethodPost, "/members/" + memberID + "/payments", `{"amount_cents":5}`, http.StatusConflict},
	}
	for _, tt := range tests {
		// Cases run in order: the second return depends on the first.
		if status, body := do(t, srv, tt.method, tt.path, tt.body); status != tt.want {
			t.Errorf("%s: %s %s = %d %v, want %d", tt.name, tt.method, tt.path, status, body, tt.want)
		}
	}
}
