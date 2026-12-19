package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestApp(t *testing.T) {
	h := handler(func(context.Context) error { return errors.New("private connection details") })
	for path, want := range map[string]int{"/": 200, "/api/health": 503, "/src/data.ts": 404} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Errorf("%s: got %d, want %d", path, w.Code, want)
		}
		if path == "/" && !strings.Contains(w.Body.String(), "<title>フロント受付</title>") {
			t.Error("expected the application, not the public mock")
		}
		if path == "/api/health" && w.Body.Len() != 0 {
			t.Error("health endpoint exposed error details")
		}
	}
}

func TestPostgres(t *testing.T) {
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("run mise run check:db with the development DB running")
	}
	db, err := pgxpool.New(t.Context(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("invalid test DB configuration")
	}
	defer db.Close()
	s := httptest.NewTLSServer(handler(db.Ping))
	defer s.Close()
	res, err := s.Client().Get(s.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatal(res.Status)
	}
}
