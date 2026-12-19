package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type guestRecord struct {
	Name string `json:"name"`
	Kana string `json:"kana"`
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
		beforeRows, err := q.ListGuests(ctx, id)
		if err != nil {
			return err
		}
		beforeGuests := make([]guestRecord, len(beforeRows))
		for i, g := range beforeRows {
			beforeGuests[i] = guestRecord{Name: g.Name, Kana: g.Kana}
		}
		if err := q.DeleteGuests(ctx, id); err != nil {
			return err
		}
		for _, g := range guests {
			if err := q.AddGuest(ctx, db.AddGuestParams{ReservationID: id, Name: g.Name, Kana: g.Kana}); err != nil {
				return err
			}
		}
		next, err := q.SetReservationState(ctx, db.SetReservationStateParams{ID: id, State: cur.State})
		if err != nil {
			return err
		}
		before, err := json.Marshal(map[string]any{"reservation": cur, "guests": beforeGuests})
		if err != nil {
			return err
		}
		after, err := json.Marshal(map[string]any{"reservation": next, "guests": guests})
		if err != nil {
			return err
		}
		if err := q.RecordHistory(ctx, db.RecordHistoryParams{
			ReservationID: id, Version: next.Version, StaffID: actor, Reason: "宿泊者名を更新", BeforeData: before, AfterData: after,
		}); err != nil {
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
		// 30 guests x 200 chars, percent-encoded at up to 9 bytes per Japanese character.
		r.Body = http.MaxBytesReader(w, r.Body, 65536)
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
