package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/alexedwards/scs/pgxstore"
	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestDraftFields(t *testing.T) {
	in, errs := parseDraft(url.Values{"booker_name": {"ヤマダ"}, "children": {"0"}})
	if len(errs) != 0 || in.Adults.Valid || !in.Children.Valid || in.Children.Int32 != 0 || in.CheckIn.Valid {
		t.Fatal("missing values and explicit zero must stay distinct")
	}
	_, errs = parseDraft(url.Values{"check_in": {"2026-12-24"}, "check_out": {"2026-12-24"}, "adults": {"-1"}})
	if errs["check_out"] == "" || errs["adults"] == "" {
		t.Fatal("expected invalid stay and count")
	}
	_, errs = parseDraft(url.Values{"adults": {"2"}, "children": {"0"}, "breakfast": {"YES"},
		"breakfast_count": {"3"}, "parking": {"NO"}, "parking_count": {"1"}, "arrival_time": {"25:00"}})
	if errs["breakfast_count"] == "" || errs["parking_count"] == "" || errs["arrival_time"] == "" {
		t.Fatal("invalid meal, parking and arrival time must be rejected")
	}
}

func checkDraft(t *testing.T, pool *pgxpool.Pool, client *http.Client, base string) {
	ctx := t.Context()
	post := func(login string, want int) db.Reservation {
		t.Helper()
		body := url.Values{"booker_kana": {"ヤマダ"}, "staff_id": {"999"}, "state": {"confirmed"}}
		req, err := http.NewRequest("POST", base+"/api/reservations", strings.NewReader(body.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Staff-ID", login)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("draft: got %d want %d", res.StatusCode, want)
		}
		var d db.Reservation
		if want == 201 {
			if err := json.NewDecoder(res.Body).Decode(&d); err != nil {
				t.Fatal(err)
			}
		}
		return d
	}
	post("other", 401)
	d := post("front", 201)
	got, err := db.New(pool).GetDraft(ctx, d.ID)
	if err != nil || got.ReservationNo == "" || got.State != "draft" || got.Version != 1 || got.BookerKana != "ヤマダ" || got.Adults.Valid {
		t.Fatal("saved draft mismatch", err)
	}
	var actor string
	err = pool.QueryRow(ctx, `SELECT login_id FROM reservation_history h JOIN staff s ON s.id=h.staff_id
		WHERE h.reservation_id=$1 AND h.after_data->>'booker_kana'='ヤマダ'`, d.ID).Scan(&actor)
	if err != nil || actor != "front" {
		t.Fatal("incorrect audit history", err)
	}
	// A fresh handler must load both the session and the draft from PostgreSQL.
	restarted := httptest.NewTLSServer(routes(pool, pgxstore.NewWithCleanupInterval(pool, 0)))
	defer restarted.Close()
	reopened := restarted.Client()
	reopened.Jar = client.Jar
	for _, path := range []string{"", "/" + d.ID.String()} {
		req, err := http.NewRequest("GET", restarted.URL+"/api/reservations"+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Staff-ID", "front")
		res, err := reopened.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != 200 || !strings.Contains(string(body), d.ReservationNo) || !strings.Contains(string(body), "ヤマダ") {
			t.Fatalf("draft not visible after restart: %s", res.Status)
		}
	}
	checkRevision(t, pool, client, base, d)
	if _, err := pool.Exec(ctx, "ALTER TABLE reservation_history ADD CONSTRAINT reject_history CHECK (false) NOT VALID"); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, "ALTER TABLE reservation_history DROP CONSTRAINT reject_history")
	post("front", 503)
	req, err := http.NewRequest("PATCH", base+"/api/reservations/"+d.ID.String(), strings.NewReader("version=3&notes=rollback"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Staff-ID", "front")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	after, err := db.New(pool).GetDraft(ctx, d.ID)
	if err != nil || res.StatusCode != 503 || after.Version != 3 || after.Notes == "rollback" {
		t.Fatal("failed edit history must roll back the update", err)
	}
	rows, err := db.New(pool).ListDrafts(ctx, db.ListDraftsParams{})
	if err != nil || len(rows) != 1 {
		t.Fatal("failed audit must roll back the draft", err)
	}
}
