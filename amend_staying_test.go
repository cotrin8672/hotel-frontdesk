package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

func checkAmendStaying(c *amendClient) {
	t := c.t
	ctx := context.Background()
	reason := "宿泊中変更"

	// 1) 今日開始の予約をチェックインし、宿泊中に延泊する。
	s := c.confirmed(0, 2, 1, "601")
	guests, err := json.Marshal([]map[string]any{{
		"name":                "宿泊 変更",
		"kana":                "",
		"reservation_room_id": s.Rooms[0].ID,
	}})
	if err != nil {
		t.Fatal(err)
	}
	s = c.must(200, "POST", "/"+s.ID.String()+"/guests", url.Values{
		"version": {fmt.Sprint(s.Version)},
		"guests":  {string(guests)},
	})
	s = c.must(200, "POST", "/"+s.ID.String()+"/checkin", url.Values{
		"version": {fmt.Sprint(s.Version)},
	})
	if s.State != "staying" {
		t.Fatalf("checkin state=%q want staying", s.State)
	}
	s, _ = c.patch(s, 200, url.Values{
		"check_out": {c.day(3)},
		"reason":    {reason},
	})
	if len(s.Rooms) == 0 || s.Rooms[0].EndsOn.Time.Format(time.DateOnly) != c.day(3) {
		t.Fatalf("staying extension ends_on=%v want %s", s.Rooms, c.day(3))
	}
	var gotReason string
	if err := c.pool.QueryRow(ctx, `SELECT reason FROM reservation_history WHERE reservation_id = $1 ORDER BY version DESC LIMIT 1`, s.ID).Scan(&gotReason); err != nil {
		t.Fatalf("latest history reason: %v", err)
	}
	if gotReason != "予約変更："+reason {
		t.Fatalf("latest history reason=%q want %q", gotReason, "予約変更："+reason)
	}

	// 2) 宿泊中の変更制限と、許可される項目・短縮。
	for _, tc := range []struct{ key, value string }{
		{"booker_name", "別 名前"},
		{"booker_kana", "ベツ"},
		{"phone", "090-9999-9999"},
		{"email", "other@example.com"},
		{"check_in", c.day(-1)},
		{"adults", "2"},
		{"children", "1"},
		{"arrival_time", "21:00"},
	} {
		c.rejected(s, url.Values{
			tc.key:   {tc.value},
			"reason": {reason},
		}, tc.key)
	}
	c.rejected(s, url.Values{
		"rooms":  {c.roomsJSON(s, 1)},
		"reason": {reason},
	}, "rooms")
	s, _ = c.patch(s, 200, url.Values{
		"notes": {"理由なしメモ"},
	})
	if s.Notes != "理由なしメモ" {
		t.Fatalf("notes=%q want 理由なしメモ", s.Notes)
	}
	var noReason string
	if err := c.pool.QueryRow(ctx, `SELECT reason FROM reservation_history WHERE reservation_id = $1 ORDER BY version DESC LIMIT 1`, s.ID).Scan(&noReason); err != nil {
		t.Fatalf("latest history reason: %v", err)
	}
	if noReason != "予約変更" {
		t.Fatalf("latest history reason=%q want %q", noReason, "予約変更")
	}
	c.rejected(s, url.Values{
		"notes":  {"変更しないメモ"},
		"reason": {strings.Repeat("あ", 201)},
	}, "reason")
	s, _ = c.patch(s, 200, url.Values{
		"notes":           {"宿泊中メモ"},
		"breakfast":       {"YES"},
		"breakfast_count": {"1"},
		"reason":          {"食事追加"},
	})
	if s.Notes != "宿泊中メモ" || s.Breakfast != "YES" || !s.BreakfastCount.Valid || s.BreakfastCount.Int32 != 1 {
		t.Fatalf("notes/breakfast not updated: notes=%q breakfast=%q count=%v", s.Notes, s.Breakfast, s.BreakfastCount)
	}
	s, _ = c.patch(s, 200, url.Values{
		"check_out": {c.day(2)},
		"reason":    {"日程短縮"},
	})
	if s.Rooms[0].EndsOn.Time.Format(time.DateOnly) != c.day(2) {
		t.Fatalf("shortened ends_on=%v want %s", s.Rooms[0].EndsOn, c.day(2))
	}

	// 3) 宿泊中に部屋移動し、開始日を過去へずらしてから延泊する。
	s = c.must(200, "POST", "/"+s.ID.String()+"/move", url.Values{
		"version":             {fmt.Sprint(s.Version)},
		"reservation_room_id": {fmt.Sprint(s.Rooms[0].ID)},
		"room_id":             {fmt.Sprint(c.rooms["602"])},
	})
	tag, err := c.pool.Exec(ctx, `UPDATE reservations SET check_in = $2::date, actual_check_in = $2::date WHERE id = $1`, s.ID, c.day(-2))
	if err != nil {
		t.Fatalf("update reservation dates: %v", err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("update reservation dates rows=%d want 1", tag.RowsAffected())
	}
	tag, err = c.pool.Exec(ctx, `UPDATE room_periods SET starts_on = $2::date WHERE reservation_id = $1 AND kind = 'stay' AND released_at IS NULL`, s.ID, c.day(-1))
	if err != nil {
		t.Fatalf("update active stay start: %v", err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("update active stay start rows=%d want 1", tag.RowsAffected())
	}
	s = c.must(200, "GET", "/"+s.ID.String(), nil)
	// With arrival 2 days ago, shortening check_out to today or yesterday must be rejected by the staying restriction, not date validation.
	c.rejected(s, url.Values{
		"check_out": {c.day(0)},
		"reason":    {reason},
	}, "check_out")
	c.rejected(s, url.Values{
		"check_out": {c.day(-1)},
		"reason":    {reason},
	}, "check_out")
	s, _ = c.patch(s, 200, url.Values{
		"check_out": {c.day(4)},
		"reason":    {reason},
	})
	if len(s.Rooms) != 1 {
		t.Fatalf("rooms=%d want 1", len(s.Rooms))
	}
	if !s.Rooms[0].RoomID.Valid || s.Rooms[0].RoomID.Int64 != c.rooms["602"] {
		t.Fatalf("room_id=%v want 602", s.Rooms[0].RoomID)
	}
	if s.Rooms[0].StartsOn.Time.Format(time.DateOnly) != c.day(-1) || s.Rooms[0].EndsOn.Time.Format(time.DateOnly) != c.day(4) {
		t.Fatalf("stay dates=%v-%v want %s-%s", s.Rooms[0].StartsOn, s.Rooms[0].EndsOn, c.day(-1), c.day(4))
	}

	// 4) 次の予約と重なる延泊は拒否され、次の予約を移動すると延泊できる。
	next := c.confirmed(4, 6, 1, "602")
	c.rejected(s, url.Values{
		"check_out": {c.day(5)},
		"reason":    {reason},
	}, "rooms")
	c.must(200, "POST", "/"+next.ID.String()+"/move", url.Values{
		"version":             {fmt.Sprint(next.Version)},
		"reservation_room_id": {fmt.Sprint(next.Rooms[0].ID)},
		"room_id":             {fmt.Sprint(c.rooms["603"])},
	})
	s, _ = c.patch(s, 200, url.Values{
		"check_out": {c.day(5)},
		"reason":    {reason},
	})
	if s.Rooms[0].EndsOn.Time.Format(time.DateOnly) != c.day(5) {
		t.Fatalf("extension after move ends_on=%v want %s", s.Rooms[0].EndsOn, c.day(5))
	}

	// 5) 期限当日の宿泊中でも、メモ変更と翌日への延泊はできる。
	tag, err = c.pool.Exec(ctx, `UPDATE reservations SET check_in = $2::date, actual_check_in = $2::date, check_out = $3::date WHERE id = $1`, s.ID, c.day(-3), c.day(-1))
	if err != nil {
		t.Fatalf("update reservation to due today: %v", err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("update reservation to due today rows=%d want 1", tag.RowsAffected())
	}
	tag, err = c.pool.Exec(ctx, `UPDATE room_periods SET starts_on = $2::date, ends_on = $3::date WHERE reservation_id = $1 AND kind = 'stay' AND released_at IS NULL`, s.ID, c.day(-3), c.day(-1))
	if err != nil {
		t.Fatalf("update stay to due today: %v", err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("update stay to due today rows=%d want 1", tag.RowsAffected())
	}
	s = c.must(200, "GET", "/"+s.ID.String(), nil)
	s, _ = c.patch(s, 200, url.Values{
		"notes":  {"宿泊中メモ更新"},
		"reason": {"メモ更新"},
	})
	if s.Notes != "宿泊中メモ更新" {
		t.Fatalf("notes=%q want updated", s.Notes)
	}
	s, _ = c.patch(s, 200, url.Values{
		"check_out": {c.day(1)},
		"reason":    {reason},
	})
	if s.Rooms[0].EndsOn.Time.Format(time.DateOnly) != c.day(1) {
		t.Fatalf("next-day extension ends_on=%v want %s", s.Rooms[0].EndsOn, c.day(1))
	}

	// 6) チェックアウト後は変更 404、退室した 2 室は清掃完了できる。
	s = c.must(200, "POST", "/"+s.ID.String()+"/checkout", url.Values{
		"version": {fmt.Sprint(s.Version)},
	})
	if s.State != "completed" {
		t.Fatalf("checkout state=%q want completed", s.State)
	}
	status, _, _, err := c.raw("PATCH", "/"+s.ID.String(), url.Values{
		"version":   {fmt.Sprint(s.Version)},
		"check_out": {c.day(2)},
		"reason":    {reason},
	})
	if err != nil {
		t.Fatalf("PATCH after checkout: %v", err)
	}
	if status != 404 {
		t.Fatalf("PATCH after checkout status=%d want 404", status)
	}
	for _, number := range []string{"601", "602"} {
		req, err := http.NewRequest("POST", c.base+"/api/rooms/"+fmt.Sprint(c.rooms[number])+"/cleaned", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Staff-ID", "front")
		res, err := c.client.Do(req)
		if err != nil {
			t.Fatalf("clean room %s: %v", number, err)
		}
		res.Body.Close()
		if res.StatusCode != 204 {
			t.Fatalf("clean room %s status=%d want 204", number, res.StatusCode)
		}
	}

	checkAmendConcurrent(c)
}

func checkAmendConcurrent(c *amendClient) {
	t := c.t
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		n := 100 + 10*i
		a := c.confirmed(n, n+1, 1, "603")
		// Future-dated confirmed reservation cannot use the checkin API, so mark it staying directly without changing version.
		tag, err := c.pool.Exec(ctx, `UPDATE reservations SET state = 'staying', actual_check_in = check_in WHERE id = $1`, a.ID)
		if err != nil {
			t.Fatalf("i=%d mark staying: %v", i, err)
		}
		if tag.RowsAffected() != 1 {
			t.Fatalf("i=%d mark staying rows=%d want 1", i, tag.RowsAffected())
		}
		b := c.draft(n+1, n+2, 1, 1)
		patchForm := url.Values{
			"version":   {fmt.Sprint(a.Version)},
			"check_out": {c.day(n + 2)},
			"reason":    {"延泊"},
		}
		confirmForm := url.Values{
			"version": {fmt.Sprint(b.Version)},
			"room_id": {fmt.Sprint(c.rooms["603"])},
		}
		type result struct {
			status int
			err    error
		}
		var patchRes, confirmRes result
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			patchRes.status, _, _, patchRes.err = c.raw("PATCH", "/"+a.ID.String(), patchForm)
		}()
		go func() {
			defer wg.Done()
			<-start
			confirmRes.status, _, _, confirmRes.err = c.raw("POST", "/"+b.ID.String()+"/confirm", confirmForm)
		}()
		close(start)
		wg.Wait()
		if patchRes.err != nil {
			t.Fatalf("i=%d PATCH error: %v", i, patchRes.err)
		}
		if confirmRes.err != nil {
			t.Fatalf("i=%d confirm error: %v", i, confirmRes.err)
		}
		ok := 0
		if patchRes.status == 200 {
			ok++
		} else if patchRes.status != 422 {
			t.Fatalf("i=%d PATCH status=%d want 200 or 422", i, patchRes.status)
		}
		if confirmRes.status == 200 {
			ok++
		} else if confirmRes.status != 409 {
			t.Fatalf("i=%d confirm status=%d want 200 or 409", i, confirmRes.status)
		}
		if ok != 1 {
			t.Fatalf("i=%d success count=%d want 1 (PATCH=%d confirm=%d)", i, ok, patchRes.status, confirmRes.status)
		}
		var overlapping int
		if err := c.pool.QueryRow(ctx, `SELECT count(*) FROM room_periods WHERE room_id = $1 AND kind = 'stay' AND released_at IS NULL AND starts_on < $3::date AND ends_on > $2::date`, c.rooms["603"], c.day(n+1), c.day(n+2)).Scan(&overlapping); err != nil {
			t.Fatalf("i=%d overlapping assignments: %v", i, err)
		}
		if overlapping != 1 {
			t.Fatalf("i=%d overlapping assignments=%d want 1", i, overlapping)
		}
		// Clean up so the staying assignment on 603 does not block later tests.
		if _, err := c.pool.Exec(ctx, `UPDATE room_periods SET released_at = now(), released_by = created_by WHERE reservation_id = $1 AND released_at IS NULL`, a.ID); err != nil {
			t.Fatalf("i=%d release a assignments: %v", i, err)
		}
		if _, err := c.pool.Exec(ctx, `UPDATE reservations SET state = 'cancelled', actual_check_in = NULL WHERE id = $1`, a.ID); err != nil {
			t.Fatalf("i=%d cancel a: %v", i, err)
		}
		tag, err = c.pool.Exec(ctx, `UPDATE reservations SET state = 'cancelled' WHERE id = $1 AND state = 'confirmed'`, b.ID)
		if err != nil {
			t.Fatalf("i=%d cancel b: %v", i, err)
		}
		if tag.RowsAffected() == 1 {
			if _, err := c.pool.Exec(ctx, `UPDATE room_periods SET released_at = now(), released_by = created_by WHERE reservation_id = $1 AND released_at IS NULL`, b.ID); err != nil {
				t.Fatalf("i=%d release b assignments: %v", i, err)
			}
		}
	}
}
