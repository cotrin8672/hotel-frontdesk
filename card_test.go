package main

import "testing"

func TestCardNumberInReference(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"visa digits", "4111111111111111", true},
		{"visa spaced", "4111 1111 1111 1111", true},
		{"visa hyphenated", "4111-1111-1111-1111", true},
		{"full-width digits", "４１１１１１１１１１１１１１１１", true},
		{"preceded by number", "2026 4111 1111 1111 1111", true},
		{"followed by date", "4111 1111 1111 1111 12/28", true},
		{"embedded in text", "カード4111111111111111です", true},
		{"amex spaced", "3782 822463 10005", true},
		{"empty", "", false},
		{"year and number", "2026-0001", false},
		{"phone-like", "090-0000-0001", false},
		{"short alphanumeric", "R-1234", false},
		{"invalid luhn", "4111 1111 1111 1112", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cardNumberInReference(tt.in); got != tt.want {
				t.Errorf("cardNumberInReference(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
