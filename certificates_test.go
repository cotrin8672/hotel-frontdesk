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

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkCertificates(t *testing.T, pool *pgxpool.Pool, client *http.Client, base string) {
	ctx := context.Background()
	c := &amendClient{t: t, pool: pool, client: client, base: base, rooms: map[string]int64{}}
	for _, num := range []string{"711", "712", "713"} {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO rooms (number,floor,room_type,capacity,beds,equipment) VALUES ($1,'7F','変更試験',2,'布団','') RETURNING id`, num).Scan(&id); err != nil {
			t.Fatalf("room %s: %v", num, err)
		}
		c.rooms[num] = id
	}
	setting := func(until, issueRole string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO document_settings (enabled,facility_name,issuer_name,address,invoice,registration_no,registration_until,tax_categories,issue_role) VALUES (true,'架空館','架空株式会社','架空県1-1',true,'T1234567890123',NULLIF($1,'')::date,'[{"name":"宿泊","rate":10,"reduced":false},{"name":"飲食","rate":8,"reduced":true}]',$2) RETURNING id`, until, issueRole).Scan(&id); err != nil {
			t.Fatalf("setting: %v", err)
		}
		return id
	}
	issue := func(v reservationResponse, sid int64, f url.Values) (int, reservationResponse, map[string]string) {
		f.Set("version", fmt.Sprint(v.Version))
		f.Set("settings_id", fmt.Sprint(sid))
		st, res, prob, err := c.raw("POST", "/"+v.ID.String()+"/documents", f)
		if err != nil {
			t.Fatalf("issue: %v", err)
		}
		return st, res, prob
	}
	last := func() int64 {
		var n int64
		if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(last),0) FROM document_counters`).Scan(&n); err != nil {
			t.Fatalf("last: %v", err)
		}
		return n
	}
	data := func(did int64) string {
		var s string
		if err := pool.QueryRow(ctx, `SELECT data::text FROM documents WHERE id=$1`, did).Scan(&s); err != nil {
			t.Fatalf("data %d: %v", did, err)
		}
		return s
	}
	guestID := func(v reservationResponse, name string) int64 {
		for _, g := range v.Guests {
			if g.Name == name {
				return g.ID
			}
		}
		t.Fatalf("guest %q not found", name)
		return 0
	}
	findDoc := func(v reservationResponse, kind, recipient string) (int64, string) {
		for _, d := range v.Documents {
			if d.Kind == kind && d.Recipient == recipient {
				return d.ID, d.Number
			}
		}
		t.Fatalf("document kind=%s recipient=%s not found", kind, recipient)
		return 0, ""
	}
	taxValues := func(raw string) map[int]bool {
		var root any
		if err := json.Unmarshal([]byte(raw), &root); err != nil {
			t.Fatalf("data json: %v", err)
		}
		out := map[int]bool{}
		var walk func(any)
		walk = func(x any) {
			switch n := x.(type) {
			case map[string]any:
				for k, v := range n {
					if k == "tax" {
						if f, ok := v.(float64); ok {
							out[int(f)] = true
						}
					}
					walk(v)
				}
			case []any:
				for _, v := range n {
					walk(v)
				}
			}
		}
		walk(root)
		return out
	}

	t.Run("certificate", func(t *testing.T) {
		sid := setting("", "staff")
		v := c.confirmed(0, 1, 2, "711", "712")
		v, _ = c.patch(v, 200, url.Values{"notes": {"社内メモ秘密"}})
		gs, _ := json.Marshal([]map[string]any{
			{"name": "証明 花子", "reservation_room_id": v.Rooms[0].ID},
			{"name": "証明 次郎", "reservation_room_id": v.Rooms[1].ID},
		})
		v = c.must(200, "POST", "/"+v.ID.String()+"/guests", url.Values{
			"version": {fmt.Sprint(v.Version)}, "guests": {string(gs)},
		})
		v, _ = c.pay(v, 200, "12080", "true", nil)
		g1 := guestID(v, "証明 花子")
		g2 := guestID(v, "証明 次郎")
		pid := v.Payments[0].ID

		st, _, prob := issue(v, sid, url.Values{"kind": {"certificate"}, "guest_id": {fmt.Sprint(g1)}})
		if st != 422 || prob["reservation"] == "" {
			t.Fatalf("before checkin status=%d problems=%v", st, prob)
		}
		v = c.must(200, "POST", "/"+v.ID.String()+"/checkin", url.Values{"version": {fmt.Sprint(v.Version)}})
		st, _, prob = issue(v, sid, url.Values{"kind": {"certificate"}, "guest_id": {fmt.Sprint(g1)}})
		if st != 422 || prob["reservation"] == "" {
			t.Fatalf("staying status=%d problems=%v", st, prob)
		}
		v = c.must(200, "POST", "/"+v.ID.String()+"/checkout", url.Values{"version": {fmt.Sprint(v.Version)}})

		st, res, prob := issue(v, sid, url.Values{"kind": {"certificate"}, "guest_id": {fmt.Sprint(g1)}})
		if st != 200 {
			t.Fatalf("issue certificate status=%d problems=%v", st, prob)
		}
		v = res
		prefix := fmt.Sprintf("C%d-", time.Now().Year())
		did, num1 := findDoc(res, "certificate", "証明 花子")
		if !strings.HasPrefix(num1, prefix) {
			t.Fatalf("number=%q want prefix %q", num1, prefix)
		}
		raw := data(did)
		if strings.Contains(raw, "社内メモ秘密") || strings.Contains(raw, "12080") {
			t.Fatalf("certificate data leaked: %s", raw)
		}
		count, before := len(res.Documents), last()
		st, res2, prob := issue(v, sid, url.Values{"kind": {"certificate"}, "guest_id": {fmt.Sprint(g1)}})
		if st != 200 {
			t.Fatalf("resend status=%d problems=%v", st, prob)
		}
		v = res2
		_, numAgain := findDoc(res2, "certificate", "証明 花子")
		if numAgain != num1 || len(res2.Documents) != count || last() != before {
			t.Fatalf("resend number=%q/%q docs=%d/%d last=%d/%d", num1, numAgain, count, len(res2.Documents), before, last())
		}
		st, res3, prob := issue(v, sid, url.Values{"kind": {"certificate"}, "guest_id": {fmt.Sprint(g2)}})
		if st != 200 {
			t.Fatalf("second guest status=%d problems=%v", st, prob)
		}
		v = res3
		_, num2 := findDoc(res3, "certificate", "証明 次郎")
		if num2 == num1 || !strings.HasPrefix(num2, prefix) {
			t.Fatalf("second number=%q first=%q", num2, num1)
		}

		t.Run("other reservation", func(t *testing.T) {
			w := c.confirmed(3, 4, 1, "713")
			before := last()
			st, _, prob := issue(w, sid, url.Values{"kind": {"certificate"}, "guest_id": {fmt.Sprint(g1)}})
			if st != 422 || last() != before {
				t.Fatalf("foreign guest status=%d problems=%v last=%d/%d", st, prob, before, last())
			}
			valid := `[{"name":"宿泊","amount":11000},{"name":"飲食","amount":1080}]`
			st, _, prob = issue(w, sid, url.Values{"kind": {"receipt"}, "payment_id": {fmt.Sprint(pid)}, "recipient": {"架空 太郎"}, "lines": {valid}})
			if st != 422 || last() != before {
				t.Fatalf("foreign payment status=%d problems=%v last=%d/%d", st, prob, before, last())
			}
		})

		t.Run("receipt", func(t *testing.T) {
			before := last()
			for _, lines := range []string{
				`[{"name":"宿泊","amount":11000}]`,
				`[{"name":"","amount":12080}]`,
				`[{"name":"宿泊","amount":0}]`,
				`[{"name":"宿泊","amount":9223372036854775807},{"name":"宿泊","amount":9223372036854775807},{"name":"宿泊","amount":12082}]`,
			} {
				st, _, prob := issue(v, sid, url.Values{"kind": {"receipt"}, "payment_id": {fmt.Sprint(pid)}, "recipient": {"架空 太郎"}, "lines": {lines}})
				if st != 422 || prob["lines"] == "" || last() != before {
					t.Fatalf("invalid lines %s status=%d problems=%v last=%d/%d", lines, st, prob, before, last())
				}
			}
			valid := `[{"name":"宿泊","amount":11000},{"name":"飲食","amount":1080}]`
			st, res, prob := issue(v, sid, url.Values{"kind": {"receipt"}, "payment_id": {fmt.Sprint(pid)}, "recipient": {"架空 太郎"}, "lines": {valid}})
			if st != 200 {
				t.Fatalf("receipt status=%d problems=%v", st, prob)
			}
			did, _ := findDoc(res, "receipt", "架空 太郎")
			taxes := taxValues(data(did))
			if !taxes[1000] || !taxes[80] {
				t.Fatalf("taxes=%v data=%s", taxes, data(did))
			}
		})
	})

	t.Run("registration and preview", func(t *testing.T) {
		r2 := c.confirmed(0, 1, 1, "713")
		r2, _ = c.pay(r2, 200, "5000", "true", nil)
		pid := r2.Payments[0].ID
		valid := `[{"name":"宿泊","amount":5000}]`
		sid := setting(c.day(-1), "staff")
		st, _, prob := issue(r2, sid, url.Values{"kind": {"receipt"}, "payment_id": {fmt.Sprint(pid)}, "recipient": {"架空 太郎"}, "lines": {valid}})
		if st != 422 || prob["registration"] == "" {
			t.Fatalf("expired registration status=%d problems=%v", st, prob)
		}
		sid = setting("", "admin")
		st, _, prob = issue(r2, sid, url.Values{"kind": {"receipt"}, "payment_id": {fmt.Sprint(pid)}, "recipient": {"架空 太郎"}, "lines": {valid}})
		if st != 403 {
			t.Fatalf("admin role status=%d problems=%v", st, prob)
		}
		st, _, _, err := c.raw("POST", "/"+r2.ID.String()+"/documents/preview", url.Values{"kind": {"receipt"}, "payment_id": {fmt.Sprint(pid)}, "recipient": {"架空 太郎"}, "lines": {valid}})
		if err != nil || st != 200 {
			t.Fatalf("preview status=%d err=%v", st, err)
		}
	})

	for _, num := range []string{"711", "712"} {
		req, err := http.NewRequest("POST", fmt.Sprintf("%s/api/rooms/%d/cleaned", c.base, c.rooms[num]), nil)
		if err != nil {
			t.Fatalf("clean request: %v", err)
		}
		req.Header.Set("X-Staff-ID", "front")
		resp, err := c.client.Do(req)
		if err != nil {
			t.Fatalf("clean %s: %v", num, err)
		}
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			t.Fatalf("clean %s status=%d", num, resp.StatusCode)
		}
	}
}
