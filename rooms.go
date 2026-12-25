package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var areaPattern = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,2})?$`)

func addRoom(ctx context.Context, pool *pgxpool.Pool, actor int64, f url.Values) error {
	capacity, err := strconv.ParseInt(f.Get("capacity"), 10, 32)
	from, validFrom := fieldDate(f.Get("available_from"))
	until, validUntil := fieldDate(f.Get("available_until"))
	if err != nil || !validFrom || !validUntil {
		return errInvalidRoom
	}
	var area pgtype.Numeric
	if raw := f.Get("area"); raw != "" && (!areaPattern.MatchString(raw) || area.Scan(raw) != nil) {
		return errInvalidRoom
	}
	room := db.AddRoomParams{
		Number: strings.TrimSpace(f.Get("number")), Floor: strings.TrimSpace(f.Get("floor")),
		RoomType: strings.TrimSpace(f.Get("room_type")), Capacity: int32(capacity), Area: area,
		Beds: strings.TrimSpace(f.Get("beds")), Equipment: strings.TrimSpace(f.Get("equipment")),
		AvailableFrom: from, AvailableUntil: until, CreatedBy: pgtype.Int8{Int64: actor, Valid: true},
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.AddRoomType(ctx, room.RoomType); err != nil {
			return err
		}
		return q.AddRoom(ctx, room)
	})
}

var errInvalidRoom = errors.New("invalid room data")

// Zero rows: a missing room or a period outside its availability (422), or an already released block (409).
func roomResult(w http.ResponseWriter, affected int64, err error, zero int) {
	var pgErr *pgconn.PgError
	errors.As(err, &pgErr)
	code := ""
	if pgErr != nil {
		code = pgErr.Code
	}
	switch {
	case err == nil && affected == 1:
		w.WriteHeader(204)
	case err == nil:
		w.WriteHeader(zero)
	// 40P01: concurrent inserts of the same period can deadlock on the exclusion constraint, which means the other one won.
	case code == "23505" || code == "23P01" || code == "40P01":
		w.WriteHeader(409)
	case errors.Is(err, errInvalidRoom) || code == "23514" || code == "22001" || code == "23503" || code == "23502":
		w.WriteHeader(422)
	default:
		w.WriteHeader(503)
	}
}

func roomRoutes(mux *http.ServeMux, pool *pgxpool.Pool) {
	q := db.New(pool)
	mux.HandleFunc("GET /api/rooms", func(w http.ResponseWriter, r *http.Request) {
		start, ok := fieldDate(r.URL.Query().Get("from"))
		if !ok || !start.Valid {
			w.WriteHeader(422)
			return
		}
		rows, err := q.RoomWeek(r.Context(), start)
		reply(w, 200, rows, err)
	})
	mux.HandleFunc("POST /api/rooms/{id}/cleaned", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			w.WriteHeader(404)
			return
		}
		user := r.Context().Value(staffKey{}).(db.CurrentStaffRow)
		n, err := q.MarkRoomCleaned(r.Context(), db.MarkRoomCleanedParams{RoomID: id, Actor: user.ID})
		switch {
		case err != nil:
			w.WriteHeader(503)
		case n == 0: // already cleaned by someone else, or nothing to clean
			w.WriteHeader(409)
		default:
			w.WriteHeader(204)
		}
	})
	admin := func(zero int, action func(context.Context, int64, url.Values) (int64, error)) http.HandlerFunc {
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
			n, err := action(r.Context(), user.ID, r.PostForm)
			roomResult(w, n, err, zero)
		}
	}
	mux.HandleFunc("POST /api/rooms", admin(409, func(ctx context.Context, actor int64, f url.Values) (int64, error) {
		return 1, addRoom(ctx, pool, actor, f)
	}))
	mux.HandleFunc("POST /api/rooms/block", admin(422, func(ctx context.Context, actor int64, f url.Values) (int64, error) {
		id, err := strconv.ParseInt(f.Get("room_id"), 10, 64)
		start, _ := fieldDate(f.Get("starts_on"))
		end, _ := fieldDate(f.Get("ends_on"))
		if err != nil || !start.Valid || !end.Valid || !end.Time.After(start.Time) {
			return 0, errInvalidRoom
		}
		return q.BlockRoom(ctx, db.BlockRoomParams{RoomID: id, Actor: actor, StartsOn: start, EndsOn: end, Reason: strings.TrimSpace(f.Get("reason"))})
	}))
	mux.HandleFunc("POST /api/rooms/release", admin(409, func(ctx context.Context, actor int64, f url.Values) (int64, error) {
		id, err := strconv.ParseInt(f.Get("block_id"), 10, 64)
		if err != nil {
			return 0, errInvalidRoom
		}
		return q.ReleaseRoom(ctx, db.ReleaseRoomParams{ID: id, Actor: actor})
	}))
}
