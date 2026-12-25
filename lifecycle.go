package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	errInvalidState = errors.New("invalid transition")
	errNotFound     = errors.New("not found")
)

func todayJST() pgtype.Date {
	now := time.Now().In(time.FixedZone("JST", 9*60*60))
	return pgtype.Date{Time: time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
}

func stateError(err error) int {
	var pgErr *pgconn.PgError
	errors.As(err, &pgErr)
	switch {
	case errors.Is(err, errNotFound):
		return 404
	case errors.Is(err, errInvalidState):
		return 422
	case errors.Is(err, errConflict), errors.Is(err, pgx.ErrNoRows):
		return 409
	case pgErr != nil && (pgErr.Code == "23P01" || pgErr.Code == "23505" || pgErr.Code == "40P01"):
		return 409
	case pgErr != nil && (pgErr.Code == "23514" || pgErr.Code == "23503"):
		return 422
	default:
		return 503
	}
}

// reservationView is both the API body and the audit snapshot.
type reservationView struct {
	db.Reservation
	Rooms    []db.ListReservationRoomsRow `json:"rooms"`
	Guests   []db.ListGuestsRow           `json:"guests"`
	Payments []db.ListPaymentsRow         `json:"payments"`
}

type reservationResponse struct {
	reservationView
	Missing   []string              `json:"missing"`
	Paid      int64                 `json:"paid"`
	Balance   *int64                `json:"balance"`
	Documents []db.ListDocumentsRow `json:"documents"`
}

func loadView(ctx context.Context, q *db.Queries, d db.Reservation) (reservationView, error) {
	rooms, err := q.ListReservationRooms(ctx, d.ID)
	if err != nil {
		return reservationView{}, err
	}
	guests, err := q.ListGuests(ctx, d.ID)
	if err != nil {
		return reservationView{}, err
	}
	payments, err := q.ListPayments(ctx, d.ID)
	if err != nil {
		return reservationView{}, err
	}
	return reservationView{Reservation: d, Rooms: rooms, Guests: guests, Payments: payments}, nil
}

func recordHistory(ctx context.Context, q *db.Queries, actor int64, reason string, before *reservationView, after reservationView) error {
	var beforeData []byte
	if before != nil {
		var err error
		beforeData, err = json.Marshal(before)
		if err != nil {
			return err
		}
	}
	afterData, err := json.Marshal(after)
	if err != nil {
		return err
	}
	return q.RecordHistory(ctx, db.RecordHistoryParams{
		ReservationID: after.ID, Version: after.Version, StaffID: actor,
		Reason: reason, BeforeData: beforeData, AfterData: afterData,
	})
}

func guestCounts(guests []db.ListGuestsRow) map[int64]int64 {
	counts := make(map[int64]int64)
	for _, g := range guests {
		counts[g.ReservationRoomID]++
	}
	return counts
}

func transition(ctx context.Context, pool *pgxpool.Pool, id pgtype.UUID, version int32, actor db.CurrentStaffRow, action string, input url.Values) (db.Reservation, error) {
	var saved db.Reservation
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		cur, err := q.GetReservationForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if cur.Version != version {
			return errConflict
		}
		view, err := loadView(ctx, q, cur)
		if err != nil {
			return err
		}
		before := &view
		var next db.Reservation
		switch action {
		case "confirm":
			next, err = confirmReservation(ctx, q, view, actor, input)
		case "cancel":
			next, err = cancelReservation(ctx, q, view, actor, input)
		case "checkin":
			next, err = checkinReservation(ctx, q, view)
		case "checkout":
			next, err = checkoutReservation(ctx, q, view, actor)
		case "move":
			next, err = moveReservation(ctx, q, view, actor, input)
		default:
			err = errInvalidState
		}
		if err != nil {
			return err
		}
		after, err := loadView(ctx, q, next)
		if err != nil {
			return err
		}
		if err := recordHistory(ctx, q, actor.ID, actionHistoryReason(action, input), before, after); err != nil {
			return err
		}
		saved = next
		return nil
	})
	return saved, err
}

func actionHistoryReason(action string, input url.Values) string {
	if action == "cancel" {
		return "予約取消：" + strings.TrimSpace(input.Get("reason"))
	}
	return map[string]string{"confirm": "予約確定・部屋割当", "checkin": "チェックイン", "checkout": "チェックアウト", "move": "部屋移動"}[action]
}

func roomFits(room db.Room, starts, ends time.Time, party int64) bool {
	return int64(room.Capacity) >= party &&
		(!room.AvailableFrom.Valid || !starts.Before(room.AvailableFrom.Time)) &&
		(!room.AvailableUntil.Valid || !ends.After(room.AvailableUntil.Time))
}

func stayRoom(ctx context.Context, q *db.Queries, id pgtype.UUID, room db.Room, reservationRoomID int64, starts, ends pgtype.Date, reason string, actor db.CurrentStaffRow) error {
	_, err := q.StayRoom(ctx, db.StayRoomParams{
		RoomID: room.ID, ReservationID: id, ReservationRoomID: pgtype.Int8{Int64: reservationRoomID, Valid: true},
		StartsOn: starts, EndsOn: ends, Reason: reason, CreatedBy: actor.ID,
	})
	return err
}

func confirmReservation(ctx context.Context, q *db.Queries, view reservationView, actor db.CurrentStaffRow, input url.Values) (db.Reservation, error) {
	cur := view.Reservation
	if cur.State != "draft" || len(missingFields(cur, view.Rooms)) != 0 {
		return db.Reservation{}, errInvalidState
	}
	raw := input["room_id"]
	if len(raw) != len(view.Rooms) {
		return db.Reservation{}, errInvalidState
	}
	counts := guestCounts(view.Guests)
	type assignment struct {
		room db.Room
		rrID int64
	}
	assignments := make([]assignment, 0, len(view.Rooms))
	seen := make(map[int64]bool, len(view.Rooms))
	var total int64
	for i, rawID := range raw {
		roomID, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil || seen[roomID] {
			return db.Reservation{}, errInvalidState
		}
		seen[roomID] = true
		room, err := q.GetRoom(ctx, roomID)
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Reservation{}, errInvalidState
		}
		if err != nil {
			return db.Reservation{}, err
		}
		rr := view.Rooms[i]
		if room.RoomType != rr.RoomType || !roomFits(room, cur.CheckIn.Time, cur.CheckOut.Time, counts[rr.ID]) {
			return db.Reservation{}, errInvalidState
		}
		total += int64(room.Capacity)
		assignments = append(assignments, assignment{room: room, rrID: rr.ID})
	}
	if total < int64(cur.Adults.Int32)+int64(cur.Children.Int32) {
		return db.Reservation{}, errInvalidState
	}
	// Insert stays in ascending room_id order so concurrent confirms assigning the same rooms in reverse order do not deadlock.
	sort.Slice(assignments, func(i, j int) bool { return assignments[i].room.ID < assignments[j].room.ID })
	for _, a := range assignments {
		if err := stayRoom(ctx, q, cur.ID, a.room, a.rrID, cur.CheckIn, cur.CheckOut, "予約割当", actor); err != nil {
			return db.Reservation{}, err
		}
	}
	return q.SetReservationState(ctx, db.SetReservationStateParams{ID: cur.ID, State: "confirmed"})
}

func cancelReservation(ctx context.Context, q *db.Queries, view reservationView, actor db.CurrentStaffRow, input url.Values) (db.Reservation, error) {
	cur := view.Reservation
	reason := strings.TrimSpace(input.Get("reason"))
	if (cur.State != "draft" && cur.State != "confirmed") || reason == "" || len([]rune(reason)) > 200 {
		return db.Reservation{}, errInvalidState
	}
	if _, err := q.ReleaseReservationStays(ctx, db.ReleaseReservationStaysParams{ReservationID: cur.ID, Actor: actor.ID, Vacated: false}); err != nil {
		return db.Reservation{}, err
	}
	return q.SetReservationState(ctx, db.SetReservationStateParams{ID: cur.ID, State: "cancelled"})
}

// roomReady rejects entry while the room waits for cleaning or holds a guest who has not checked out.
func roomReady(ctx context.Context, q *db.Queries, roomID int64, id pgtype.UUID) error {
	if _, err := q.LockRoom(ctx, roomID); err != nil {
		return err
	}
	blocked, err := q.RoomEntryBlocked(ctx, db.RoomEntryBlockedParams{RoomID: roomID, ReservationID: id})
	if err == nil && blocked {
		err = errInvalidState
	}
	return err
}

func checkinReservation(ctx context.Context, q *db.Queries, view reservationView) (db.Reservation, error) {
	cur := view.Reservation
	todayDate := todayJST()
	today := todayDate.Time
	if cur.State != "confirmed" || today.Before(cur.CheckIn.Time) || !today.Before(cur.CheckOut.Time) {
		return db.Reservation{}, errInvalidState
	}
	if len(view.Rooms) == 0 {
		return db.Reservation{}, errInvalidState
	}
	counts := guestCounts(view.Guests)
	roomIDs := make([]int64, 0, len(view.Rooms))
	for _, rr := range view.Rooms {
		if !rr.RoomID.Valid || counts[rr.ID] < 1 {
			return db.Reservation{}, errInvalidState
		}
		roomIDs = append(roomIDs, rr.RoomID.Int64)
	}
	sort.Slice(roomIDs, func(i, j int) bool { return roomIDs[i] < roomIDs[j] })
	for _, roomID := range roomIDs {
		if err := roomReady(ctx, q, roomID, cur.ID); err != nil {
			return db.Reservation{}, err
		}
	}
	return q.SetReservationState(ctx, db.SetReservationStateParams{ID: cur.ID, State: "staying", ActualCheckIn: todayDate})
}

func checkoutReservation(ctx context.Context, q *db.Queries, view reservationView, actor db.CurrentStaffRow) (db.Reservation, error) {
	cur := view.Reservation
	if cur.State != "staying" {
		return db.Reservation{}, errInvalidState
	}
	if _, err := q.ReleaseReservationStays(ctx, db.ReleaseReservationStaysParams{ReservationID: cur.ID, Actor: actor.ID, Vacated: true}); err != nil {
		return db.Reservation{}, err
	}
	return q.SetReservationState(ctx, db.SetReservationStateParams{ID: cur.ID, State: "completed", ActualCheckOut: todayJST()})
}

func moveReservation(ctx context.Context, q *db.Queries, view reservationView, actor db.CurrentStaffRow, input url.Values) (db.Reservation, error) {
	cur := view.Reservation
	if cur.State != "confirmed" && cur.State != "staying" {
		return db.Reservation{}, errInvalidState
	}
	rrID, err := strconv.ParseInt(input.Get("reservation_room_id"), 10, 64)
	if err != nil {
		return db.Reservation{}, errInvalidState
	}
	var target db.ListReservationRoomsRow
	found := false
	for _, rr := range view.Rooms {
		if rr.ID == rrID && rr.RoomID.Valid && rr.StayID.Valid {
			target = rr
			found = true
			break
		}
	}
	if !found {
		return db.Reservation{}, errInvalidState
	}
	roomID, err := strconv.ParseInt(input.Get("room_id"), 10, 64)
	if err != nil || roomID == target.RoomID.Int64 {
		return db.Reservation{}, errInvalidState
	}
	effective := target.StartsOn
	if cur.State == "staying" {
		effective = todayJST()
	}
	if effective.Time.Before(target.StartsOn.Time) || !effective.Time.Before(target.EndsOn.Time) {
		return db.Reservation{}, errInvalidState
	}
	room, err := q.GetRoom(ctx, roomID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Reservation{}, errInvalidState
	}
	if err != nil {
		return db.Reservation{}, err
	}
	party := guestCounts(view.Guests)[target.ID]
	if !roomFits(room, effective.Time, target.EndsOn.Time, party) {
		return db.Reservation{}, errInvalidState
	}
	total := int64(room.Capacity)
	for _, rr := range view.Rooms {
		if rr.ID == target.ID || !rr.Capacity.Valid {
			continue
		}
		total += int64(rr.Capacity.Int32)
	}
	if total < int64(cur.Adults.Int32)+int64(cur.Children.Int32) {
		return db.Reservation{}, errInvalidState
	}
	staying := cur.State == "staying"
	if staying {
		if err := roomReady(ctx, q, room.ID, cur.ID); err != nil {
			return db.Reservation{}, err
		}
	}
	if _, err := q.ExchangeStay(ctx, db.ExchangeStayParams{ID: target.StayID.Int64, Effective: effective, Actor: actor.ID, Vacated: staying}); err != nil {
		return db.Reservation{}, err
	}
	if err := stayRoom(ctx, q, cur.ID, room, target.ID, effective, target.EndsOn, "部屋移動", actor); err != nil {
		return db.Reservation{}, err
	}
	return q.SetReservationState(ctx, db.SetReservationStateParams{ID: cur.ID, State: cur.State})
}

func sendReservation(ctx context.Context, w http.ResponseWriter, status int, q *db.Queries, d db.Reservation) {
	view, err := loadView(ctx, q, d)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	docs, err := q.ListDocuments(ctx, d.ID)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	var paid int64
	for _, p := range view.Payments {
		if p.Confirmed && !p.Voided {
			paid += int64(p.Amount)
		}
	}
	var balance *int64
	if view.Charge.Valid {
		b := int64(view.Charge.Int32) - paid
		balance = &b
	}
	json.NewEncoder(w).Encode(reservationResponse{reservationView: view, Missing: missingFields(d, view.Rooms), Paid: paid, Balance: balance, Documents: docs})
}

func lifecycleRoutes(mux *http.ServeMux, pool *pgxpool.Pool) {
	q := db.New(pool)
	action := func(w http.ResponseWriter, r *http.Request) {
		id, err := pgUUID(r.PathValue("id"))
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		if err != nil || r.ParseForm() != nil {
			w.WriteHeader(400)
			return
		}
		version, err := strconv.ParseInt(r.PostFormValue("version"), 10, 32)
		if err != nil || version < 1 {
			w.WriteHeader(422)
			return
		}
		user := r.Context().Value(staffKey{}).(db.CurrentStaffRow)
		saved, err := transition(r.Context(), pool, id, int32(version), user, r.PathValue("action"), r.PostForm)
		if err != nil {
			status := stateError(err)
			if latest, loadErr := q.GetReservation(r.Context(), id); loadErr == nil && status == 409 {
				sendReservation(r.Context(), w, 409, q, latest)
				return
			}
			w.WriteHeader(status)
			return
		}
		sendReservation(r.Context(), w, 200, q, saved)
	}
	mux.HandleFunc("POST /api/reservations/{id}/{action}", action)
	mux.HandleFunc("GET /api/rooms/available", func(w http.ResponseWriter, r *http.Request) {
		f := r.URL.Query()
		party, err := strconv.ParseInt(f.Get("party"), 10, 32)
		start, okStart := fieldDate(f.Get("from"))
		end, okEnd := fieldDate(f.Get("to"))
		if err != nil || !okStart || !okEnd || !start.Valid || !end.Valid || !end.Time.After(start.Time) {
			w.WriteHeader(422)
			return
		}
		rows, err := q.AvailableRooms(r.Context(), db.AvailableRoomsParams{
			RoomType: f.Get("type"), PartySize: int32(party), StartsOn: start, EndsOn: end,
		})
		reply(w, 200, rows, err)
	})
}

func pgUUID(raw string) (pgtype.UUID, error) {
	var id pgtype.UUID
	err := id.Scan(raw)
	return id, err
}
