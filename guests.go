package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/unicode/norm"
)

type guestRecord struct {
	ReservationRoomID int64  `json:"reservation_room_id"`
	Name              string `json:"name"`
	Kana              string `json:"kana"`
}

// guestKey normalizes a guest name for duplicate detection across rooms.
func guestKey(name string) string {
	name = norm.NFKC.String(name)
	name = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, name)
	return strings.ToLower(name)
}

// Replacing the guest list increments the reservation version and is audited with the reservation row.
func replaceGuests(ctx context.Context, pool *pgxpool.Pool, id pgtype.UUID, version int32, actor int64, raw string) (db.Reservation, error) {
	var guests []guestRecord
	// json.Unmarshal replaces invalid UTF-8 with U+FFFD, so reject it on the raw input.
	if !utf8.ValidString(raw) || json.Unmarshal([]byte(raw), &guests) != nil || guests == nil || len(guests) > 30 {
		return db.Reservation{}, errInvalidState
	}
	for i := range guests {
		guests[i].Name = strings.TrimSpace(guests[i].Name)
		guests[i].Kana = strings.TrimSpace(guests[i].Kana)
		if guests[i].Name == "" || len([]rune(guests[i].Name)) > 100 || len([]rune(guests[i].Kana)) > 100 ||
			strings.ContainsRune(guests[i].Name+guests[i].Kana, 0) {
			return db.Reservation{}, errInvalidState
		}
	}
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
		if cur.State != "draft" && cur.State != "confirmed" {
			return errInvalidState
		}
		before, err := loadView(ctx, q, cur)
		if err != nil {
			return err
		}
		rooms := make(map[int64]db.ListReservationRoomsRow, len(before.Rooms))
		for _, room := range before.Rooms {
			rooms[room.ID] = room
		}
		counts := make(map[int64]int, len(before.Rooms))
		// shortcut: 同姓同名の別人も拒否する。予約をまたぐ重複は判定しない(2026-12-23承認)。
		keyRoom := make(map[string]int64)
		for _, g := range guests {
			if _, ok := rooms[g.ReservationRoomID]; !ok {
				return errInvalidState
			}
			counts[g.ReservationRoomID]++
			if room := rooms[g.ReservationRoomID]; room.Capacity.Valid && counts[g.ReservationRoomID] > int(room.Capacity.Int32) {
				return errInvalidState
			}
			key := guestKey(g.Name)
			if prev, seen := keyRoom[key]; seen && prev != g.ReservationRoomID {
				return errInvalidState
			}
			keyRoom[key] = g.ReservationRoomID
		}
		if err := q.DeleteGuests(ctx, id); err != nil {
			return err
		}
		for _, g := range guests {
			if err := q.AddGuest(ctx, db.AddGuestParams{ReservationRoomID: g.ReservationRoomID, Name: g.Name, Kana: g.Kana}); err != nil {
				return err
			}
		}
		next, err := q.SetReservationState(ctx, db.SetReservationStateParams{ID: id, State: cur.State})
		if err != nil {
			return err
		}
		after, err := loadView(ctx, q, next)
		if err != nil {
			return err
		}
		if err := recordHistory(ctx, q, actor, "宿泊者名を更新", &before, after); err != nil {
			return err
		}
		saved = next
		return nil
	})
	return saved, err
}

func guestRoutes(mux *http.ServeMux, pool *pgxpool.Pool) {
	q := db.New(pool)
	mux.HandleFunc("POST /api/reservations/{id}/guests", func(w http.ResponseWriter, r *http.Request) {
		id, err := pgUUID(r.PathValue("id"))
		// 30 guests x (name + kana) x 100 chars, percent-encoded at up to 9 bytes per Japanese character,
		// plus JSON punctuation percent-encoded, within 131072 bytes.
		r.Body = http.MaxBytesReader(w, r.Body, 131072)
		if err != nil || r.ParseForm() != nil {
			w.WriteHeader(400)
			return
		}
		version, err := parseInt32(r.PostForm.Get("version"))
		if err != nil || version < 1 {
			w.WriteHeader(422)
			return
		}
		user := r.Context().Value(staffKey{}).(db.CurrentStaffRow)
		saved, err := replaceGuests(r.Context(), pool, id, version, user.ID, r.PostForm.Get("guests"))
		if err != nil {
			status := stateError(err)
			if status == 409 {
				if latest, loadErr := q.GetReservation(r.Context(), id); loadErr == nil {
					sendReservation(r.Context(), w, 409, q, latest)
					return
				}
			}
			w.WriteHeader(status)
			return
		}
		sendReservation(r.Context(), w, 200, q, saved)
	})
}

func parseInt32(raw string) (int32, error) {
	n, err := strconv.ParseInt(raw, 10, 32)
	return int32(n), err
}
