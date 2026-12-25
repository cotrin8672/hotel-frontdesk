package main

import (
	"net/http"
	"time"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
)

type todayResponse struct {
	Date         string                    `json:"date"`
	Arrived      int32                     `json:"arrived"`
	Departed     int32                     `json:"departed"`
	Vacant       int32                     `json:"vacant"`
	Reservations []db.TodayReservationsRow `json:"reservations"`
	Cleaning     []db.TodayCleaningRow     `json:"cleaning"`
}

func todayRoutes(mux *http.ServeMux, q *db.Queries) {
	mux.HandleFunc("GET /api/today", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		today := todayJST()
		counts, err := q.TodayCounts(ctx, today)
		var reservations []db.TodayReservationsRow
		var cleaning []db.TodayCleaningRow
		if err == nil {
			reservations, err = q.TodayReservations(ctx, today)
		}
		if err == nil {
			cleaning, err = q.TodayCleaning(ctx, today)
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		reply(w, 200, todayResponse{
			Date:         today.Time.Format(time.DateOnly),
			Arrived:      counts.Arrived,
			Departed:     counts.Departed,
			Vacant:       counts.Vacant,
			Reservations: reservations,
			Cleaning:     cleaning,
		}, nil)
	})
}
