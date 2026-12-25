package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

var amendPeriodKeys = []string{"booker_name", "booker_kana", "phone", "email", "check_in", "adults", "children", "arrival_time"}

const amendReasonProblem = "変更理由は200文字以内で入力してください"
const stayLockedProblem = "宿泊中は変更できません"

func amendProblems(before reservationView, fields url.Values, rooms []roomInput) map[string]string {
	problems := map[string]string{}
	rawReason := fields.Get("reason")
	reason := strings.TrimSpace(rawReason)
	if reason != "" && (!utf8.ValidString(rawReason) || strings.ContainsRune(rawReason, 0) || utf8.RuneCountInString(reason) > 200) {
		problems["reason"] = amendReasonProblem
	}
	if before.State == "staying" {
		values := draftFields(before.Reservation)
		for _, k := range amendPeriodKeys {
			if strings.TrimSpace(fields.Get(k)) != values[k] {
				problems[k] = stayLockedProblem
			}
		}
		if fields.Has("check_out") {
			next := strings.TrimSpace(fields.Get("check_out"))
			if next != values["check_out"] {
				if d, ok := fieldDate(next); ok && d.Valid && !d.Time.After(todayJST().Time) {
					problems["check_out"] = "今日より後の日付にしてください。今日出発する場合はチェックアウトしてください"
				}
			}
		}
		if fields.Has("rooms") && !sameRoomPlan(before.Rooms, rooms) {
			problems["rooms"] = "宿泊中は部屋の構成を変更できません"
		}
	}
	return problems
}

func sameRoomPlan(before []db.ListReservationRoomsRow, rooms []roomInput) bool {
	if len(before) != len(rooms) {
		return false
	}
	for i, rr := range before {
		if rr.ID != rooms[i].ID || rr.RoomType != rooms[i].RoomType {
			return false
		}
	}
	return true
}

func roomTaken(err error) bool {
	var pgErr *pgconn.PgError
	errors.As(err, &pgErr)
	return pgErr != nil && (pgErr.Code == "23P01" || pgErr.Code == "40P01")
}

func sameDate(a, b pgtype.Date) bool {
	return a.Valid == b.Valid && (!a.Valid || a.Time.Equal(b.Time))
}

func adjustStays(ctx context.Context, q *db.Queries, next db.Reservation, actor db.CurrentStaffRow) (map[string]string, error) {
	view, err := loadView(ctx, q, next)
	if err != nil {
		return nil, err
	}
	if missing := missingFields(next, view.Rooms); len(missing) != 0 {
		return map[string]string{"missing": "確定後も必要な項目です：" + strings.Join(missing, "、")}, nil
	}
	counts := guestCounts(view.Guests)
	assigned := []db.ListReservationRoomsRow{}
	unassigned := []db.ListReservationRoomsRow{}
	for _, rr := range view.Rooms {
		if rr.RoomID.Valid && rr.StayID.Valid {
			assigned = append(assigned, rr)
		} else {
			unassigned = append(unassigned, rr)
		}
	}
	sort.Slice(assigned, func(i, j int) bool { return assigned[i].RoomID.Int64 < assigned[j].RoomID.Int64 })
	sort.Slice(unassigned, func(i, j int) bool { return unassigned[i].ID < unassigned[j].ID })
	total := int64(0)
	for _, rr := range assigned {
		room, err := q.GetRoom(ctx, rr.RoomID.Int64)
		if errors.Is(err, pgx.ErrNoRows) {
			return map[string]string{"rooms": "割り当てた部屋が見つかりません"}, nil
		}
		if err != nil {
			return nil, err
		}
		starts := next.CheckIn
		if next.State == "staying" && rr.StartsOn.Valid {
			starts = rr.StartsOn
		}
		ends := next.CheckOut
		if !roomFits(room, starts.Time, ends.Time, counts[rr.ID]) {
			return map[string]string{"rooms": rr.Number.String + "は変更後の日程で利用できません（他の予約・休止・利用期間と重なっています）。先に部屋を移動するか、日程を見直してください"}, nil
		}
		if !sameDate(starts, rr.StartsOn) || !sameDate(ends, rr.EndsOn) {
			if _, err := q.SetStayPeriod(ctx, db.SetStayPeriodParams{ID: rr.StayID.Int64, StartsOn: starts, EndsOn: ends}); err != nil {
				if roomTaken(err) {
					return map[string]string{"rooms": rr.Number.String + "は変更後の日程で利用できません（他の予約・休止・利用期間と重なっています）。先に部屋を移動するか、日程を見直してください"}, nil
				}
				return nil, err
			}
		}
		total += int64(room.Capacity)
	}
	remaining := int64(next.Adults.Int32) + int64(next.Children.Int32) - total
	// shortcut: picks per room by average need, so adding several rooms of different types at once can be refused although another combination fits; try all combinations if that happens in practice.
	for i, rr := range unassigned {
		left := int64(len(unassigned) - i)
		need := (remaining + left - 1) / left
		if need < 1 {
			need = 1
		}
		candidates, err := q.AvailableRooms(ctx, db.AvailableRoomsParams{
			RoomType: rr.RoomType, PartySize: 1, StartsOn: next.CheckIn, EndsOn: next.CheckOut,
		})
		if err != nil {
			return nil, err
		}
		if len(candidates) == 0 {
			return map[string]string{"rooms": "追加した部屋（" + rr.RoomType + "）の空室がありません"}, nil
		}
		chosen := candidates[0]
		for _, c := range candidates {
			if int64(c.Capacity) >= need && (int64(chosen.Capacity) < need || c.Capacity < chosen.Capacity) {
				chosen = c
			} else if int64(chosen.Capacity) < need && c.Capacity > chosen.Capacity {
				chosen = c
			}
		}
		if err := stayRoom(ctx, q, next.ID, chosen, rr.ID, next.CheckIn, next.CheckOut, "予約変更による割当", actor); err != nil {
			if roomTaken(err) {
				return map[string]string{"rooms": "追加した部屋（" + rr.RoomType + "）の空室がありません"}, nil
			}
			return nil, err
		}
		total += int64(chosen.Capacity)
		remaining -= int64(chosen.Capacity)
	}
	if total < int64(next.Adults.Int32)+int64(next.Children.Int32) {
		return map[string]string{"adults": fmt.Sprintf("割り当てた部屋の定員合計（%d名）を超えています", total)}, nil
	}
	return nil, nil
}
