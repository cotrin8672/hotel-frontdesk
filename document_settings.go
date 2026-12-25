package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/text/unicode/norm"
)

type taxCategory struct {
	Name    string `json:"name"`
	Rate    *int   `json:"rate"`
	Reduced bool   `json:"reduced"`
}

type documentSettingsView struct {
	ID                int64         `json:"id"`
	Enabled           bool          `json:"enabled"`
	FacilityName      string        `json:"facility_name"`
	IssuerName        string        `json:"issuer_name"`
	Address           string        `json:"address"`
	Phone             string        `json:"phone"`
	Invoice           bool          `json:"invoice"`
	RegistrationNo    string        `json:"registration_no"`
	RegistrationFrom  *string       `json:"registration_from"`
	RegistrationUntil *string       `json:"registration_until"`
	TaxCategories     []taxCategory `json:"tax_categories"`
	Rounding          string        `json:"rounding"`
	Honorific         string        `json:"honorific"`
	ReceiptNote       string        `json:"receipt_note"`
	ReceiptPrefix     string        `json:"receipt_prefix"`
	CertificatePrefix string        `json:"certificate_prefix"`
	CertificateText   string        `json:"certificate_text"`
	Design            string        `json:"design"`
	IssueRole         string        `json:"issue_role"`
	VoidRole          string        `json:"void_role"`
}

func viewDocumentSettings(s db.DocumentSetting) (documentSettingsView, error) {
	v := documentSettingsView{
		ID:                s.ID,
		Enabled:           s.Enabled,
		FacilityName:      s.FacilityName,
		IssuerName:        s.IssuerName,
		Address:           s.Address,
		Phone:             s.Phone,
		Invoice:           s.Invoice,
		RegistrationNo:    s.RegistrationNo,
		TaxCategories:     []taxCategory{},
		Rounding:          s.Rounding,
		Honorific:         s.Honorific,
		ReceiptNote:       s.ReceiptNote,
		ReceiptPrefix:     s.ReceiptPrefix,
		CertificatePrefix: s.CertificatePrefix,
		CertificateText:   s.CertificateText,
		Design:            s.Design,
		IssueRole:         s.IssueRole,
		VoidRole:          s.VoidRole,
	}
	if s.RegistrationFrom.Valid {
		d := s.RegistrationFrom.Time.Format("2006-01-02")
		v.RegistrationFrom = &d
	}
	if s.RegistrationUntil.Valid {
		d := s.RegistrationUntil.Time.Format("2006-01-02")
		v.RegistrationUntil = &d
	}
	if len(s.TaxCategories) > 0 {
		var cats []taxCategory
		if err := json.Unmarshal(s.TaxCategories, &cats); err != nil {
			return documentSettingsView{}, err
		}
		if cats != nil {
			v.TaxCategories = cats
		}
	}
	return v, nil
}

func documentSettingsRoutes(mux *http.ServeMux, q *db.Queries) {
	mux.HandleFunc("GET /api/documents/settings", func(w http.ResponseWriter, r *http.Request) {
		s, err := q.CurrentDocumentSettings(r.Context())
		if err != nil {
			reply(w, 200, nil, err)
			return
		}
		v, err := viewDocumentSettings(s)
		reply(w, 200, v, err)
	})

	mux.HandleFunc("POST /api/documents/settings", func(w http.ResponseWriter, r *http.Request) {
		user := r.Context().Value(staffKey{}).(db.CurrentStaffRow)
		if user.Role != "admin" {
			w.WriteHeader(403)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 32768)
		if r.ParseForm() != nil {
			w.WriteHeader(400)
			return
		}
		ctx := r.Context()
		current, err := q.CurrentDocumentSettings(ctx)
		if err != nil {
			reply(w, 200, nil, err)
			return
		}
		if id, err := strconv.ParseInt(r.PostForm.Get("id"), 10, 64); err != nil || id != current.ID {
			v, err := viewDocumentSettings(current)
			reply(w, 409, v, err)
			return
		}
		params, problems := parseDocumentSettings(r.PostForm)
		if len(problems) > 0 {
			reply(w, 422, problems, nil)
			return
		}
		params.CreatedBy = pgtype.Int8{Int64: user.ID, Valid: true}
		created, err := q.AddDocumentSettings(ctx, params)
		if err != nil {
			reply(w, 200, nil, err)
			return
		}
		v, err := viewDocumentSettings(created)
		reply(w, 200, v, err)
	})
}

var (
	registrationPattern = regexp.MustCompile(`^T[0-9]{13}$`)
	prefixPattern       = regexp.MustCompile(`^[A-Za-z0-9-]{1,10}$`)
)

func parseDocumentSettings(f url.Values) (db.AddDocumentSettingsParams, map[string]string) {
	problems := map[string]string{}
	var p db.AddDocumentSettingsParams

	text := func(key string, min, max int) string {
		raw := f.Get(key)
		if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
			problems[key] = "文字の形式を確認してください"
			return ""
		}
		v := strings.TrimSpace(raw)
		n := utf8.RuneCountInString(v)
		if n < min || n > max {
			problems[key] = "文字数を確認してください"
		}
		return v
	}
	flag := func(key string) bool {
		switch f.Get(key) {
		case "true", "on", "1":
			return true
		}
		return false
	}

	p.Enabled = flag("enabled")
	p.Invoice = flag("invoice")
	p.FacilityName = text("facility_name", 0, 100)
	p.IssuerName = text("issuer_name", 0, 100)
	p.Address = text("address", 0, 200)
	p.Phone = text("phone", 0, 40)

	rawReg := f.Get("registration_no")
	if !utf8.ValidString(rawReg) || strings.ContainsRune(rawReg, 0) {
		problems["registration_no"] = "文字の形式を確認してください"
	} else {
		reg := strings.ToUpper(norm.NFKC.String(strings.TrimSpace(rawReg)))
		if reg != "" && !registrationPattern.MatchString(reg) {
			problems["registration_no"] = "登録番号はTと数字13桁で入力してください"
		}
		p.RegistrationNo = reg
	}

	date := func(key string) pgtype.Date {
		d, ok := fieldDate(f.Get(key))
		if !ok {
			problems[key] = "日付を確認してください"
		}
		return d
	}
	p.RegistrationFrom = date("registration_from")
	p.RegistrationUntil = date("registration_until")
	if p.RegistrationFrom.Valid && p.RegistrationUntil.Valid && !p.RegistrationUntil.Time.After(p.RegistrationFrom.Time) {
		problems["registration_until"] = "終了日は開始日より後にしてください"
	}

	rawTax := f.Get("tax_categories")
	if !utf8.ValidString(rawTax) || strings.ContainsRune(rawTax, 0) {
		problems["tax_categories"] = "税区分の形式を確認してください"
	} else {
		var cats []taxCategory
		if err := json.Unmarshal([]byte(rawTax), &cats); err != nil {
			problems["tax_categories"] = "税区分の形式を確認してください"
		} else {
			if len(cats) < 1 || len(cats) > 10 {
				problems["tax_categories"] = "税区分は1〜10件で入力してください"
			}
			seen := map[string]bool{}
			for i := range cats {
				name := strings.TrimSpace(cats[i].Name)
				cats[i].Name = name
				n := utf8.RuneCountInString(name)
				if n < 1 || n > 40 || strings.ContainsRune(name, 0) {
					problems["tax_categories"] = "税区分の名前は1〜40文字で入力してください"
					break
				}
				if seen[name] {
					problems["tax_categories"] = "税区分の名前が重複しています"
					break
				}
				seen[name] = true
				if cats[i].Rate != nil {
					if *cats[i].Rate < 0 || *cats[i].Rate > 100 {
						problems["tax_categories"] = "税率は0〜100の整数で入力してください"
						break
					}
				} else if cats[i].Reduced {
					problems["tax_categories"] = "税率がない区分は軽減税率にできません"
					break
				}
			}
			if _, ok := problems["tax_categories"]; !ok {
				b, err := json.Marshal(cats)
				if err != nil {
					problems["tax_categories"] = "税区分の形式を確認してください"
				} else {
					p.TaxCategories = b
				}
			}
		}
	}

	if raw := f.Get("rounding"); !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		problems["rounding"] = "文字の形式を確認してください"
	} else {
		raw = strings.TrimSpace(raw)
		if raw != "floor" && raw != "round" && raw != "ceil" {
			problems["rounding"] = "端数処理は切り捨て・四捨五入・切り上げのいずれかを選択してください"
		}
		p.Rounding = raw
	}
	p.Honorific = text("honorific", 1, 10)
	p.ReceiptNote = text("receipt_note", 1, 100)

	prefix := func(key string) string {
		raw := f.Get(key)
		if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) || !prefixPattern.MatchString(raw) {
			problems[key] = "接頭辞は半角英数字とハイフンの1〜10文字で入力してください"
			return raw
		}
		return raw
	}
	p.ReceiptPrefix = prefix("receipt_prefix")
	p.CertificatePrefix = prefix("certificate_prefix")
	if _, bad1 := problems["receipt_prefix"]; !bad1 {
		if _, bad2 := problems["certificate_prefix"]; !bad2 && p.ReceiptPrefix == p.CertificatePrefix {
			problems["certificate_prefix"] = "接頭辞は領収書と証明書で別にしてください"
		}
	}

	p.CertificateText = text("certificate_text", 1, 500)

	choice := func(key string, allowed ...string) string {
		v := strings.TrimSpace(f.Get(key))
		for _, a := range allowed {
			if v == a {
				return v
			}
		}
		problems[key] = "選択肢を確認してください"
		return v
	}
	p.Design = choice("design", "classic", "japanese", "contemporary")
	p.IssueRole = choice("issue_role", "staff", "admin")
	p.VoidRole = choice("void_role", "staff", "admin")

	if p.Enabled {
		if p.FacilityName == "" {
			problems["facility_name"] = "施設名を入力してください"
		}
		if p.IssuerName == "" {
			problems["issuer_name"] = "発行者名を入力してください"
		}
		if p.Address == "" {
			problems["address"] = "住所を入力してください"
		}
	}
	if p.Enabled && p.Invoice && p.RegistrationNo == "" {
		problems["registration_no"] = "登録番号を入力してください"
	}
	return p, problems
}
