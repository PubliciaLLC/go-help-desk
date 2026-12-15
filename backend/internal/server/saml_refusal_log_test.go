package server

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/crewjam/saml"
	"github.com/stretchr/testify/require"
)

// Every SAML refusal is one WARN line with a short reason. The response itself
// (the person's email and name when the assertion is not encrypted, up to
// megabytes from an unauthenticated sender) is never in it.
func TestLogSAMLRefusals(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantReason string
	}{
		{"a response with a huge body",
			&saml.InvalidResponseError{
				Response:   "<samlp:Response>leak-canary@example.com" + strings.Repeat("A", 3<<20) + "</samlp:Response>",
				PrivateErr: errors.New("cannot validate signature on Response: x"),
			},
			"cannot validate signature on Response: x"},
		{"a status that the sender chose is capped",
			&saml.InvalidResponseError{
				Response:   "leak-canary@example.com",
				PrivateErr: saml.ErrBadStatus{Status: strings.Repeat("S", 1<<20)},
			},
			"…"},
		{"no private error",
			&saml.InvalidResponseError{Response: "leak-canary@example.com"},
			"reason=\"invalid response\""},
		{"a replayed assertion", errSAMLAssertionReplayed, errSAMLAssertionReplayed.Error()},
		{"a body over the cap", &http.MaxBytesError{Limit: 1}, "request body too large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			prev := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
			t.Cleanup(func() { slog.SetDefault(prev) })

			calls := 0
			wrapped := logSAMLRefusals(func(w http.ResponseWriter, _ *http.Request, _ error) {
				calls++
				http.Error(w, "Forbidden", http.StatusForbidden)
			})
			rec := httptest.NewRecorder()
			wrapped(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/saml/acs", nil), tc.err)

			line := strings.TrimSuffix(buf.String(), "\n")
			require.NotContains(t, line, "\n", "exactly one line")
			require.Contains(t, line, "level=WARN")
			require.Contains(t, line, `msg="SAML sign-in refused"`)
			require.NotContains(t, line, "leak-canary")
			require.Less(t, len(line), 512)
			require.Contains(t, line, tc.wantReason)
			require.Equal(t, 1, calls)
			require.Equal(t, http.StatusForbidden, rec.Code)
		})
	}
}
