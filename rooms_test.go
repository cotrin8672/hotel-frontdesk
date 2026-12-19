package main

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

func checkRooms(t *testing.T, pool *pgxpool.Pool, staff *http.Client, base, hash, password string) {
	ctx := t.Context()
	if err := db.New(pool).CreateAdmin(ctx, db.CreateAdminParams{LoginID: "manager", PasswordHash: hash}); err != nil {
		t.Fatal(err)
	}
	admin := *staff
	admin.Jar, _ = cookiejar.New(nil)
	login, err := admin.PostForm(base+"/api/login", url.Values{"login_id": {"manager"}, "password": {password}})
	if err != nil {
		t.Fatal(err)
	}
	login.Body.Close()
	if login.StatusCode != 204 {
		t.Fatal(login.Status)
	}
	post := func(c *http.Client, path string, form url.Values) int {
		req, err := http.NewRequest("POST", base+"/api/rooms"+path, strings.NewReader(form.Encode()))
		if err != nil {
			return 0
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Staff-ID", "manager")
		if c == staff {
			req.Header.Set("X-Staff-ID", "front")
		}
		res, err := c.Do(req)
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	week := func() []db.RoomWeekRow {
		t.Helper()
		req, err := http.NewRequest("GET", base+"/api/rooms?from=2027-01-01", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Staff-ID", "front")
		res, err := staff.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var rows []db.RoomWeekRow
		if err := json.NewDecoder(res.Body).Decode(&rows); err != nil || res.StatusCode != 200 {
			t.Fatal("load room week", res.Status, err)
		}
		return rows
	}
	if len(week()) != 0 {
		t.Fatal("migrations must not include samples")
	}
	room := url.Values{"number": {"01A"}, "capacity": {"2"}, "room_type": {"洋室"}, "area": {"16.5"}, "available_from": {"2027-01-01"}}
	for _, bad := range []url.Values{{"number": {"X"}, "capacity": {"0"}, "room_type": {"洋室"}},
		{"number": {"X"}, "capacity": {"1"}}, {"number": {"X"}, "capacity": {"1"}, "room_type": {"洋室"}, "area": {"1e3"}}} {
		if post(&admin, "", bad) != 422 {
			t.Fatal("invalid room accepted", bad)
		}
	}
	if post(staff, "", room) != 403 || post(&admin, "", room) != 204 || post(&admin, "", room) != 409 {
		t.Fatal("room creation permissions or uniqueness")
	}
	sample, err := os.ReadFile("db/dev/rooms.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(sample)); err != nil {
		t.Fatal(err)
	}
	rows := week()
	if len(rows) != 1 || rows[0].Number != "01A" || rows[0].BlockID.Valid {
		t.Fatal("unexpected rooms or demo data")
	}
	period := func(start, end string) url.Values {
		return url.Values{"room_id": {strconv.FormatInt(rows[0].ID, 10)}, "starts_on": {start}, "ends_on": {end}, "reason": {"工事"}}
	}
	first := period("2027-01-01", "2027-01-03")
	if post(staff, "/block", first) != 403 || post(&admin, "/block", period("2026-12-30", "2027-01-01")) != 422 ||
		post(&admin, "/block", period("2027-01-02", "2027-01-02")) != 422 {
		t.Fatal("block permissions or date validation")
	}
	results := make(chan int, 2)
	for range 2 {
		go func() { results <- post(&admin, "/block", first) }()
	}
	a, b := <-results, <-results
	if min(a, b) != 204 || max(a, b) != 409 {
		t.Fatalf("concurrent blocks: %d %d", a, b)
	}
	if post(&admin, "/block", period("2027-01-02", "2027-01-04")) != 409 ||
		post(&admin, "/block", period("2027-01-03", "2027-01-04")) != 204 {
		t.Fatal("half-open boundary")
	}
	blocks := week()
	if len(blocks) != 2 || !blocks[0].BlockID.Valid {
		t.Fatal("expected two blocks")
	}
	release := url.Values{"block_id": {strconv.FormatInt(blocks[0].BlockID.Int64, 10)}}
	if post(staff, "/release", release) != 403 || post(&admin, "/release", release) != 204 ||
		post(&admin, "/release", release) != 409 || post(&admin, "/block", first) != 204 {
		t.Fatal("release and reuse")
	}
	var n int
	err = pool.QueryRow(ctx, "SELECT count(*) FROM room_periods WHERE released_at IS NOT NULL AND released_by=created_by").Scan(&n)
	if err != nil || n != 1 {
		t.Fatal("released block history", err)
	}
}
