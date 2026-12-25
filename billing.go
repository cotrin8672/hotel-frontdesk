package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/unicode/norm"
)

const maxCharge = int64(1<<31 - 1)

// calcCharge sums nightly rates for the reservation's rooms. Missing rates or mixed
// units/amounts make the result NULL so staff enter the charge manually.
func calcCharge(ctx context.Context, q *db.Queries, roomTypes []string, checkIn, checkOut pgtype.Date, adults, children pgtype.Int4) (pgtype.Int4, error) {
	if !checkIn.Valid || !checkOut.Valid || !checkOut.Time.After(checkIn.Time) || !adults.Valid || len(roomTypes) == 0 {
		return pgtype.Int4{}, nil
	}
	// Skip stays over 366 nights so a date typo does not expand huge night lists; staff can enter the charge manually.
	if checkOut.Time.Sub(checkIn.Time) > 366*24*time.Hour {
		return pgtype.Int4{}, nil
	}
	counts := map[string]int{}
	order := make([]string, 0, len(roomTypes))
	for _, t := range roomTypes {
		if t == "" {
			return pgtype.Int4{}, nil
		}
		if counts[t] == 0 {
			order = append(order, t)
		}
		counts[t]++
	}
	rates := make(map[string][]db.NightRatesRow, len(order))
	for _, t := range order {
		rows, err := q.NightRates(ctx, db.NightRatesParams{FromDate: checkIn, ToDate: checkOut, RoomType: t})
		if err != nil {
			return pgtype.Int4{}, err
		}
		if len(rows) == 0 {
			return pgtype.Int4{}, nil
		}
		rates[t] = rows
	}
	nights := len(rates[order[0]])
	for _, t := range order {
		if len(rates[t]) != nights {
			return pgtype.Int4{}, nil
		}
	}
	childrenCount := int64(0)
	if children.Valid {
		childrenCount = int64(children.Int32)
	}
	adultsCount := int64(adults.Int32)
	var total int64
	for i := 0; i < nights; i++ {
		unit := ""
		var personAmount int32
		var personChild int64
		personSet := false
		var roomNight int64
		for _, t := range order {
			row := rates[t][i]
			if !row.Found {
				return pgtype.Int4{}, nil
			}
			switch row.Unit {
			case "room":
				if unit == "person" {
					return pgtype.Int4{}, nil
				}
				unit = "room"
				roomNight += int64(counts[t]) * int64(row.Amount)
			case "person":
				if unit == "room" {
					return pgtype.Int4{}, nil
				}
				unit = "person"
				child := int64(row.Amount)
				if row.ChildAmount.Valid {
					child = int64(row.ChildAmount.Int32)
				}
				if !personSet {
					personAmount, personChild, personSet = row.Amount, child, true
				} else if row.Amount != personAmount || (childrenCount > 0 && child != personChild) {
					return pgtype.Int4{}, nil
				}
			default:
				return pgtype.Int4{}, nil
			}
		}
		switch unit {
		case "room":
			total += roomNight
		case "person":
			total += adultsCount*int64(personAmount) + childrenCount*personChild
		default:
			return pgtype.Int4{}, nil
		}
		if total > maxCharge {
			return pgtype.Int4{}, nil
		}
	}
	return pgtype.Int4{Int32: int32(total), Valid: true}, nil
}

func sameInt4(a, b pgtype.Int4) bool {
	return a.Valid == b.Valid && (!a.Valid || a.Int32 == b.Int32)
}

func luhnValid(digits string) bool {
	if len(digits) < 13 || len(digits) > 19 {
		return false
	}
	sum := 0
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if (len(digits)-1-i)%2 == 1 {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}

func cardNumberInReference(s string) bool {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	check := func() bool {
		for i := range tokens {
			total := 0
			for j := i; j < len(tokens); j++ {
				total += len(tokens[j])
				if total > 19 {
					break
				}
				if total >= 13 && luhnValid(strings.Join(tokens[i:j+1], "")) {
					return true
				}
			}
		}
		return false
	}
	for _, r := range norm.NFKC.String(s) {
		switch {
		case r >= '0' && r <= '9':
			cur.WriteRune(r)
		case r == '-' || unicode.IsSpace(r):
			flush()
		default:
			flush()
			if check() {
				return true
			}
			tokens = tokens[:0]
		}
	}
	flush()
	return check()
}

var (
	errInvalidMethod    = errors.New("invalid payment method")
	errPaymentUnchanged = errors.New("payment unchanged")
)

func changePayments(ctx context.Context, pool *pgxpool.Pool, id pgtype.UUID, version int32, actor int64, reason string, change func(ctx context.Context, q *db.Queries) error) (db.Reservation, error) {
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
		before, err := loadView(ctx, q, cur)
		if err != nil {
			return err
		}
		if err := change(ctx, q); err != nil {
			return err
		}
		next, err := q.SetReservationState(ctx, db.SetReservationStateParams{ID: id, State: cur.State})
		if err != nil {
			return err
		}
		after, err := loadView(ctx, q, next)
		if err != nil {
			return err
		}
		if err := recordHistory(ctx, q, actor, reason, &before, after); err != nil {
			return err
		}
		saved = next
		return nil
	})
	return saved, err
}

func billingRoutes(mux *http.ServeMux, pool *pgxpool.Pool) {
	pooled := db.New(pool)
	handleErr := func(w http.ResponseWriter, r *http.Request, id pgtype.UUID, err error) {
		var receiptErr *activeReceiptError
		if errors.As(err, &receiptErr) {
			reply(w, 422, map[string]string{"payment": "領収書 " + receiptErr.number + " を失効してから取り消してください"}, nil)
			return
		}
		if errors.Is(err, errInvalidMethod) {
			reply(w, 422, map[string]string{"method": "支払方法を選択してください"}, nil)
			return
		}
		if errors.Is(err, errPaymentUnchanged) {
			reply(w, 422, map[string]string{"payment": "この入金は確認済みか取消済みです。最新の内容を確認してください"}, nil)
			return
		}
		status := stateError(err)
		if status == 409 {
			if latest, loadErr := pooled.GetReservation(r.Context(), id); loadErr == nil {
				sendReservation(r.Context(), w, 409, pooled, latest)
				return
			}
		}
		w.WriteHeader(status)
	}
	form := func(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
		id, err := pgUUID(r.PathValue("id"))
		r.Body = http.MaxBytesReader(w, r.Body, 65536)
		if err != nil || r.ParseForm() != nil {
			w.WriteHeader(400)
			return pgtype.UUID{}, false
		}
		return id, true
	}
	versionOf := func(r *http.Request) (int32, bool) {
		version, err := parseInt32(r.PostForm.Get("version"))
		return version, err == nil && version >= 1
	}

	mux.HandleFunc("POST /api/reservations/{id}/payments", func(w http.ResponseWriter, r *http.Request) {
		id, ok := form(w, r)
		if !ok {
			return
		}
		problems := map[string]string{}
		version, ok := versionOf(r)
		if !ok {
			problems["version"] = "版が必要です"
		}
		amountInt, err := strconv.ParseInt(r.PostForm.Get("amount"), 10, 32)
		if err != nil || amountInt < 1 {
			problems["amount"] = "1以上の整数で入力してください"
		}
		paidOn, paidOK := fieldDate(r.PostForm.Get("paid_on"))
		if !paidOK || !paidOn.Valid {
			problems["paid_on"] = "日付を確認してください"
		}
		reference := strings.TrimSpace(r.PostForm.Get("reference"))
		if !utf8.ValidString(r.PostForm.Get("reference")) || strings.ContainsRune(reference, 0) || utf8.RuneCountInString(reference) > 100 {
			problems["reference"] = "100文字以内で入力してください"
		} else if cardNumberInReference(reference) {
			problems["reference"] = "カード番号は入力できません"
		}
		confirmedRaw := r.PostForm.Get("confirmed")
		if confirmedRaw != "true" && confirmedRaw != "false" {
			problems["confirmed"] = "true または false で入力してください"
		}
		if len(problems) != 0 {
			reply(w, 422, problems, nil)
			return
		}
		confirmed := confirmedRaw == "true"
		user := r.Context().Value(staffKey{}).(db.CurrentStaffRow)
		saved, err := changePayments(r.Context(), pool, id, version, user.ID, "入金を記録", func(ctx context.Context, q *db.Queries) error {
			n, err := q.AddPayment(ctx, db.AddPaymentParams{
				ReservationID: id, Amount: int32(amountInt), PaidOn: paidOn,
				Method: r.PostForm.Get("method"), Reference: reference, Actor: user.ID, Confirmed: confirmed,
			})
			if err != nil {
				return err
			}
			if n == 0 {
				return errInvalidMethod
			}
			return nil
		})
		if err != nil {
			handleErr(w, r, id, err)
			return
		}
		sendReservation(r.Context(), w, 200, pooled, saved)
	})

	paymentAction := func(action string, run func(ctx context.Context, q *db.Queries, r *http.Request, user db.CurrentStaffRow, id pgtype.UUID, pid int64, reason string) error, reasonOf func(r *http.Request) (string, string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			id, ok := form(w, r)
			if !ok {
				return
			}
			pid, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
			if err != nil || pid < 1 {
				w.WriteHeader(400)
				return
			}
			problems := map[string]string{}
			version, ok := versionOf(r)
			if !ok {
				problems["version"] = "版が必要です"
			}
			reason := ""
			if reasonOf != nil {
				var reasonProblem string
				reason, reasonProblem = reasonOf(r)
				if reasonProblem != "" {
					problems["reason"] = reasonProblem
				}
			}
			if len(problems) != 0 {
				reply(w, 422, problems, nil)
				return
			}
			user := r.Context().Value(staffKey{}).(db.CurrentStaffRow)
			histReason := map[string]string{"confirm": "入金を確認", "void": "入金を取消"}[action]
			if action == "void" && reason != "" {
				histReason += "：" + reason
			}
			saved, err := changePayments(r.Context(), pool, id, version, user.ID, histReason, func(ctx context.Context, q *db.Queries) error {
				return run(ctx, q, r, user, id, pid, reason)
			})
			if err != nil {
				handleErr(w, r, id, err)
				return
			}
			sendReservation(r.Context(), w, 200, pooled, saved)
		}
	}

	mux.HandleFunc("POST /api/reservations/{id}/payments/{pid}/confirm", paymentAction("confirm", func(ctx context.Context, q *db.Queries, r *http.Request, user db.CurrentStaffRow, id pgtype.UUID, pid int64, _ string) error {
		n, err := q.ConfirmPayment(ctx, db.ConfirmPaymentParams{Actor: user.ID, ID: pid, ReservationID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return errPaymentUnchanged
		}
		return nil
	}, nil))

	mux.HandleFunc("POST /api/reservations/{id}/payments/{pid}/void", paymentAction("void", func(ctx context.Context, q *db.Queries, r *http.Request, user db.CurrentStaffRow, id pgtype.UUID, pid int64, reason string) error {
		number, err := q.ActiveReceiptNumber(ctx, pid)
		if err == nil {
			return &activeReceiptError{number: number}
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		n, err := q.VoidPayment(ctx, db.VoidPaymentParams{Actor: user.ID, Reason: reason, ID: pid, ReservationID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return errPaymentUnchanged
		}
		return nil
	}, func(r *http.Request) (string, string) {
		raw := r.PostForm.Get("reason")
		reason := strings.TrimSpace(raw)
		if !utf8.ValidString(raw) || strings.ContainsRune(reason, 0) || utf8.RuneCountInString(reason) > 200 {
			return "", "200文字以内で入力してください"
		}
		if cardNumberInReference(reason) {
			return "", "カード番号は入力できません"
		}
		return reason, ""
	}))
}
