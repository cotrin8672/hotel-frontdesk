package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func checkMultiRoom(t *testing.T, pool *pgxpool.Pool, client *http.Client, base string) {
	ctx := t.Context()
	_, err := pool.Exec(ctx, `INSERT INTO room_types(name) VALUES('複数試験');
		INSERT INTO rooms(number,floor,room_type,capacity,beds,equipment)
		VALUES('501','5F','複数試験',2,'布団',''),('502','5F','複数試験',2,'布団',''),
		      ('503','5F','複数試験',2,'布団',''),('504','5F','複数試験',1,'布団',''),
		      ('505','5F','複数試験',1,'布団','')`)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	rows, err := pool.Query(ctx, `SELECT number, id FROM rooms WHERE room_type='複数試験'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var number string
		var id int64
		if err = rows.Scan(&number, &id); err != nil {
			t.Fatal(err)
		}
		ids[number] = id
	}
	rows.Close()
	if len(ids) != 5 {
		t.Fatalf("multiroom seed rooms: got %d want 5", len(ids))
	}
	roomID := func(number string) int64 {
		t.Helper()
		id, ok := ids[number]
		if !ok {
			t.Fatalf("room %s missing", number)
		}
		return id
	}

	day := func(offset int) string {
		return todayJST().Time.AddDate(0, 0, offset).Format("2006-01-02")
	}

	sendRaw := func(method, path string, fields url.Values) (int, reservationResponse, error) {
		var body string
		if fields != nil {
			body = fields.Encode()
		}
		req, err := http.NewRequest(method, base+"/api/reservations"+path, strings.NewReader(body))
		if err != nil {
			return 0, reservationResponse{}, err
		}
		if fields != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		req.Header.Set("X-Staff-ID", "front")
		res, err := client.Do(req)
		if err != nil {
			return 0, reservationResponse{}, err
		}
		defer res.Body.Close()
		var v reservationResponse
		_ = json.NewDecoder(res.Body).Decode(&v)
		return res.StatusCode, v, nil
	}
	send := func(method, path string, fields url.Values) (int, reservationResponse) {
		t.Helper()
		status, v, err := sendRaw(method, path, fields)
		if err != nil {
			t.Fatalf("%s %s request failed: %v", method, path, err)
		}
		return status, v
	}
	get := func(id pgtype.UUID, why string) reservationResponse {
		t.Helper()
		status, v := send("GET", "/"+id.String(), nil)
		if status != 200 {
			t.Fatalf("%s: GET reservation got %d want 200", why, status)
		}
		return v
	}
	create := func(label, roomsJSON string, startOffset, endOffset int, adults, children int) reservationResponse {
		t.Helper()
		status, v := send("POST", "", url.Values{
			"booker_name": {"複数 試験"}, "phone": {"090-0000-0500"},
			"adults": {strconv.Itoa(adults)}, "children": {strconv.Itoa(children)},
			"rooms": {roomsJSON}, "check_in": {day(startOffset)}, "check_out": {day(endOffset)},
		})
		if status != 201 {
			t.Fatalf("%s: create draft got %d want 201", label, status)
		}
		return v
	}
	create2 := func(label string, startOffset, endOffset, adults, children int) reservationResponse {
		t.Helper()
		return create(label, `[{"room_type":"複数試験"},{"room_type":"複数試験"}]`, startOffset, endOffset, adults, children)
	}
	confirmFields := func(v reservationResponse, rooms ...int64) url.Values {
		f := url.Values{"version": {strconv.Itoa(int(v.Version))}}
		for _, room := range rooms {
			f.Add("room_id", strconv.FormatInt(room, 10))
		}
		return f
	}
	confirm := func(label string, v reservationResponse, rooms ...int64) (int, reservationResponse) {
		t.Helper()
		return send("POST", "/"+v.ID.String()+"/confirm", confirmFields(v, rooms...))
	}
	activeStays := func(id pgtype.UUID) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM room_periods WHERE reservation_id=$1 AND kind='stay' AND released_at IS NULL`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	guestsJSON := func(gs ...map[string]any) string {
		t.Helper()
		b, err := json.Marshal(gs)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	guest := func(name, kana string, rrID int64) map[string]any {
		return map[string]any{"name": name, "kana": kana, "reservation_room_id": rrID}
	}
	rrIDForRoom := func(v reservationResponse, room int64, why string) int64 {
		t.Helper()
		for _, rr := range v.Rooms {
			if rr.RoomID.Valid && rr.RoomID.Int64 == room {
				return rr.ID
			}
		}
		t.Fatalf("%s: assigned room %d not found in rooms %+v", why, room, v.Rooms)
		return 0
	}
	closeTo := func(label string, before, after reservationResponse) {
		t.Helper()
		if after.Version != before.Version {
			t.Fatalf("%s: version changed from %d to %d", label, before.Version, after.Version)
		}
		if after.State != before.State {
			t.Fatalf("%s: state changed from %q to %q", label, before.State, after.State)
		}
	}

	// a) 片方の客室が埋まっている2室予約の確定は409、空いている2室なら200。
	// Assignments insert in room_id order, so blocked takes free 501 first then occupied 502 to verify rollback after a partial insert.
	aOwner := create2("a owner", 20, 22, 2, 0)
	if status, v := confirm("a owner", aOwner, roomID("502"), roomID("503")); status != 200 || activeStays(aOwner.ID) != 2 {
		t.Fatalf("a owner confirm: got %d state=%q active stays=%d want 200/confirmed/2", status, v.State, activeStays(aOwner.ID))
	}
	aBlocked := create2("a blocked", 20, 22, 2, 0)
	aBlockedBefore := aBlocked
	var aBlockedHistoryBefore int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM reservation_history WHERE reservation_id=$1`, aBlocked.ID).Scan(&aBlockedHistoryBefore); err != nil {
		t.Fatal(err)
	}
	if status, v := confirm("a blocked", aBlocked, roomID("501"), roomID("502")); status != 409 {
		t.Fatalf("a blocked confirm with occupied room: got %d want 409", status)
	} else {
		aBlocked = v
	}
	aBlocked = get(aBlocked.ID, "a blocked after 409")
	if aBlocked.State != "draft" {
		t.Fatalf("a blocked: state=%q want draft after rejected confirm", aBlocked.State)
	}
	if aBlocked.Version != aBlockedBefore.Version {
		t.Fatalf("a blocked: version=%d want unchanged %d", aBlocked.Version, aBlockedBefore.Version)
	}
	if n := activeStays(aBlocked.ID); n != 0 {
		t.Fatalf("a blocked: active stays=%d want 0 after rejected confirm", n)
	}
	var aBlockedHistoryAfter int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM reservation_history WHERE reservation_id=$1`, aBlocked.ID).Scan(&aBlockedHistoryAfter); err != nil {
		t.Fatal(err)
	}
	if aBlockedHistoryAfter != aBlockedHistoryBefore {
		t.Fatalf("a blocked: reservation_history count changed from %d to %d after 409", aBlockedHistoryBefore, aBlockedHistoryAfter)
	}
	aFree := create2("a free", 20, 22, 2, 0)
	status, aFreeAfter := confirm("a free", aFree, roomID("501"), roomID("504"))
	if status != 200 {
		t.Fatalf("a free confirm with free rooms: got %d want 200", status)
	}
	if len(aFreeAfter.Rooms) != 2 || !aFreeAfter.Rooms[0].RoomID.Valid || !aFreeAfter.Rooms[1].RoomID.Valid {
		t.Fatalf("a free confirm: want 2 assigned rooms, got %+v", aFreeAfter.Rooms)
	}
	if got := []int64{aFreeAfter.Rooms[0].RoomID.Int64, aFreeAfter.Rooms[1].RoomID.Int64}; !(got[0] == roomID("501") || got[0] == roomID("504")) || got[0] == got[1] {
		t.Fatalf("a free confirm: assigned rooms %v want 501 and 504", got)
	}
	var historyRoomsRaw []byte
	if err := pool.QueryRow(ctx, `SELECT after_data->'rooms' FROM reservation_history WHERE reservation_id=$1 AND reason='予約確定・部屋割当' ORDER BY version DESC LIMIT 1`, aFree.ID).Scan(&historyRoomsRaw); err != nil {
		t.Fatalf("a free history: %v", err)
	}
	var historyRooms []struct {
		Number string `json:"number"`
	}
	if err := json.Unmarshal(historyRoomsRaw, &historyRooms); err != nil {
		t.Fatalf("a free history rooms decode: %v", err)
	}
	if len(historyRooms) != 2 {
		t.Fatalf("a free history: want 2 room numbers, got %d (%s)", len(historyRooms), historyRoomsRaw)
	}
	numbers := []string{historyRooms[0].Number, historyRooms[1].Number}
	sort.Strings(numbers)
	if numbers[0] != "501" || numbers[1] != "504" {
		t.Fatalf("a free history: room numbers %v want [501 504]", numbers)
	}

	// b) 部屋順が逆の2予約を同時確定すると一方200・他方409(5回)。
	for i := 0; i < 5; i++ {
		start := 30 + i*3
		ra := create2(fmt.Sprintf("b ra %d", i), start, start+2, 2, 0)
		rb := create2(fmt.Sprintf("b rb %d", i), start, start+2, 2, 0)
		type result struct {
			status int
			err    error
		}
		results := make([]result, 2)
		var wg sync.WaitGroup
		for j, item := range []struct {
			v     reservationResponse
			rooms []int64
		}{
			{ra, []int64{roomID("501"), roomID("502")}},
			{rb, []int64{roomID("502"), roomID("501")}},
		} {
			wg.Add(1)
			go func(j int, v reservationResponse, rooms []int64) {
				defer wg.Done()
				status, _, err := sendRaw("POST", "/"+v.ID.String()+"/confirm", confirmFields(v, rooms...))
				results[j] = result{status, err}
			}(j, item.v, item.rooms)
		}
		wg.Wait()
		statuses := []int{}
		for j, res := range results {
			if res.err != nil {
				t.Fatalf("b iteration %d request %d failed: %v", i, j, res.err)
			}
			statuses = append(statuses, res.status)
		}
		sort.Ints(statuses)
		if statuses[0] != 200 || statuses[1] != 409 {
			t.Fatalf("b iteration %d: concurrent reverse-order confirms got statuses %v want [200 409]", i, statuses)
		}
	}

	// c) 確定時の入力検証。
	cUnder := create2("c capacity short", 50, 52, 3, 0)
	cUnderBefore := cUnder
	if status, _ := confirm("c capacity short", cUnder, roomID("504"), roomID("505")); status != 422 {
		t.Fatalf("c capacity short: got %d want 422", status)
	}
	cUnder = get(cUnder.ID, "c capacity short")
	closeTo("c capacity short", cUnderBefore, cUnder)
	if n := activeStays(cUnder.ID); n != 0 {
		t.Fatalf("c capacity short: active stays=%d want 0", n)
	}
	cDup := create2("c duplicate room", 50, 52, 2, 0)
	cDupBefore := cDup
	if status, _ := confirm("c duplicate room", cDup, roomID("501"), roomID("501")); status != 422 {
		t.Fatalf("c duplicate room: got %d want 422", status)
	}
	cDup = get(cDup.ID, "c duplicate room")
	closeTo("c duplicate room", cDupBefore, cDup)
	if n := activeStays(cDup.ID); n != 0 {
		t.Fatalf("c duplicate room: active stays=%d want 0", n)
	}
	cOne := create2("c one room_id", 50, 52, 2, 0)
	cOneBefore := cOne
	if status, _ := confirm("c one room_id", cOne, roomID("501")); status != 422 {
		t.Fatalf("c one room_id: got %d want 422", status)
	}
	cOne = get(cOne.ID, "c one room_id")
	closeTo("c one room_id", cOneBefore, cOne)
	if n := activeStays(cOne.ID); n != 0 {
		t.Fatalf("c one room_id: active stays=%d want 0", n)
	}

	// c') 確定時の部屋ごとの宿泊者数による定員検証と、確定後の移動検証。
	cGuests := create2("c' room guests", 52, 54, 2, 0)
	cGuestsRR0 := cGuests.Rooms[0].ID
	cGuestsRR1 := cGuests.Rooms[1].ID
	status, cGuests = send("POST", "/"+cGuests.ID.String()+"/guests", url.Values{
		"version": {strconv.Itoa(int(cGuests.Version))},
		"guests": {guestsJSON(
			guest("部屋 一郎", "", cGuestsRR0), guest("部屋 二郎", "", cGuestsRR0),
			guest("部屋 三郎", "", cGuestsRR1))},
	})
	if status != 200 || len(cGuests.Guests) != 3 {
		t.Fatalf("c' draft guests: got %d with %d guests want 200 with 3", status, len(cGuests.Guests))
	}
	cGuestsBefore := cGuests
	if status, _ := confirm("c' per-room capacity", cGuests, roomID("504"), roomID("501")); status != 422 {
		t.Fatalf("c' per-room capacity confirm: got %d want 422", status)
	}
	cGuestsLatest := get(cGuests.ID, "c' after rejected confirm")
	closeTo("c' per-room capacity", cGuestsBefore, cGuestsLatest)
	if n := activeStays(cGuests.ID); n != 0 {
		t.Fatalf("c' per-room capacity: active stays=%d want 0", n)
	}
	status, cGuestsConfirm := confirm("c' valid rooms", cGuests, roomID("501"), roomID("502"))
	if status != 200 {
		t.Fatalf("c' valid confirm: got %d want 200", status)
	}
	cGuestsRR501 := rrIDForRoom(cGuestsConfirm, roomID("501"), "c' move")
	cGuestsMoveBefore := cGuestsConfirm
	status, _ = send("POST", "/"+cGuestsConfirm.ID.String()+"/move", url.Values{
		"version":             {strconv.Itoa(int(cGuestsConfirm.Version))},
		"reservation_room_id": {strconv.FormatInt(cGuestsRR501, 10)},
		"room_id":             {strconv.FormatInt(roomID("504"), 10)},
	})
	if status != 422 {
		t.Fatalf("c' move over-capacity room: got %d want 422", status)
	}
	cGuestsMoveAfter := get(cGuestsConfirm.ID, "c' after rejected move")
	closeTo("c' move over-capacity room", cGuestsMoveBefore, cGuestsMoveAfter)
	if got := rrIDForRoom(cGuestsMoveAfter, roomID("501"), "c' after rejected move"); got != cGuestsRR501 {
		t.Fatalf("c' move over-capacity room: room 501 reservation_room_id=%d want %d", got, cGuestsRR501)
	}
	if n := activeStays(cGuestsConfirm.ID); n != 2 {
		t.Fatalf("c' move over-capacity room: active stays=%d want 2", n)
	}

	// d) 宿泊者の検証。
	dRes := create2("d guests", 55, 57, 2, 0)
	status, dRes = confirm("d guests", dRes, roomID("503"), roomID("504"))
	if status != 200 {
		t.Fatalf("d confirm: got %d want 200", status)
	}
	rr503 := rrIDForRoom(dRes, roomID("503"), "d")
	rr504 := rrIDForRoom(dRes, roomID("504"), "d")
	dOther := create2("d other reservation", 55, 57, 2, 0)
	otherRR := dOther.Rooms[0].ID
	dBase := dRes
	tryGuests := func(why, raw string) {
		t.Helper()
		status, _ := send("POST", "/"+dRes.ID.String()+"/guests", url.Values{
			"version": {strconv.Itoa(int(dRes.Version))}, "guests": {raw},
		})
		if status != 422 {
			t.Fatalf("d %s: got %d want 422", why, status)
		}
		latest := get(dRes.ID, "d "+why)
		if latest.Version != dBase.Version || len(latest.Guests) != len(dBase.Guests) {
			t.Fatalf("d %s: changed on rejection: version %d->%d guests %d->%d",
				why, dBase.Version, latest.Version, len(dBase.Guests), len(latest.Guests))
		}
	}
	tryGuests("fullwidth space duplicate", guestsJSON(
		guest("山田 太郎", "", rr503), guest("山田　太郎", "", rr504)))
	tryGuests("case-insensitive duplicate", guestsJSON(
		guest("ABC", "", rr503), guest("ａｂｃ", "", rr504)))
	tryGuests("other reservation room id", guestsJSON(
		guest("他人 部屋", "", otherRR)))
	tryGuests("over capacity room 504", guestsJSON(
		guest("甲 一郎", "", rr503), guest("乙 二郎", "", rr504), guest("丙 三郎", "", rr504)))
	status, dAfter := send("POST", "/"+dRes.ID.String()+"/guests", url.Values{
		"version": {strconv.Itoa(int(dRes.Version))}, "guests": {guestsJSON(
			guest("佐藤 一郎", "サトウ イチロウ", rr503),
			guest("鈴木 二郎", "スズキ ジロウ", rr504))},
	})
	if status != 200 || len(dAfter.Guests) != 2 {
		t.Fatalf("d different people: got %d with %d guests want 200 with 2", status, len(dAfter.Guests))
	}
	status, dSame := send("POST", "/"+dRes.ID.String()+"/guests", url.Values{
		"version": {strconv.Itoa(int(dAfter.Version))},
		"guests": {guestsJSON(
			guest("同じ 苗字", "", rr503), guest("同じ 苗字", "", rr503))},
	})
	if status != 200 || len(dSame.Guests) != 2 {
		t.Fatalf("d same name in same room: got %d with %d guests want 200 with 2", status, len(dSame.Guests))
	}
	dRes = dSame

	// e) チェックイン: 今日開始、片方の部屋だけ宿泊者がいると422、両方そろうと200。
	eRes := create2("e checkin", 0, 2, 2, 0)
	status, eRes = confirm("e checkin", eRes, roomID("501"), roomID("502"))
	if status != 200 {
		t.Fatalf("e confirm: got %d want 200", status)
	}
	rr501 := rrIDForRoom(eRes, roomID("501"), "e")
	rr502 := rrIDForRoom(eRes, roomID("502"), "e")
	status, eRes = send("POST", "/"+eRes.ID.String()+"/guests", url.Values{
		"version": {strconv.Itoa(int(eRes.Version))},
		"guests":  {guestsJSON(guest("一人目 太郎", "", rr501))},
	})
	if status != 200 {
		t.Fatalf("e one guest register: got %d want 200", status)
	}
	eBefore := eRes
	if status, _ := send("POST", "/"+eRes.ID.String()+"/checkin", url.Values{"version": {strconv.Itoa(int(eRes.Version))}}); status != 422 {
		t.Fatalf("e checkin with one room's guest: got %d want 422", status)
	}
	eLatest := get(eRes.ID, "e after rejected checkin")
	if eLatest.State != "confirmed" || eLatest.Version != eBefore.Version {
		t.Fatalf("e rejected checkin changed reservation: state=%q version=%d want confirmed/%d",
			eLatest.State, eLatest.Version, eBefore.Version)
	}
	status, eRes = send("POST", "/"+eRes.ID.String()+"/guests", url.Values{
		"version": {strconv.Itoa(int(eRes.Version))}, "guests": {guestsJSON(
			guest("一人目 太郎", "", rr501), guest("二人目 花子", "", rr502))},
	})
	if status != 200 {
		t.Fatalf("e two guests register: got %d want 200", status)
	}
	status, eRes = send("POST", "/"+eRes.ID.String()+"/checkin", url.Values{"version": {strconv.Itoa(int(eRes.Version))}})
	if status != 200 || eRes.State != "staying" {
		t.Fatalf("e checkin with both rooms' guests: got %d state=%q want 200/staying", status, eRes.State)
	}

	// f) 宿泊中に片方だけ503へ移動。
	fBefore := eRes
	fRR := rrIDForRoom(eRes, roomID("502"), "f")
	var fStayID, remainStayID int64
	var remainRR int64
	for _, rr := range eRes.Rooms {
		if rr.ID == fRR {
			if !rr.StayID.Valid {
				t.Fatalf("f: moving room %d has no stay id", fRR)
			}
			fStayID = rr.StayID.Int64
		} else {
			if !rr.StayID.Valid {
				t.Fatalf("f: remaining room %d has no stay id", rr.ID)
			}
			remainRR = rr.ID
			remainStayID = rr.StayID.Int64
		}
	}
	status, fAfter := send("POST", "/"+eRes.ID.String()+"/move", url.Values{
		"version":             {strconv.Itoa(int(eRes.Version))},
		"reservation_room_id": {strconv.FormatInt(fRR, 10)},
		"room_id":             {strconv.FormatInt(roomID("503"), 10)},
	})
	if status != 200 {
		t.Fatalf("f move one room to 503: got %d want 200", status)
	}
	if len(fAfter.Rooms) != 2 {
		t.Fatalf("f after move: want 2 rooms, got %d", len(fAfter.Rooms))
	}
	var movedOK, remainOK bool
	for _, rr := range fAfter.Rooms {
		if rr.ID == fRR {
			if !rr.RoomID.Valid || rr.RoomID.Int64 != roomID("503") || !rr.StayID.Valid || rr.StayID.Int64 == fStayID {
				t.Fatalf("f moved room: room_id=%+v stay_id=%+v, want room 503 with new stay (old stay %d)", rr.RoomID, rr.StayID, fStayID)
			}
			movedOK = true
		}
		if rr.ID == remainRR {
			if !rr.RoomID.Valid || rr.RoomID.Int64 != roomID("501") || !rr.StayID.Valid || rr.StayID.Int64 != remainStayID {
				t.Fatalf("f remaining room: room_id=%+v stay_id=%+v, want unchanged room 501 stay %d", rr.RoomID, rr.StayID, remainStayID)
			}
			remainOK = true
		}
	}
	if !movedOK || !remainOK {
		t.Fatalf("f after move: rooms=%+v missing moved or remaining row", fAfter.Rooms)
	}
	if fAfter.Version <= fBefore.Version {
		t.Fatalf("f move: version did not advance (%d -> %d)", fBefore.Version, fAfter.Version)
	}

	// g) チェックアウト後の清掃待ちと次予約のチェックイン。
	status, gAfter := send("POST", "/"+eRes.ID.String()+"/checkout", url.Values{"version": {strconv.Itoa(int(fAfter.Version))}})
	if status != 200 || gAfter.State != "completed" {
		t.Fatalf("g checkout: got %d state=%q want 200/completed", status, gAfter.State)
	}
	currentRooms := []int64{roomID("501"), roomID("503")}
	for _, room := range currentRooms {
		var waiting int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM room_periods WHERE reservation_id=$1 AND room_id=$2 AND vacated_at IS NOT NULL AND cleaned_at IS NULL`, eRes.ID, room).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting != 1 {
			t.Fatalf("g checkout: room %d waiting cleaning rows=%d want 1", room, waiting)
		}
	}
	clean := func(room int64) {
		t.Helper()
		req, err := http.NewRequest("POST", base+"/api/rooms/"+strconv.FormatInt(room, 10)+"/cleaned", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Staff-ID", "front")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != 204 {
			t.Fatalf("g clean room %d: got %d want 204", room, res.StatusCode)
		}
	}
	clean(currentRooms[0])
	gNext := create2("g next", 0, 2, 2, 0)
	status, gNext = confirm("g next", gNext, currentRooms[0], currentRooms[1])
	if status != 200 {
		t.Fatalf("g next confirm same rooms: got %d want 200", status)
	}
	// 移動前の部屋ではなく、その時点の2室が割り当てられていることを確認。
	gRooms := []int64{rrIDForRoom(gNext, currentRooms[0], "g"), rrIDForRoom(gNext, currentRooms[1], "g")}
	status, gNext = send("POST", "/"+gNext.ID.String()+"/guests", url.Values{
		"version": {strconv.Itoa(int(gNext.Version))}, "guests": {guestsJSON(
			guest("次 一郎", "", gRooms[0]), guest("次 二郎", "", gRooms[1]))},
	})
	if status != 200 {
		t.Fatalf("g next guests: got %d want 200", status)
	}
	gBefore := gNext
	if status, _ := send("POST", "/"+gNext.ID.String()+"/checkin", url.Values{"version": {strconv.Itoa(int(gNext.Version))}}); status != 422 {
		t.Fatalf("g next checkin with one room still waiting cleaning: got %d want 422", status)
	}
	gLatest := get(gNext.ID, "g next after rejected checkin")
	if gLatest.State != "confirmed" || gLatest.Version != gBefore.Version {
		t.Fatalf("g next rejected checkin changed reservation: state=%q version=%d want confirmed/%d", gLatest.State, gLatest.Version, gBefore.Version)
	}
	clean(currentRooms[1])
	status, gNext = send("POST", "/"+gNext.ID.String()+"/checkin", url.Values{"version": {strconv.Itoa(int(gNext.Version))}})
	if status != 200 || gNext.State != "staying" {
		t.Fatalf("g next checkin after both cleaned: got %d state=%q want 200/staying", status, gNext.State)
	}

	// h) 確定済み2室予約の取消で有効な割当が0件。
	hRes := create2("h cancel", 60, 62, 2, 0)
	status, hRes = confirm("h cancel", hRes, roomID("504"), roomID("505"))
	if status != 200 || activeStays(hRes.ID) != 2 {
		t.Fatalf("h confirm: got %d active stays=%d want 200/2", status, activeStays(hRes.ID))
	}
	status, hRes = send("POST", "/"+hRes.ID.String()+"/cancel", url.Values{
		"version": {strconv.Itoa(int(hRes.Version))}, "reason": {"複数室取消試験"},
	})
	if status != 200 || hRes.State != "cancelled" {
		t.Fatalf("h cancel: got %d state=%q want 200/cancelled", status, hRes.State)
	}
	if n := activeStays(hRes.ID); n != 0 {
		t.Fatalf("h cancel: active stays=%d want 0", n)
	}

	// i) 下書き編集: 追加と宿泊者のいない部屋の削除は200、宿泊者のいる部屋の削除は422。
	iRes := create("i draft", `[{"room_type":"複数試験"}]`, 70, 72, 2, 0)
	iRoom0 := iRes.Rooms[0].ID
	patch := func(v reservationResponse, roomsJSON string, extra url.Values) (int, reservationResponse) {
		t.Helper()
		f := url.Values{"version": {strconv.Itoa(int(v.Version))}, "rooms": {roomsJSON}}
		for k, vals := range extra {
			f[k] = vals
		}
		return send("PATCH", "/"+v.ID.String(), f)
	}
	status, iRes = patch(iRes, fmt.Sprintf(`[{"id":%d,"room_type":"複数試験"},{"room_type":"複数試験"}]`, iRoom0), nil)
	if status != 200 || len(iRes.Rooms) != 2 {
		t.Fatalf("i add room: got %d rooms=%d want 200/2", status, len(iRes.Rooms))
	}
	var iAdded int64
	for _, rr := range iRes.Rooms {
		if rr.ID != iRoom0 {
			iAdded = rr.ID
		}
	}
	if iAdded == 0 {
		t.Fatalf("i add room: new room id not found in %+v", iRes.Rooms)
	}
	status, iRes = patch(iRes, fmt.Sprintf(`[{"id":%d,"room_type":"複数試験"}]`, iRoom0), nil)
	if status != 200 || len(iRes.Rooms) != 1 || iRes.Rooms[0].ID != iRoom0 {
		t.Fatalf("i delete empty room: got %d rooms=%+v want 200 with only %d", status, iRes.Rooms, iRoom0)
	}
	status, iRes = send("POST", "/"+iRes.ID.String()+"/guests", url.Values{
		"version": {strconv.Itoa(int(iRes.Version))},
		"guests":  {guestsJSON(guest("宿泊 太郎", "シュクハク タロウ", iRoom0))},
	})
	if status != 200 {
		t.Fatalf("i add guest to draft: got %d want 200", status)
	}
	status, iRes = patch(iRes, fmt.Sprintf(`[{"id":%d,"room_type":"複数試験"},{"room_type":"複数試験"}]`, iRoom0), nil)
	if status != 200 || len(iRes.Rooms) != 2 {
		t.Fatalf("i add second room after guest: got %d rooms=%d want 200/2", status, len(iRes.Rooms))
	}
	for _, rr := range iRes.Rooms {
		if rr.ID != iRoom0 {
			iAdded = rr.ID
		}
	}
	iBeforeDelete := iRes
	status, _ = patch(iRes, fmt.Sprintf(`[{"id":%d,"room_type":"複数試験"}]`, iAdded), url.Values{"notes": {"消されるべきでない"}})
	if status != 422 {
		t.Fatalf("i delete room with guest: got %d want 422", status)
	}
	iLatest := get(iRes.ID, "i after rejected delete")
	if iLatest.Version != iBeforeDelete.Version {
		t.Fatalf("i delete occupied room: version changed %d->%d", iBeforeDelete.Version, iLatest.Version)
	}
	if len(iLatest.Rooms) != 2 {
		t.Fatalf("i delete occupied room: rooms changed to %d (%+v), want 2", len(iLatest.Rooms), iLatest.Rooms)
	}
	if len(iLatest.Guests) != 1 || iLatest.Guests[0].ReservationRoomID != iRoom0 {
		t.Fatalf("i delete occupied room: guests changed to %+v", iLatest.Guests)
	}
	if iLatest.Notes != "" {
		t.Fatalf("i delete occupied room: notes saved as %q want empty", iLatest.Notes)
	}
	iOther := create("i other reservation", `[{"room_type":"複数試験"}]`, 70, 72, 2, 0)
	iOtherRR := iOther.Rooms[0].ID
	status, _ = patch(iRes, fmt.Sprintf(`[{"id":%d,"room_type":"複数試験"}]`, iOtherRR), url.Values{"notes": {"他予約の部屋"}})
	if status != 422 {
		t.Fatalf("i patch other reservation room id: got %d want 422", status)
	}
	iLatest = get(iRes.ID, "i after other reservation room id")
	if iLatest.Version != iBeforeDelete.Version || len(iLatest.Rooms) != 2 || iLatest.Notes != "" {
		t.Fatalf("i patch other reservation room id changed draft: version=%d rooms=%d notes=%q",
			iLatest.Version, len(iLatest.Rooms), iLatest.Notes)
	}
}

func TestPostgresRoomMigration(t *testing.T) {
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
	schema := fmt.Sprintf("room_migration_test_%d", time.Now().UnixNano())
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
	goose := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "goose", append([]string{"-dir", "db/migrations"}, args...)...)
		cmd.Env = append(os.Environ(), "GOOSE_DRIVER=postgres", "GOOSE_DBSTRING="+u.String())
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	mustGoose := func(args ...string) {
		t.Helper()
		if out, err := goose(args...); err != nil {
			t.Fatalf("goose %v failed: %v\n%s", args, err, out)
		}
	}
	mustGoose("up-to", "8")
	isolated, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal("test schema connection failed")
	}
	defer isolated.Close()

	var staffID int64
	if err := isolated.QueryRow(ctx, `INSERT INTO staff(login_id,password_hash,role) VALUES('mig','x','staff') RETURNING id`).Scan(&staffID); err != nil {
		t.Fatal(err)
	}
	if _, err := isolated.Exec(ctx, `INSERT INTO room_types(name) VALUES('移行室')`); err != nil {
		t.Fatal(err)
	}
	var roomA, roomB int64
	if err := isolated.QueryRow(ctx, `INSERT INTO rooms(number,floor,room_type,capacity,beds,equipment)
		VALUES('901','9F','移行室',2,'布団','') RETURNING id`).Scan(&roomA); err != nil {
		t.Fatal(err)
	}
	if err := isolated.QueryRow(ctx, `INSERT INTO rooms(number,floor,room_type,capacity,beds,equipment)
		VALUES('902','9F','移行室',2,'布団','') RETURNING id`).Scan(&roomB); err != nil {
		t.Fatal(err)
	}
	var confirmedID, draftID pgtype.UUID
	if err := isolated.QueryRow(ctx, `INSERT INTO reservations
		(booker_name,booker_kana,phone,email,notes,state,room_type,check_in,check_out,adults,children)
		VALUES('移行 確認','イコウ カクニン','090-0000-0901','','','confirmed','移行室','2027-01-10','2027-01-12',1,0)
		RETURNING id`).Scan(&confirmedID); err != nil {
		t.Fatal(err)
	}
	if err := isolated.QueryRow(ctx, `INSERT INTO reservations
		(booker_name,booker_kana,phone,email,notes,state,room_type,check_in,check_out,adults,children)
		VALUES('移行 下書','イコウ カキ','090-0000-0902','','','draft','移行室','2027-02-01','2027-02-02',1,0)
		RETURNING id`).Scan(&draftID); err != nil {
		t.Fatal(err)
	}
	if _, err := isolated.Exec(ctx, `INSERT INTO room_periods
		(room_id,kind,reservation_id,starts_on,ends_on,reason,created_by)
		VALUES($1,'stay',$2,'2027-01-10','2027-01-12','予約割当',$3)`, roomA, confirmedID, staffID); err != nil {
		t.Fatal(err)
	}
	if _, err := isolated.Exec(ctx, `INSERT INTO reservation_guests(reservation_id,name,kana)
		VALUES($1,'移行 宿泊','イコウ シュクハク')`, confirmedID); err != nil {
		t.Fatal(err)
	}
	if _, err := isolated.Exec(ctx, `INSERT INTO room_periods
		(room_id,kind,starts_on,ends_on,reason,created_by)
		VALUES($1,'block','2027-01-20','2027-01-22','休止',$2)`, roomB, staffID); err != nil {
		t.Fatal(err)
	}

	mustGoose("up-to", "9")

	for _, tc := range []struct {
		name string
		id   pgtype.UUID
	}{
		{"confirmed", confirmedID},
		{"draft", draftID},
	} {
		var n int
		var roomType string
		if err := isolated.QueryRow(ctx, `SELECT count(*), COALESCE(min(room_type),'') FROM reservation_rooms WHERE reservation_id=$1`, tc.id).Scan(&n, &roomType); err != nil {
			t.Fatal(err)
		}
		if n != 1 || roomType != "移行室" {
			t.Fatalf("migration %s reservation_rooms: count=%d room_type=%q want 1/'移行室'", tc.name, n, roomType)
		}
	}
	var confirmedRR int64
	if err := isolated.QueryRow(ctx, `SELECT id FROM reservation_rooms WHERE reservation_id=$1`, confirmedID).Scan(&confirmedRR); err != nil {
		t.Fatal(err)
	}
	var stayRoomID int64
	if err := isolated.QueryRow(ctx, `SELECT reservation_room_id FROM room_periods WHERE reservation_id=$1 AND kind='stay'`, confirmedID).Scan(&stayRoomID); err != nil {
		t.Fatalf("migration stay reservation_room_id: %v", err)
	}
	if stayRoomID != confirmedRR {
		t.Fatalf("migration stay reservation_room_id=%d want %d", stayRoomID, confirmedRR)
	}
	var guestRoomID int64
	if err := isolated.QueryRow(ctx, `SELECT reservation_room_id FROM reservation_guests WHERE name='移行 宿泊'`).Scan(&guestRoomID); err != nil {
		t.Fatalf("migration guest reservation_room_id: %v", err)
	}
	if guestRoomID != confirmedRR {
		t.Fatalf("migration guest reservation_room_id=%d want %d", guestRoomID, confirmedRR)
	}
	var blockRoomID pgtype.Int8
	if err := isolated.QueryRow(ctx, `SELECT reservation_room_id FROM room_periods WHERE kind='block' AND reason='休止'`).Scan(&blockRoomID); err != nil {
		t.Fatalf("migration block reservation_room_id: %v", err)
	}
	if blockRoomID.Valid {
		t.Fatalf("migration block reservation_room_id=%v want NULL", blockRoomID)
	}

	mustGoose("down-to", "8")
	for _, tc := range []struct {
		name string
		id   pgtype.UUID
	}{
		{"confirmed", confirmedID},
		{"draft", draftID},
	} {
		var roomType string
		if err := isolated.QueryRow(ctx, `SELECT room_type FROM reservations WHERE id=$1`, tc.id).Scan(&roomType); err != nil {
			t.Fatalf("down %s reservation room_type: %v", tc.name, err)
		}
		if roomType != "移行室" {
			t.Fatalf("down %s reservation room_type=%q want '移行室'", tc.name, roomType)
		}
	}
	var guestReservationID pgtype.UUID
	if err := isolated.QueryRow(ctx, `SELECT reservation_id FROM reservation_guests WHERE name='移行 宿泊'`).Scan(&guestReservationID); err != nil {
		t.Fatalf("down guest reservation_id: %v", err)
	}
	if guestReservationID != confirmedID {
		t.Fatalf("down guest reservation_id=%v want %v", guestReservationID, confirmedID)
	}

	mustGoose("up-to", "9")
	var draftFirstRR, draftSecondRR int64
	if err := isolated.QueryRow(ctx, `SELECT id FROM reservation_rooms WHERE reservation_id=$1`, draftID).Scan(&draftFirstRR); err != nil {
		t.Fatal(err)
	}
	if err := isolated.QueryRow(ctx, `INSERT INTO reservation_rooms(reservation_id,room_type) VALUES($1,'移行室') RETURNING id`, draftID).Scan(&draftSecondRR); err != nil {
		t.Fatal(err)
	}
	if out, err := goose("down-to", "8"); err == nil {
		t.Fatalf("goose down-to 8 with two-room reservation succeeded, want failure\n%s", out)
	} else if !strings.Contains(out, "has reservations with multiple rooms") {
		t.Fatalf("goose down-to 8 output missing 00009 exception message, got:\n%s", out)
	}
	var draftRooms int
	if err := isolated.QueryRow(ctx, `SELECT count(*) FROM reservation_rooms WHERE reservation_id=$1`, draftID).Scan(&draftRooms); err != nil {
		t.Fatalf("reservation_rooms after failed down: %v", err)
	}
	if draftRooms != 2 {
		t.Fatalf("reservation_rooms after failed down: draft rooms=%d want 2", draftRooms)
	}

	mustGoose("up")
	if _, err := isolated.Exec(ctx, `UPDATE reservation_rooms SET removed_at=now() WHERE id=$1`, draftSecondRR); err != nil {
		t.Fatal(err)
	}
	mustGoose("down-to", "9")
	var removedDraft int
	if err := isolated.QueryRow(ctx, `SELECT count(*) FROM reservation_rooms WHERE id=$1`, draftSecondRR).Scan(&removedDraft); err != nil {
		t.Fatalf("removed draft room after down-to 9: %v", err)
	}
	if removedDraft != 0 {
		t.Fatalf("removed draft room without stay history after down-to 9 count=%d want 0", removedDraft)
	}
	var firstDraft int
	if err := isolated.QueryRow(ctx, `SELECT count(*) FROM reservation_rooms WHERE id=$1`, draftFirstRR).Scan(&firstDraft); err != nil {
		t.Fatalf("first draft room after down-to 9: %v", err)
	}
	if firstDraft != 1 {
		t.Fatalf("first draft room after down-to 9 count=%d want 1", firstDraft)
	}
	if err := isolated.QueryRow(ctx, `SELECT count(*) FROM reservation_rooms WHERE reservation_id=$1`, draftID).Scan(&draftRooms); err != nil {
		t.Fatal(err)
	}
	if draftRooms != 1 {
		t.Fatalf("draft rooms after down-to 9=%d want 1", draftRooms)
	}

	mustGoose("up")
	var removedRoomB int64
	if err := isolated.QueryRow(ctx, `INSERT INTO reservation_rooms(reservation_id,room_type,removed_at)
		VALUES($1,'移行室',now()) RETURNING id`, confirmedID).Scan(&removedRoomB); err != nil {
		t.Fatal(err)
	}
	if _, err := isolated.Exec(ctx, `INSERT INTO room_periods
		(room_id,kind,reservation_id,reservation_room_id,starts_on,ends_on,reason,created_by,released_at,released_by)
		VALUES($1,'stay',$2,$3,'2027-03-01','2027-03-02','割当',$4,now(),$4)`,
		roomB, confirmedID, removedRoomB, staffID); err != nil {
		t.Fatal(err)
	}
	if out, err := goose("down-to", "9"); err == nil {
		t.Fatalf("goose down-to 9 with released stay history succeeded, want failure\n%s", out)
	} else if !strings.Contains(out, "cannot roll back") {
		t.Fatalf("goose down-to 9 output missing cannot roll back message, got:\n%s", out)
	}
	var removedB int
	if err := isolated.QueryRow(ctx, `SELECT count(*) FROM reservation_rooms WHERE id=$1`, removedRoomB).Scan(&removedB); err != nil {
		t.Fatalf("removed room after failed down-to 9: %v", err)
	}
	if removedB != 1 {
		t.Fatalf("removed room with stay history after failed down-to 9 count=%d want 1", removedB)
	}
	var releasedPeriods int
	if err := isolated.QueryRow(ctx, `SELECT count(*) FROM room_periods WHERE reservation_id=$1 AND reservation_room_id=$2 AND released_at IS NOT NULL`, confirmedID, removedRoomB).Scan(&releasedPeriods); err != nil {
		t.Fatalf("released period after failed down-to 9: %v", err)
	}
	if releasedPeriods != 1 {
		t.Fatalf("released room_periods after failed down-to 9 count=%d want 1", releasedPeriods)
	}
}
