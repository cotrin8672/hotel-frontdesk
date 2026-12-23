package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/xuri/excelize/v2"
)

// shortcut: 現物受領後に施設のシート・セル対応と照合する。現在は架空様式のみ。
const sheet = "予約票（試用）"

var cells = []struct{ key, label, cell string }{
	{"reservation_no", "予約番号", "B2"}, {"booker_name", "予約者名", "B3"}, {"booker_kana", "フリガナ", "B4"},
	{"phone", "電話", "B5"}, {"email", "メール", "B6"}, {"check_in", "到着日", "B7"}, {"check_out", "出発日", "B8"},
	{"nights", "泊数", "B9"}, {"adults", "大人", "B10"}, {"children", "子ども", "B11"},
	{"room_type", "希望部屋タイプ", "B12"}, {"arrival_time", "到着予定", "B13"},
	{"parking", "駐車場", "B14"}, {"parking_count", "台数", "B15"},
	{"breakfast", "朝食", "B16"}, {"breakfast_count", "朝食人数", "B17"},
	{"dinner", "夕食", "B18"}, {"dinner_count", "夕食人数", "B19"}, {"notes", "備考", "B20"},
}

func sampleTemplate() (*bytes.Buffer, error) {
	f := excelize.NewFile()
	defer f.Close()
	format := "yyyy/mm/dd"
	date, err := f.NewStyle(&excelize.Style{CustomNumFmt: &format})
	if err != nil {
		return nil, err
	}
	wrap, err := f.NewStyle(&excelize.Style{Alignment: &excelize.Alignment{WrapText: true, Vertical: "top"}})
	if err != nil {
		return nil, err
	}
	if err := errors.Join(
		f.SetSheetName("Sheet1", sheet),
		f.SetCellStr(sheet, "A1", "予約票（架空様式）"),
		f.SetCellStr(sheet, "B1", "下書き・予約未確定"),
		f.SetColWidth(sheet, "A", "A", 25), f.SetColWidth(sheet, "B", "B", 62),
		f.SetCellStyle(sheet, "B7", "B8", date), f.SetCellStyle(sheet, "B20", "B20", wrap),
		f.SetRowHeight(sheet, 20, 120),
	); err != nil {
		return nil, err
	}
	for _, c := range cells {
		if err := f.SetCellStr(sheet, "A"+c.cell[1:], c.label); err != nil {
			return nil, err
		}
		if err := f.SetCellStr(sheet, c.cell, "{{"+c.key+"}}"); err != nil {
			return nil, err
		}
	}
	return f.WriteToBuffer()
}

func reservationExcel(template []byte, d db.Reservation, rooms []db.ListReservationRoomsRow) (*bytes.Buffer, error) {
	f, err := excelize.OpenReader(bytes.NewReader(template))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	values := draftFields(d)
	values["reservation_no"] = d.ReservationNo
	roomTypes := make([]string, 0, len(rooms))
	for _, room := range rooms {
		if room.RoomType != "" {
			roomTypes = append(roomTypes, room.RoomType)
		}
	}
	values["room_type"] = strings.Join(roomTypes, "、")
	if d.CheckIn.Valid && d.CheckOut.Valid {
		values["nights"] = strconv.FormatInt((d.CheckOut.Time.Unix()-d.CheckIn.Time.Unix())/86400, 10)
	}
	for _, c := range cells {
		marker, err := f.GetCellValue(sheet, c.cell)
		if err != nil || marker != "{{"+c.key+"}}" {
			return nil, fmt.Errorf("invalid template cell %s", c.cell)
		}
		v := values[c.key]
		switch {
		case v == "":
			err = f.SetCellStr(sheet, c.cell, "")
		case c.key == "check_in":
			err = f.SetCellValue(sheet, c.cell, d.CheckIn.Time)
		case c.key == "check_out":
			err = f.SetCellValue(sheet, c.cell, d.CheckOut.Time)
		case c.key == "parking" || c.key == "breakfast" || c.key == "dinner":
			err = f.SetCellStr(sheet, c.cell, map[string]string{"YES": "あり", "NO": "なし", "UNKNOWN": "未確認"}[v])
		case c.key == "adults" || c.key == "children" || c.key == "nights" || strings.HasSuffix(c.key, "_count"):
			var n int64
			n, err = strconv.ParseInt(v, 10, 64)
			if err == nil {
				err = f.SetCellInt(sheet, c.cell, n)
			}
		default:
			err = f.SetCellStr(sheet, c.cell, v)
		}
		if err != nil {
			return nil, err
		}
	}
	return f.WriteToBuffer()
}

func exportDraft(q *db.Queries) http.HandlerFunc {
	template, templateErr := sampleTemplate()
	return func(w http.ResponseWriter, r *http.Request) {
		var id pgtype.UUID
		if id.Scan(r.PathValue("id")) != nil {
			w.WriteHeader(404)
			return
		}
		d, err := q.GetReservation(r.Context(), id)
		if errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(404)
			return
		}
		if err != nil || templateErr != nil {
			w.WriteHeader(503)
			return
		}
		if strconv.Itoa(int(d.Version)) != r.URL.Query().Get("version") {
			sendReservation(r.Context(), w, 409, q, d)
			return
		}
		rooms, err := q.ListReservationRooms(r.Context(), id)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		file, err := reservationExcel(template.Bytes(), d, rooms)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", `attachment; filename="`+d.ReservationNo+`.xlsx"`)
		file.WriteTo(w)
	}
}
