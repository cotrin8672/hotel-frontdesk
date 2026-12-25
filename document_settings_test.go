package main

import (
	"net/url"
	"strings"
	"testing"
)

func validDocumentSettingsForm() url.Values {
	return url.Values{
		"enabled":            {"true"},
		"facility_name":      {"テストホテル"},
		"issuer_name":        {"テスト太郎"},
		"address":            {"東京都千代田区1-2-3"},
		"phone":              {"03-0000-0000"},
		"invoice":            {"true"},
		"registration_no":    {"T1234567890123"},
		"registration_from":  {"2025-04-01"},
		"registration_until": {"2026-03-31"},
		"tax_categories":     {`[{"name":"標準","rate":10,"reduced":false},{"name":"軽減","rate":8,"reduced":true}]`},
		"rounding":           {"floor"},
		"honorific":          {"様"},
		"receipt_note":       {"領収書"},
		"receipt_prefix":     {"RCP"},
		"certificate_prefix": {"CRT"},
		"certificate_text":   {"宿泊を証明します"},
		"design":             {"classic"},
		"issue_role":         {"staff"},
		"void_role":          {"admin"},
	}
}

func TestParseDocumentSettings(t *testing.T) {
	base := func() url.Values {
		f := validDocumentSettingsForm()
		return f
	}

	t.Run("正常系", func(t *testing.T) {
		p, problems := parseDocumentSettings(base())
		if len(problems) != 0 {
			t.Fatalf("unexpected problems: %v", problems)
		}
		if !p.Enabled || !p.Invoice {
			t.Fatalf("flags not parsed: enabled=%v invoice=%v", p.Enabled, p.Invoice)
		}
		if p.RegistrationNo != "T1234567890123" {
			t.Fatalf("registration_no = %q", p.RegistrationNo)
		}
		if p.Rounding != "floor" || p.Design != "classic" || p.IssueRole != "staff" || p.VoidRole != "admin" {
			t.Fatalf("choices not parsed: %q %q %q %q", p.Rounding, p.Design, p.IssueRole, p.VoidRole)
		}
	})

	t.Run("全角の登録番号を正規化する", func(t *testing.T) {
		f := base()
		f.Set("registration_no", "Ｔ１２３４５６７８９０１２３")
		p, problems := parseDocumentSettings(f)
		if len(problems) != 0 {
			t.Fatalf("unexpected problems: %v", problems)
		}
		if p.RegistrationNo != "T1234567890123" {
			t.Fatalf("registration_no = %q, want T1234567890123", p.RegistrationNo)
		}
	})

	t.Run("enabled=falseなら施設名と住所が空でも通る", func(t *testing.T) {
		f := base()
		f.Set("enabled", "false")
		f.Set("facility_name", "")
		f.Set("address", "")
		if _, problems := parseDocumentSettings(f); len(problems) != 0 {
			t.Fatalf("unexpected problems: %v", problems)
		}
	})

	twentyEleven := `[`
	for i := 0; i < 11; i++ {
		if i > 0 {
			twentyEleven += ","
		}
		twentyEleven += `{"name":"区分` + string(rune('A'+i)) + `","rate":10,"reduced":false}`
	}
	twentyEleven += `]`

	cases := []struct {
		name string
		key  string
		mod  func(url.Values)
	}{
		{
			name: "登録番号の桁不足",
			key:  "registration_no",
			mod:  func(f url.Values) { f.Set("registration_no", "T123456789012") },
		},
		{
			name: "enabledで住所が空",
			key:  "address",
			mod:  func(f url.Values) { f.Set("address", "") },
		},
		{
			name: "enabled+invoiceで登録番号が空",
			key:  "registration_no",
			mod:  func(f url.Values) { f.Set("registration_no", "") },
		},
		{
			name: "接頭辞が同じ",
			key:  "certificate_prefix",
			mod:  func(f url.Values) { f.Set("certificate_prefix", "RCP") },
		},
		{
			name: "接頭辞に日本語",
			key:  "receipt_prefix",
			mod:  func(f url.Values) { f.Set("receipt_prefix", "領収") },
		},
		{
			name: "税率101",
			key:  "tax_categories",
			mod: func(f url.Values) {
				f.Set("tax_categories", `[{"name":"標準","rate":101,"reduced":false}]`)
			},
		},
		{
			name: "税区分0件",
			key:  "tax_categories",
			mod:  func(f url.Values) { f.Set("tax_categories", `[]`) },
		},
		{
			name: "税区分11件",
			key:  "tax_categories",
			mod:  func(f url.Values) { f.Set("tax_categories", twentyEleven) },
		},
		{
			name: "税区分同名",
			key:  "tax_categories",
			mod: func(f url.Values) {
				f.Set("tax_categories", `[{"name":"標準","rate":10,"reduced":false},{"name":"標準","rate":8,"reduced":true}]`)
			},
		},
		{
			name: "rate nullでreduced true",
			key:  "tax_categories",
			mod: func(f url.Values) {
				f.Set("tax_categories", `[{"name":"対象外","rate":null,"reduced":true}]`)
			},
		},
		{
			name: "rounding=x",
			key:  "rounding",
			mod:  func(f url.Values) { f.Set("rounding", "x") },
		},
		{
			name: "design=x",
			key:  "design",
			mod:  func(f url.Values) { f.Set("design", "x") },
		},
		{
			name: "issue_role=x",
			key:  "issue_role",
			mod:  func(f url.Values) { f.Set("issue_role", "x") },
		},
		{
			name: "証明文501文字",
			key:  "certificate_text",
			mod:  func(f url.Values) { f.Set("certificate_text", strings.Repeat("あ", 501)) },
		},
		{
			name: "施設名にNUL",
			key:  "facility_name",
			mod:  func(f url.Values) { f.Set("facility_name", "宿\x00名") },
		},
		{
			name: "untilがfromより前",
			key:  "registration_until",
			mod: func(f url.Values) {
				f.Set("registration_from", "2025-04-01")
				f.Set("registration_until", "2025-03-31")
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := base()
			tc.mod(f)
			_, problems := parseDocumentSettings(f)
			if _, ok := problems[tc.key]; !ok {
				t.Fatalf("expected problem for key %q, got %v", tc.key, problems)
			}
		})
	}
}
