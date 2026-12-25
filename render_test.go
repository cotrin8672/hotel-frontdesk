package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func intPtr(v int) *int { return &v }

func sampleDocument(design, kind string) documentData {
	rate10 := intPtr(10)
	rate8 := intPtr(8)
	data := documentData{
		Kind:           kind,
		Number:         "R-2026-0001",
		Design:         design,
		IssuedOn:       "2026-12-25",
		Recipient:      "山田 太郎",
		Honorific:      " 様",
		Facility:       "ホテル星見",
		Issuer:         "支配人 佐藤 花子",
		Address:        "東京都千代田区見本町1-2-3",
		Phone:          "03-0000-0000",
		Amount:         12000,
		PaidOn:         "2026-12-25",
		Note:           "宿泊代として",
		StayPeriod:     "2026-12-20 〜 2026-12-21",
		Invoice:        true,
		RegistrationNo: "T1234567890123",
		Lines: []taxLine{
			{Name: "宿泊料金", Rate: rate10, Reduced: false, Amount: 10000},
			{Name: "朝食", Rate: rate8, Reduced: true, Amount: 2000},
		},
		Totals: []taxTotal{
			{Rate: rate10, Reduced: false, Amount: 10000, Tax: 909},
			{Rate: rate8, Reduced: true, Amount: 2000, Tax: 145},
		},
		CheckIn:  "2026-12-20",
		CheckOut: "2026-12-21",
		Text:     "上記の者は、当施設に宿泊したことを証明します。",
	}
	if kind == "certificate" {
		data.Number = "C-2026-0001"
	}
	return data
}

func TestRenderDocument(t *testing.T) {
	ctx := context.Background()
	designs := []string{"classic", "japanese", "contemporary"}
	for _, design := range designs {
		sample := sampleDocument(design, "receipt")
		sample.Number = ""
		sample.Invoice = false
		numbered := sampleDocument(design, "receipt")
		cert := sampleDocument(design, "certificate")

		cases := []struct {
			name string
			data documentData
		}{
			{"receipt-sample", sample},
			{"receipt-numbered-invoice", numbered},
			{"certificate", cert},
		}
		for _, tc := range cases {
			pdf, err := renderDocument(ctx, tc.data)
			if err != nil {
				t.Fatalf("%s/%s: %v", design, tc.name, err)
			}
			if !bytes.HasPrefix(pdf, []byte("%PDF")) {
				t.Fatalf("%s/%s: PDF header missing", design, tc.name)
			}
		}
	}

	t.Run("long recipient", func(t *testing.T) {
		data := sampleDocument("classic", "receipt")
		data.Recipient = strings.Repeat("宛", 100)
		data.Honorific = " 様"
		pdf, err := renderDocument(ctx, data)
		if err != nil {
			t.Fatalf("100 full-width recipient: %v", err)
		}
		if !bytes.HasPrefix(pdf, []byte("%PDF")) {
			t.Fatal("PDF header missing")
		}
	})

	t.Run("typst markup is literal", func(t *testing.T) {
		data := sampleDocument("japanese", "receipt")
		data.Recipient = `#panic() $x$ *太字* \`
		data.Honorific = " 様"
		pdf, err := renderDocument(ctx, data)
		if err != nil {
			t.Fatalf("literal recipient: %v", err)
		}
		if !bytes.HasPrefix(pdf, []byte("%PDF")) {
			t.Fatal("PDF header missing")
		}
	})

	t.Run("unbreakable ASCII", func(t *testing.T) {
		data := sampleDocument("contemporary", "receipt")
		data.Recipient = strings.Repeat("W", 100)
		data.Honorific = ""
		pdf, err := renderDocument(ctx, data)
		if err == nil {
			if !bytes.HasPrefix(pdf, []byte("%PDF")) {
				t.Fatal("PDF header missing")
			}
			return
		}
		if !errors.Is(err, errDocumentOverflow) {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("certificate text overflow", func(t *testing.T) {
		data := sampleDocument("classic", "certificate")
		data.Text = strings.Repeat("あ", 5000)
		_, err := renderDocument(ctx, data)
		if !errors.Is(err, errDocumentOverflow) {
			t.Fatalf("err = %v, want errDocumentOverflow", err)
		}
	})
}

func TestRenderAfterFontDirRemoved(t *testing.T) {
	ctx := context.Background()
	data := sampleDocument("classic", "receipt")
	if _, err := renderDocument(ctx, data); err != nil {
		t.Fatalf("first render: %v", err)
	}
	dir, err := fontDir()
	if err != nil {
		t.Fatalf("fontDir: %v", err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatalf("remove font dir: %v", err)
	}
	pdf, err := renderDocument(ctx, data)
	if err != nil {
		t.Fatalf("render after font dir removal: %v", err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatal("PDF header missing")
	}
}
