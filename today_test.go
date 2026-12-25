package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func (c *amendClient) getJSON(path string, out any) int {
	c.t.Helper()
	req, err := http.NewRequest("GET", c.base+path, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("X-Staff-ID", "front")
	res, err := c.client.Do(req)
	if err != nil {
		c.t.Fatalf("GET %s: %v", path, err)
	}
	defer res.Body.Close()
	if out != nil && res.StatusCode == 200 {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			c.t.Fatalf("GET %s decode: %v", path, err)
		}
	}
	return res.StatusCode
}

func (c *amendClient) todayData() todayResponse {
	c.t.Helper()
	var r todayResponse
	if st := c.getJSON("/api/today", &r); st != 200 {
		c.t.Fatalf("GET /api/today status=%d", st)
	}
	return r
}

func (c *amendClient) row(id pgtype.UUID) *db.TodayReservationsRow {
	c.t.Helper()
	r := c.todayData()
	for i := range r.Reservations {
		if r.Reservations[i].ID.String() == id.String() {
			return &r.Reservations[i]
		}
	}
	return nil
}

func (c *amendClient) guests(v reservationResponse, names ...string) reservationResponse {
	c.t.Helper()
	items := make([]map[string]any, 0, len(names))
	for i, name := range names {
		items = append(items, map[string]any{
			"name":                name,
			"kana":                "",
			"reservation_room_id": v.Rooms[i].ID,
		})
	}
	b, err := json.Marshal(items)
	if err != nil {
		c.t.Fatal(err)
	}
	return c.must(200, "POST", "/"+v.ID.String()+"/guests", url.Values{
		"version": {fmt.Sprint(v.Version)},
		"guests":  {string(b)},
	})
}

func (c *amendClient) clean(number string) int {
	c.t.Helper()
	req, err := http.NewRequest("POST", c.base+"/api/rooms/"+fmt.Sprint(c.rooms[number])+"/cleaned", nil)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("X-Staff-ID", "front")
	res, err := c.client.Do(req)
	if err != nil {
		c.t.Fatalf("clean room %s: %v", number, err)
	}
	res.Body.Close()
	return res.StatusCode
}

func checkToday(t *testing.T, pool *pgxpool.Pool, client *http.Client, base string) {
	t.Helper()
	ctx := context.Background()
	c := &amendClient{t: t, pool: pool, client: client, base: base, rooms: map[string]int64{}}

	rows, err := pool.Query(ctx, `SELECT number, id FROM rooms WHERE number IN ('601','602','603')`)
	if err != nil {
		t.Fatalf("select rooms: %v", err)
	}
	for rows.Next() {
		var number string
		var id int64
		if err := rows.Scan(&number, &id); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		c.rooms[number] = id
	}
	rows.Close()
	if rows.Err() != nil {
		t.Fatal(rows.Err())
	}

	findCleaning := func(r todayResponse, number string) *db.TodayCleaningRow {
		for i := range r.Cleaning {
			if r.Cleaning[i].Number == number {
				return &r.Cleaning[i]
			}
		}
		return nil
	}
	week := func() []db.RoomWeekRow {
		t.Helper()
		var w []db.RoomWeekRow
		if st := c.getJSON("/api/rooms?from="+c.day(0), &w); st != 200 {
			t.Fatalf("GET /api/rooms status=%d", st)
		}
		return w
	}
	cancel := func(v reservationResponse) reservationResponse {
		t.Helper()
		return c.must(200, "POST", "/"+v.ID.String()+"/cancel", url.Values{
			"version": {fmt.Sprint(v.Version)},
			"reason":  {"テスト取消"},
		})
	}

	// a)
	before := c.todayData()
	v := c.confirmed(0, 2, 2, "601", "602")
	r := c.row(v.ID)
	if r == nil {
		t.Fatalf("a: confirmed reservation missing from today")
	}
	if r.Rooms != "601・602" {
		t.Fatalf("a: rooms=%q want 601・602", r.Rooms)
	}
	if !r.GuestsMissing {
		t.Fatalf("a: guests_missing=false want true")
	}
	if got := c.todayData().Vacant; got != before.Vacant-2 {
		t.Fatalf("a: vacant=%d want %d", got, before.Vacant-2)
	}
	tomorrow := c.confirmed(1, 2, 1, "603")
	if c.row(tomorrow.ID) != nil {
		t.Fatalf("a: tomorrow arrival must not appear in today")
	}

	// b)
	v = c.guests(v, "前室 太郎")
	if r := c.row(v.ID); r == nil || !r.GuestsMissing {
		t.Fatalf("b: guests_missing after first room=%v want true", r)
	}
	v = c.guests(v, "前室 太郎", "後室 花子")
	if r := c.row(v.ID); r == nil || r.GuestsMissing {
		t.Fatalf("b: guests_missing after both rooms=%v want false", r)
	}
	arrivedBefore := c.todayData().Arrived
	v = c.must(200, "POST", "/"+v.ID.String()+"/checkin", url.Values{
		"version": {fmt.Sprint(v.Version)},
	})
	if v.State != "staying" {
		t.Fatalf("b: state=%q want staying", v.State)
	}
	afterCheckin := c.todayData()
	if r := c.row(v.ID); r == nil || r.State != "staying" {
		t.Fatalf("b: today row after checkin=%v want staying", r)
	}
	if afterCheckin.Arrived != arrivedBefore+1 {
		t.Fatalf("b: arrived=%d want %d", afterCheckin.Arrived, arrivedBefore+1)
	}

	// c)
	tomorrow = cancel(tomorrow)
	{
		var dbg string
		_ = pool.QueryRow(ctx, `SELECT coalesce(string_agg(p.id::text || ':' || p.kind || ':' || p.starts_on::text || ':' || p.ends_on::text || ':rel=' || (p.released_at IS NOT NULL)::text || ':vac=' || (p.vacated_at IS NOT NULL)::text || ':cln=' || (p.cleaned_at IS NOT NULL)::text, ','), '') FROM room_periods p WHERE p.room_id=$1`, c.rooms["603"]).Scan(&dbg)
		t.Logf("v=%+v 603=%s periods=%s", v, dbg, "")
	}
	v = c.must(200, "POST", "/"+v.ID.String()+"/move", url.Values{
		"version":             {fmt.Sprint(v.Version)},
		"reservation_room_id": {fmt.Sprint(v.Rooms[0].ID)},
		"room_id":             {fmt.Sprint(c.rooms["603"])},
	})
	if findCleaning(c.todayData(), "601") == nil {
		t.Fatalf("c: cleaning list missing 601 after move")
	}
	w := week()
	found601Past, found603Active := false, false
	for _, rr := range w {
		if rr.ReservationNo.Valid && rr.ReservationNo.String == tomorrow.ReservationNo {
			t.Fatalf("c: cancelled reservation appears in rooms: %+v", rr)
		}
		if rr.Number == "601" && rr.Past && strings.Contains(rr.Guests, "前室 太郎") {
			found601Past = true
			endsOn := rr.EndsOn.Time.Format(time.DateOnly)
			if endsOn != c.day(0) && endsOn != rr.StartsOn.Time.AddDate(0, 0, 1).Format(time.DateOnly) {
				t.Fatalf("c: early checkout room 601 ends_on=%q want today or start+1", endsOn)
			}
			if rr.Guests != "前室 太郎" {
				t.Fatalf("c: room 601 past guests=%q want 前室 太郎", rr.Guests)
			}
		}
		if rr.Number == "603" && !rr.Past && strings.Contains(rr.Guests, "前室 太郎") {
			found603Active = true
		}
	}
	if !found601Past {
		t.Fatalf("c: room 601 past row with 前室 太郎 not found: %+v", w)
	}
	if !found603Active {
		t.Fatalf("c: room 603 active row with 前室 太郎 not found: %+v", w)
	}

	// d)
	expired := c.confirmed(0, 1, 1, "601")
	if _, err := pool.Exec(ctx, `UPDATE reservations SET check_in=$2::date, check_out=$3::date, booker_name=$4 WHERE id=$1`, expired.ID, c.day(-3), c.day(-2), "期限切れ 予約"); err != nil {
		t.Fatalf("d: expire reservation dates: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE room_periods SET starts_on=$2::date, ends_on=$3::date WHERE reservation_id=$1 AND kind='stay' AND released_at IS NULL`, expired.ID, c.day(-3), c.day(-2)); err != nil {
		t.Fatalf("d: expire reservation stay: %v", err)
	}
	next := c.confirmed(0, 1, 1, "601")
	tr := c.todayData()
	rowNext := c.row(next.ID)
	if rowNext == nil || rowNext.Cleaning != "601" {
		t.Fatalf("d: cleaning=%v want 601", rowNext)
	}
	cl := findCleaning(tr, "601")
	if cl == nil || cl.BookerName != next.BookerName || cl.BookerName == "期限切れ 予約" {
		t.Fatalf("d: cleaning 601 booker=%v want %q not expired", cl, next.BookerName)
	}
	hasPast, hasActive := false, false
	for _, rr := range week() {
		if rr.Number == "601" {
			if rr.Past {
				hasPast = true
			} else {
				hasActive = true
			}
		}
	}
	if !hasPast || !hasActive {
		t.Fatalf("d: room 601 past=%v active=%v want both", hasPast, hasActive)
	}

	// e)
	var hist []historyEntry
	if st := c.getJSON("/api/reservations/"+v.ID.String()+"/history", &hist); st != 200 {
		t.Fatalf("e: history status=%d", st)
	}
	foundMove := false
	for i, h := range hist {
		if h.At.IsZero() {
			t.Fatalf("e: history[%d] at is zero", i)
		}
		if h.Staff != "front" {
			t.Fatalf("e: history[%d] staff=%q want front", i, h.Staff)
		}
		if i > 0 && hist[i-1].Version < h.Version {
			t.Fatalf("e: history not descending at %d: %d then %d", i, hist[i-1].Version, h.Version)
		}
		if h.Reason != "部屋移動" {
			continue
		}
		hasRoom := false
		for _, ch := range h.Changes {
			if ch == "部屋：601・602 → 603・602" {
				hasRoom = true
			}
		}
		if hasRoom {
			foundMove = true
		}
	}
	if !foundMove {
		t.Fatalf("e: move history with room change not found: %+v", hist)
	}
	if st := c.getJSON("/api/reservations/00000000-0000-0000-0000-000000000000/history", nil); st != 404 {
		t.Fatalf("e: missing reservation history status=%d want 404", st)
	}

	// f)
	beforeF := c.todayData()
	v = c.must(200, "POST", "/"+v.ID.String()+"/checkout", url.Values{
		"version": {fmt.Sprint(v.Version)},
	})
	if v.State != "completed" {
		t.Fatalf("f: checkout state=%q want completed", v.State)
	}
	afterF := c.todayData()
	if afterF.Departed != beforeF.Departed+1 {
		t.Fatalf("f: departed=%d want %d", afterF.Departed, beforeF.Departed+1)
	}
	if c.row(v.ID) != nil {
		t.Fatalf("f: checked-out reservation still in today")
	}
	for _, number := range []string{"602", "603"} {
		if findCleaning(afterF, number) == nil {
			t.Fatalf("f: cleaning list missing %s after checkout", number)
		}
	}
	hist = nil
	if st := c.getJSON("/api/reservations/"+v.ID.String()+"/history", &hist); st != 200 {
		t.Fatalf("f: history status=%d", st)
	}
	foundCheckout := false
	for _, h := range hist {
		if h.At.IsZero() {
			t.Fatalf("f: history at is zero: %+v", h)
		}
		if h.Reason != "チェックアウト" {
			continue
		}
		foundCheckout = true
		for _, ch := range h.Changes {
			if strings.HasPrefix(ch, "部屋：") {
				t.Fatalf("f: checkout history has room change: %q", ch)
			}
		}
	}
	if !foundCheckout {
		t.Fatalf("f: checkout history not found: %+v", hist)
	}
	for _, number := range []string{"601", "602", "603"} {
		if st := c.clean(number); st != 204 {
			t.Fatalf("f: clean room %s status=%d want 204", number, st)
		}
	}
	cleaned := c.todayData()
	for _, number := range []string{"601", "602", "603"} {
		if findCleaning(cleaned, number) != nil {
			t.Fatalf("f: cleaning list still has %s after clean", number)
		}
	}

	// g)
	next = c.guests(next, "延泊 花子")
	next = c.must(200, "POST", "/"+next.ID.String()+"/checkin", url.Values{
		"version": {fmt.Sprint(next.Version)},
	})
	pre := c.todayData()
	if _, err := pool.Exec(ctx, `UPDATE reservations SET check_in=$2::date, check_out=$3::date, actual_check_in=$2::date WHERE id=$1`, next.ID, c.day(-2), c.day(-1)); err != nil {
		t.Fatalf("g: shift reservation dates: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE room_periods SET starts_on=$2::date, ends_on=$3::date WHERE reservation_id=$1 AND kind='stay' AND released_at IS NULL`, next.ID, c.day(-2), c.day(-1)); err != nil {
		t.Fatalf("g: shift stay period: %v", err)
	}
	post := c.todayData()
	rowNext = c.row(next.ID)
	if rowNext == nil || rowNext.State != "staying" {
		t.Fatalf("g: overdue staying reservation=%v want staying", rowNext)
	}
	if post.Vacant != pre.Vacant {
		t.Fatalf("g: vacant=%d want %d (601 must not be counted vacant)", post.Vacant, pre.Vacant)
	}
	next = c.must(200, "POST", "/"+next.ID.String()+"/checkout", url.Values{
		"version": {fmt.Sprint(next.Version)},
	})
	if st := c.clean("601"); st != 204 {
		t.Fatalf("g: clean room 601 status=%d want 204", st)
	}

	// h)
	if _, err := pool.Exec(ctx, `UPDATE room_periods SET starts_on=$2::date WHERE reservation_id=$1 AND kind='stay' AND released_at IS NOT NULL`, next.ID, c.day(-3)); err != nil {
		t.Fatalf("h: update stay start: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE reservations SET actual_check_in=$2::date WHERE id=$1`, next.ID, c.day(-1)); err != nil {
		t.Fatalf("h: update actual_check_in: %v", err)
	}
	var late []db.RoomWeekRow
	if st := c.getJSON("/api/rooms?from="+c.day(-3), &late); st != 200 {
		t.Fatalf("h: GET /api/rooms status=%d", st)
	}
	startsOn := ""
	for _, rr := range late {
		if rr.Number == "601" && rr.ReservationNo.Valid && rr.ReservationNo.String == next.ReservationNo && rr.Past {
			startsOn = rr.StartsOn.Time.Format(time.DateOnly)
			break
		}
	}
	if startsOn != c.day(-1) {
		t.Fatalf("h: late arrival past row on 601 starts_on=%q want %q", startsOn, c.day(-1))
	}

	// i)
	lateStay := c.confirmed(-1, 1, 1, "601")
	lateStay = c.guests(lateStay, "遅着 太郎")
	lateStay = c.must(200, "POST", "/"+lateStay.ID.String()+"/checkin", url.Values{
		"version": {fmt.Sprint(lateStay.Version)},
	})
	var staying []db.RoomWeekRow
	if st := c.getJSON("/api/rooms?from="+c.day(-1), &staying); st != 200 {
		t.Fatalf("i: GET /api/rooms status=%d", st)
	}
	foundLate := false
	for _, rr := range staying {
		if rr.Number == "601" && !rr.Past && rr.ReservationNo.Valid && rr.ReservationNo.String == lateStay.ReservationNo {
			foundLate = true
			if got := rr.StartsOn.Time.Format(time.DateOnly); got != c.day(0) {
				t.Fatalf("i: late staying row on 601 starts_on=%q want %q", got, c.day(0))
			}
		}
	}
	if !foundLate {
		t.Fatalf("i: late staying row on 601 not found: %+v", staying)
	}

	cancel(expired)
}
