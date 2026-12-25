package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5/pgtype"
)

type historyEntry struct {
	Version int32     `json:"version"`
	At      time.Time `json:"at"`
	Staff   string    `json:"staff"`
	Reason  string    `json:"reason"`
	Changes []string  `json:"changes"`
}

func historyRoutes(mux *http.ServeMux, q *db.Queries) {
	mux.HandleFunc("GET /api/reservations/{id}/history", func(w http.ResponseWriter, r *http.Request) {
		var id pgtype.UUID
		if id.Scan(r.PathValue("id")) != nil {
			w.WriteHeader(404)
			return
		}
		rows, err := q.ListHistory(r.Context(), id)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		if len(rows) == 0 {
			w.WriteHeader(404)
			return
		}
		entries := make([]historyEntry, 0, len(rows))
		for _, row := range rows {
			entries = append(entries, historyEntry{
				Version: row.Version,
				At:      row.ChangedAt.Time,
				Staff:   row.Staff,
				Reason:  row.Reason,
				Changes: historyChanges(row.BeforeData, row.AfterData),
			})
		}
		reply(w, 200, entries, nil)
	})
}

func decodeSnapshot(data []byte) map[string]any {
	if len(data) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil {
		return nil
	}
	if res, ok := m["reservation"].(map[string]any); ok {
		flat := make(map[string]any, len(res)+2)
		for k, v := range res {
			flat[k] = v
		}
		if guests, ok := m["guests"]; ok {
			flat["guests"] = guests
		}
		m = flat
	}
	return m
}

func displayValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "なし"
	case string:
		switch x {
		case "":
			return "なし"
		case "YES":
			return "あり"
		case "NO":
			return "なし"
		case "UNKNOWN":
			return "未確認"
		}
		return x
	case json.Number:
		return x.String()
	case bool:
		if x {
			return "あり"
		}
		return "なし"
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return ""
		}
		return string(b)
	}
}

func roomList(m map[string]any) ([]any, bool) {
	raw, ok := m["rooms"]
	if !ok {
		return nil, false
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, true
	}
	return list, true
}

func roomField(m map[string]any, key string) string {
	if rooms, ok := roomList(m); ok {
		parts := []string{}
		for _, item := range rooms {
			room, ok := item.(map[string]any)
			if !ok {
				continue
			}
			v := displayValue(room[key])
			if v == "なし" {
				continue
			}
			parts = append(parts, v)
		}
		return strings.Join(parts, "・")
	}
	if v, ok := m["room_type"]; ok {
		return displayValue(v)
	}
	return ""
}

func guestNames(m map[string]any) string {
	raw, ok := m["guests"]
	if !ok {
		return ""
	}
	list, _ := raw.([]any)
	parts := []string{}
	for _, item := range list {
		g, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if name, ok := g["name"].(string); ok && name != "" {
			parts = append(parts, name)
		}
	}
	return strings.Join(parts, "、")
}

func guestKanas(m map[string]any) string {
	raw, ok := m["guests"]
	if !ok {
		return ""
	}
	list, _ := raw.([]any)
	parts := []string{}
	for _, item := range list {
		g, ok := item.(map[string]any)
		if !ok {
			continue
		}
		kana, _ := g["kana"].(string)
		parts = append(parts, kana)
	}
	return strings.Join(parts, "\x00")
}

func guestRooms(m map[string]any) (string, bool) {
	raw, ok := m["guests"]
	if !ok {
		return "", false
	}
	list, ok := raw.([]any)
	if !ok {
		return "", false
	}
	parts := []string{}
	for _, item := range list {
		g, ok := item.(map[string]any)
		if !ok {
			return "", false
		}
		v, ok := g["reservation_room_id"]
		if !ok {
			return "", false
		}
		parts = append(parts, displayValue(v))
	}
	return strings.Join(parts, "\x00"), true
}

func nonEmptyText(s string) string {
	if s == "" {
		return "なし"
	}
	return s
}

func historyChanges(before, after []byte) []string {
	changes := []string{}
	if len(before) == 0 {
		return changes
	}
	b := decodeSnapshot(before)
	a := decodeSnapshot(after)
	if b == nil || a == nil {
		return changes
	}
	fields := [][2]string{
		{"booker_name", "予約者名"},
		{"booker_kana", "フリガナ"},
		{"phone", "電話"},
		{"email", "メール"},
		{"check_in", "到着日"},
		{"check_out", "出発日"},
		{"adults", "大人"},
		{"children", "子ども"},
		{"arrival_time", "到着予定"},
		{"parking", "駐車場"},
		{"parking_count", "駐車台数"},
		{"breakfast", "朝食"},
		{"breakfast_count", "朝食人数"},
		{"dinner", "夕食"},
		{"dinner_count", "夕食人数"},
	}
	for _, f := range fields {
		old, now := displayValue(b[f[0]]), displayValue(a[f[0]])
		if old != now {
			changes = append(changes, f[1]+"："+old+" → "+now)
		}
	}
	if displayValue(b["notes"]) != displayValue(a["notes"]) {
		changes = append(changes, "備考を変更")
	}
	_, hasBeforeRooms := b["rooms"]
	_, hasAfterRooms := a["rooms"]
	if hasBeforeRooms && hasAfterRooms {
		state, _ := a["state"].(string)
		if state != "completed" && state != "cancelled" {
			old, now := roomField(b, "number"), roomField(a, "number")
			if old != now {
				changes = append(changes, "部屋："+nonEmptyText(old)+" → "+nonEmptyText(now))
			}
		}
	}
	oldType, newType := roomField(b, "room_type"), roomField(a, "room_type")
	if oldType != newType {
		changes = append(changes, "希望部屋タイプ："+nonEmptyText(oldType)+" → "+nonEmptyText(newType))
	}
	if _, ok := b["guests"]; ok {
		old, now := guestNames(b), guestNames(a)
		if old != now {
			changes = append(changes, "宿泊者："+nonEmptyText(old)+" → "+nonEmptyText(now))
		} else {
			changed := guestKanas(b) != guestKanas(a)
			if !changed {
				oldRooms, oldOK := guestRooms(b)
				newRooms, newOK := guestRooms(a)
				changed = oldOK && newOK && oldRooms != newRooms
			}
			if changed {
				changes = append(changes, "宿泊者のフリガナ・部屋を変更")
			}
		}
	}
	if _, ok := b["charge"]; ok {
		if _, ok := a["charge"]; ok {
			old, now := yenValue(b["charge"]), yenValue(a["charge"])
			if old != now {
				changes = append(changes, "宿泊料金："+old+" → "+now)
			}
		}
	}
	oldPayments, oldHasPayments := paymentList(b)
	newPayments, newHasPayments := paymentList(a)
	if oldHasPayments && newHasPayments {
		ids := make([]int64, 0, len(newPayments))
		for id := range newPayments {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			now := newPayments[id]
			old, existed := oldPayments[id]
			if !existed || boolField(old, "confirmed") != boolField(now, "confirmed") ||
				boolField(old, "voided") != boolField(now, "voided") {
				changes = append(changes, paymentText(now))
			}
		}
	}
	return changes
}

func formatWithCommas(n int64) string {
	s := strconv.FormatInt(n, 10)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	var b strings.Builder
	b.WriteString(sign)
	first := len(s) % 3
	if first == 0 {
		first = 3
	}
	b.WriteString(s[:first])
	for i := first; i < len(s); i += 3 {
		b.WriteByte(',')
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func yenValue(v any) string {
	if v == nil {
		return "なし"
	}
	if n, ok := v.(json.Number); ok {
		if i, err := n.Int64(); err == nil {
			return formatWithCommas(i) + "円"
		}
		return n.String() + "円"
	}
	return displayValue(v) + "円"
}

func paymentList(m map[string]any) (map[int64]map[string]any, bool) {
	raw, ok := m["payments"]
	if !ok {
		return nil, false
	}
	if raw == nil {
		return map[int64]map[string]any{}, true
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	payments := make(map[int64]map[string]any, len(list))
	for _, item := range list {
		p, ok := item.(map[string]any)
		if !ok {
			continue
		}
		n, ok := p["id"].(json.Number)
		if !ok {
			continue
		}
		id, err := n.Int64()
		if err != nil {
			continue
		}
		payments[id] = p
	}
	return payments, true
}

func boolField(m map[string]any, key string) bool {
	v, _ := m[key].(bool)
	return v
}

func paymentText(p map[string]any) string {
	method, _ := p["method"].(string)
	amount := displayValue(p["amount"])
	if n, ok := p["amount"].(json.Number); ok {
		if i, err := n.Int64(); err == nil {
			amount = formatWithCommas(i)
		} else {
			amount = n.String()
		}
	}
	status := "未確認"
	if boolField(p, "voided") {
		status = "取消済み"
	} else if boolField(p, "confirmed") {
		status = "確認済み"
	}
	return "入金：" + method + " " + amount + "円（" + status + "）"
}
