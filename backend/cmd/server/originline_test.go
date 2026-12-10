package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The origin guard locks out an install whose BASE_URL is not the address
// people type, and only the log can say what it accepts.
func TestEmitOriginLine(t *testing.T) {
	line := func(accepted, baseURL string) string {
		var buf bytes.Buffer
		emitOriginLine(slog.New(slog.NewTextHandler(&buf, nil)), accepted, baseURL)
		return buf.String()
	}

	t.Run("usable: an INFO that names the origin and the setting", func(t *testing.T) {
		got := line("https://help.example.com", "https://help.example.com:443")
		require.Contains(t, got, "level=INFO")
		require.Contains(t, got, "browser requests are accepted only from https://help.example.com (BASE_URL); requests from any other origin are refused")
		require.NotContains(t, got, ":443", "the default port is not shown")
	})

	t.Run("unusable: a WARN that says what BASE_URL was", func(t *testing.T) {
		got := line("", "ftp://helpdesk.example.com")
		require.Contains(t, got, "level=WARN")
		require.Contains(t, got, "BASE_URL has no usable origin: every request that carries an Origin header is refused")
		require.True(t, strings.Contains(got, "base_url=ftp://helpdesk.example.com"), got)
	})
}
