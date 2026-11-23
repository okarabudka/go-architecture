package httpapi_test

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

	"github.com/okarabudka/go-architecture/hexagonal/internal/adapter/httpapi"
	"github.com/okarabudka/go-architecture/hexagonal/internal/adapter/memory"
	"github.com/okarabudka/go-architecture/hexagonal/internal/app"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	now := func() time.Time { return time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC) }
	lib := app.New(memory.New(), now, uuid.NewString)
	srv := httptest.NewServer(httpapi.New(lib, slog.New(slog.DiscardHandler)))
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

func TestLendingFlow(t *testing.T) {
	srv := newServer(t)

	status, member := do(t, srv, http.MethodPost, "/members", `{"name":"Ada"}`)
	if status != http.StatusCreated || member["name"] != "Ada" {
		t.Fatalf("POST /members = %d %v", status, member)
	}
	status, book := do(t, srv, http.MethodPost, "/books", `{"title":"Dune","author":"Frank Herbert"}`)
	if status != http.StatusCreated || book["available"] != true {
		t.Fatalf("POST /books = %d %v", status, book)
	}

	borrow := `{"member_id":"` + member["id"].(string) + `","book_id":"` + book["id"].(string) + `"}`
	status, loan := do(t, srv, http.MethodPost, "/loans", borrow)
	if status != http.StatusCreated || loan["due_at"] != "2026-03-15T10:00:00Z" {
		t.Fatalf("POST /loans = %d %v", status, loan)
	}
	if status, body := do(t, srv, http.MethodPost, "/loans", borrow); status != http.StatusConflict {
		t.Fatalf("second POST /loans = %d %v, want 409", status, body)
	}
	if status, body := do(t, srv, http.MethodGet, "/books/"+book["id"].(string), ""); status != http.StatusOK || body["available"] != false {
		t.Fatalf("GET /books/{id} = %d %v", status, body)
	}

	status, returned := do(t, srv, http.MethodPost, "/loans/"+loan["id"].(string)+"/return", "")
	if status != http.StatusOK || returned["returned_at"] == nil || returned["fee_cents"] != 0.0 {
		t.Fatalf("POST /loans/{id}/return = %d %v", status, returned)
	}
	if status, body := do(t, srv, http.MethodGet, "/members/"+member["id"].(string), ""); status != http.StatusOK || body["active_loans"] != 0.0 {
		t.Fatalf("GET /members/{id} = %d %v", status, body)
	}
}

func TestStatusCodes(t *testing.T) {
	srv := newServer(t)
	_, member := do(t, srv, http.MethodPost, "/members", `{"name":"Ada"}`)
	memberID := member["id"].(string)
	unknown := uuid.NewString()

	tests := []struct {
		name, method, path, body string
		want                     int
	}{
		{"health", http.MethodGet, "/healthz", "", http.StatusOK},
		{"malformed JSON", http.MethodPost, "/members", `{"name":`, http.StatusBadRequest},
		{"unknown field", http.MethodPost, "/members", `{"nick":"x"}`, http.StatusBadRequest},
		{"empty name", http.MethodPost, "/members", `{"name":""}`, http.StatusBadRequest},
		{"missing author", http.MethodPost, "/books", `{"title":"Dune"}`, http.StatusBadRequest},
		{"malformed id", http.MethodGet, "/members/42", "", http.StatusNotFound},
		{"unknown member", http.MethodGet, "/members/" + unknown, "", http.StatusNotFound},
		{"unknown book", http.MethodGet, "/books/" + unknown, "", http.StatusNotFound},
		{"loans of unknown member", http.MethodGet, "/members/" + unknown + "/loans", "", http.StatusNotFound},
		{"loans of member", http.MethodGet, "/members/" + memberID + "/loans", "", http.StatusOK},
		{"borrow with bad ids", http.MethodPost, "/loans", `{"member_id":"x","book_id":"y"}`, http.StatusBadRequest},
		{"borrow unknown book", http.MethodPost, "/loans", `{"member_id":"` + memberID + `","book_id":"` + unknown + `"}`, http.StatusNotFound},
		{"return unknown loan", http.MethodPost, "/loans/" + unknown + "/return", "", http.StatusNotFound},
		{"pay nothing", http.MethodPost, "/members/" + memberID + "/payments", `{"amount_cents":0}`, http.StatusBadRequest},
		{"pay more than owed", http.MethodPost, "/members/" + memberID + "/payments", `{"amount_cents":10}`, http.StatusConflict},
		{"wrong method", http.MethodDelete, "/members/" + memberID, "", http.StatusMethodNotAllowed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if status, body := do(t, srv, tt.method, tt.path, tt.body); status != tt.want {
				t.Fatalf("%s %s = %d %v, want %d", tt.method, tt.path, status, body, tt.want)
			}
		})
	}
}
