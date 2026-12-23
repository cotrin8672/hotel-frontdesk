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
	send := func(method, path string, fields url.Values) (int, reservationResponse) {
		t.Helper()
		req, err := http.NewRequest(method, base+"/api/reservations"+path, strings.NewReader(fields.Encode()))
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
		var v reservationResponse
		_ = json.NewDecoder(res.Body).Decode(&v)
		return res.StatusCode, v
	}
	post := func(path string, fields url.Values) (int, db.Reservation) {
		t.Helper()
		status, v := send("POST", path, fields)
		return status, v.Reservation
	}
	today := todayJST().Time.Format("2006-01-02")
	create := func(name string) db.Reservation {
		status, d := post("", url.Values{"booker_name": {name}, "phone": {"090-0000-0040"},
			"adults": {"2"}, "children": {"0"}, "rooms": {`[{"room_type":"和室"}]`},
			"check_in": {today}, "check_out": {todayJST().Time.AddDate(0, 0, 2).Format("2006-01-02")}})
		if status != 201 {
			t.Fatalf("create draft %d", status)
		}
		return d
	}
	rr := func(d db.Reservation) int64 {
		t.Helper()
		rooms, err := db.New(pool).ListReservationRooms(ctx, d.ID)
		if err != nil || len(rooms) == 0 {
			t.Fatal("reservation rooms missing", err)
		}
		return rooms[0].ID
	}
	move := func(d db.Reservation, room int64) url.Values {
		return url.Values{"version": {strconv.Itoa(int(d.Version))}, "reservation_room_id": {strconv.FormatInt(rr(d), 10)}, "room_id": {strconv.FormatInt(room, 10)}}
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
	if status, winner = post("/"+winner.ID.String()+"/move", move(winner, ids[1])); status != 409 {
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
	moveFields := move(winner, ids[1])
	moveFields.Set("effective", "2099-01-01")
	if status, winner = post("/"+winner.ID.String()+"/move", moveFields); status != 200 {
		t.Fatalf("move after cancel %d", status)
	}
	if rooms, err := db.New(pool).ListReservationRooms(ctx, winner.ID); err != nil || len(rooms) == 0 || rooms[0].StartsOn.Time.Format("2006-01-02") != today || rooms[0].RoomID.Int64 != ids[1] {
		t.Fatal("move must not create a future room gap", err)
	}
	// Guest names are required before check-in, and invalid entries are rejected atomically.
	if status, _ := post("/"+winner.ID.String()+"/checkin", url.Values{"version": {strconv.Itoa(int(winner.Version))}}); status != 422 {
		t.Fatalf("checkin without guests accepted %d", status)
	}
	versionBeforeInvalid := winner.Version
	var historyBefore int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM reservation_history WHERE reservation_id=$1", winner.ID).Scan(&historyBefore); err != nil {
		t.Fatal(err)
	}
	if status, _ := post("/"+winner.ID.String()+"/guests", url.Values{"version": {strconv.Itoa(int(winner.Version))}, "guests": {fmtGuest("", "x", rr(winner))}}); status != 422 {
		t.Fatalf("invalid guest accepted %d", status)
	}
	var historyAfter int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM reservation_history WHERE reservation_id=$1", winner.ID).Scan(&historyAfter); err != nil {
		t.Fatal(err)
	}
	unchanged, err := db.New(pool).GetReservation(ctx, winner.ID)
	if err != nil || unchanged.Version != versionBeforeInvalid || historyAfter != historyBefore {
		t.Fatal("invalid guest changed reservation or history")
	}
	if guests, err := db.New(pool).ListGuests(ctx, winner.ID); err != nil || len(guests) != 0 {
		t.Fatal("invalid guest was saved")
	}
	if status, winner = post("/"+winner.ID.String()+"/guests", url.Values{"version": {strconv.Itoa(int(winner.Version))}, "guests": {fmtGuest("宿泊 花子", "シュクハク ハナコ", rr(winner))}}); status != 200 {
		t.Fatalf("guests %d", status)
	}
	guestList, err := db.New(pool).ListGuests(ctx, winner.ID)
	if err != nil || len(guestList) != 1 || guestList[0].Name != "宿泊 花子" {
		t.Fatal("guest list not saved", err)
	}
	var auditedGuest string
	if err := pool.QueryRow(ctx, `SELECT after_data->'guests'->0->>'name' FROM reservation_history
		WHERE reservation_id=$1 AND version=$2 AND jsonb_array_length(before_data->'guests')=0`, winner.ID, winner.Version).Scan(&auditedGuest); err != nil || auditedGuest != "宿泊 花子" {
		t.Fatal("guest update not audited with before/after guests", err)
	}
	// Conflict responses carry the latest guests so the screen never overwrites them with an empty list.
	staleGuestStatus, staleView := send("POST", "/"+winner.ID.String()+"/guests", url.Values{"version": {strconv.Itoa(int(winner.Version - 1))}, "guests": {fmtGuest("上書き", "", rr(winner))}})
	if staleGuestStatus != 409 || len(staleView.Guests) != 1 || staleView.Guests[0].Name != "宿泊 花子" {
		t.Fatalf("stale guest update %d %v", staleGuestStatus, staleView.Guests)
	}
	if status, view := send("GET", "/"+winner.ID.String()+"/xlsx?version="+strconv.Itoa(int(winner.Version-1)), nil); status != 409 || len(view.Guests) != 1 {
		t.Fatalf("stale excel %d %v", status, view.Guests)
	}
	if guestList, err = db.New(pool).ListGuests(ctx, winner.ID); err != nil || len(guestList) != 1 || guestList[0].Name != "宿泊 花子" {
		t.Fatal("stale guest update replaced first update")
	}
	if status, winner = post("/"+winner.ID.String()+"/checkin", url.Values{"version": {strconv.Itoa(int(winner.Version))}}); status != 200 || winner.State != "staying" || !winner.ActualCheckIn.Valid {
		t.Fatalf("checkin %d %s", status, winner.State)
	}
	if status, _ := post("/"+winner.ID.String()+"/guests", url.Values{"version": {strconv.Itoa(int(winner.Version))}, "guests": {fmtGuest("宿泊中変更", "", rr(winner))}}); status != 422 {
		t.Fatalf("guest edit while staying accepted %d", status)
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
		"children": {"0"}, "rooms": {`[{"room_type":"和室"}]`}, "check_in": {futureDate}, "check_out": {futureEnd}})
	if status != 201 {
		t.Fatalf("future draft %d", status)
	}
	if status, future = post("/"+future.ID.String()+"/confirm", url.Values{"version": {"1"}, "room_id": {strconv.FormatInt(extra, 10)}}); status != 200 {
		t.Fatalf("confirm future %d", status)
	}
	if status, future = post("/"+future.ID.String()+"/guests", url.Values{"version": {strconv.Itoa(int(future.Version))}, "guests": {fmtGuest("未来 太郎", "", rr(future))}}); status != 200 {
		t.Fatalf("future guests %d", status)
	}
	if status, _ := post("/"+future.ID.String()+"/checkin", url.Values{"version": {strconv.Itoa(int(future.Version))}}); status != 422 {
		t.Fatalf("early check-in accepted %d", status)
	}
	checkCleaning(t, pool, client, base, post, ids, rr)
}

// The next guest enters a room only after the previous one checked out and the room was cleaned (spec 16).
func checkCleaning(t *testing.T, pool *pgxpool.Pool, client *http.Client, base string, post func(string, url.Values) (int, db.Reservation), ids []int64, rr func(db.Reservation) int64) {
	ctx := t.Context()
	day := func(offset int) string { return todayJST().Time.AddDate(0, 0, offset).Format("2006-01-02") }
	v := func(d db.Reservation) string { return strconv.Itoa(int(d.Version)) }
	cleaned := func(room int64) int {
		t.Helper()
		req, _ := http.NewRequest("POST", base+"/api/rooms/"+strconv.FormatInt(room, 10)+"/cleaned", nil)
		req.Header.Set("X-Staff-ID", "front")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	ready := func() db.Reservation {
		t.Helper()
		status, d := post("", url.Values{"booker_name": {"清掃"}, "phone": {"090-0000-0041"}, "adults": {"1"}, "children": {"0"},
			"rooms": {`[{"room_type":"和室"}]`}, "check_in": {day(0)}, "check_out": {day(1)}})
		if status != 201 {
			t.Fatalf("cleaning draft %d", status)
		}
		if status, d = post("/"+d.ID.String()+"/confirm", url.Values{"version": {v(d)}, "room_id": {strconv.FormatInt(ids[1], 10)}}); status != 200 {
			t.Fatalf("cleaning confirm %d", status)
		}
		if status, d = post("/"+d.ID.String()+"/guests", url.Values{"version": {v(d)}, "guests": {fmtGuest("清掃 確認", "", rr(d))}}); status != 200 {
			t.Fatalf("cleaning guests %d", status)
		}
		return d
	}
	// The earlier checkout left room ids[1] waiting for cleaning.
	next := ready()
	if status, _ := post("/"+next.ID.String()+"/checkin", url.Values{"version": {v(next)}}); status != 422 {
		t.Fatalf("check-in before cleaning accepted %d", status)
	}
	if status := cleaned(ids[1]); status != 204 {
		t.Fatalf("cleaned %d", status)
	}
	if status := cleaned(ids[1]); status != 409 {
		t.Fatalf("second cleaned %d", status)
	}
	status, next := post("/"+next.ID.String()+"/checkin", url.Values{"version": {v(next)}})
	if status != 200 {
		t.Fatalf("check-in after cleaning %d", status)
	}
	// Simulate an overstay: the guest's dates are in the past but they have not checked out.
	for _, sql := range []string{
		`UPDATE reservations SET check_in=$2::date, check_out=$3::date, actual_check_in=$2::date WHERE id=$1`,
		`UPDATE room_periods SET starts_on=$2::date, ends_on=$3::date WHERE reservation_id=$1 AND released_at IS NULL`,
	} {
		if _, err := pool.Exec(ctx, sql, next.ID, day(-2), day(0)); err != nil {
			t.Fatal(err)
		}
	}
	next, _ = db.New(pool).GetReservation(ctx, next.ID)
	week, err := db.New(pool).RoomWeek(ctx, todayJST())
	shown := false
	for _, r := range week {
		shown = shown || (r.ID == ids[1] && r.ReservationState.String == "staying")
	}
	if err != nil || !shown {
		t.Fatal("board must keep showing a guest past departure who has not checked out", err)
	}
	arriving := ready()
	if status, _ := post("/"+arriving.ID.String()+"/checkin", url.Values{"version": {v(arriving)}}); status != 422 {
		t.Fatalf("check-in into an overstayed room accepted %d", status)
	}
	if status, _ := post("/"+next.ID.String()+"/checkout", url.Values{"version": {v(next)}}); status != 200 {
		t.Fatalf("overstay checkout %d", status)
	}
	if status, _ := post("/"+arriving.ID.String()+"/checkin", url.Values{"version": {v(arriving)}}); status != 422 {
		t.Fatalf("check-in right after checkout, before cleaning, accepted %d", status)
	}
	if status := cleaned(ids[1]); status != 204 {
		t.Fatalf("cleaned after overstay %d", status)
	}
	if status, arriving = post("/"+arriving.ID.String()+"/checkin", url.Values{"version": {v(arriving)}}); status != 200 {
		t.Fatalf("check-in after overstay cleared %d", status)
	}
	// Moving a staying guest leaves the old room waiting for cleaning.
	if status, _ := post("/"+arriving.ID.String()+"/move", url.Values{"version": {v(arriving)}, "reservation_room_id": {strconv.FormatInt(rr(arriving), 10)}, "room_id": {strconv.FormatInt(ids[0], 10)}}); status != 200 {
		t.Fatalf("in-stay move %d", status)
	}
	arriving, _ = db.New(pool).GetReservation(ctx, arriving.ID)
	board := func() (cleaning bool) {
		t.Helper()
		req, _ := http.NewRequest("GET", base+"/api/rooms?from="+day(0), nil)
		req.Header.Set("X-Staff-ID", "front")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var rows []db.RoomWeekRow
		if err := json.NewDecoder(res.Body).Decode(&rows); err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.ID == ids[1] {
				return r.NeedsCleaning
			}
		}
		t.Fatal("room missing from board")
		return false
	}
	if !board() {
		t.Fatal("board must show the vacated room as waiting for cleaning")
	}
	// Moving back into the uncleaned room is rejected and leaves the current room untouched.
	if status, _ := post("/"+arriving.ID.String()+"/move", url.Values{"version": {v(arriving)}, "reservation_room_id": {strconv.FormatInt(rr(arriving), 10)}, "room_id": {strconv.FormatInt(ids[1], 10)}}); status != 422 {
		t.Fatalf("in-stay move into an uncleaned room accepted %d", status)
	}
	if rooms, err := db.New(pool).ListReservationRooms(ctx, arriving.ID); err != nil || len(rooms) == 0 || rooms[0].RoomID.Int64 != ids[0] {
		t.Fatal("rejected move changed the stay", err)
	}
	if status := cleaned(ids[1]); status != 204 || board() {
		t.Fatalf("cleaning not cleared on the board %d", status)
	}
	var cleanedBy int64
	if err := pool.QueryRow(ctx, `SELECT cleaned_by FROM room_periods WHERE room_id=$1 AND vacated_at IS NOT NULL ORDER BY cleaned_at DESC LIMIT 1`, ids[1]).Scan(&cleanedBy); err != nil || cleanedBy == 0 {
		t.Fatal("cleaning must record who cleaned", err)
	}
	// Check-in on the departure date is rejected.
	late := ready()
	for _, sql := range []string{
		`UPDATE reservations SET check_in=$2::date, check_out=$3::date WHERE id=$1`,
		`UPDATE room_periods SET starts_on=$2::date, ends_on=$3::date WHERE reservation_id=$1 AND released_at IS NULL`,
	} {
		if _, err := pool.Exec(ctx, sql, late.ID, day(-1), day(0)); err != nil {
			t.Fatal(err)
		}
	}
	if status, _ := post("/"+late.ID.String()+"/checkin", url.Values{"version": {v(late)}}); status != 422 {
		t.Fatalf("check-in on the departure date accepted %d", status)
	}
}

func fmtGuest(name, kana string, reservationRoomID int64) string {
	raw, _ := json.Marshal([]map[string]any{{"name": name, "kana": kana, "reservation_room_id": reservationRoomID}})
	return string(raw)
}
