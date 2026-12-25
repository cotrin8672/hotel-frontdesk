package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	errDocNotAllowed    = errors.New("document role not allowed")
	errDocDisabled      = errors.New("document issue disabled")
	errDocSettingsShift = errors.New("document settings changed")
	errDocInvalid       = errors.New("document input invalid")
	errDocRender        = errors.New("document render failed")
	errDocUnavailable   = errors.New("document unavailable")
)

type activeReceiptError struct {
	number string
}

func (e *activeReceiptError) Error() string { return "receipt " + e.number + " is active" }

func docDate(t time.Time) string {
	return fmt.Sprintf("%d年%d月%d日", t.Year(), int(t.Month()), t.Day())
}

func docDateKey(t time.Time) string { return t.Format("2006-01-02") }

func sameDocumentContent(storedData []byte, cand documentData) (bool, error) {
	var stored map[string]any
	if err := json.Unmarshal(storedData, &stored); err != nil {
		return false, err
	}
	raw, err := json.Marshal(cand)
	if err != nil {
		return false, err
	}
	var fresh map[string]any
	if err := json.Unmarshal(raw, &fresh); err != nil {
		return false, err
	}
	delete(stored, "number")
	delete(stored, "issued_on")
	delete(fresh, "number")
	delete(fresh, "issued_on")
	return reflect.DeepEqual(stored, fresh), nil
}

func documentText(raw string, min, max int) (string, bool) {
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return "", false
	}
	v := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(v)
	if n < min || n > max {
		return v, false
	}
	return v, true
}

func taxTotals(lines []taxLine, rounding string) []taxTotal {
	type group struct {
		amount  int64
		reduced bool
	}
	groups := map[int]*group{}
	for _, l := range lines {
		k := -1
		if l.Rate != nil {
			k = *l.Rate
		}
		g := groups[k]
		if g == nil {
			g = &group{}
			groups[k] = g
		}
		g.amount += l.Amount
		if l.Reduced {
			g.reduced = true
		}
	}
	totals := make([]taxTotal, 0, len(groups))
	for k, g := range groups {
		var tax int64
		if k > 0 && g.amount > 0 {
			num := g.amount * int64(k)
			den := int64(100 + k)
			switch rounding {
			case "ceil":
				tax = (num + den - 1) / den
			case "round":
				tax = (2*num + den) / (2 * den)
			default:
				tax = num / den
			}
		}
		var rate *int
		if k >= 0 {
			v := k
			rate = &v
		}
		totals = append(totals, taxTotal{Rate: rate, Reduced: g.reduced, Amount: g.amount, Tax: tax})
	}
	sort.SliceStable(totals, func(i, j int) bool {
		ri, rj := totals[i].Rate, totals[j].Rate
		if ri == nil {
			return false
		}
		if rj == nil {
			return true
		}
		return *ri > *rj
	})
	return totals
}

func parseTaxCategories(s db.DocumentSetting) (map[string]taxCategory, error) {
	cats := map[string]taxCategory{}
	if len(s.TaxCategories) == 0 {
		return cats, nil
	}
	var list []taxCategory
	if err := json.Unmarshal(s.TaxCategories, &list); err != nil {
		return nil, err
	}
	for _, c := range list {
		cats[strings.TrimSpace(c.Name)] = c
	}
	return cats, nil
}

func inRegistrationPeriod(s db.DocumentSetting, day string) bool {
	if s.RegistrationFrom.Valid && day < docDateKey(s.RegistrationFrom.Time) {
		return false
	}
	if s.RegistrationUntil.Valid && day > docDateKey(s.RegistrationUntil.Time) {
		return false
	}
	return true
}

func stayPeriodOf(cur db.Reservation) string {
	if !cur.CheckIn.Valid || !cur.CheckOut.Valid {
		return ""
	}
	return docDate(cur.CheckIn.Time) + "〜" + docDate(cur.CheckOut.Time)
}

func documentTarget(kind string, f url.Values) (int64, bool) {
	key := ""
	switch kind {
	case "receipt":
		key = "payment_id"
	case "certificate":
		key = "guest_id"
	default:
		return 0, false
	}
	v, err := strconv.ParseInt(f.Get(key), 10, 64)
	if err != nil || v < 1 {
		return 0, false
	}
	return v, true
}

func buildDocument(ctx context.Context, q *db.Queries, cur db.Reservation, s db.DocumentSetting, f url.Values) (documentData, int64, map[string]string, error) {
	problems := map[string]string{}
	kind := strings.TrimSpace(f.Get("kind"))

	design := strings.TrimSpace(f.Get("design"))
	if design == "" {
		design = s.Design
	} else if design != "classic" && design != "japanese" && design != "contemporary" {
		problems["design"] = "デザインを選択してください"
	}

	data := documentData{
		Kind:      kind,
		Design:    design,
		IssuedOn:  docDate(todayJST().Time),
		Honorific: s.Honorific,
		Facility:  s.FacilityName,
		Issuer:    s.IssuerName,
		Address:   s.Address,
		Phone:     s.Phone,
	}

	switch kind {
	case "receipt":
		pid, err := strconv.ParseInt(f.Get("payment_id"), 10, 64)
		if err != nil || pid < 1 {
			problems["payment"] = "入金を選択してください"
			return data, 0, problems, nil
		}
		pay, err := q.GetPayment(ctx, db.GetPaymentParams{ID: pid, ReservationID: cur.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			problems["payment"] = "入金を確認してください"
			return data, pid, problems, nil
		}
		if err != nil {
			return data, pid, nil, err
		}
		if !pay.Confirmed || pay.Voided {
			problems["payment"] = "確認済みで未取消の入金を選択してください"
			return data, pid, problems, nil
		}

		recipient, ok := documentText(f.Get("recipient"), 1, 100)
		if !ok {
			problems["recipient"] = "宛名は1〜100文字で入力してください"
		}
		data.Recipient = recipient

		if raw := f.Get("note"); raw == "" {
			data.Note = s.ReceiptNote
		} else {
			note, ok := documentText(raw, 1, 100)
			if !ok {
				problems["note"] = "但し書きは1〜100文字で入力してください"
			}
			data.Note = note
		}

		data.Amount = int64(pay.Amount)
		data.PaidOn = docDate(pay.PaidOn.Time)
		data.StayPeriod = stayPeriodOf(cur)
		data.Invoice = s.Invoice

		if s.Invoice {
			data.RegistrationNo = s.RegistrationNo
			day := ""
			if cur.CheckOut.Valid {
				day = docDateKey(cur.CheckOut.Time)
			} else if pay.PaidOn.Valid {
				day = docDateKey(pay.PaidOn.Time)
			}
			if day != "" && !inRegistrationPeriod(s, day) {
				problems["registration"] = "登録番号の適用期間外です"
			}

			cats, err := parseTaxCategories(s)
			if err != nil {
				return data, pid, nil, err
			}
			var rawLines []struct {
				Name   string `json:"name"`
				Amount int64  `json:"amount"`
			}
			if err := json.Unmarshal([]byte(f.Get("lines")), &rawLines); err != nil || len(rawLines) == 0 {
				problems["lines"] = "内訳を確認してください"
			} else {
				lines := make([]taxLine, 0, len(rawLines))
				var sum int64
				linesOK := true
				for _, rl := range rawLines {
					name := strings.TrimSpace(rl.Name)
					cat, found := cats[name]
					if !found {
						problems["lines"] = "内訳の税区分を確認してください"
						linesOK = false
						break
					}
					if rl.Amount < 1 {
						problems["lines"] = "内訳の金額は1以上で入力してください"
						linesOK = false
						break
					}
					if rl.Amount > data.Amount {
						// Reject any line above the total so int64 addition cannot overflow.
						problems["lines"] = "内訳の合計が入金額と一致しません"
						linesOK = false
						break
					}
					lines = append(lines, taxLine{Name: cat.Name, Rate: cat.Rate, Reduced: cat.Reduced, Amount: rl.Amount})
					sum += rl.Amount
				}
				if linesOK {
					if sum != data.Amount {
						problems["lines"] = "内訳の合計が入金額と一致しません"
					} else {
						data.Lines = lines
						data.Totals = taxTotals(lines, s.Rounding)
					}
				}
			}
		}
		return data, pid, problems, nil

	case "certificate":
		gid, err := strconv.ParseInt(f.Get("guest_id"), 10, 64)
		gidOK := err == nil && gid >= 1
		if !gidOK {
			problems["guest"] = "宿泊者を選択してください"
		}
		if cur.State != "completed" || !cur.ActualCheckIn.Valid || !cur.ActualCheckOut.Valid {
			problems["reservation"] = "チェックアウト後に発行できます"
		}
		if !gidOK {
			return data, 0, problems, nil
		}
		guest, err := q.GetGuest(ctx, db.GetGuestParams{ID: gid, ReservationID: cur.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			problems["guest"] = "宿泊者を確認してください"
			return data, gid, problems, nil
		}
		if err != nil {
			return data, gid, nil, err
		}
		data.Recipient = guest.Name
		data.CheckIn = docDate(cur.ActualCheckIn.Time)
		data.CheckOut = docDate(cur.ActualCheckOut.Time)
		data.Text = s.CertificateText
		return data, gid, problems, nil

	default:
		problems["kind"] = "帳票の種類を確認してください"
		return data, 0, problems, nil
	}
}

func docForm(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	id, err := pgUUID(r.PathValue("id"))
	r.Body = http.MaxBytesReader(w, r.Body, 65536)
	if err != nil || r.ParseForm() != nil {
		w.WriteHeader(400)
		return pgtype.UUID{}, false
	}
	return id, true
}

func documentRoutes(mux *http.ServeMux, pool *pgxpool.Pool) {
	pooled := db.New(pool)

	handleErr := func(w http.ResponseWriter, r *http.Request, id pgtype.UUID, err error) {
		switch {
		case errors.Is(err, errDocNotAllowed):
			w.WriteHeader(403)
		case errors.Is(err, errDocDisabled):
			reply(w, 422, map[string]string{"settings": "帳票設定で正式発行が有効になっていません"}, nil)
		case errors.Is(err, errDocSettingsShift):
			reply(w, 422, map[string]string{"settings": "帳票設定が変わりました。見本を確認し直してください"}, nil)
		case errors.Is(err, errDocUnavailable):
			reply(w, 422, map[string]string{"document": "対象の帳票が見つからないか、すでに失効しています"}, nil)
		case errors.Is(err, errDocumentOverflow):
			reply(w, 422, map[string]string{"recipient": "文字が枠に収まりません。短くしてください"}, nil)
		case errors.Is(err, errDocRender):
			w.WriteHeader(503)
		case errors.Is(err, errDocInvalid):
			w.WriteHeader(422)
		default:
			status := stateError(err)
			if status == 409 {
				if latest, loadErr := pooled.GetReservation(r.Context(), id); loadErr == nil {
					sendReservation(r.Context(), w, 409, pooled, latest)
					return
				}
			}
			w.WriteHeader(status)
		}
	}

	mux.HandleFunc("POST /api/reservations/{id}/documents/preview", func(w http.ResponseWriter, r *http.Request) {
		id, ok := docForm(w, r)
		if !ok {
			return
		}
		ctx := r.Context()
		q := pooled
		cur, err := q.GetReservation(ctx, id)
		if err != nil {
			handleErr(w, r, id, err)
			return
		}
		s, err := q.CurrentDocumentSettings(ctx)
		if err != nil {
			handleErr(w, r, id, err)
			return
		}
		data, _, problems, err := buildDocument(ctx, q, cur, s, r.PostForm)
		if err != nil {
			handleErr(w, r, id, err)
			return
		}
		if len(problems) > 0 {
			reply(w, 422, problems, nil)
			return
		}
		data.Number = ""
		pdf, err := renderDocument(ctx, data)
		if errors.Is(err, errDocumentOverflow) {
			reply(w, 422, map[string]string{"recipient": "文字が枠に収まりません。短くしてください"}, nil)
			return
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(200)
		w.Write(pdf)
	})

	mux.HandleFunc("POST /api/reservations/{id}/documents", func(w http.ResponseWriter, r *http.Request) {
		id, ok := docForm(w, r)
		if !ok {
			return
		}
		ctx := r.Context()
		user := ctx.Value(staffKey{}).(db.CurrentStaffRow)
		version, err := strconv.ParseInt(r.PostForm.Get("version"), 10, 32)
		if err != nil || version < 1 {
			reply(w, 422, map[string]string{"version": "版が必要です"}, nil)
			return
		}
		settingsID, _ := strconv.ParseInt(r.PostForm.Get("settings_id"), 10, 64)
		var saved db.Reservation
		var problems map[string]string
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			q := db.New(tx)
			cur, err := q.GetReservationForUpdate(ctx, id)
			if errors.Is(err, pgx.ErrNoRows) {
				return errNotFound
			}
			if err != nil {
				return err
			}
			s, err := q.CurrentDocumentSettings(ctx)
			if err != nil {
				return err
			}
			if s.IssueRole == "admin" && user.Role != "admin" {
				return errDocNotAllowed
			}
			if !s.Enabled {
				return errDocDisabled
			}

			kind := strings.TrimSpace(r.PostForm.Get("kind"))
			if target, ok := documentTarget(kind, r.PostForm); ok {
				active, err := q.ActiveDocument(ctx, db.ActiveDocumentParams{Kind: kind, Target: target})
				if err == nil {
					cand, _, candProblems, err := buildDocument(ctx, q, cur, s, r.PostForm)
					if err != nil {
						return err
					}
					if len(candProblems) > 0 {
						problems = candProblems
						return errDocInvalid
					}
					same, err := sameDocumentContent(active.Data, cand)
					if err != nil {
						return err
					}
					if same {
						saved = cur
						return nil
					}
					return errConflict
				}
				if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}

			if cur.Version != int32(version) {
				return errConflict
			}
			if settingsID != s.ID {
				return errDocSettingsShift
			}

			data, target, candProblems, err := buildDocument(ctx, q, cur, s, r.PostForm)
			if err != nil {
				return err
			}
			if len(candProblems) > 0 {
				problems = candProblems
				return errDocInvalid
			}

			now := todayJST()
			year := int32(now.Time.Year())
			seq, err := q.NextDocumentNumber(ctx, db.NextDocumentNumberParams{Kind: kind, Year: year})
			if err != nil {
				return err
			}
			prefix := s.ReceiptPrefix
			if kind == "certificate" {
				prefix = s.CertificatePrefix
			}
			number := fmt.Sprintf("%s%d-%05d", prefix, year, seq)
			data.Number = number

			var replaces pgtype.Int8
			if lastID, err := q.LastVoidedDocument(ctx, db.LastVoidedDocumentParams{Kind: kind, Target: target}); err == nil {
				replaces = pgtype.Int8{Int64: lastID, Valid: true}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}

			pdf, err := renderDocument(ctx, data)
			if errors.Is(err, errDocumentOverflow) {
				return errDocumentOverflow
			}
			if err != nil {
				return errDocRender
			}
			payload, err := json.Marshal(data)
			if err != nil {
				return err
			}

			before, err := loadView(ctx, q, cur)
			if err != nil {
				return err
			}
			params := db.AddDocumentParams{
				Kind: kind, Number: number, ReservationID: cur.ID, Recipient: data.Recipient,
				SettingsID: s.ID, Data: payload, Pdf: pdf, IssuedBy: user.ID, ReplacesID: replaces,
			}
			if kind == "receipt" {
				params.PaymentID = pgtype.Int8{Int64: target, Valid: true}
			} else {
				params.GuestID = pgtype.Int8{Int64: target, Valid: true}
			}
			if _, err := q.AddDocument(ctx, params); err != nil {
				return err
			}
			next, err := q.SetReservationState(ctx, db.SetReservationStateParams{ID: cur.ID, State: cur.State})
			if err != nil {
				return err
			}
			after, err := loadView(ctx, q, next)
			if err != nil {
				return err
			}
			title := "領収書"
			if kind == "certificate" {
				title = "宿泊証明書"
			}
			if err := recordHistory(ctx, q, user.ID, title+"を発行："+number, &before, after); err != nil {
				return err
			}
			saved = next
			return nil
		})
		if err != nil {
			if errors.Is(err, errDocInvalid) && len(problems) > 0 {
				reply(w, 422, problems, nil)
				return
			}
			handleErr(w, r, id, err)
			return
		}
		sendReservation(ctx, w, 200, pooled, saved)
	})

	mux.HandleFunc("POST /api/reservations/{id}/documents/{did}/void", func(w http.ResponseWriter, r *http.Request) {
		id, ok := docForm(w, r)
		if !ok {
			return
		}
		did, err := strconv.ParseInt(r.PathValue("did"), 10, 64)
		if err != nil || did < 1 {
			w.WriteHeader(404)
			return
		}
		ctx := r.Context()
		user := ctx.Value(staffKey{}).(db.CurrentStaffRow)
		problems := map[string]string{}
		version, err := strconv.ParseInt(r.PostForm.Get("version"), 10, 32)
		if err != nil || version < 1 {
			problems["version"] = "版が必要です"
		}
		reason, ok := documentText(r.PostForm.Get("reason"), 1, 200)
		if !ok {
			problems["reason"] = "理由は1〜200文字で入力してください"
		}
		if len(problems) > 0 {
			reply(w, 422, problems, nil)
			return
		}
		var saved db.Reservation
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			q := db.New(tx)
			cur, err := q.GetReservationForUpdate(ctx, id)
			if errors.Is(err, pgx.ErrNoRows) {
				return errNotFound
			}
			if err != nil {
				return err
			}
			s, err := q.CurrentDocumentSettings(ctx)
			if err != nil {
				return err
			}
			if s.VoidRole == "admin" && user.Role != "admin" {
				return errDocNotAllowed
			}
			if cur.Version != int32(version) {
				return errConflict
			}
			docs, err := q.ListDocuments(ctx, cur.ID)
			if err != nil {
				return err
			}
			var target *db.ListDocumentsRow
			for i := range docs {
				if docs[i].ID == did {
					target = &docs[i]
					break
				}
			}
			if target == nil || target.Voided {
				return errDocUnavailable
			}
			before, err := loadView(ctx, q, cur)
			if err != nil {
				return err
			}
			n, err := q.VoidDocument(ctx, db.VoidDocumentParams{Actor: user.ID, Reason: reason, ID: did, ReservationID: cur.ID})
			if err != nil {
				return err
			}
			if n == 0 {
				return errDocUnavailable
			}
			next, err := q.SetReservationState(ctx, db.SetReservationStateParams{ID: cur.ID, State: cur.State})
			if err != nil {
				return err
			}
			after, err := loadView(ctx, q, next)
			if err != nil {
				return err
			}
			title := "領収書"
			if target.Kind == "certificate" {
				title = "宿泊証明書"
			}
			hist := fmt.Sprintf("%sを失効：%s（%s）", title, target.Number, reason)
			if err := recordHistory(ctx, q, user.ID, hist, &before, after); err != nil {
				return err
			}
			saved = next
			return nil
		})
		if err != nil {
			handleErr(w, r, id, err)
			return
		}
		sendReservation(ctx, w, 200, pooled, saved)
	})

	mux.HandleFunc("GET /api/documents/{id}/pdf", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			w.WriteHeader(404)
			return
		}
		doc, err := pooled.DocumentPDF(r.Context(), id)
		if errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(404)
			return
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s.pdf"`, doc.Number))
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(200)
		w.Write(doc.Pdf)
	})
}
