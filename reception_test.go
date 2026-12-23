package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/xuri/excelize/v2"
)

func checkRevision(t *testing.T, pool *pgxpool.Pool, client *http.Client, base string, d db.Reservation) {
	t.Helper()
	path := "/" + d.ID.String()
	request := func(suffix string, f url.Values, want int) []byte {
		t.Helper()
		method := "GET"
		if f != nil {
			method = "PATCH"
		}
		req, err := http.NewRequest(method, base+"/api/reservations"+suffix, strings.NewReader(f.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Staff-ID", "front")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s: got %d want %d: %v", suffix, res.StatusCode, want, err)
		}
		return body
	}
	request(path, url.Values{"notes": {"missing version"}}, 422)
	notes := "=1+2\n" + strings.Repeat("架空", 500)
	request(path, url.Values{
		"version": {"1"}, "booker_name": {"=1+2"}, "phone": {"090-0000-0001"}, "notes": {notes},
		"check_in": {"2027-01-30"}, "check_out": {"2027-02-02"}, "parking": {"YES"}, "breakfast": {"NO"},
	}, 200)
	var latest db.Reservation
	if err := json.Unmarshal(request(path, url.Values{"version": {"1"}, "notes": {"stale"}}, 409), &latest); err != nil ||
		latest.Version != 2 || latest.Notes != notes || latest.BookerKana != d.BookerKana {
		t.Fatal("conflict response did not preserve the first edit", err)
	}
	var audited bool
	err := pool.QueryRow(t.Context(), `SELECT before_data->>'notes'='' AND after_data->>'notes'=$2
		FROM reservation_history WHERE reservation_id=$1 AND version=2`, d.ID, notes).Scan(&audited)
	if err != nil || !audited {
		t.Fatal("edit history mismatch", err)
	}
	for q, count := range map[string]int{" ﾔﾏ ": 1, "０９００００００００１": 1, "090": 0, d.ReservationNo: 1} {
		var rows []db.ListDraftsRow
		err := json.Unmarshal(request("?from=2027-01-30&to=2027-01-30&q="+url.QueryEscape(q), nil, 200), &rows)
		if err != nil || len(rows) != count || (count > 0 && rows[0].Total != 1) {
			t.Fatalf("search %q: %d, %v", q, len(rows), err)
		}
	}
	request(path+"/xlsx?version=1", nil, 409)
	book, err := excelize.OpenReader(bytes.NewReader(request(path+"/xlsx?version=2", nil, 200)))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	for cell, want := range map[string]string{"B2": d.ReservationNo, "B3": "=1+2", "B5": "090-0000-0001",
		"B7": "2027/01/30", "B9": "3", "B14": "あり", "B16": "なし", "B18": "未確認", "B20": notes} {
		got, err := book.GetCellValue(sheet, cell)
		formula, ferr := book.GetCellFormula(sheet, cell)
		if err != nil || ferr != nil || formula != "" || got != want {
			t.Errorf("unexpected Excel value or formula at %s: %.30q", cell, got)
		}
	}
	checkConcurrentEdit(t, pool, client, base+"/api/reservations"+path, d)
}

func checkConcurrentEdit(t *testing.T, pool *pgxpool.Pool, client *http.Client, endpoint string, d db.Reservation) {
	start := make(chan struct{})
	results := make(chan int, 2)
	for i := range 2 {
		req, err := http.NewRequest("PATCH", endpoint, strings.NewReader("version=2&adults="+strconv.Itoa(i+1)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Staff-ID", "front")
		go func() {
			<-start
			res, err := client.Do(req)
			if err != nil {
				results <- 0
				return
			}
			res.Body.Close()
			results <- res.StatusCode
		}()
	}
	close(start)
	a, b := <-results, <-results
	if min(a, b) != 200 || max(a, b) != 409 {
		t.Fatalf("concurrent PATCH returned %d, %d", a, b)
	}
	var count int
	err := pool.QueryRow(t.Context(), "SELECT count(*) FROM reservation_history WHERE reservation_id=$1 AND version>2", d.ID).Scan(&count)
	if err != nil || count != 1 {
		t.Fatal("expected exactly one revision", err)
	}
}

func TestMissingFields(t *testing.T) {
	if len(missingFields(db.Reservation{}, nil)) != 6 {
		t.Fatal("incomplete draft must flag fields without blocking save")
	}
	rooms := []db.ListReservationRoomsRow{{RoomType: "和室"}, {RoomType: ""}}
	count := 0
	for _, field := range missingFields(db.Reservation{}, rooms) {
		if field == "希望部屋タイプ" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("one empty room type must be flagged once, got %d", count)
	}
}

func TestTemplate(t *testing.T) {
	template, err := sampleTemplate()
	if err != nil {
		t.Fatal(err)
	}
	original := bytes.Clone(template.Bytes())
	if _, err := reservationExcel(template.Bytes(), db.Reservation{}, nil); err != nil || !bytes.Equal(original, template.Bytes()) {
		t.Fatal("template altered or generation failed", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(original))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.RemoveRow(sheet, 20); err != nil {
		t.Fatal(err)
	}
	broken, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reservationExcel(broken.Bytes(), db.Reservation{}, nil); err == nil {
		t.Fatal("missing notes cell accepted")
	}
}
