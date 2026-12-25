package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type amendClient struct {
	t      *testing.T
	pool   *pgxpool.Pool
	client *http.Client
	base   string
	rooms  map[string]int64
}

func (c *amendClient) raw(method, path string, f url.Values) (int, reservationResponse, map[string]string, error) {
	req, err := http.NewRequest(method, c.base+"/api/reservations"+path, strings.NewReader(f.Encode()))
	if err != nil {
		return 0, reservationResponse{}, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Staff-ID", "front")
	res, err := c.client.Do(req)
	if err != nil {
		return 0, reservationResponse{}, nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	var v reservationResponse
	problems := map[string]string{}
	if res.StatusCode == 422 {
		_ = json.Unmarshal(body, &problems)
	} else {
		_ = json.Unmarshal(body, &v)
	}
	return res.StatusCode, v, problems, err
}

func (c *amendClient) must(want int, method, path string, f url.Values) reservationResponse {
	status, v, problems, err := c.raw(method, path, f)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	if status != want {
		c.t.Fatalf("%s %s: status=%d want=%d problems=%v", method, path, status, want, problems)
	}
	return v
}

func (c *amendClient) day(n int) string {
	return todayJST().Time.AddDate(0, 0, n).Format(time.DateOnly)
}

func (c *amendClient) draft(from, to, adults, rooms int) reservationResponse {
	items := make([]map[string]string, rooms)
	for i := range items {
		items[i] = map[string]string{"room_type": "変更試験"}
	}
	b, err := json.Marshal(items)
	if err != nil {
		c.t.Fatal(err)
	}
	f := url.Values{}
	f.Set("booker_name", "変更 試験")
	f.Set("phone", "090-0000-0600")
	f.Set("children", "0")
	f.Set("check_in", c.day(from))
	f.Set("check_out", c.day(to))
	f.Set("adults", fmt.Sprint(adults))
	f.Set("rooms", string(b))
	return c.must(201, "POST", "", f)
}

func (c *amendClient) confirmed(from, to, adults int, numbers ...string) reservationResponse {
	v := c.draft(from, to, adults, len(numbers))
	f := url.Values{}
	f.Set("version", fmt.Sprint(v.Version))
	for _, n := range numbers {
		id, ok := c.rooms[n]
		if !ok {
			c.t.Fatalf("unknown room %s", n)
		}
		f.Add("room_id", fmt.Sprint(id))
	}
	return c.must(200, "POST", "/"+v.ID.String()+"/confirm", f)
}

func (c *amendClient) patch(v reservationResponse, want int, f url.Values) (reservationResponse, map[string]string) {
	if f == nil {
		f = url.Values{}
	}
	if f.Get("version") == "" {
		f.Set("version", fmt.Sprint(v.Version))
	}
	status, res, problems, err := c.raw("PATCH", "/"+v.ID.String(), f)
	if err != nil {
		c.t.Fatalf("PATCH: %v", err)
	}
	if status != want {
		c.t.Fatalf("PATCH status=%d want=%d problems=%v", status, want, problems)
	}
	return res, problems
}

func (c *amendClient) snapshot(id pgtype.UUID) string {
	ctx := context.Background()
	var version, state, checkIn, checkOut, adults, notes any
	if err := c.pool.QueryRow(ctx, `SELECT version, state, check_in::text, check_out::text, adults, coalesce(notes, '') FROM reservations WHERE id = $1`, id).Scan(&version, &state, &checkIn, &checkOut, &adults, &notes); err != nil {
		c.t.Fatalf("snapshot reservation: %v", err)
	}
	var assignments string
	if err := c.pool.QueryRow(ctx, `SELECT coalesce(string_agg(room_id::text || ':' || starts_on::text || ':' || ends_on::text, ',' ORDER BY room_id), '') FROM room_periods WHERE reservation_id = $1 AND released_at IS NULL AND room_id IS NOT NULL`, id).Scan(&assignments); err != nil {
		c.t.Fatalf("snapshot assignments: %v", err)
	}
	var histories, rooms int
	if err := c.pool.QueryRow(ctx, `SELECT count(*) FROM reservation_history WHERE reservation_id = $1`, id).Scan(&histories); err != nil {
		c.t.Fatalf("snapshot history: %v", err)
	}
	if err := c.pool.QueryRow(ctx, `SELECT count(*) FROM reservation_rooms WHERE reservation_id = $1 AND removed_at IS NULL`, id).Scan(&rooms); err != nil {
		c.t.Fatalf("snapshot rooms: %v", err)
	}
	return fmt.Sprintf("v=%v state=%v check_in=%v check_out=%v adults=%v notes=%v assign=%s hist=%d rooms=%d", version, state, checkIn, checkOut, adults, notes, assignments, histories, rooms)
}

func (c *amendClient) rejected(v reservationResponse, f url.Values, key string) {
	before := c.snapshot(v.ID)
	_, problems := c.patch(v, 422, f)
	if strings.TrimSpace(problems[key]) == "" {
		c.t.Fatalf("expected %s error, got %v", key, problems)
	}
	if after := c.snapshot(v.ID); after != before {
		c.t.Fatalf("snapshot changed on rejection: before=%s after=%s", before, after)
	}
}

func (c *amendClient) roomsJSON(v reservationResponse, add int) string {
	items := make([]map[string]any, 0, len(v.Rooms)+add)
	for _, r := range v.Rooms {
		items = append(items, map[string]any{"id": r.ID, "room_type": r.RoomType})
	}
	for i := 0; i < add; i++ {
		items = append(items, map[string]any{"room_type": "変更試験"})
	}
	b, err := json.Marshal(items)
	if err != nil {
		c.t.Fatal(err)
	}
	return string(b)
}

func checkAmend(t *testing.T, pool *pgxpool.Pool, client *http.Client, base string) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO room_types (name) VALUES ('変更試験') ON CONFLICT (name) DO NOTHING`); err != nil {
		t.Fatalf("create room type: %v", err)
	}
	c := &amendClient{t: t, pool: pool, client: client, base: base, rooms: map[string]int64{}}
	for _, r := range []struct {
		number   string
		capacity int
	}{
		{"601", 2},
		{"602", 2},
		{"603", 1},
	} {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO rooms (number, floor, room_type, capacity, beds, equipment) VALUES ($1, '6F', '変更試験', $2, '布団', '') RETURNING id`, r.number, r.capacity).Scan(&id); err != nil {
			t.Fatalf("create room %s: %v", r.number, err)
		}
		c.rooms[r.number] = id
	}

	// 1) 日程変更で両室が動き、元の日程が空く。
	a := c.confirmed(20, 22, 4, "601", "602")
	moved, _ := c.patch(a, 200, url.Values{
		"check_in":  {c.day(23)},
		"check_out": {c.day(25)},
		"reason":    {"日程変更"},
	})
	aCur := moved
	if len(aCur.Rooms) != len(a.Rooms) {
		t.Fatalf("rooms count changed: %d -> %d", len(a.Rooms), len(aCur.Rooms))
	}
	beforeRooms := map[int64][2]string{}
	for _, r := range a.Rooms {
		beforeRooms[r.RoomID.Int64] = [2]string{r.StartsOn.Time.Format(time.DateOnly), r.EndsOn.Time.Format(time.DateOnly)}
	}
	for _, r := range aCur.Rooms {
		old, ok := beforeRooms[r.RoomID.Int64]
		if !ok {
			t.Fatalf("room id changed: %v", r.RoomID)
		}
		if old[0] != c.day(20) || old[1] != c.day(22) {
			t.Fatalf("unexpected original dates: %v", old)
		}
		if r.StartsOn.Time.Format(time.DateOnly) != c.day(23) || r.EndsOn.Time.Format(time.DateOnly) != c.day(25) {
			t.Fatalf("room dates not moved: %v-%v", r.StartsOn, r.EndsOn)
		}
	}
	var reason string
	if err := pool.QueryRow(ctx, `SELECT reason FROM reservation_history WHERE reservation_id = $1 ORDER BY version DESC LIMIT 1`, a.ID).Scan(&reason); err != nil {
		t.Fatalf("latest history: %v", err)
	}
	if reason != "予約変更：日程変更" {
		t.Fatalf("reason=%q", reason)
	}
	c.confirmed(20, 22, 4, "601", "602")

	// 2) 競合する変更は巻き戻す。
	c.rejected(aCur, url.Values{
		"check_in": {c.day(21)},
		"reason":   {"日程変更"},
	}, "rooms")
	c.confirmed(26, 28, 2, "602")
	c.rejected(aCur, url.Values{
		"check_out": {c.day(27)},
		"reason":    {"日程変更"},
	}, "rooms")

	// 3) 入力検証と古い version。
	aCur, _ = c.patch(aCur, 200, url.Values{
		"notes": {"理由なしメモ"},
	})
	if aCur.Notes != "理由なしメモ" {
		t.Fatalf("notes=%q want 理由なしメモ", aCur.Notes)
	}
	var noReason string
	if err := pool.QueryRow(ctx, `SELECT reason FROM reservation_history WHERE reservation_id = $1 ORDER BY version DESC LIMIT 1`, a.ID).Scan(&noReason); err != nil {
		t.Fatalf("latest history: %v", err)
	}
	if noReason != "予約変更" {
		t.Fatalf("reason=%q want 予約変更", noReason)
	}
	c.rejected(aCur, url.Values{
		"check_out": {c.day(24)},
		"reason":    {strings.Repeat("あ", 201)},
	}, "reason")
	c.rejected(aCur, url.Values{
		"phone":     {""},
		"check_out": {c.day(24)},
		"reason":    {"日程変更"},
	}, "missing")
	c.rejected(aCur, url.Values{
		"adults": {"5"},
		"reason": {"日程変更"},
	}, "adults")
	beforeStale := c.snapshot(aCur.ID)
	stale := url.Values{
		"version":   {fmt.Sprint(a.Version)},
		"check_out": {c.day(24)},
		"reason":    {"日程変更"},
	}
	c.patch(aCur, 409, stale)
	if after := c.snapshot(aCur.ID); after != beforeStale {
		t.Fatalf("stale version changed snapshot: before=%s after=%s", beforeStale, after)
	}

	// 4) 部屋追加・削除と空き部屋の再利用。
	d := c.confirmed(30, 32, 2, "601")
	dAdded, _ := c.patch(d, 200, url.Values{
		"rooms":  {c.roomsJSON(d, 1)},
		"adults": {"3"},
		"reason": {"部屋追加"},
	})
	if len(dAdded.Rooms) != 2 {
		t.Fatalf("added rooms len=%d", len(dAdded.Rooms))
	}
	for _, r := range dAdded.Rooms {
		if !r.RoomID.Valid {
			t.Fatalf("room id invalid: %v", r.RoomID)
		}
	}
	var addedNumber string
	for _, r := range dAdded.Rooms {
		if !r.RoomID.Valid || r.RoomID.Int64 == c.rooms["601"] {
			continue
		}
		for number, roomID := range c.rooms {
			if roomID == r.RoomID.Int64 {
				addedNumber = number
			}
		}
	}
	if addedNumber == "" {
		t.Fatalf("added room not found")
	}
	dRemoved, _ := c.patch(dAdded, 200, url.Values{
		"rooms":  {c.roomsJSON(d, 0)},
		"adults": {"2"},
		"reason": {"部屋削除"},
	})
	if len(dRemoved.Rooms) != 1 {
		t.Fatalf("removed rooms len=%d", len(dRemoved.Rooms))
	}
	var removedID int64
	for _, r := range dAdded.Rooms {
		kept := false
		for _, k := range dRemoved.Rooms {
			if k.ID == r.ID {
				kept = true
			}
		}
		if !kept {
			removedID = r.ID
		}
	}
	if removedID == 0 {
		t.Fatalf("removed room not found in %+v", dAdded.Rooms)
	}
	var removedAt pgtype.Timestamptz
	if err := pool.QueryRow(ctx, `SELECT removed_at FROM reservation_rooms WHERE id = $1`, removedID).Scan(&removedAt); err != nil {
		t.Fatalf("removed reservation_room: %v", err)
	}
	if !removedAt.Valid {
		t.Fatalf("removed reservation_room %d removed_at is NULL", removedID)
	}
	var releasedCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM room_periods WHERE reservation_id = $1 AND reservation_room_id = $2 AND released_at IS NOT NULL AND vacated_at IS NULL`, d.ID, removedID).Scan(&releasedCount); err != nil {
		t.Fatalf("released period: %v", err)
	}
	if releasedCount != 1 {
		t.Fatalf("released room periods=%d want 1", releasedCount)
	}
	var removeReason string
	var beforeCount, afterCount int
	if err := pool.QueryRow(ctx, `SELECT reason, jsonb_array_length(before_data->'rooms'), jsonb_array_length(after_data->'rooms') FROM reservation_history WHERE reservation_id = $1 ORDER BY version DESC LIMIT 1`, d.ID).Scan(&removeReason, &beforeCount, &afterCount); err != nil {
		t.Fatalf("remove history: %v", err)
	}
	if removeReason != "予約変更：部屋削除" {
		t.Fatalf("remove history reason=%q", removeReason)
	}
	if beforeCount != 2 || afterCount != 1 {
		t.Fatalf("remove history rooms before=%d after=%d want 2/1", beforeCount, afterCount)
	}
	reuseAdults := 2
	if addedNumber == "603" {
		reuseAdults = 1
	}
	c.confirmed(30, 32, reuseAdults, addedNumber)
	e := c.confirmed(40, 42, 5, "601", "602", "603")
	c.rejected(e, url.Values{
		"rooms":  {c.roomsJSON(e, 1)},
		"reason": {"部屋追加"},
	}, "rooms")

	// 5) 宿泊者がいる部屋は置き換えられない。
	guestPayload, err := json.Marshal([]map[string]any{{
		"name":                "変更 花子",
		"kana":                "",
		"reservation_room_id": dRemoved.Rooms[0].ID,
	}})
	if err != nil {
		t.Fatal(err)
	}
	dCur := c.must(200, "POST", "/"+dRemoved.ID.String()+"/guests", url.Values{
		"version": {fmt.Sprint(dRemoved.Version)},
		"guests":  {string(guestPayload)},
	})
	newOnly, err := json.Marshal([]map[string]any{{"room_type": "変更試験"}})
	if err != nil {
		t.Fatal(err)
	}
	c.rejected(dCur, url.Values{
		"rooms":  {string(newOnly)},
		"adults": {"1"},
		"reason": {"部屋変更"},
	}, "rooms")

	// 6) 取消済みへの変更は 404。
	canceled := c.must(200, "POST", "/"+dCur.ID.String()+"/cancel", url.Values{
		"version": {fmt.Sprint(dCur.Version)},
		"reason":  {"予約取消"},
	})
	c.patch(canceled, 404, url.Values{
		"check_out": {c.day(33)},
		"reason":    {"日程変更"},
	})

	checkAmendStaying(c)
}
