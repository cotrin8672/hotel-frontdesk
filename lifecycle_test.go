package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

func checkLifecycle(t *testing.T, pool *pgxpool.Pool, client *http.Client, base string) {
	ctx := t.Context()
	_, err := pool.Exec(ctx, `INSERT INTO room_types(name) VALUES('和室') ON CONFLICT DO NOTHING;
		INSERT INTO rooms(number,floor,room_type,capacity,beds,equipment)
		VALUES('401','4F','和室',3,'布団3組','浴室'),('402','4F','和室',3,'布団3組','浴室')`)
	if err != nil {
		t.Fatal(err)
	}
	post := func(path string, fields url.Values) (int, db.Reservation) {
		t.Helper()
		req, err := http.NewRequest("POST", base+"/api/reservations"+path, strings.NewReader(fields.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Staff-ID", "front")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var d db.Reservation
		_ = json.NewDecoder(res.Body).Decode(&d)
		return res.StatusCode, d
	}
	today := todayJST().Time.Format("2006-01-02")
	create := func(name string) db.Reservation {
		status, d := post("", url.Values{"booker_name": {name}, "phone": {"090-0000-0040"},
			"adults": {"2"}, "children": {"0"}, "room_type": {"和室"},
			"check_in": {today}, "check_out": {todayJST().Time.AddDate(0, 0, 2).Format("2006-01-02")}})
		if status != 201 {
			t.Fatalf("create draft %d", status)
		}
		return d
	}
	ids := []int64{}
	rows, err := pool.Query(ctx, "SELECT id FROM rooms WHERE number IN ('401','402') ORDER BY number")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	confirm := func(d db.Reservation, room int64) url.Values {
		return url.Values{"version": {strconv.Itoa(int(d.Version))}, "room_id": {strconv.FormatInt(room, 10)}}
	}
	a, b := create("A"), create("B")
	if status, _ := post("/"+a.ID.String()+"/confirm", url.Values{"version": {"1"}}); status != 422 {
		t.Fatalf("missing room accepted %d", status)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	var mu sync.Mutex
	results := []int{}
	for _, pair := range []struct {
		d    db.Reservation
		room int64
	}{{a, ids[0]}, {b, ids[0]}} {
		go func(d db.Reservation, room int64) {
			defer wg.Done()
			status, _ := post("/"+d.ID.String()+"/confirm", confirm(d, room))
			mu.Lock()
			results = append(results, status)
			mu.Unlock()
		}(pair.d, pair.room)
	}
	wg.Wait()
	if min(results[0], results[1]) != 200 || max(results[0], results[1]) != 409 {
		t.Fatalf("concurrent confirm %v", results)
	}
	winner, loser := db.Reservation{}, db.Reservation{}
	for _, d := range []db.Reservation{a, b} {
		current, err := db.New(pool).GetReservation(ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.State == "confirmed" {
			winner = current
		} else {
			loser = current
		}
	}
	if winner.State != "confirmed" || loser.State != "draft" {
		t.Fatalf("bad winner/loser %s/%s", winner.State, loser.State)
	}
	if status, _ := post("/"+loser.ID.String()+"/confirm", confirm(loser, ids[1])); status != 200 {
		t.Fatalf("second room %d", status)
	}
	status := 0
	if status, winner = post("/"+winner.ID.String()+"/move", confirm(winner, ids[1])); status != 409 {
		t.Fatalf("move conflict %d", status)
	}
	loser, _ = db.New(pool).GetReservation(ctx, loser.ID)
	if status, _ := post("/"+loser.ID.String()+"/cancel", url.Values{"version": {strconv.Itoa(int(loser.Version))}, "reason": {"test cancel"}}); status != 200 {
		t.Fatalf("cancel %d", status)
	}
	var released int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM room_periods WHERE reservation_id=$1 AND released_at IS NOT NULL`, loser.ID).Scan(&released); err != nil || released != 1 {
		t.Fatal("cancel did not release", err)
	}
	var recorded bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM reservation_history WHERE reservation_id=$1 AND reason LIKE '%test cancel%')`, loser.ID).Scan(&recorded); err != nil || !recorded {
		t.Fatal("cancel reason not recorded", err)
	}
	var activeStayID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM room_periods WHERE reservation_id=$1 AND kind='stay' AND released_at IS NULL", winner.ID).Scan(&activeStayID); err != nil {
		t.Fatal(err)
	}
	if n, err := db.New(pool).ReleaseRoom(ctx, db.ReleaseRoomParams{ID: activeStayID, Actor: 1}); err != nil || n != 0 {
		t.Fatal("maintenance release must not release stay allocation", n, err)
	}
	if status, winner = post("/"+winner.ID.String()+"/move", url.Values{"version": {strconv.Itoa(int(winner.Version))}, "room_id": {strconv.FormatInt(ids[1], 10)}, "effective": {"2099-01-01"}}); status != 200 {
		t.Fatalf("move after cancel %d", status)
	}
	if stay, err := db.New(pool).FindActiveStay(ctx, winner.ID); err != nil || stay.StartsOn.Time.Format("2006-01-02") != today || stay.RoomID != ids[1] {
		t.Fatal("move must not create a future room gap", err)
	}
	if status, winner = post("/"+winner.ID.String()+"/checkin", url.Values{"version": {strconv.Itoa(int(winner.Version))}}); status != 200 || winner.State != "staying" || !winner.ActualCheckIn.Valid {
		t.Fatalf("checkin %d %s", status, winner.State)
	}
	if status, winner = post("/"+winner.ID.String()+"/checkout", url.Values{"version": {strconv.Itoa(int(winner.Version))}}); status != 200 || winner.State != "completed" || !winner.ActualCheckOut.Valid {
		t.Fatalf("checkout %d %s", status, winner.State)
	}
	if status, _ := post("/"+winner.ID.String()+"/cancel", url.Values{"version": {strconv.Itoa(int(winner.Version))}, "reason": {"late"}}); status != 422 {
		t.Fatalf("cancel completed %d", status)
	}
	// Early check-in is rejected; on/after arrival it is allowed.
	var extra int64
	if err := pool.QueryRow(ctx, `INSERT INTO rooms(number,floor,room_type,capacity,beds,equipment)
		VALUES('403','4F','和室',1,'布団','浴室') RETURNING id`).Scan(&extra); err != nil {
		t.Fatal(err)
	}
	futureDate := todayJST().Time.AddDate(0, 0, 2).Format("2006-01-02")
	futureEnd := todayJST().Time.AddDate(0, 0, 4).Format("2006-01-02")
	status, future := post("", url.Values{"booker_name": {"Future"}, "phone": {"090-0000-0040"}, "adults": {"1"},
		"children": {"0"}, "room_type": {"和室"}, "check_in": {futureDate}, "check_out": {futureEnd}})
	if status != 201 {
		t.Fatalf("future draft %d", status)
	}
	if status, future = post("/"+future.ID.String()+"/confirm", url.Values{"version": {"1"}, "room_id": {strconv.FormatInt(extra, 10)}}); status != 200 {
		t.Fatalf("confirm future %d", status)
	}
	if status, _ := post("/"+future.ID.String()+"/checkin", url.Values{"version": {strconv.Itoa(int(future.Version))}}); status != 422 {
		t.Fatalf("early check-in accepted %d", status)
	}
}
