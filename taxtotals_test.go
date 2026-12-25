package main

import "testing"

func taxIntPtr(v int) *int { return &v }

func TestTaxTotals(t *testing.T) {
	t.Run("11000円@10%と1080円@8%軽減", func(t *testing.T) {
		lines := []taxLine{
			{Name: "宿泊", Rate: taxIntPtr(10), Amount: 11000},
			{Name: "軽減", Rate: taxIntPtr(8), Reduced: true, Amount: 1080},
		}
		totals := taxTotals(lines, "floor")
		if len(totals) != 2 {
			t.Fatalf("len = %d, want 2", len(totals))
		}
		if totals[0].Rate == nil || *totals[0].Rate != 10 || totals[0].Amount != 11000 || totals[0].Tax != 1000 || totals[0].Reduced {
			t.Fatalf("totals[0] = %+v", totals[0])
		}
		if totals[1].Rate == nil || *totals[1].Rate != 8 || totals[1].Amount != 1080 || totals[1].Tax != 80 || !totals[1].Reduced {
			t.Fatalf("totals[1] = %+v", totals[1])
		}
		var grand int64
		for _, tt := range totals {
			grand += tt.Amount
		}
		if grand != 12080 {
			t.Fatalf("grand total = %d, want 12080", grand)
		}
	})

	t.Run("同率2行は合計して1回だけ丸める", func(t *testing.T) {
		lines := []taxLine{
			{Name: "A", Rate: taxIntPtr(10), Amount: 105},
			{Name: "B", Rate: taxIntPtr(10), Amount: 105},
		}
		totals := taxTotals(lines, "floor")
		if len(totals) != 1 {
			t.Fatalf("len = %d, want 1", len(totals))
		}
		if totals[0].Amount != 210 {
			t.Fatalf("amount = %d, want 210", totals[0].Amount)
		}
		if totals[0].Tax != 19 {
			t.Fatalf("tax = %d, want 19 (row-wise would be 18)", totals[0].Tax)
		}
	})

	t.Run("floor/round/ceilで結果が違う", func(t *testing.T) {
		lines := []taxLine{{Name: "A", Rate: taxIntPtr(10), Amount: 105}}
		floor := taxTotals(lines, "floor")[0].Tax
		round := taxTotals(lines, "round")[0].Tax
		ceil := taxTotals(lines, "ceil")[0].Tax
		if floor != 9 || round != 10 || ceil != 10 {
			t.Fatalf("floor=%d round=%d ceil=%d, want 9/10/10", floor, round, ceil)
		}
		if floor == round {
			t.Fatalf("floor and round should differ: %d", floor)
		}
	})

	t.Run("対象外は税額0で最後、税率の高い順", func(t *testing.T) {
		lines := []taxLine{
			{Name: "対象外", Rate: nil, Amount: 500},
			{Name: "軽減", Rate: taxIntPtr(8), Amount: 1080},
			{Name: "標準", Rate: taxIntPtr(10), Amount: 11000},
		}
		totals := taxTotals(lines, "floor")
		if len(totals) != 3 {
			t.Fatalf("len = %d, want 3", len(totals))
		}
		if totals[0].Rate == nil || *totals[0].Rate != 10 {
			t.Fatalf("totals[0] = %+v, want rate 10 first", totals[0])
		}
		if totals[1].Rate == nil || *totals[1].Rate != 8 {
			t.Fatalf("totals[1] = %+v, want rate 8 second", totals[1])
		}
		if totals[2].Rate != nil {
			t.Fatalf("totals[2] = %+v, want rate nil last", totals[2])
		}
		if totals[2].Tax != 0 || totals[2].Amount != 500 {
			t.Fatalf("totals[2] = %+v, want tax 0 amount 500", totals[2])
		}
	})
}
