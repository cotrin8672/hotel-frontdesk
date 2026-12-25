package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkDocuments(t *testing.T, pool *pgxpool.Pool, client *http.Client, base string) {
	ctx := context.Background()
	c := &amendClient{t: t, pool: pool, client: client, base: base, rooms: map[string]int64{}}
	if _, err := pool.Exec(ctx, `INSERT INTO room_types (name) VALUES ('変更試験') ON CONFLICT (name) DO NOTHING`); err != nil {
		t.Fatalf("room type: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO rooms (number, floor, room_type, capacity, beds, equipment) SELECT '701','7F','変更試験',2,'布団','' WHERE NOT EXISTS (SELECT 1 FROM rooms WHERE number='701')`); err != nil {
		t.Fatalf("room: %v", err)
	}

	setting := func(enabled bool, voidRole string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO document_settings (enabled, facility_name, issuer_name, address, tax_categories, void_role) VALUES ($1,'架空館','架空株式会社','架空県1-1','[{"name":"宿泊","rate":10,"reduced":false}]',$2) RETURNING id`, enabled, voidRole).Scan(&id); err != nil {
			t.Fatalf("setting: %v", err)
		}
		return id
	}
	counter := func() int {
		var n int
		if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(last),0) FROM document_counters WHERE kind='receipt'`).Scan(&n); err != nil {
			t.Fatalf("counter: %v", err)
		}
		return n
	}
	issue := func(v reservationResponse, sid, pid int64, recipient string) (int, reservationResponse, map[string]string) {
		f := url.Values{
			"version":     {fmt.Sprint(v.Version)},
			"settings_id": {fmt.Sprint(sid)},
			"kind":        {"receipt"},
			"payment_id":  {fmt.Sprint(pid)},
			"recipient":   {recipient},
		}
		st, res, problems, err := c.raw("POST", "/"+v.ID.String()+"/documents", f)
		if err != nil {
			t.Fatalf("issue: %v", err)
		}
		return st, res, problems
	}
	problem := func(problems map[string]string, key string) {
		t.Helper()
		if strings.TrimSpace(problems[key]) == "" {
			t.Fatalf("missing problem %q: %v", key, problems)
		}
	}

	v := c.draft(260, 261, 1, 1)
	v, _ = c.pay(v, 200, "3000", "true", nil)
	pid := v.Payments[len(v.Payments)-1].ID

	// 1) 無効時は 422(settings)、番号を消費しない。
	sid := setting(false, "admin")
	before := counter()
	st, _, problems := issue(v, sid, pid, "架空 太郎")
	if st != 422 {
		t.Fatalf("disabled issue status=%d", st)
	}
	problem(problems, "settings")
	if counter() != before {
		t.Fatalf("disabled issue consumed counter: %d -> %d", before, counter())
	}

	// 2) 宛名必須、発行で番号・履歴が入る。
	sid = setting(true, "admin")
	st, _, problems = issue(v, sid, pid, "")
	if st != 422 {
		t.Fatalf("empty recipient status=%d", st)
	}
	problem(problems, "recipient")
	before = counter()
	st, v, problems = issue(v, sid, pid, "架空 太郎")
	if st != 200 {
		t.Fatalf("issue status=%d problems=%v", st, problems)
	}
	if len(v.Documents) != 1 {
		t.Fatalf("documents=%d want 1", len(v.Documents))
	}
	doc := v.Documents[0]
	prefix := fmt.Sprintf("R%s-", c.day(0)[:4])
	if !strings.HasPrefix(doc.Number, prefix) || len(doc.Number) != len(prefix)+5 {
		t.Fatalf("number=%q want prefix %q + 5 digits", doc.Number, prefix)
	}
	if _, err := strconv.Atoi(doc.Number[len(prefix):]); err != nil {
		t.Fatalf("number=%q suffix not digits", doc.Number)
	}
	if counter() != before+1 {
		t.Fatalf("counter=%d want %d", counter(), before+1)
	}
	if got, want := c.lastReason(v.ID.String()), "領収書を発行："+doc.Number; got != want {
		t.Fatalf("reason=%q want %q", got, want)
	}

	// 3) 同じ内容の旧 version 再送は 200 で番号不変、内容変更は 409。
	oldVer := v.Version - 1
	before = counter()
	st, res, problems := issue(reservationResponse{ID: v.ID, Version: oldVer}, sid, pid, "架空 太郎")
	if st != 200 {
		t.Fatalf("resend status=%d problems=%v", st, problems)
	}
	if len(res.Documents) != 1 || counter() != before {
		t.Fatalf("resend documents=%d counter=%d want 1/%d", len(res.Documents), counter(), before)
	}
	st, _, _ = issue(reservationResponse{ID: v.ID, Version: oldVer}, sid, pid, "架空 花子")
	if st != 409 {
		t.Fatalf("changed recipient resend status=%d want 409", st)
	}

	// 4) 有効な領収書がある入金の取消は 422(payment)。
	st, _, problems, err := c.raw("POST", fmt.Sprintf("/%s/payments/%d/void", v.ID.String(), pid), url.Values{"version": {fmt.Sprint(v.Version)}, "reason": {"取消"}})
	if err != nil {
		t.Fatalf("void payment: %v", err)
	}
	if st != 422 {
		t.Fatalf("void payment status=%d", st)
	}
	problem(problems, "payment")

	// 5) 失効は admin 設定で 403、staff 設定で理由必須・失効・再発行。
	stale := setting(true, "admin")
	voidPath := fmt.Sprintf("/%s/documents/%d/void", v.ID.String(), doc.ID)
	st, _, _, err = c.raw("POST", voidPath, url.Values{"version": {fmt.Sprint(v.Version)}, "reason": {"宛名の訂正"}})
	if err != nil {
		t.Fatalf("void doc 403: %v", err)
	}
	if st != 403 {
		t.Fatalf("void doc status=%d want 403", st)
	}
	sid = setting(true, "staff")
	st, _, problems, err = c.raw("POST", voidPath, url.Values{"version": {fmt.Sprint(v.Version)}, "reason": {""}})
	if err != nil {
		t.Fatalf("void doc empty reason: %v", err)
	}
	if st != 422 {
		t.Fatalf("void doc empty reason status=%d", st)
	}
	problem(problems, "reason")
	st, v, problems, err = c.raw("POST", voidPath, url.Values{"version": {fmt.Sprint(v.Version)}, "reason": {"宛名の訂正"}})
	if err != nil {
		t.Fatalf("void doc: %v", err)
	}
	if st != 200 {
		t.Fatalf("void doc status=%d problems=%v", st, problems)
	}
	voided := false
	for _, d := range v.Documents {
		if d.ID == doc.ID && d.Voided {
			voided = true
		}
	}
	if !voided {
		t.Fatalf("document %d not voided: %+v", doc.ID, v.Documents)
	}
	st, v, problems = issue(v, sid, pid, "架空 太郎")
	if st != 200 {
		t.Fatalf("reissue status=%d problems=%v", st, problems)
	}
	if len(v.Documents) != 2 {
		t.Fatalf("documents=%d want 2", len(v.Documents))
	}
	re := v.Documents[len(v.Documents)-1]
	if re.Number == doc.Number {
		t.Fatalf("reissue number=%q same as original", re.Number)
	}
	if !re.ReplacesID.Valid || re.ReplacesID.Int64 != doc.ID {
		t.Fatalf("replaces_id=%v want %d", re.ReplacesID, doc.ID)
	}

	// 6) 設定変更後は古い settings_id が 422(settings)、古い version が 409、番号不変。
	v, _ = c.pay(v, 200, "1000", "true", nil)
	pid2 := v.Payments[len(v.Payments)-1].ID
	before = counter()
	st, _, problems = issue(v, stale, pid2, "架空 太郎")
	if st != 422 {
		t.Fatalf("stale settings status=%d", st)
	}
	problem(problems, "settings")
	st, _, _ = issue(reservationResponse{ID: v.ID, Version: v.Version - 1}, sid, pid2, "架空 太郎")
	if st != 409 {
		t.Fatalf("stale version status=%d want 409", st)
	}
	if counter() != before {
		t.Fatalf("stale issue consumed counter: %d -> %d", before, counter())
	}
}
