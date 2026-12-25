package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type ratesSettings struct {
	Rates []struct {
		ID int64 `json:"id"`
	} `json:"rates"`
	Methods []struct {
		Name   string `json:"name"`
		Active bool   `json:"active"`
	} `json:"methods"`
}

func (c *amendClient) settings(path string, f url.Values) (int, map[string]string) {
	req, err := http.NewRequest(http.MethodPost, c.base+"/api/settings/"+path, strings.NewReader(f.Encode()))
	if err != nil {
		c.t.Fatalf("settings request %s: %v", path, err)
	}
	req.Header.Set("X-Staff-ID", "front")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.client.Do(req)
	if err != nil {
		c.t.Fatalf("settings %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatalf("settings %s: read body: %v", path, err)
	}
	var errs map[string]string
	if resp.StatusCode == http.StatusUnprocessableEntity {
		if err := json.Unmarshal(body, &errs); err != nil {
			c.t.Fatalf("settings %s: decode 422 body %q: %v", path, body, err)
		}
	}
	return resp.StatusCode, errs
}

func checkRates(t *testing.T, pool *pgxpool.Pool, client *http.Client, base string) {
	c := &amendClient{
		t:      t,
		pool:   pool,
		client: client,
		base:   base,
		rooms:  map[string]int64{},
	}

	if _, err := pool.Exec(context.Background(), `INSERT INTO room_types (name) VALUES ('変更試験2') ON CONFLICT (name) DO NOTHING`); err != nil {
		t.Fatalf("create second room type: %v", err)
	}

	rows, err := pool.Query(context.Background(), "SELECT number, id FROM rooms")
	if err != nil {
		t.Fatalf("select rooms: %v", err)
	}
	for rows.Next() {
		var number string
		var id int64
		if err := rows.Scan(&number, &id); err != nil {
			rows.Close()
			t.Fatalf("scan room: %v", err)
		}
		c.rooms[number] = id
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatalf("iterate rooms: %v", err)
	}
	rows.Close()

	d0 := 200
	d1 := 201
	d2 := 202
	d3 := 203
	d4 := 204

	setRole := func(role string) {
		if _, err := pool.Exec(context.Background(), "UPDATE staff SET role=$1 WHERE login_id='front'", role); err != nil {
			t.Fatalf("set front role %s: %v", role, err)
		}
	}

	getSettings := func() (int, ratesSettings) {
		req, err := http.NewRequest(http.MethodGet, c.base+"/api/settings", nil)
		if err != nil {
			t.Fatalf("get settings request: %v", err)
		}
		req.Header.Set("X-Staff-ID", "front")
		resp, err := c.client.Do(req)
		if err != nil {
			t.Fatalf("get settings: %v", err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("get settings: read body: %v", err)
		}
		var out ratesSettings
		if resp.StatusCode == http.StatusOK {
			if err := json.Unmarshal(body, &out); err != nil {
				t.Fatalf("get settings: decode body %q: %v", body, err)
			}
		}
		return resp.StatusCode, out
	}

	baseRate := func(amount string) url.Values {
		return url.Values{
			"room_type": {"変更試験"},
			"unit":      {"room"},
			"amount":    {amount},
			"weekdays":  {""},
		}
	}

	addRate := func(f url.Values) {
		code, errs := c.settings("rates", f)
		if code != http.StatusNoContent {
			t.Fatalf("POST /api/settings/rates %v: status %d want 204 (body %v)", f, code, errs)
		}
	}

	deleteAllRates := func() []int64 {
		status, s := getSettings()
		if status != http.StatusOK {
			t.Fatalf("GET /api/settings: status %d want 200", status)
		}
		ids := make([]int64, 0, len(s.Rates))
		for _, r := range s.Rates {
			code, errs := c.settings("rates/"+strconv.FormatInt(r.ID, 10)+"/remove", nil)
			if code != http.StatusNoContent {
				t.Fatalf("remove rate %d: status %d want 204 (body %v)", r.ID, code, errs)
			}
			ids = append(ids, r.ID)
		}
		return ids
	}

	expectCharge := func(r reservationResponse, want int, label string) {
		if !r.Charge.Valid {
			t.Fatalf("%s: charge is invalid, want %d", label, want)
		}
		if got := int(r.Charge.Int32); got != want {
			t.Fatalf("%s: charge = %d, want %d", label, got, want)
		}
	}

	expectKey := func(errs map[string]string, keys ...string) bool {
		for _, k := range keys {
			if _, ok := errs[k]; ok {
				return true
			}
		}
		return false
	}

	weekdayNum := func(date string) int {
		tm, err := time.Parse("2006-01-02", date)
		if err != nil {
			t.Fatalf("parse date %q: %v", date, err)
		}
		wd := int(tm.Weekday())
		if wd == 0 {
			wd = 7
		}
		return wd
	}

	// 1) 一般スタッフは rates/methods を変更できず、GET は参照できる。
	if code, _ := c.settings("rates", baseRate("10000")); code != http.StatusForbidden {
		t.Fatalf("staff rates: status %d want 403", code)
	}
	if code, _ := c.settings("methods", url.Values{"name": {"商品券"}, "active": {"true"}}); code != http.StatusForbidden {
		t.Fatalf("staff methods: status %d want 403", code)
	}
	if status, _ := getSettings(); status != http.StatusOK {
		t.Fatalf("staff GET /api/settings: status %d want 200", status)
	}

	setRole("admin")
	defer setRole("staff")

	// 2) 料金がなければ Charge は無効、Balance は nil。
	deleteAllRates()
	r2 := c.draft(d0, d2, 2, 1)
	if r2.Charge.Valid {
		t.Fatalf("no rates: Charge.Valid = true (%d), want false", r2.Charge.Int32)
	}
	if r2.Balance != nil {
		t.Fatalf("no rates: Balance = %v, want nil", *r2.Balance)
	}

	// 3) 期間料金、曜日別料金、基本料金の順に登録し、期間 > 曜日 > 基本の優先順位を確認する。
	periodRate := baseRate("20000")
	periodRate.Set("starts_on", c.day(d0))
	periodRate.Set("ends_on", c.day(d1))
	addRate(periodRate)

	weekdayRate := baseRate("15000")
	weekdayRate.Set("weekdays", strconv.Itoa(weekdayNum(c.day(d0))))
	addRate(weekdayRate)

	addRate(baseRate("10000"))
	r3 := c.draft(d0, d2, 2, 1)
	expectCharge(r3, 30000, "period beats weekday and base, base for second night")

	r3 = c.draft(d0+7, d0+9, 2, 1)
	expectCharge(r3, 25000, "weekday beats base outside period")

	// 4) 全削除と再削除 409、person 料金・子どもの計算・新しい登録の優先。
	ids := deleteAllRates()
	if len(ids) == 0 {
		t.Fatal("delete all rates: expected at least one rate id")
	}
	if code, _ := c.settings("rates/"+strconv.FormatInt(ids[0], 10)+"/remove", nil); code != http.StatusConflict {
		t.Fatalf("remove already deleted rate: status %d want 409", code)
	}

	addRate(url.Values{
		"room_type":    {"変更試験"},
		"unit":         {"person"},
		"amount":       {"8000"},
		"child_amount": {"4000"},
		"weekdays":     {""},
	})
	r4 := c.draft(d0, d2, 2, 1)
	r4, _ = c.patch(r4, http.StatusOK, url.Values{"children": {"1"}})
	expectCharge(r4, 40000, "person 2 adults 1 child 2 nights 1 room")

	r4b := c.draft(d0, d2, 2, 2)
	r4b, _ = c.patch(r4b, http.StatusOK, url.Values{"children": {"1"}})
	expectCharge(r4b, 40000, "person 2 adults 1 child 2 nights 2 rooms")

	addRate(url.Values{
		"room_type": {"変更試験"},
		"unit":      {"person"},
		"amount":    {"5000"},
		"weekdays":  {""},
	})
	r4c := c.draft(d0, d1, 2, 1)
	r4c, _ = c.patch(r4c, http.StatusOK, url.Values{"children": {"1"}})
	expectCharge(r4c, 15000, "newest person rate without child_amount 1 night")

	// 4b) 子ども0人・大人単価が同じで子ども単価だけ違う2タイプでも計算できる。
	deleteAllRates()
	for _, rt := range []struct{ name, child string }{{"変更試験", "4000"}, {"変更試験2", "2000"}} {
		addRate(url.Values{
			"room_type":    {rt.name},
			"unit":         {"person"},
			"amount":       {"8000"},
			"child_amount": {rt.child},
			"weekdays":     {""},
		})
	}
	r4d := c.must(http.StatusCreated, http.MethodPost, "", url.Values{
		"booker_name": {"変更 試験"},
		"phone":       {"090-0000-0600"},
		"children":    {"0"},
		"check_in":    {c.day(d0)},
		"check_out":   {c.day(d1)},
		"adults":      {"2"},
		"rooms":       {`[{"room_type":"変更試験"},{"room_type":"変更試験2"}]`},
	})
	expectCharge(r4d, 16000, "same adult amount different child amounts with 0 children")

	// 4c) 400泊（366泊超）は Charge を計算しない。
	r4e := c.draft(d0, d0+400, 2, 1)
	if r4e.Charge.Valid {
		t.Fatalf("400 nights: Charge.Valid = true (%d), want false", r4e.Charge.Int32)
	}

	// 5) 不正入力は該当キーの 422 になり、料金件数は増えない。
	_, before := getSettings()
	invalidCases := []struct {
		name string
		f    url.Values
		keys []string
	}{
		{
			name: "negative amount",
			f: func() url.Values {
				f := baseRate("-1")
				return f
			}(),
			keys: []string{"amount"},
		},
		{
			name: "invalid unit",
			f: func() url.Values {
				f := baseRate("10000")
				f.Set("unit", "x")
				return f
			}(),
			keys: []string{"unit"},
		},
		{
			name: "weekday 8",
			f: func() url.Values {
				f := baseRate("10000")
				f.Set("weekdays", "8")
				return f
			}(),
			keys: []string{"weekdays"},
		},
		{
			name: "duplicate weekday",
			f: func() url.Values {
				f := baseRate("10000")
				f.Set("weekdays", "1,1")
				return f
			}(),
			keys: []string{"weekdays"},
		},
		{
			name: "starts_on only",
			f: func() url.Values {
				f := baseRate("10000")
				f.Set("starts_on", c.day(d0))
				return f
			}(),
			keys: []string{"starts_on", "ends_on"},
		},
		{
			name: "unknown room_type",
			f: func() url.Values {
				f := baseRate("10000")
				f.Set("room_type", "存在しない")
				return f
			}(),
			keys: []string{"room_type"},
		},
		{
			name: "child_amount for room unit",
			f: func() url.Values {
				f := baseRate("10000")
				f.Set("child_amount", "1000")
				return f
			}(),
			keys: []string{"child_amount"},
		},
	}
	for _, tc := range invalidCases {
		code, errs := c.settings("rates", tc.f)
		if code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status %d want 422 (body %v)", tc.name, code, errs)
		}
		if !expectKey(errs, tc.keys...) {
			t.Fatalf("%s: expected error key %v, got %v", tc.name, tc.keys, errs)
		}
	}
	_, after := getSettings()
	if len(after.Rates) != len(before.Rates) {
		t.Fatalf("invalid rates changed rate count: before %d after %d", len(before.Rates), len(after.Rates))
	}

	// 6) charge_override の設定・解除・不正値。
	r6 := c.draft(d0, d2, 2, 1)
	if !r6.Charge.Valid {
		t.Fatal("charge override base: Charge is invalid")
	}
	originalCharge := int(r6.Charge.Int32)
	r6, _ = c.patch(r6, http.StatusOK, url.Values{"charge_override": {"5000"}})
	expectCharge(r6, 5000, "charge_override 5000")
	r6, _ = c.patch(r6, http.StatusOK, url.Values{"charge_override": {""}})
	expectCharge(r6, originalCharge, "charge_override cleared")
	_, _ = c.patch(r6, http.StatusUnprocessableEntity, url.Values{"charge_override": {"-1"}})

	// 7) 確定予約の Charge 再計算と override の維持。
	r7 := c.confirmed(d0, d2, 2, "601")
	if !r7.Charge.Valid {
		t.Fatal("confirmed reservation: Charge is invalid")
	}
	confirmedOriginalCharge := int(r7.Charge.Int32)

	addRate(url.Values{
		"room_type": {"変更試験"},
		"unit":      {"person"},
		"amount":    {"6000"},
		"weekdays":  {""},
	})
	r7, _ = c.patch(r7, http.StatusOK, url.Values{"notes": {"料金改定後"}})
	expectCharge(r7, confirmedOriginalCharge, "confirmed notes-only patch keeps charge")

	r7, _ = c.patch(r7, http.StatusOK, url.Values{"check_out": {c.day(d3)}})
	expectCharge(r7, 36000, "confirmed check_out extended uses new rate")

	r7, _ = c.patch(r7, http.StatusOK, url.Values{"charge_override": {"7000"}})
	expectCharge(r7, 7000, "confirmed charge_override 7000")
	r7, _ = c.patch(r7, http.StatusOK, url.Values{"check_out": {c.day(d4)}})
	expectCharge(r7, 7000, "confirmed check_out extended keeps charge_override")

	// 8) methods の追加・無効化・名前の長さ検証。
	methodOrder := func(s ratesSettings) []string {
		out := make([]string, 0, len(s.Methods))
		for _, m := range s.Methods {
			out = append(out, m.Name)
		}
		return out
	}
	_, s8 := getSettings()
	if len(s8.Methods) == 0 || s8.Methods[0].Name != "現金" {
		t.Fatalf("methods first = %v, want 現金", methodOrder(s8))
	}
	orderBeforeToggle := strings.Join(methodOrder(s8), ",")
	if code, errs := c.settings("methods", url.Values{"name": {"商品券"}, "active": {"true"}}); code != http.StatusNoContent {
		t.Fatalf("add method: status %d want 204 (body %v)", code, errs)
	}
	findMethod := func(s ratesSettings, name string) (bool, bool) {
		for _, m := range s.Methods {
			if m.Name == name {
				return true, m.Active
			}
		}
		return false, false
	}
	_, s8 = getSettings()
	if found, active := findMethod(s8, "商品券"); !found || !active {
		t.Fatalf("added method %q: found=%v active=%v, want found=true active=true", "商品券", found, active)
	}
	if got := methodOrder(s8); len(got) == 0 || got[0] != "現金" || strings.Join(got[:min(len(got), len(strings.Split(orderBeforeToggle, ",")))], ",") != orderBeforeToggle {
		t.Fatalf("methods order after upsert active=true = %v, want prefix %s", got, orderBeforeToggle)
	}
	if code, errs := c.settings("methods", url.Values{"name": {"商品券"}, "active": {"false"}}); code != http.StatusNoContent {
		t.Fatalf("disable method: status %d want 204 (body %v)", code, errs)
	}
	_, s8 = getSettings()
	if found, active := findMethod(s8, "商品券"); !found || active {
		t.Fatalf("disabled method %q: found=%v active=%v, want found=true active=false", "商品券", found, active)
	}
	if got := methodOrder(s8); len(got) == 0 || got[0] != "現金" || strings.Join(got[:min(len(got), len(strings.Split(orderBeforeToggle, ",")))], ",") != orderBeforeToggle {
		t.Fatalf("methods order after upsert active=false = %v, want prefix %s", got, orderBeforeToggle)
	}
	code, errs := c.settings("methods", url.Values{"name": {strings.Repeat("a", 41)}, "active": {"true"}})
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("41-char method name: status %d want 422 (body %v)", code, errs)
	}
	if errs["name"] == "" {
		t.Fatalf("41-char method name: expected name error, got %v", errs)
	}

	// 後始末: 料金をすべて削除し、作成した確定予約を取り消す。
	deleteAllRates()
	c.must(http.StatusOK, http.MethodPost, "/"+r7.ID.String()+"/cancel", url.Values{
		"version": {fmt.Sprint(r7.Version)},
		"reason":  {"後始末"},
	})
}
