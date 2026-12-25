package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/unicode/norm"
)

var nonDigits = regexp.MustCompile(`[^0-9]`)
var phoneQuery = regexp.MustCompile(`^[0-9+() -]+$`)

// These checks never confirm a reservation or reserve a room.
func missingFields(d db.Reservation, rooms []db.ListReservationRoomsRow) []string {
	missing := []string{}
	if d.BookerName == "" {
		missing = append(missing, "予約者名（カナ可）")
	}
	if !d.CheckIn.Valid {
		missing = append(missing, "到着日")
	}
	if !d.CheckOut.Valid {
		missing = append(missing, "出発日")
	}
	if !d.Adults.Valid || int64(d.Adults.Int32)+int64(d.Children.Int32) < 1 {
		missing = append(missing, "大人の人数と合計1名以上")
	}
	roomTypeMissing := len(rooms) == 0
	for _, room := range rooms {
		if room.RoomType == "" {
			roomTypeMissing = true
		}
	}
	if roomTypeMissing {
		missing = append(missing, "希望部屋タイプ")
	}
	if d.Phone == "" && d.Email == "" {
		missing = append(missing, "連絡先（電話またはメール・運用確認中）")
	}
	return missing
}

func reply(w http.ResponseWriter, status int, value any, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		w.WriteHeader(404)
		return
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}

func fieldDate(raw string) (pgtype.Date, bool) {
	if raw == "" {
		return pgtype.Date{}, true
	}
	d, err := time.Parse(time.DateOnly, raw)
	valid := err == nil && d.Year() > 0
	return pgtype.Date{Time: d, Valid: valid}, valid
}

func parseDraft(f url.Values) (db.CreateDraftParams, map[string]string) {
	problems := map[string]string{}
	text := func(key string, limit int) string {
		v := strings.TrimSpace(f.Get(key))
		if !utf8.ValidString(v) || strings.ContainsRune(v, 0) || utf8.RuneCountInString(v) > limit {
			problems[key] = "文字数または文字の形式を確認してください"
		}
		return v
	}
	date := func(key string) pgtype.Date {
		d, ok := fieldDate(f.Get(key))
		if !ok {
			problems[key] = "日付を確認してください"
		}
		return d
	}
	count := func(key string) pgtype.Int4 {
		if f.Get(key) == "" {
			return pgtype.Int4{}
		}
		n, err := strconv.ParseInt(f.Get(key), 10, 32)
		if err != nil || n < 0 {
			problems[key] = "0以上の整数で入力してください"
		}
		return pgtype.Int4{Int32: int32(n), Valid: err == nil}
	}
	in, out := date("check_in"), date("check_out")
	if in.Valid && out.Valid && !out.Time.After(in.Time) {
		problems["check_out"] = "出発日は到着日より後にしてください"
	}
	input := db.CreateDraftParams{
		BookerName: text("booker_name", 100), BookerKana: text("booker_kana", 100),
		Phone: text("phone", 100), Email: text("email", 254), Notes: text("notes", 2000),
		CheckIn: in, CheckOut: out, Adults: count("adults"), Children: count("children"),
		ArrivalTime: text("arrival_time", 5), ChargeOverride: count("charge_override"),
	}
	validateContact(input, problems)
	input.Parking, input.ParkingCount = serviceChoice("parking", f.Get("parking"), count("parking_count"), input, problems)
	input.Breakfast, input.BreakfastCount = serviceChoice("breakfast", f.Get("breakfast"), count("breakfast_count"), input, problems)
	input.Dinner, input.DinnerCount = serviceChoice("dinner", f.Get("dinner"), count("dinner_count"), input, problems)
	return input, problems
}

func validateContact(input db.CreateDraftParams, problems map[string]string) {
	if input.ArrivalTime != "" {
		if t, err := time.Parse("15:04", input.ArrivalTime); err != nil || t.Format("15:04") != input.ArrivalTime {
			problems["arrival_time"] = "到着予定は時:分で入力してください"
		}
	}
	if input.Email != "" {
		if a, err := mail.ParseAddress(input.Email); err != nil || a.Address != input.Email {
			problems["email"] = "メールアドレスを確認してください"
		}
	}
	if input.Phone != "" && nonDigits.ReplaceAllString(norm.NFKC.String(input.Phone), "") == "" {
		problems["phone"] = "電話番号を確認してください"
	}
}

func serviceChoice(key, v string, n pgtype.Int4, input db.CreateDraftParams, problems map[string]string) (string, pgtype.Int4) {
	switch v {
	case "":
		v = "UNKNOWN"
	case "YES", "NO", "UNKNOWN":
	default:
		problems[key] = "希望を選択してください"
	}
	if n.Valid {
		switch {
		case v != "YES" || n.Int32 < 1:
			problems[key+"_count"] = "「あり」の場合だけ1以上で入力してください"
		case key != "parking" && input.Adults.Valid && input.Children.Valid &&
			int64(n.Int32) > int64(input.Adults.Int32)+int64(input.Children.Int32):
			problems[key+"_count"] = "宿泊人数を超えています"
		}
	}
	return v, n
}

func draftFields(d db.Reservation) map[string]string {
	values := map[string]string{
		"booker_name": d.BookerName, "booker_kana": d.BookerKana, "phone": d.Phone, "email": d.Email, "notes": d.Notes,
		"arrival_time": d.ArrivalTime, "parking": d.Parking, "breakfast": d.Breakfast, "dinner": d.Dinner,
	}
	for k, n := range map[string]pgtype.Int4{"adults": d.Adults, "children": d.Children, "parking_count": d.ParkingCount, "breakfast_count": d.BreakfastCount, "dinner_count": d.DinnerCount, "charge_override": d.ChargeOverride} {
		if n.Valid {
			values[k] = strconv.Itoa(int(n.Int32))
		}
	}
	for k, date := range map[string]pgtype.Date{"check_in": d.CheckIn, "check_out": d.CheckOut} {
		if date.Valid {
			values[k] = date.Time.Format(time.DateOnly)
		}
	}
	return values
}

var errConflict = errors.New("draft changed")

type roomInput struct {
	ID       int64  `json:"id"`
	RoomType string `json:"room_type"`
}

func parseRooms(raw string) ([]roomInput, bool) {
	// json.Unmarshal replaces invalid UTF-8 with U+FFFD, so reject it on the raw input.
	if !utf8.ValidString(raw) {
		return nil, false
	}
	var rooms []roomInput
	if err := json.Unmarshal([]byte(raw), &rooms); err != nil {
		return nil, false
	}
	if len(rooms) < 1 || len(rooms) > 30 {
		return nil, false
	}
	seen := map[int64]bool{}
	for i := range rooms {
		rooms[i].RoomType = strings.TrimSpace(rooms[i].RoomType)
		if rooms[i].ID < 0 || strings.ContainsRune(rooms[i].RoomType, 0) || utf8.RuneCountInString(rooms[i].RoomType) > 100 {
			return nil, false
		}
		if rooms[i].ID != 0 {
			if seen[rooms[i].ID] {
				return nil, false
			}
			seen[rooms[i].ID] = true
		}
	}
	return rooms, true
}

const roomsParseProblem = "部屋は1〜30室、部屋タイプは100文字以内で入力してください"

func roomsProblem(before reservationView, rooms []roomInput) string {
	existing := map[int64]bool{}
	for _, room := range before.Rooms {
		existing[room.ID] = true
	}
	keep := map[int64]bool{}
	for _, room := range rooms {
		if room.ID == 0 {
			continue
		}
		if !existing[room.ID] {
			return "部屋の構成が変わっています。最新版を確認してください"
		}
		keep[room.ID] = true
	}
	counts := guestCounts(before.Guests)
	for _, room := range before.Rooms {
		if !keep[room.ID] && counts[room.ID] > 0 {
			return "宿泊者が登録されている部屋は削除できません。先に宿泊者名を消してください"
		}
	}
	return ""
}

func saveRooms(ctx context.Context, q *db.Queries, id pgtype.UUID, before []db.ListReservationRoomsRow, rooms []roomInput, actor db.CurrentStaffRow) error {
	keep := map[int64]bool{}
	for _, room := range rooms {
		if room.ID != 0 {
			keep[room.ID] = true
		}
	}
	for _, room := range before {
		if !keep[room.ID] {
			if room.StayID.Valid {
				if _, err := q.ReleaseStay(ctx, db.ReleaseStayParams{ID: room.StayID.Int64, Actor: actor.ID}); err != nil {
					return err
				}
			}
			if _, err := q.RemoveReservationRoom(ctx, db.RemoveReservationRoomParams{ID: room.ID, ReservationID: id}); err != nil {
				return err
			}
		}
	}
	for _, room := range rooms {
		if room.ID == 0 {
			if err := q.AddReservationRoom(ctx, db.AddReservationRoomParams{ReservationID: id, RoomType: room.RoomType}); err != nil {
				return err
			}
		} else {
			if _, err := q.SetReservationRoomType(ctx, db.SetReservationRoomTypeParams{RoomType: room.RoomType, ID: room.ID, ReservationID: id}); err != nil {
				return err
			}
		}
	}
	return nil
}

func createDraft(ctx context.Context, q *db.Queries, staff db.CurrentStaffRow, fields url.Values) (db.Reservation, map[string]string, error) {
	input, problems := parseDraft(fields)
	var rooms []roomInput
	if fields.Has("rooms") {
		parsed, ok := parseRooms(fields.Get("rooms"))
		if !ok {
			problems["rooms"] = roomsParseProblem
		} else {
			rooms = parsed
			if msg := roomsProblem(reservationView{}, rooms); msg != "" {
				problems["rooms"] = msg
			}
		}
	} else {
		rooms = []roomInput{{}}
	}
	if len(problems) != 0 {
		return db.Reservation{}, problems, nil
	}
	if input.ChargeOverride.Valid {
		input.Charge = input.ChargeOverride
	} else {
		types := make([]string, len(rooms))
		for i, room := range rooms {
			types[i] = room.RoomType
		}
		charge, err := calcCharge(ctx, q, types, input.CheckIn, input.CheckOut, input.Adults, input.Children)
		if err != nil {
			return db.Reservation{}, nil, err
		}
		input.Charge = charge
	}
	created, err := q.CreateDraft(ctx, input)
	if err != nil {
		return db.Reservation{}, nil, err
	}
	if err := saveRooms(ctx, q, created.ID, nil, rooms, staff); err != nil {
		return db.Reservation{}, nil, err
	}
	view, err := loadView(ctx, q, created)
	if err != nil {
		return db.Reservation{}, nil, err
	}
	if err := recordHistory(ctx, q, staff.ID, "下書き作成", nil, view); err != nil {
		return db.Reservation{}, nil, err
	}
	return created, nil, nil
}

func updateDraft(ctx context.Context, q *db.Queries, staff db.CurrentStaffRow, fields url.Values, id pgtype.UUID, version int32) (db.Reservation, map[string]string, error) {
	current, err := q.GetReservationForUpdate(ctx, id)
	if err != nil {
		return db.Reservation{}, nil, err
	}
	if current.Version != version {
		return current, nil, errConflict
	}
	if current.State != "draft" && current.State != "confirmed" && current.State != "staying" {
		return db.Reservation{}, nil, pgx.ErrNoRows
	}
	before, err := loadView(ctx, q, current)
	if err != nil {
		return db.Reservation{}, nil, err
	}
	for k, value := range draftFields(current) {
		if !fields.Has(k) {
			fields.Set(k, value)
		}
	}
	input, problems := parseDraft(fields)
	var rooms []roomInput
	if fields.Has("rooms") {
		parsed, ok := parseRooms(fields.Get("rooms"))
		if !ok {
			problems["rooms"] = roomsParseProblem
		} else {
			rooms = parsed
			if msg := roomsProblem(before, rooms); msg != "" {
				problems["rooms"] = msg
			}
		}
	}
	if current.State != "draft" {
		for k, v := range amendProblems(before, fields, rooms) {
			problems[k] = v
		}
	}
	if len(problems) != 0 {
		return db.Reservation{}, problems, nil
	}
	nextTypes := make([]string, 0, len(before.Rooms))
	beforeTypes := make([]string, 0, len(before.Rooms))
	if fields.Has("rooms") {
		for _, room := range rooms {
			nextTypes = append(nextTypes, room.RoomType)
		}
	} else {
		for _, room := range before.Rooms {
			nextTypes = append(nextTypes, room.RoomType)
		}
	}
	for _, room := range before.Rooms {
		beforeTypes = append(beforeTypes, room.RoomType)
	}
	charge := input.ChargeOverride
	if !charge.Valid {
		// Keep a stored charge unless it is a draft, absent, or its inputs changed, so later rate edits do not rewrite confirmed amounts.
		if current.State == "draft" || !current.Charge.Valid ||
			!sameDate(before.CheckIn, input.CheckIn) || !sameDate(before.CheckOut, input.CheckOut) ||
			!sameInt4(before.Adults, input.Adults) || !sameInt4(before.Children, input.Children) ||
			!sameInt4(before.ChargeOverride, input.ChargeOverride) || !slices.Equal(beforeTypes, nextTypes) {
			charge, err = calcCharge(ctx, q, nextTypes, input.CheckIn, input.CheckOut, input.Adults, input.Children)
			if err != nil {
				return db.Reservation{}, nil, err
			}
		} else {
			charge = current.Charge
		}
	}
	updated, err := q.UpdateDraft(ctx, db.UpdateDraftParams{
		ID: id, Version: version, BookerName: input.BookerName, BookerKana: input.BookerKana,
		Phone: input.Phone, Email: input.Email, Notes: input.Notes, CheckIn: input.CheckIn, CheckOut: input.CheckOut,
		Adults: input.Adults, Children: input.Children, ArrivalTime: input.ArrivalTime,
		Parking: input.Parking, Breakfast: input.Breakfast, Dinner: input.Dinner,
		ParkingCount: input.ParkingCount, BreakfastCount: input.BreakfastCount, DinnerCount: input.DinnerCount,
		Charge: charge, ChargeOverride: input.ChargeOverride,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return current, nil, errConflict
	}
	if err != nil {
		return db.Reservation{}, nil, err
	}
	if fields.Has("rooms") {
		if err := saveRooms(ctx, q, id, before.Rooms, rooms, staff); err != nil {
			return db.Reservation{}, nil, err
		}
	}
	if current.State != "draft" {
		stayProblems, err := adjustStays(ctx, q, updated, staff)
		if err != nil {
			return db.Reservation{}, nil, err
		}
		if len(stayProblems) != 0 {
			return db.Reservation{}, stayProblems, nil
		}
	}
	view, err := loadView(ctx, q, updated)
	if err != nil {
		return db.Reservation{}, nil, err
	}
	reason := "下書き編集"
	if current.State != "draft" {
		reason = "予約変更"
		if r := strings.TrimSpace(fields.Get("reason")); r != "" {
			reason += "：" + r
		}
	}
	if err := recordHistory(ctx, q, staff.ID, reason, &before, view); err != nil {
		return db.Reservation{}, nil, err
	}
	return updated, nil, nil
}

func saveDraft(ctx context.Context, pool *pgxpool.Pool, staff db.CurrentStaffRow, fields url.Values, id pgtype.UUID) (db.Reservation, map[string]string, error) {
	var version int32
	if id.Valid {
		v, err := strconv.ParseInt(fields.Get("version"), 10, 32)
		if err != nil || v < 1 {
			return db.Reservation{}, map[string]string{"version": "版が必要です"}, nil
		}
		version = int32(v)
	}
	var saved db.Reservation
	var problems map[string]string
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		var err error
		if id.Valid {
			saved, problems, err = updateDraft(ctx, q, staff, fields, id, version)
		} else {
			saved, problems, err = createDraft(ctx, q, staff, fields)
		}
		// Problems can surface after writes (e.g. stay adjustments), so roll back whenever any were reported.
		if err == nil && len(problems) != 0 {
			return errInvalidState
		}
		return err
	})
	if len(problems) != 0 {
		return db.Reservation{}, problems, nil
	}
	if err != nil {
		if errors.Is(err, errConflict) {
			return saved, nil, errConflict
		}
		return db.Reservation{}, nil, err
	}
	return saved, nil, nil
}

func draftRoutes(mux *http.ServeMux, pool *pgxpool.Pool, q *db.Queries) {
	save := func(w http.ResponseWriter, r *http.Request) {
		var id pgtype.UUID
		status := 201
		if r.Method == "PATCH" {
			if id.Scan(r.PathValue("id")) != nil {
				w.WriteHeader(404)
				return
			}
			status = 200
		}
		// 30 rooms x 100 chars plus 2000-char notes, with Japanese characters percent-encoded up to 9 bytes each.
		r.Body = http.MaxBytesReader(w, r.Body, 65536)
		if r.ParseForm() != nil || len(r.PostForm) == 0 {
			w.WriteHeader(400)
			return
		}
		saved, problems, err := saveDraft(r.Context(), pool, r.Context().Value(staffKey{}).(db.CurrentStaffRow), r.PostForm, id)
		if errors.Is(err, errConflict) {
			sendReservation(r.Context(), w, 409, q, saved)
			return
		}
		if len(problems) > 0 {
			reply(w, 422, problems, nil)
			return
		}
		if err != nil {
			reply(w, status, nil, err)
			return
		}
		sendReservation(r.Context(), w, status, q, saved)
	}
	mux.HandleFunc("POST /api/reservations", save)
	mux.HandleFunc("PATCH /api/reservations/{id}", save)
	mux.HandleFunc("GET /api/reservations", listDrafts(q))
	mux.HandleFunc("GET /api/reservations/{id}", func(w http.ResponseWriter, r *http.Request) {
		var id pgtype.UUID
		if id.Scan(r.PathValue("id")) != nil {
			w.WriteHeader(404)
			return
		}
		row, err := q.GetReservation(r.Context(), id)
		if err != nil {
			reply(w, 200, nil, err)
			return
		}
		sendReservation(r.Context(), w, 200, q, row)
	})
	mux.HandleFunc("GET /api/reservations/{id}/xlsx", exportDraft(q))
}

func listDrafts(q *db.Queries) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f := r.URL.Query()
		offset, err := strconv.ParseInt(f.Get("offset"), 10, 32)
		if f.Has("offset") && (err != nil || offset < 0) {
			w.WriteHeader(400)
			return
		}
		from, okFrom := fieldDate(f.Get("from"))
		to, okTo := fieldDate(f.Get("to"))
		if !okFrom || !okTo || (from.Valid && to.Valid && from.Time.After(to.Time)) {
			reply(w, 422, map[string]string{"from": "到着日の範囲を確認してください"}, nil)
			return
		}
		query := strings.TrimSpace(norm.NFKC.String(f.Get("q")))
		var digits string
		if phoneQuery.MatchString(query) {
			digits = nonDigits.ReplaceAllString(query, "")
		}
		if f.Has("state") {
			var state pgtype.Text
			if raw := f.Get("state"); raw != "" && raw != "all" {
				if raw != "draft" && raw != "confirmed" && raw != "staying" && raw != "completed" && raw != "cancelled" {
					w.WriteHeader(422)
					return
				}
				state = pgtype.Text{String: raw, Valid: true}
			}
			rows, err := q.ListReservations(r.Context(), db.ListReservationsParams{
				State: state, DateFrom: from, DateTo: to, Search: query, Digits: digits,
				ByDate: f.Get("sort") == "date", PageOffset: int32(offset),
			})
			reply(w, 200, rows, err)
			return
		}
		rows, err := q.ListDrafts(r.Context(), db.ListDraftsParams{
			PageOffset: int32(offset), DateFrom: from, DateTo: to, Search: query,
			Digits: digits, ByDate: f.Get("sort") == "date",
		})
		reply(w, 200, rows, err)
	}
}
