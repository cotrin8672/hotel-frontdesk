package main

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/alexedwards/scs/pgxstore"
	"github.com/jackc/pgx/v5/pgxpool"
)

func checkAccounts(t *testing.T, pool *pgxpool.Pool, hash, pw string) {
	if _, err := pool.Exec(t.Context(), `INSERT INTO staff(login_id,password_hash,role) VALUES('boss',$1,'admin')`, hash); err != nil {
		t.Fatal(err)
	}
	// Separate handlers keep the per-process attempt limits independent.
	client := func(login string) func(string, url.Values, int) string {
		s := httptest.NewTLSServer(routes(pool, pgxstore.NewWithCleanupInterval(pool, 0)))
		t.Cleanup(s.Close)
		c := s.Client()
		c.Jar, _ = cookiejar.New(nil)
		return func(path string, fields url.Values, want int) string {
			t.Helper()
			method := "POST"
			if fields == nil {
				method = "GET"
			}
			req, err := http.NewRequest(method, s.URL+"/api/"+path, strings.NewReader(fields.Encode()))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("X-Staff-ID", login)
			res, err := c.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != want {
				t.Fatalf("%s %s got %d want %d", login, path, res.StatusCode, want)
			}
			if path == "staff/create" && want == 200 {
				var result struct{ Temporary string }
				if err := json.NewDecoder(res.Body).Decode(&result); err != nil || len(result.Temporary) < 15 {
					t.Fatal("missing temporary password")
				}
				return result.Temporary
			}
			return ""
		}
	}
	admin, staff := client("boss"), client("new")
	admin("login", url.Values{"login_id": {"boss"}, "password": {pw}}, 204)
	admin("staff/disable", url.Values{"login_id": {"boss"}}, 422)
	target := url.Values{"login_id": {"new"}, "role": {"staff"}}
	tmp := admin("staff/create", target, 200)
	staff("login", url.Values{"login_id": {"new"}, "password": {tmp}}, 204)
	staff("reservations", nil, 403)
	staff("password", url.Values{"current_password": {tmp}, "new_password": {pw}}, 204)
	staff("me", nil, 401)
	staff("login", url.Values{"login_id": {"new"}, "password": {pw}}, 204)
	staff("reservations", nil, 200)
	staff("staff", nil, 403)
	staff("staff/create", target, 403)
	admin("staff/disable", target, 204)
	admin("staff/enable", target, 204)
	staff("me", nil, 401)
	second := client("boss")
	second("login", url.Values{"login_id": {"boss"}, "password": {pw}}, 204)
	staff("login", url.Values{"login_id": {"new"}, "password": {pw}}, 204)
	second("staff/reset", target, 200)
	staff("me", nil, 401)
	var events int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM staff_history").Scan(&events); err != nil || events != 5 {
		t.Fatal("unexpected staff audit count", events, err)
	}
}
