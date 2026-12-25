package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/alexedwards/scs/pgxstore"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostgresAuth(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("run mise run check:db")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal("invalid test DB configuration")
	}
	defer pool.Close()
	schema := fmt.Sprintf("auth_test_%d", time.Now().UnixNano())
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal("test DB requires a URL")
	}
	params := u.Query()
	params.Set("search_path", schema)
	u.RawQuery = params.Encode()
	migrate := exec.CommandContext(ctx, "goose", "-dir", "db/migrations", "up")
	migrate.Env = append(os.Environ(), "GOOSE_DRIVER=postgres", "GOOSE_DBSTRING="+u.String())
	if err := migrate.Run(); err != nil {
		t.Fatal("goose up:", err)
	}
	isolated, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal("test schema connection failed")
	}
	defer isolated.Close()
	const password = "test only long passphrase"
	hash, err := argon2id.CreateHash(password, argon2id.DefaultParams)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := isolated.Exec(ctx, `INSERT INTO staff(login_id,password_hash,role) VALUES('front',$1,'staff')`, hash); err != nil {
		t.Fatal(err)
	}
	s := httptest.NewTLSServer(routes(isolated, pgxstore.NewWithCleanupInterval(isolated, 0)))
	defer s.Close()
	client := s.Client()
	client.Jar, _ = cookiejar.New(nil)
	request := func(path, pw, origin string, want int) *http.Response {
		t.Helper()
		method := http.MethodPost
		if path == "me" {
			method = http.MethodGet
		}
		req, err := http.NewRequest(method, s.URL+"/api/"+path, strings.NewReader(url.Values{"login_id": {"front"}, "password": {pw}}.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s: got %d want %d", path, res.StatusCode, want)
		}
		return res
	}
	request("me", "", "", 401)
	request("reservations", "", "", 401)
	request("login", password, "https://other.invalid", 403)
	request("login", "wrong", "", 401)
	login := request("login", password, s.URL, 204)
	c := login.Cookies()[0]
	if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe session cookie")
	}
	request("me", "", "", 200)
	t.Run("draft", func(t *testing.T) { checkDraft(t, isolated, client, s.URL) })
	t.Run("rooms", func(t *testing.T) { checkRooms(t, isolated, client, s.URL, hash, password) })
	t.Run("lifecycle", func(t *testing.T) { checkLifecycle(t, isolated, client, s.URL) })
	t.Run("multiroom", func(t *testing.T) { checkMultiRoom(t, isolated, client, s.URL) })
	t.Run("amend", func(t *testing.T) { checkAmend(t, isolated, client, s.URL) })
	t.Run("today", func(t *testing.T) { checkToday(t, isolated, client, s.URL) })
	t.Run("rates", func(t *testing.T) { checkRates(t, isolated, client, s.URL) })
	t.Run("payments", func(t *testing.T) { checkPayments(t, isolated, client, s.URL) })
	t.Run("payments-atomic", func(t *testing.T) { checkPaymentsAtomic(t, isolated, client, s.URL) })
	t.Run("documents", func(t *testing.T) { checkDocuments(t, isolated, client, s.URL) })
	t.Run("certificates", func(t *testing.T) { checkCertificates(t, isolated, client, s.URL) })
	t.Run("documents-pdf", func(t *testing.T) { checkDocumentPDF(t, isolated, client, s.URL) })
	t.Run("accounts", func(t *testing.T) { checkAccounts(t, isolated, hash, password) })
	request("logout", "", "", 204)
	client.Jar.SetCookies(login.Request.URL, []*http.Cookie{c})
	request("me", "", "", 401)
	request("login", password, "", 204)
	if _, err := isolated.Exec(ctx, "UPDATE staff SET active=false WHERE login_id='front'"); err != nil {
		t.Fatal(err)
	}
	request("me", "", "", 401)
	request("login", password, "", 401)
}
