package database_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
)

func TestEscapeLike(t *testing.T) {
	cases := []struct{ in, want string }{
		{"vpn", "vpn"},
		{"a_b", `a\_b`},
		{"50%", `50\%`},
		{`a\b`, `a\\b`},
		{`\%_`, `\\\%\_`},
		{"", ""},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, database.EscapeLike(tc.in), "%q", tc.in)
	}
}
