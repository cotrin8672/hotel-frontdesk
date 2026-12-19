package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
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
	case pgErr != nil && (pgErr.Code == "23P01" || pgErr.Code == "23505"):
		return 409
	case pgErr != nil && (pgErr.Code == "23514" || pgErr.Code == "23503"):
		return 422
	default:
		return 503
	}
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
		var next db.Reservation
		switch action {
		case "confirm":
			next, err = confirmReservation(ctx, q, cur, actor, input)
		case "cancel":
			next, err = cancelReservation(ctx, q, cur, actor, input)
		case "checkin":
			next, err = checkinReservation(ctx, q, cur)
		case "checkout":
			next, err = checkoutReservation(ctx, q, cur, actor)
		case "move":
			next, err = moveReservation(ctx, q, cur, actor, input)
		default:
			err = errInvalidState
		}
		if err != nil {
			return err
		}
		before, err := json.Marshal(cur)
		if err != nil {
			return err
		}
		after, err := json.Marshal(next)
		if err != nil {
			return err
		}
		if err := q.RecordHistory(ctx, db.RecordHistoryParams{
			ReservationID: id, Version: next.Version, StaffID: actor.ID,
			Reason: actionHistoryReason(action, input), BeforeData: before, AfterData: after,
		}); err != nil {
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

func stayRoom(ctx context.Context, q *db.Queries, id pgtype.UUID, room db.Room, starts, ends pgtype.Date, reason string, actor db.CurrentStaffRow) error {
	_, err := q.StayRoom(ctx, db.StayRoomParams{
		RoomID: room.ID, ReservationID: id, StartsOn: starts, EndsOn: ends, Reason: reason, CreatedBy: actor.ID,
	})
	return err
}

func confirmReservation(ctx context.Context, q *db.Queries, cur db.Reservation, actor db.CurrentStaffRow, input url.Values) (db.Reservation, error) {
	if cur.State != "draft" || len(missingFields(cur)) != 0 {
		return db.Reservation{}, errInvalidState
	}
	roomID, err := strconv.ParseInt(input.Get("room_id"), 10, 64)
	if err != nil {
		return db.Reservation{}, errInvalidState
	}
	room, err := q.GetRoom(ctx, roomID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Reservation{}, errInvalidState
	}
	if err != nil {
		return db.Reservation{}, err
	}
	party := int64(cur.Adults.Int32) + int64(cur.Children.Int32)
	if room.RoomType != cur.RoomType || !roomFits(room, cur.CheckIn.Time, cur.CheckOut.Time, party) {
		return db.Reservation{}, errInvalidState
	}
	if err := stayRoom(ctx, q, cur.ID, room, cur.CheckIn, cur.CheckOut, "予約割当", actor); err != nil {
		return db.Reservation{}, err
	}
	return q.SetReservationState(ctx, db.SetReservationStateParams{ID: cur.ID, State: "confirmed"})
}

func cancelReservation(ctx context.Context, q *db.Queries, cur db.Reservation, actor db.CurrentStaffRow, input url.Values) (db.Reservation, error) {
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

func checkinReservation(ctx context.Context, q *db.Queries, cur db.Reservation) (db.Reservation, error) {
	todayDate := todayJST()
	today := todayDate.Time
	if cur.State != "confirmed" || today.Before(cur.CheckIn.Time) || !today.Before(cur.CheckOut.Time) {
		return db.Reservation{}, errInvalidState
	}
	guests, err := q.ListGuests(ctx, cur.ID)
	if err != nil {
		return db.Reservation{}, err
	}
	if len(guests) == 0 {
		return db.Reservation{}, errInvalidState
	}
	stay, err := q.ActiveStay(ctx, cur.ID)
	if err != nil {
		return db.Reservation{}, err
	}
	if err := roomReady(ctx, q, stay.RoomID, cur.ID); err != nil {
		return db.Reservation{}, err
	}
	return q.SetReservationState(ctx, db.SetReservationStateParams{ID: cur.ID, State: "staying", ActualCheckIn: todayDate})
}

func checkoutReservation(ctx context.Context, q *db.Queries, cur db.Reservation, actor db.CurrentStaffRow) (db.Reservation, error) {
	if cur.State != "staying" {
		return db.Reservation{}, errInvalidState
	}
	if _, err := q.ReleaseReservationStays(ctx, db.ReleaseReservationStaysParams{ReservationID: cur.ID, Actor: actor.ID, Vacated: true}); err != nil {
		return db.Reservation{}, err
	}
	return q.SetReservationState(ctx, db.SetReservationStateParams{ID: cur.ID, State: "completed", ActualCheckOut: todayJST()})
}

func moveReservation(ctx context.Context, q *db.Queries, cur db.Reservation, actor db.CurrentStaffRow, input url.Values) (db.Reservation, error) {
	if cur.State != "confirmed" && cur.State != "staying" {
		return db.Reservation{}, errInvalidState
	}
	active, err := q.ActiveStay(ctx, cur.ID)
	if err != nil {
		return db.Reservation{}, err
	}
	roomID, err := strconv.ParseInt(input.Get("room_id"), 10, 64)
	if err != nil || roomID == active.RoomID {
		return db.Reservation{}, errInvalidState
	}
	effective := active.StartsOn
	if cur.State == "staying" {
		effective = todayJST()
	}
	if effective.Time.Before(active.StartsOn.Time) || !effective.Time.Before(active.EndsOn.Time) {
		return db.Reservation{}, errInvalidState
	}
	room, err := q.GetRoom(ctx, roomID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Reservation{}, errInvalidState
	}
	if err != nil {
		return db.Reservation{}, err
	}
	party := int64(cur.Adults.Int32) + int64(cur.Children.Int32)
	if !roomFits(room, effective.Time, active.EndsOn.Time, party) {
		return db.Reservation{}, errInvalidState
	}
	staying := cur.State == "staying"
	if staying {
		if err := roomReady(ctx, q, room.ID, cur.ID); err != nil {
			return db.Reservation{}, err
		}
	}
	if _, err := q.ExchangeStay(ctx, db.ExchangeStayParams{ID: active.ID, Effective: effective, Actor: actor.ID, Vacated: staying}); err != nil {
		return db.Reservation{}, err
	}
	if err := stayRoom(ctx, q, cur.ID, room, effective, active.EndsOn, "部屋移動", actor); err != nil {
		return db.Reservation{}, err
	}
	return q.SetReservationState(ctx, db.SetReservationStateParams{ID: cur.ID, State: cur.State})
}

type reservationResponse struct {
	db.Reservation
	Missing []string              `json:"missing"`
	Stay    *db.FindActiveStayRow `json:"stay,omitempty"`
	Guests  []db.ListGuestsRow    `json:"guests"`
}

func sendReservation(ctx context.Context, w http.ResponseWriter, status int, q *db.Queries, d db.Reservation) {
	guests, err := q.ListGuests(ctx, d.ID)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	view := reservationResponse{Reservation: d, Missing: missingFields(d), Guests: guests}
	if stay, err := q.FindActiveStay(ctx, d.ID); err == nil {
		view.Stay = &stay
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(view)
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
