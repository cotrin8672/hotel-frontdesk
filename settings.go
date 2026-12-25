package main

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5/pgtype"
)

type settingsResponse struct {
	RoomTypes []string                   `json:"room_types"`
	Rates     []db.ListRatesRow          `json:"rates"`
	Methods   []db.ListPaymentMethodsRow `json:"methods"`
}

func settingsRoutes(mux *http.ServeMux, q *db.Queries) {
	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		roomTypes, err := q.ListRoomTypes(ctx)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		rates, err := q.ListRates(ctx)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		methods, err := q.ListPaymentMethods(ctx)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		reply(w, 200, settingsResponse{RoomTypes: roomTypes, Rates: rates, Methods: methods}, nil)
	})

	admin := func(action func(http.ResponseWriter, *http.Request, db.CurrentStaffRow)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			user := r.Context().Value(staffKey{}).(db.CurrentStaffRow)
			if user.Role != "admin" {
				w.WriteHeader(403)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 16384)
			if r.ParseForm() != nil {
				w.WriteHeader(400)
				return
			}
			action(w, r, user)
		}
	}

	mux.HandleFunc("POST /api/settings/rates", admin(func(w http.ResponseWriter, r *http.Request, user db.CurrentStaffRow) {
		problems := map[string]string{}
		roomType := strings.TrimSpace(r.PostForm.Get("room_type"))
		if roomType == "" {
			problems["room_type"] = "部屋タイプを選択してください"
		} else {
			types, err := q.ListRoomTypes(r.Context())
			if err != nil {
				w.WriteHeader(503)
				return
			}
			found := false
			for _, name := range types {
				if name == roomType {
					found = true
					break
				}
			}
			if !found {
				problems["room_type"] = "存在しない部屋タイプです"
			}
		}
		unit := r.PostForm.Get("unit")
		if unit != "room" && unit != "person" {
			problems["unit"] = "単価の単位を選択してください"
		}
		amount, err := strconv.ParseInt(r.PostForm.Get("amount"), 10, 32)
		if err != nil || amount < 0 || amount > 100000000 {
			problems["amount"] = "0〜100000000の整数で入力してください"
		}
		var childAmount pgtype.Int4
		if raw := r.PostForm.Get("child_amount"); raw != "" {
			if unit != "person" {
				problems["child_amount"] = "子ども料金は人数単位のときだけ入力できます"
			} else if v, err := strconv.ParseInt(raw, 10, 32); err != nil || v < 0 || v > 100000000 {
				problems["child_amount"] = "0〜100000000の整数で入力してください"
			} else {
				childAmount = pgtype.Int4{Int32: int32(v), Valid: true}
			}
		}
		weekdays, weekdayProblem := parseRateWeekdays(r.PostForm.Get("weekdays"))
		if weekdayProblem != "" {
			problems["weekdays"] = weekdayProblem
		}
		startsRaw := strings.TrimSpace(r.PostForm.Get("starts_on"))
		endsRaw := strings.TrimSpace(r.PostForm.Get("ends_on"))
		var startsOn, endsOn pgtype.Date
		if (startsRaw == "") != (endsRaw == "") {
			if startsRaw == "" {
				problems["starts_on"] = "開始日と終了日は両方入力してください"
			} else {
				problems["ends_on"] = "開始日と終了日は両方入力してください"
			}
		} else if startsRaw != "" {
			start, startOK := fieldDate(startsRaw)
			end, endOK := fieldDate(endsRaw)
			if !startOK || !start.Valid {
				problems["starts_on"] = "日付を確認してください"
			}
			if !endOK || !end.Valid {
				problems["ends_on"] = "日付を確認してください"
			}
			if startOK && endOK && start.Valid && end.Valid {
				if !end.Time.After(start.Time) {
					problems["ends_on"] = "終了日は開始日より後にしてください"
				} else {
					startsOn, endsOn = start, end
				}
			}
		}
		if len(problems) > 0 {
			reply(w, 422, problems, nil)
			return
		}
		if err := q.AddRate(r.Context(), db.AddRateParams{
			RoomType: roomType, Unit: unit, Amount: int32(amount), ChildAmount: childAmount,
			Weekdays: weekdays, StartsOn: startsOn, EndsOn: endsOn, Actor: user.ID,
		}); err != nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))

	mux.HandleFunc("POST /api/settings/rates/{id}/remove", admin(func(w http.ResponseWriter, r *http.Request, user db.CurrentStaffRow) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			w.WriteHeader(404)
			return
		}
		n, err := q.RemoveRate(r.Context(), db.RemoveRateParams{Actor: user.ID, ID: id})
		if err != nil {
			w.WriteHeader(503)
			return
		}
		if n == 0 {
			w.WriteHeader(409)
			return
		}
		w.WriteHeader(204)
	}))

	mux.HandleFunc("POST /api/settings/methods", admin(func(w http.ResponseWriter, r *http.Request, _ db.CurrentStaffRow) {
		problems := map[string]string{}
		rawName := r.PostForm.Get("name")
		name := strings.TrimSpace(rawName)
		if !utf8.ValidString(rawName) || strings.ContainsRune(rawName, 0) ||
			utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 40 {
			problems["name"] = "名称は1〜40文字で入力してください"
		}
		activeRaw := r.PostForm.Get("active")
		if activeRaw != "true" && activeRaw != "false" {
			problems["active"] = "true または false で入力してください"
		}
		if len(problems) > 0 {
			reply(w, 422, problems, nil)
			return
		}
		if err := q.SavePaymentMethod(r.Context(), db.SavePaymentMethodParams{
			Name: name, Active: activeRaw == "true",
		}); err != nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))
}

func parseRateWeekdays(raw string) ([]int32, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []int32{1, 2, 3, 4, 5, 6, 7}, ""
	}
	seen := map[int32]bool{}
	days := []int32{}
	for _, part := range strings.Split(raw, ",") {
		n, err := strconv.ParseInt(strings.TrimSpace(part), 10, 32)
		if err != nil || n < 1 || n > 7 {
			return nil, "曜日は1〜7の数字をカンマ区切りで入力してください"
		}
		day := int32(n)
		if seen[day] {
			return nil, "曜日が重複しています"
		}
		seen[day] = true
		days = append(days, day)
	}
	sort.Slice(days, func(i, j int) bool { return days[i] < days[j] })
	return days, ""
}
