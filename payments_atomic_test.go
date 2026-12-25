package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkPaymentsAtomic(t *testing.T, pool *pgxpool.Pool, client *http.Client, base string) {
	t.Helper()
	ctx := context.Background()
	c := &amendClient{t: t, pool: pool, client: client, base: base, rooms: map[string]int64{}}

	r1 := c.draft(10, 11, 1, 1)
	id1 := r1.ID.String()
	p1 := c.must(200, "POST", "/"+id1+"/payments", atomicPayVals(c, r1.Version, "atomic-1", false))
	var pid int64
	found := false
	for _, p := range p1.Payments {
		if !p.Confirmed && !p.Voided {
			pid, found = p.ID, true
		}
	}
	if !found {
		t.Fatal("unconfirmed payment not found")
	}
	pidStr := strconv.FormatInt(pid, 10)
	confirmPath := "/" + id1 + "/payments/" + pidStr + "/confirm"
	voidPath := "/" + id1 + "/payments/" + pidStr + "/void"

	if _, err := pool.Exec(ctx, `CREATE FUNCTION reject_history() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'history unavailable'; END $$`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TRIGGER reject_history BEFORE INSERT ON reservation_history FOR EACH ROW EXECUTE FUNCTION reject_history()`); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS reject_history ON reservation_history`)
		_, _ = pool.Exec(context.Background(), `DROP FUNCTION IF EXISTS reject_history()`)
	}()

	before := atomicSnapshot(t, pool, id1)
	atomicStatus(t, c, 503, "POST", "/"+id1+"/payments", atomicPayVals(c, p1.Version, "atomic-reject", false))
	atomicStatus(t, c, 503, "POST", confirmPath, url.Values{"version": {fmt.Sprint(p1.Version)}})
	atomicStatus(t, c, 503, "POST", voidPath, url.Values{"version": {fmt.Sprint(p1.Version)}, "reason": {"atomic-reject"}})
	if after := atomicSnapshot(t, pool, id1); after != before {
		t.Fatalf("state changed under trigger: %s -> %s", before, after)
	}

	if _, err := pool.Exec(ctx, `DROP TRIGGER IF EXISTS reject_history ON reservation_history`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DROP FUNCTION IF EXISTS reject_history()`); err != nil {
		t.Fatal(err)
	}
	r2 := c.draft(12, 13, 1, 1)
	id2 := r2.ID.String()
	orig1 := atomicSnapshot(t, pool, id1)
	orig2 := atomicSnapshot(t, pool, id2)
	atomicStatus(t, c, 422, "POST", "/"+id2+"/payments/"+pidStr+"/confirm", url.Values{"version": {fmt.Sprint(r2.Version)}})
	atomicStatus(t, c, 422, "POST", "/"+id2+"/payments/"+pidStr+"/void", url.Values{"version": {fmt.Sprint(r2.Version)}, "reason": {"atomic-cross"}})
	if now := atomicSnapshot(t, pool, id1); now != orig1 {
		t.Fatalf("original payment or reservation changed: %s -> %s", orig1, now)
	}
	if now := atomicSnapshot(t, pool, id2); now != orig2 {
		t.Fatalf("other reservation changed: %s -> %s", orig2, now)
	}

	c.must(200, "POST", confirmPath, url.Values{"version": {fmt.Sprint(p1.Version)}})

	rCancel := c.draft(14, 15, 1, 1)
	idCancel := rCancel.ID.String()
	canceled := c.must(200, "POST", "/"+idCancel+"/cancel", url.Values{"version": {fmt.Sprint(rCancel.Version)}, "reason": {"atomic-cancel"}})
	c.must(200, "POST", "/"+idCancel+"/payments", atomicPayVals(c, canceled.Version, "atomic-cancel", false))

	rDone := c.draft(16, 17, 1, 1)
	idDone := rDone.ID.String()
	if _, err := pool.Exec(ctx, `UPDATE reservations SET state='completed' WHERE id=$1::uuid`, idDone); err != nil {
		t.Fatal(err)
	}
	var doneVer string
	if err := pool.QueryRow(ctx, `SELECT version::text FROM reservations WHERE id=$1::uuid`, idDone).Scan(&doneVer); err != nil {
		t.Fatal(err)
	}
	c.must(200, "POST", "/"+idDone+"/payments", atomicPayVals(c, doneVer, "atomic-done", true))

	atomicStatus(t, c, 404, "POST", "/00000000-0000-0000-0000-000000000000/payments", atomicPayVals(c, 1, "atomic-missing", false))

	rConc := c.draft(18, 19, 1, 1)
	idConc := rConc.ID.String()
	concPath := "/" + idConc + "/payments"
	beforeCount := atomicPaymentCount(t, pool, idConc)
	start := make(chan struct{})
	type result struct {
		status int
		err    error
	}
	ch := make(chan result, 2)
	for i := 0; i < 2; i++ {
		go func(i int) {
			<-start
			st, _, _, err := c.raw("POST", concPath, atomicPayVals(c, rConc.Version, fmt.Sprintf("atomic-conc-%d", i), false))
			ch <- result{status: st, err: err}
		}(i)
	}
	close(start)
	ok, conflict := 0, 0
	for i := 0; i < 2; i++ {
		res := <-ch
		if res.err != nil {
			t.Fatal(res.err)
		}
		switch res.status {
		case 200:
			ok++
		case 409:
			conflict++
		default:
			t.Fatalf("concurrent payment status %d", res.status)
		}
	}
	if ok != 1 || conflict != 1 {
		t.Fatalf("concurrent statuses: 200=%d, 409=%d", ok, conflict)
	}
	if afterCount := atomicPaymentCount(t, pool, idConc); afterCount != beforeCount+1 {
		t.Fatalf("payment count %d -> %d, want %d", beforeCount, afterCount, beforeCount+1)
	}
}

func atomicPayVals(c *amendClient, version any, ref string, confirmed bool) url.Values {
	return url.Values{
		"version":   {fmt.Sprint(version)},
		"amount":    {"1000"},
		"paid_on":   {c.day(0)},
		"method":    {"現金"},
		"reference": {ref},
		"confirmed": {strconv.FormatBool(confirmed)},
	}
}

func atomicStatus(t *testing.T, c *amendClient, want int, method, path string, f url.Values) {
	t.Helper()
	st, _, _, err := c.raw(method, path, f)
	if err != nil {
		t.Fatal(err)
	}
	if st != want {
		t.Fatalf("%s %s: status %d, want %d", method, path, st, want)
	}
}

func atomicSnapshot(t *testing.T, pool *pgxpool.Pool, id string) string {
	t.Helper()
	var ver, pays string
	if err := pool.QueryRow(context.Background(), `SELECT version::text FROM reservations WHERE id=$1::uuid`, id).Scan(&ver); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(context.Background(), `SELECT count(*)::text || '|' || COALESCE(string_agg(id::text || ':' || COALESCE(confirmed_at::text, '') || ':' || COALESCE(voided_at::text, ''), ',' ORDER BY id), '') FROM payments WHERE reservation_id=$1::uuid`, id).Scan(&pays); err != nil {
		t.Fatal(err)
	}
	return ver + "|" + pays
}

func atomicPaymentCount(t *testing.T, pool *pgxpool.Pool, id string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM payments WHERE reservation_id=$1::uuid`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
