package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkDocumentPDF(t *testing.T, pool *pgxpool.Pool, client *http.Client, base string) {
	ctx := context.Background()
	c := &amendClient{t: t, pool: pool, client: client, base: base, rooms: map[string]int64{}}
	if _, err := pool.Exec(ctx, `INSERT INTO room_types (name) VALUES ('変更試験') ON CONFLICT (name) DO NOTHING`); err != nil {
		t.Fatalf("room type: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO rooms (number, floor, room_type, capacity, beds, equipment) SELECT '701','7F','変更試験',2,'布団','' WHERE NOT EXISTS (SELECT 1 FROM rooms WHERE number='701')`); err != nil {
		t.Fatalf("room: %v", err)
	}

	setting := func(address string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO document_settings (enabled, facility_name, issuer_name, address, tax_categories, void_role) VALUES (true,'架空館','架空株式会社',$1,'[{"name":"宿泊","rate":10,"reduced":false}]','staff') RETURNING id`, address).Scan(&id); err != nil {
			t.Fatalf("setting: %v", err)
		}
		return id
	}
	fetch := func(cl *http.Client, method, path string, f url.Values) (int, string, []byte) {
		var body io.Reader
		if f != nil {
			body = strings.NewReader(f.Encode())
		}
		req, err := http.NewRequest(method, path, body)
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		if f != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		req.Header.Set("X-Staff-ID", "front")
		res, err := cl.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		return res.StatusCode, res.Header.Get("Content-Type"), b
	}
	snapshot := func() string {
		var docs int
		var seq int64
		if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM documents), (SELECT COALESCE(sum(last),0) FROM document_counters)`).Scan(&docs, &seq); err != nil {
			t.Fatalf("snapshot: %v", err)
		}
		return fmt.Sprintf("documents=%d counters=%d", docs, seq)
	}
	counter := func() int64 {
		var seq int64
		if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(last),0) FROM document_counters`).Scan(&seq); err != nil {
			t.Fatalf("counter: %v", err)
		}
		return seq
	}
	issue := func(tt *testing.T, v reservationResponse, sid, pid int64) (int, reservationResponse, map[string]string) {
		f := url.Values{
			"version":     {fmt.Sprint(v.Version)},
			"settings_id": {fmt.Sprint(sid)},
			"kind":        {"receipt"},
			"payment_id":  {fmt.Sprint(pid)},
			"recipient":   {"架空 太郎"},
		}
		st, res, problems, err := c.raw("POST", "/"+v.ID.String()+"/documents", f)
		if err != nil {
			tt.Fatalf("issue: %v", err)
		}
		return st, res, problems
	}
	paymentCount := func(pid int64) int {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM documents WHERE payment_id=$1`, pid).Scan(&n); err != nil {
			t.Fatalf("payment documents: %v", err)
		}
		return n
	}
	hash := func(b []byte) string {
		return fmt.Sprintf("%x", sha256.Sum256(b))
	}

	sid := setting("架空県1-1")
	v := c.draft(260, 261, 1, 1)
	versionOf := func() int32 {
		var ver int32
		if err := pool.QueryRow(ctx, `SELECT version FROM reservations WHERE id=$1`, v.ID).Scan(&ver); err != nil {
			t.Fatalf("version: %v", err)
		}
		return ver
	}
	v, _ = c.pay(v, 200, "3000", "true", nil)
	pid := v.Payments[len(v.Payments)-1].ID

	// 1) 見本: 3デザインとも PDF を返し、保存状態と版を変えない。
	beforeSnap, beforeVer := snapshot(), versionOf()
	for _, design := range []string{"classic", "japanese", "contemporary"} {
		f := url.Values{"kind": {"receipt"}, "payment_id": {fmt.Sprint(pid)}, "recipient": {"架空 太郎"}, "design": {design}}
		st, ct, body := fetch(client, "POST", base+"/api/reservations/"+v.ID.String()+"/documents/preview", f)
		if st != 200 || ct != "application/pdf" {
			t.Fatalf("preview %s: status=%d content-type=%q", design, st, ct)
		}
		if !strings.HasPrefix(string(body), "%PDF") {
			t.Fatalf("preview %s: not PDF", design)
		}
	}
	if snapshot() != beforeSnap || versionOf() != beforeVer {
		t.Fatalf("preview changed state: %q -> %q, version %d -> %d", beforeSnap, snapshot(), beforeVer, versionOf())
	}

	// 2) 発行した PDF は設定変更・失効後も同一。存在しない ID は 404。
	st, v, problems := issue(t, v, sid, pid)
	if st != 200 || len(v.Documents) != 1 {
		t.Fatalf("issue status=%d documents=%d problems=%v", st, len(v.Documents), problems)
	}
	did := v.Documents[0].ID
	pdfPath := fmt.Sprintf("%s/api/documents/%d/pdf", base, did)
	st1, ct1, body1 := fetch(client, "GET", pdfPath, nil)
	st2, _, body2 := fetch(client, "GET", pdfPath, nil)
	if st1 != 200 || st2 != 200 || ct1 != "application/pdf" || !strings.HasPrefix(string(body1), "%PDF") {
		t.Fatalf("pdf: status=%d/%d content-type=%q", st1, st2, ct1)
	}
	if hash(body1) != hash(body2) {
		t.Fatalf("pdf differs between fetches")
	}
	sid = setting("架空県2-2")
	st, _, body3 := fetch(client, "GET", pdfPath, nil)
	if st != 200 || hash(body1) != hash(body3) {
		t.Fatalf("pdf changed after settings update: status=%d", st)
	}
	st, v, _, err := c.raw("POST", fmt.Sprintf("/%s/documents/%d/void", v.ID.String(), did), url.Values{"version": {fmt.Sprint(v.Version)}, "reason": {"宛名の訂正"}})
	if err != nil {
		t.Fatalf("void: %v", err)
	}
	if st != 200 {
		t.Fatalf("void status=%d", st)
	}
	st, _, body4 := fetch(client, "GET", pdfPath, nil)
	if st != 200 || hash(body1) != hash(body4) {
		t.Fatalf("pdf changed after void: status=%d", st)
	}
	st, _, _ = fetch(client, "GET", base+"/api/documents/999999999/pdf", nil)
	if st != 404 {
		t.Fatalf("missing pdf status=%d want 404", st)
	}

	// 3) Cookie の無いクライアントは 401。
	anon := &http.Client{Transport: client.Transport}
	st, _, _ = fetch(anon, "GET", pdfPath, nil)
	if st != 401 {
		t.Fatalf("anonymous pdf status=%d want 401", st)
	}

	// 4) 描画失敗は番号を残さず、同じ版で再発行できる。
	v, _ = c.pay(v, 200, "1000", "true", nil)
	pidRender := v.Payments[len(v.Payments)-1].ID
	t.Run("render failure", func(t *testing.T) {
		t.Setenv("TYPST", "typst-missing-for-test")
		beforeSnap, beforeVer := snapshot(), versionOf()
		st, _, problems := issue(t, v, sid, pidRender)
		if st != 503 {
			t.Fatalf("render failure status=%d want 503 problems=%v", st, problems)
		}
		if snapshot() != beforeSnap || versionOf() != beforeVer {
			t.Fatalf("render failure changed state: %q -> %q, version %d -> %d", beforeSnap, snapshot(), beforeVer, versionOf())
		}
	})
	st, v, problems = issue(t, v, sid, pidRender)
	if st != 200 {
		t.Fatalf("issue after render failure status=%d problems=%v", st, problems)
	}

	// 5) 履歴保存に失敗したら帳票も残らない。
	v, _ = c.pay(v, 200, "1000", "true", nil)
	pidHistory := v.Payments[len(v.Payments)-1].ID
	if _, err := pool.Exec(ctx, `CREATE FUNCTION reject_doc_history() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'history unavailable'; END $$`); err != nil {
		t.Fatalf("create function: %v", err)
	}
	defer pool.Exec(context.Background(), `DROP FUNCTION IF EXISTS reject_doc_history() CASCADE`)
	if _, err := pool.Exec(ctx, `CREATE TRIGGER reject_doc_history BEFORE INSERT ON reservation_history FOR EACH ROW EXECUTE FUNCTION reject_doc_history()`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	defer pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS reject_doc_history ON reservation_history`)
	t.Run("history failure", func(t *testing.T) {
		beforeSnap := snapshot()
		st, _, problems := issue(t, v, sid, pidHistory)
		if st != 503 {
			t.Fatalf("history failure status=%d want 503 problems=%v", st, problems)
		}
		if snapshot() != beforeSnap {
			t.Fatalf("history failure changed state: %q -> %q", beforeSnap, snapshot())
		}
	})
	if _, err := pool.Exec(ctx, `DROP TRIGGER IF EXISTS reject_doc_history ON reservation_history`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}

	// 6) 同じ入金の同時発行は1件だけ作られ、番号も1つだけ進む。
	v, _ = c.pay(v, 200, "1000", "true", nil)
	pidConcurrent := v.Payments[len(v.Payments)-1].ID
	beforeCounter := counter()
	f := url.Values{
		"version":     {fmt.Sprint(v.Version)},
		"settings_id": {fmt.Sprint(sid)},
		"kind":        {"receipt"},
		"payment_id":  {fmt.Sprint(pidConcurrent)},
		"recipient":   {"架空 太郎"},
	}
	type result struct {
		status   int
		problems map[string]string
		err      error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			st, _, problems, err := c.raw("POST", "/"+v.ID.String()+"/documents", f)
			results <- result{st, problems, err}
		}()
	}
	for range 2 {
		r := <-results
		if r.err != nil {
			t.Fatalf("concurrent issue: %v", r.err)
		}
		if r.status != 200 {
			t.Fatalf("concurrent issue status=%d want 200 problems=%v", r.status, r.problems)
		}
	}
	if n := paymentCount(pidConcurrent); n != 1 {
		t.Fatalf("concurrent documents=%d want 1", n)
	}
	if got := counter(); got != beforeCounter+1 {
		t.Fatalf("concurrent counter=%d want %d", got, beforeCounter+1)
	}
}
