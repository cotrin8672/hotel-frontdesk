package main

import (
	"reflect"
	"testing"
)

func TestHistoryChanges(t *testing.T) {
	tests := []struct {
		name   string
		before string
		after  string
		want   []string
	}{
		{
			name:   "beforeなしは空配列",
			before: "",
			after:  `{"reservation":{"booker_name":"A"}}`,
			want:   []string{},
		},
		{
			name:   "旧形式の大人と宿泊者",
			before: `{"reservation":{"booker_name":"A","adults":null},"guests":[]}`,
			after:  `{"reservation":{"booker_name":"A","adults":2},"guests":[{"name":"花子"}]}`,
			want:   []string{"大人：なし → 2", "宿泊者：なし → 花子"},
		},
		{
			name:   "新形式の出発日と朝食と備考",
			before: `{"booker_name":"A","check_out":"2026-01-02","breakfast":"UNKNOWN","notes":"旧メモ"}`,
			after:  `{"booker_name":"A","check_out":"2026-01-03","breakfast":"YES","notes":"新メモ"}`,
			want:   []string{"出発日：2026-01-02 → 2026-01-03", "朝食：未確認 → あり", "備考を変更"},
		},
		{
			name:   "部屋番号の変更",
			before: `{"rooms":[{"number":"201"},{"number":"202"}]}`,
			after:  `{"rooms":[{"number":"201"},{"number":"101"}]}`,
			want:   []string{"部屋：201・202 → 201・101"},
		},
		{
			name:   "未割当から割当",
			before: `{"rooms":[]}`,
			after:  `{"rooms":[{"number":"201"}]}`,
			want:   []string{"部屋：なし → 201"},
		},
		{
			name:   "完了時は部屋を出さない",
			before: `{"rooms":[{"number":"201"}]}`,
			after:  `{"rooms":[{"number":"202"}],"state":"completed"}`,
			want:   []string{},
		},
		{
			name:   "宿泊者のフリガナだけの変更",
			before: `{"guests":[{"name":"花子","kana":"ハナコ","reservation_room_id":1}]}`,
			after:  `{"guests":[{"name":"花子","kana":"はなこ","reservation_room_id":1}]}`,
			want:   []string{"宿泊者のフリガナ・部屋を変更"},
		},
		{
			name:   "宿泊者の部屋の入れ替え",
			before: `{"guests":[{"name":"太郎","kana":"タロウ","reservation_room_id":1},{"name":"花子","kana":"ハナコ","reservation_room_id":2}]}`,
			after:  `{"guests":[{"name":"太郎","kana":"タロウ","reservation_room_id":2},{"name":"花子","kana":"ハナコ","reservation_room_id":1}]}`,
			want:   []string{"宿泊者のフリガナ・部屋を変更"},
		},
		{
			name:   "変化なし",
			before: `{"booker_name":"A","notes":"同じ","rooms":[{"number":"201"}],"guests":[{"name":"花子"}]}`,
			after:  `{"booker_name":"A","notes":"同じ","rooms":[{"number":"201"}],"guests":[{"name":"花子"}]}`,
			want:   []string{},
		},
		{
			name:   "料金の変更",
			before: `{"charge":null}`,
			after:  `{"charge":24000}`,
			want:   []string{"宿泊料金：なし → 24,000円"},
		},
		{
			name:   "入金の追加",
			before: `{"payments":[]}`,
			after:  `{"payments":[{"id":1,"amount":10000,"method":"現金","confirmed":false,"voided":false}]}`,
			want:   []string{"入金：現金 10,000円（未確認）"},
		},
		{
			name:   "入金の確認",
			before: `{"payments":[{"id":1,"amount":10000,"method":"現金","confirmed":false,"voided":false}]}`,
			after:  `{"payments":[{"id":1,"amount":10000,"method":"現金","confirmed":true,"voided":false}]}`,
			want:   []string{"入金：現金 10,000円（確認済み）"},
		},
		{
			name:   "入金の取消",
			before: `{"payments":[{"id":1,"amount":10000,"method":"現金","confirmed":true,"voided":false}]}`,
			after:  `{"payments":[{"id":1,"amount":10000,"method":"現金","confirmed":true,"voided":true}]}`,
			want:   []string{"入金：現金 10,000円（取消済み）"},
		},
		{
			name:   "旧形式は料金を比べない",
			before: `{"reservation":{"booker_name":"A"}}`,
			after:  `{"booker_name":"A","charge":24000,"payments":[{"id":1,"amount":10000,"method":"現金","confirmed":false,"voided":false}]}`,
			want:   []string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := historyChanges([]byte(tt.before), []byte(tt.after))
			if got == nil {
				t.Fatalf("historyChanges returned nil")
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("historyChanges = %#v, want %#v", got, tt.want)
			}
		})
	}
}
