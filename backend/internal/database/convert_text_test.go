package database_test

import (
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
)

func TestStorableText(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"empty", "", true},
		{"ASCII", "client-1", true},
		{"multi-byte UTF-8", "café", true},
		{"NUL", "c\x00", false},
		{"NUL in the middle", "a\x00b", false},
		{"not UTF-8", "c\xff", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := database.StorableText(tc.in); got != tc.want {
				t.Fatalf("StorableText(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}
