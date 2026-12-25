package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func (c *amendClient) pay(v reservationResponse, want int, amount, confirmed string, extra url.Values) (reservationResponse, map[string]string) {
	f := url.Values{}
	f.Set("version", fmt.Sprint(v.Version))
	f.Set("amount", amount)
	f.Set("paid_on", c.day(0))
	f.Set("method", "現金")
	f.Set("reference", "")
	f.Set("confirmed", confirmed)
	for k, vals := range extra {
		f[k] = vals
	}
	status, res, h, err := c.raw("POST", "/"+v.ID.String()+"/payments", f)
	if err != nil {
		c.t.Fatalf("pay: %v", err)
	}
	if status != want {
		c.t.Fatalf("pay status=%d want=%d body=%+v h=%v", status, want, res, h)
	}
	return res, h
}

func (c *amendClient) lastReason(id interface{}) string {
	var reason string
	err := c.pool.QueryRow(context.Background(),
		`SELECT reason FROM reservation_history WHERE reservation_id=$1 ORDER BY version DESC LIMIT 1`, id).Scan(&reason)
	if err != nil {
		c.t.Fatalf("lastReason: %v", err)
	}
	return reason
}

func (c *amendClient) state(id interface{}) string {
	rows, err := c.pool.Query(context.Background(),
		`SELECT id, confirmed_at IS NOT NULL, voided_at IS NOT NULL FROM payments WHERE reservation_id=$1 ORDER BY id`, id)
	if err != nil {
		c.t.Fatalf("state payments: %v", err)
	}
	defer rows.Close()
	var parts []string
	for rows.Next() {
		var pid int64
		var conf, voided bool
		if err := rows.Scan(&pid, &conf, &voided); err != nil {
			c.t.Fatalf("state scan: %v", err)
		}
		parts = append(parts, fmt.Sprintf("%d:%t:%t", pid, conf, voided))
	}
	var ver int32
	if err := c.pool.QueryRow(context.Background(), `SELECT version FROM reservations WHERE id=$1`, id).Scan(&ver); err != nil {
		c.t.Fatalf("state version: %v", err)
	}
	return fmt.Sprintf("%s|v%d", strings.Join(parts, ","), ver)
}

func (c *amendClient) voidPay(v reservationResponse, pid int64, want int, reason string) reservationResponse {
	f := url.Values{}
	f.Set("version", fmt.Sprint(v.Version))
	if reason != "" {
		f.Set("reason", reason)
	}
	status, res, h, err := c.raw("POST", fmt.Sprintf("/%s/payments/%d/void", v.ID.String(), pid), f)
	if err != nil {
		c.t.Fatalf("void: %v", err)
	}
	if status != want {
		c.t.Fatalf("void status=%d want=%d body=%+v h=%v", status, want, res, h)
	}
	return res
}

func checkPayments(t *testing.T, pool *pgxpool.Pool, client *http.Client, base string) {
	ctx := context.Background()
	c := &amendClient{t: t, pool: pool, client: client, base: base, rooms: map[string]int64{}}

	v := c.draft(250, 251, 1, 1)
	v, _ = c.patch(v, 200, url.Values{"charge_override": {"10000"}})

	// 1) confirmed 3000
	beforeVer := v.Version
	v, _ = c.pay(v, 200, "3000", "true", nil)
	if v.Paid != 3000 || v.Balance == nil || *v.Balance != 7000 || v.Version != beforeVer+1 {
		t.Fatalf("step1: paid=%d balance=%v version=%d", v.Paid, v.Balance, v.Version)
	}
	last := v.Payments[len(v.Payments)-1]
	if last.Staff != "front" {
		t.Fatalf("staff=%q", last.Staff)
	}
	if r := c.lastReason(v.ID); r != "入金を記録" {
		t.Fatalf("reason=%q", r)
	}
	dup, _ := c.pay(reservationResponse{ID: v.ID, Version: beforeVer}, 409, "3000", "true", nil)
	if len(dup.Payments) != 1 {
		t.Fatalf("resend response payments=%d", len(dup.Payments))
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM payments WHERE reservation_id=$1`, v.ID).Scan(&count); err != nil {
		t.Fatalf("count payments: %v", err)
	}
	if count != 1 {
		t.Fatalf("resend payments in db=%d: %s", count, c.state(v.ID))
	}

	// 2) unconfirmed 2000 then confirm
	v, _ = c.pay(v, 200, "2000", "false", nil)
	if v.Paid != 3000 {
		t.Fatalf("unconfirmed paid=%d", v.Paid)
	}
	unconf := v.Payments[len(v.Payments)-1]
	confirm := func(pid int64, version int32, want int) map[string]string {
		f := url.Values{"version": {fmt.Sprint(version)}, "confirmed": {"true"}}
		st, res, problems, err := c.raw("POST", fmt.Sprintf("/%s/payments/%d/confirm", v.ID.String(), pid), f)
		if err != nil {
			t.Fatalf("confirm: %v", err)
		}
		if st != want {
			t.Fatalf("confirm st=%d want=%d res=%+v problems=%v", st, want, res, problems)
		}
		if st == 200 {
			v = res
		}
		return problems
	}
	confirm(unconf.ID, v.Version, 200)
	if v.Paid != 5000 {
		t.Fatalf("confirmed paid=%d", v.Paid)
	}
	if r := c.lastReason(v.ID); r != "入金を確認" {
		t.Fatalf("confirm reason=%q", r)
	}
	if p := confirm(unconf.ID, v.Version, 422); strings.TrimSpace(p["payment"]) == "" {
		t.Fatalf("reconfirm problems=%v", p)
	}

	// 3) void without reason (latest 2000), then first with reason
	v = c.voidPay(v, unconf.ID, 200, "")
	if v.Paid != 3000 {
		t.Fatalf("void paid=%d", v.Paid)
	}
	if r := c.lastReason(v.ID); r != "入金を取消" {
		t.Fatalf("void reason=%q", r)
	}
	void := func(pid int64, version int32, reason string, want int) map[string]string {
		f := url.Values{"version": {fmt.Sprint(version)}}
		if reason != "" {
			f.Set("reason", reason)
		}
		st, res, problems, err := c.raw("POST", fmt.Sprintf("/%s/payments/%d/void", v.ID.String(), pid), f)
		if err != nil {
			t.Fatalf("void: %v", err)
		}
		if st != want {
			t.Fatalf("void st=%d want=%d res=%+v problems=%v", st, want, res, problems)
		}
		if st == 200 {
			v = res
		}
		return problems
	}
	if p := void(unconf.ID, v.Version, "", 422); strings.TrimSpace(p["payment"]) == "" {
		t.Fatalf("revoid problems=%v", p)
	}
	first := v.Payments[0].ID
	void(first, v.Version, "金額の誤り", 200)
	if r := c.lastReason(v.ID); r != "入金を取消：金額の誤り" {
		t.Fatalf("void with reason=%q", r)
	}
	if p := void(first, v.Version, "金額の誤り", 422); strings.TrimSpace(p["payment"]) == "" {
		t.Fatalf("revoid again problems=%v", p)
	}
	f := url.Values{"version": {fmt.Sprint(v.Version)}, "confirmed": {"true"}}
	st, res, p, err := c.raw("POST", fmt.Sprintf("/%s/payments/%d/confirm", v.ID.String(), first), f)
	if err != nil || st != 422 {
		t.Fatalf("confirm voided st=%d err=%v res=%+v problems=%v", st, err, res, p)
	}
	if strings.TrimSpace(p["payment"]) == "" {
		t.Fatalf("confirm voided problems=%v", p)
	}

	// 4) overpay
	v, _ = c.pay(v, 200, "99999", "true", nil)
	if v.Balance == nil || *v.Balance >= 0 {
		t.Fatalf("expected negative balance, got %v", v.Balance)
	}

	// 5) invalid inputs keep state
	valid := url.Values{
		"version":   {fmt.Sprint(v.Version)},
		"amount":    {"100"},
		"paid_on":   {c.day(0)},
		"method":    {"現金"},
		"reference": {""},
		"confirmed": {"true"},
	}
	invalid := func(f url.Values, key string) {
		before := c.state(v.ID)
		st, _, problems, err := c.raw("POST", "/"+v.ID.String()+"/payments", f)
		if err != nil || st != 422 {
			t.Fatalf("invalid %s=%q: st=%d err=%v problems=%v", key, f.Get(key), st, err, problems)
		}
		if strings.TrimSpace(problems[key]) == "" {
			t.Fatalf("invalid %s=%q: expected %s error, got %v", key, f.Get(key), key, problems)
		}
		if after := c.state(v.ID); after != before {
			t.Fatalf("invalid %s=%q state changed: %s -> %s", key, f.Get(key), before, after)
		}
	}
	cases := []struct{ key, value string }{
		{"amount", "0"},
		{"amount", "1.5"},
		{"amount", "abc"},
		{"amount", "-1"},
		{"paid_on", ""},
		{"paid_on", "2026-02-30"},
		{"method", ""},
		{"method", "未登録"},
		{"reference", "4111 1111 1111 1111"},
		{"reference", "４１１１１１１１１１１１１１１１"},
		{"reference", strings.Repeat("a", 101)},
	}
	for _, tc := range cases {
		f := url.Values{}
		for k, vals := range valid {
			f[k] = append([]string(nil), vals...)
		}
		f.Set(tc.key, tc.value)
		invalid(f, tc.key)
	}
	if _, err := pool.Exec(ctx, `UPDATE payment_methods SET active=false WHERE name='振込'`); err != nil {
		t.Fatalf("disable 振込: %v", err)
	}
	defer pool.Exec(context.Background(), `UPDATE payment_methods SET active=true WHERE name='振込'`)
	f = url.Values{}
	for k, vals := range valid {
		f[k] = append([]string(nil), vals...)
	}
	f.Set("method", "振込")
	invalid(f, "method")
	if _, err := pool.Exec(ctx, `UPDATE payment_methods SET active=true WHERE name='振込'`); err != nil {
		t.Fatalf("enable 振込: %v", err)
	}

	voidReason := func(reason string) {
		before := c.state(v.ID)
		f := url.Values{"version": {fmt.Sprint(v.Version)}, "reason": {reason}}
		st, _, problems, err := c.raw("POST", fmt.Sprintf("/%s/payments/%d/void", v.ID.String(), v.Payments[len(v.Payments)-1].ID), f)
		if err != nil || st != 422 {
			t.Fatalf("invalid reason: st=%d err=%v problems=%v", st, err, problems)
		}
		if strings.TrimSpace(problems["reason"]) == "" {
			t.Fatalf("invalid reason: expected reason error, got %v", problems)
		}
		if after := c.state(v.ID); after != before {
			t.Fatalf("invalid reason state changed: %s -> %s", before, after)
		}
	}
	voidReason(strings.Repeat("あ", 201))
	voidReason("4111 1111 1111 1111")

	v, _ = c.pay(v, 200, "100", "false", url.Values{"reference": {"2026-0001"}})
}
