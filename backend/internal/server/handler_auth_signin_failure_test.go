package server_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// A failed local sign-in leaves a trace: one log line per failure at the
// handler, and one audit entry on the account when its budget is first spent.
// The response is unchanged by either (the existing byte-for-byte tests pin
// that).

// postSignIn posts a local sign-in and returns what session.send does. A failed
// sign-in writes its login_throttled entry in the background (countFailedSignIn),
// and the harness has one connection, so the test waits for that write before
// its next query, as it would for any other request.
func postSignIn(t *testing.T, h *harness, s *session, body map[string]any) (*http.Response, []byte) {
	t.Helper()
	res, b := s.send(t, http.MethodPost, "/api/v1/auth/local/login", body)
	h.srv.WaitBackgroundForTest()
	return res, b
}

// captureSignInLog points the default logger at a buffer for the length of the
// test, so the test can read what the handler logged.
func captureSignInLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// signInFailureLines is every log line the handler wrote for a failed sign-in.
// The SAML-only refusal has its own operator line, which is not this one.
func signInFailureLines(log string) []string {
	var out []string
	for _, l := range strings.Split(log, "\n") {
		if strings.Contains(l, "local sign-in failed") {
			out = append(out, l)
		}
	}
	return out
}

func TestLocalSignInFailure_LogsOneLineWithoutSecrets(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 10)
	defer cleanup()
	buf := captureSignInLog(t)
	s := &session{h: h}

	res, _ := postSignIn(t, h, s,
		map[string]any{"email": "staff@test.local", "password": "Sup3r-Secret-Guess"})
	require.Equal(t, http.StatusUnauthorized, res.StatusCode)

	lines := signInFailureLines(buf.String())
	require.Len(t, lines, 1)
	line := lines[0]
	require.Contains(t, line, "reason=invalid_credentials")
	require.Contains(t, line, "user_id="+h.staffID.String(), "the account the address matched")
	require.Contains(t, line, "client_addr=", "the client address as the request has it; the limiter keys on a hash of the typed address, which is never logged")
	require.NotContains(t, line, "Sup3r-Secret-Guess", "the typed password is never logged")
	require.NotContains(t, line, "staff@test.local", "the typed address is never logged in clear")
	require.NotContains(t, buf.String(), "Sup3r-Secret-Guess")
}

// The S-19 rule: a right password for a SAML-only account is counted like a
// wrong one, so its failure line must say the same thing a wrong one does.
func TestLocalSignInFailure_SAMLOnlyRightPasswordIsLoggedAsAWrongOne(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 10)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
	buf := captureSignInLog(t)
	s := &session{h: h}

	res, _ := postSignIn(t, h, s,
		map[string]any{"email": "staff@test.local", "password": "password"})
	require.Equal(t, http.StatusUnauthorized, res.StatusCode)

	lines := signInFailureLines(buf.String())
	require.Len(t, lines, 1)
	require.Contains(t, lines[0], "reason=invalid_credentials")
	require.NotContains(t, strings.ToLower(lines[0]), "saml", "the failure line must not single the account out")
}

func TestLocalSignInFailure_RefusedOverBudgetIsLoggedAsLocked(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 3)
	defer cleanup()
	buf := captureSignInLog(t)
	s := &session{h: h}

	var codes []int
	for range 4 {
		res, _ := postSignIn(t, h, s,
			map[string]any{"email": "staff@test.local", "password": "wrong"})
		codes = append(codes, res.StatusCode)
	}
	require.Equal(t, []int{401, 401, 401, 429}, codes)

	lines := signInFailureLines(buf.String())
	require.Len(t, lines, 4)
	for i, l := range lines[:3] {
		require.Contains(t, l, "reason=invalid_credentials", "attempt %d", i+1)
	}
	require.Contains(t, lines[3], "reason=locked")
	require.Contains(t, lines[3], "user_id="+h.staffID.String())
}

func TestLocalSignInFailure_NonexistentAddressIsLoggedWithoutAnAccount(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 10)
	defer cleanup()
	buf := captureSignInLog(t)
	s := &session{h: h}

	res, _ := postSignIn(t, h, s,
		map[string]any{"email": "ghost@test.local", "password": "wrong"})
	require.Equal(t, http.StatusUnauthorized, res.StatusCode)

	lines := signInFailureLines(buf.String())
	require.Len(t, lines, 1)
	require.Contains(t, lines[0], "reason=invalid_credentials")
	require.NotContains(t, lines[0], "user_id=")
	require.NotContains(t, lines[0], "ghost@test.local")
}

// The first failure that spends the budget is audited once, on the account.
// Further refusals in the same window add nothing.
func TestLoginThrottle_AuditsOnceWhenTheBudgetIsSpent(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 3)
	defer cleanup()
	s := &session{h: h}

	for range 6 {
		res, _ := postSignIn(t, h, s,
			map[string]any{"email": "staff@test.local", "password": "wrong"})
		res.Body.Close()
	}

	entries, err := h.auditStore.ListByEntityActions(context.Background(), "user", h.staffID,
		audit.ActionFilter{Only: []string{"login_throttled"}}, 50, 0)
	require.NoError(t, err)
	require.Len(t, entries, 1, "one entry per window, not one per refused guess")

	e := entries[0]
	require.Nil(t, e.ActorID, "no actor: the attacker is not a signed-in person")
	require.Equal(t, "user", e.EntityType)
	require.Equal(t, h.staffID, e.EntityID)
	require.EqualValues(t, 3, e.After["count"], "the count the window was spent at")
	require.EqualValues(t, 60, e.After["window_seconds"], "the window the count is in")
}

// A SAML-only right password spends the budget like a wrong one, and so is
// audited like one (S-19).
func TestLoginThrottle_SAMLOnlyRightPasswordIsAuditedLikeAWrongOne(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 2)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
	s := &session{h: h}

	for range 3 {
		res, _ := postSignIn(t, h, s,
			map[string]any{"email": "staff@test.local", "password": "password"})
		res.Body.Close()
	}

	entries, err := h.auditStore.ListByEntityActions(context.Background(), "user", h.staffID,
		audit.ActionFilter{Only: []string{"login_throttled"}}, 50, 0)
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

// An address with no account has no account to record against.
func TestLoginThrottle_NonexistentAddressIsNeverAudited(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 3)
	defer cleanup()
	s := &session{h: h}

	for range 5 {
		res, _ := postSignIn(t, h, s,
			map[string]any{"email": "ghost@test.local", "password": "wrong"})
		res.Body.Close()
	}

	page, err := h.auditStore.Search(context.Background(), audit.Filter{Action: "login_throttled"}, 50, 0)
	require.NoError(t, err)
	require.Empty(t, page.Entries)
}

// The failed-sign-in log carries no value derived from the typed address: not
// the limiter key (an unsalted hash of the address, dictionary-attackable), not
// the address itself in any casing or padding. A known account is named by its
// id; an unknown one is named by nothing but the reason and the client address.
func TestLocalSignInFailure_LogCarriesNoValueDerivedFromTheTypedAddress(t *testing.T) {
	hexKey := regexp.MustCompile(`[0-9a-f]{64}`)
	cases := []struct {
		name    string
		typed   string
		wantUID bool
	}{
		{name: "known account, unusual casing and padding", typed: "  STAFF@Test.Local ", wantUID: true},
		{name: "unknown address, unusual casing and padding", typed: "\tGhost@TEST.local  ", wantUID: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarnessWithRateLimit(t, 10)
			defer cleanup()
			buf := captureSignInLog(t)
			s := &session{h: h}

			res, _ := postSignIn(t, h, s,
				map[string]any{"email": tc.typed, "password": "wrong"})
			require.Equal(t, http.StatusUnauthorized, res.StatusCode)

			lines := signInFailureLines(buf.String())
			require.Len(t, lines, 1)
			line := lines[0]
			require.Contains(t, line, "reason=invalid_credentials")
			require.Contains(t, line, "client_addr=")
			require.NotRegexp(t, hexKey, line, "no hash of the address, the limiter key included")
			require.NotRegexp(t, hexKey, buf.String())
			for _, form := range []string{tc.typed, strings.TrimSpace(tc.typed), strings.ToLower(strings.TrimSpace(tc.typed))} {
				require.NotContains(t, buf.String(), form, "the typed address is never logged")
			}
			if tc.wantUID {
				require.Contains(t, line, "user_id="+h.staffID.String())
			} else {
				require.NotContains(t, line, "user_id=")
			}
		})
	}
}

// A typed value that is not an address, or a password typed into the address
// field, reaches no log line: not at ERROR (the lookup of an address that does
// not parse used to fail with its text in the error), and not in any form.
func TestLocalSignInFailure_MalformedAddressIsNotLoggedAtError(t *testing.T) {
	cases := []struct {
		name, typed, probe string
	}{
		{name: "a bare word", typed: "jsmith", probe: "jsmith"},
		{name: "a password typed into the address field", typed: "Hunter2-MyPassword!", probe: "Hunter2-MyPassword!"},
		{name: "an address with a stray quote", typed: `staff@test.local"x`, probe: "staff@test.local"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarnessWithRateLimit(t, 10)
			defer cleanup()
			buf := captureSignInLog(t)
			s := &session{h: h}

			res, _ := postSignIn(t, h, s,
				map[string]any{"email": tc.typed, "password": tc.typed})
			require.Equal(t, http.StatusUnauthorized, res.StatusCode)

			require.NotContains(t, buf.String(), "level=ERROR", "a malformed address is not a fault")
			require.NotContains(t, buf.String(), tc.probe, "the typed value is never logged")
			lines := signInFailureLines(buf.String())
			require.Len(t, lines, 1)
			require.Contains(t, lines[0], "reason=invalid_credentials")
			require.NotContains(t, lines[0], "user_id=")
		})
	}
}

// The limiter keys on what the password check looks up. A variant the check
// cannot match (a display-name wrapper, a quoted local part) has a budget of its
// own and must not be audited against the account it resolves to.
func TestLoginThrottle_VariantsThatCannotSignInAreNeverAudited(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 2)
	defer cleanup()
	s := &session{h: h}

	for _, variant := range []string{"<staff@test.local>", `"staff"@test.local`, "< staff@test.local>"} {
		for range 2 {
			res, _ := postSignIn(t, h, s,
				map[string]any{"email": variant, "password": "password"})
			require.Equal(t, http.StatusUnauthorized, res.StatusCode)
			res.Body.Close()
		}
	}

	entries, err := h.auditStore.ListByEntityActions(context.Background(), "user", h.staffID,
		audit.ActionFilter{Only: []string{"login_throttled"}}, 50, 0)
	require.NoError(t, err)
	require.Empty(t, entries, "no variant spends the account's budget")

	// The account's own budget is untouched: its first two real failures spend it.
	for range 2 {
		res, _ := postSignIn(t, h, s,
			map[string]any{"email": "staff@test.local", "password": "wrong"})
		res.Body.Close()
	}
	entries, err = h.auditStore.ListByEntityActions(context.Background(), "user", h.staffID,
		audit.ActionFilter{Only: []string{"login_throttled"}}, 50, 0)
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

// A store fault reading the account is logged by its SQLSTATE alone. The
// store's own error names the address it was looking up, so its text is never
// logged, and nothing typed is.
func TestLocalSignInFailure_StoreFaultIsLoggedByStateOnly(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 10)
	defer cleanup()
	buf := captureSignInLog(t)
	s := &session{h: h}

	// The users table is gone for this transaction, so the lookup faults.
	_, err := h.tx.ExecContext(context.Background(), `ALTER TABLE users RENAME TO users_gone`)
	require.NoError(t, err)

	typed := "  Staff@Test.Local "
	res, _ := postSignIn(t, h, s, map[string]any{"email": typed, "password": "Hunter2-Guess"})
	res.Body.Close()
	require.NotEqual(t, http.StatusUnauthorized, res.StatusCode, "a fault is not a wrong password")

	require.Contains(t, buf.String(), `msg="reading the account for a sign-in failed"`)
	require.Contains(t, buf.String(), "sqlstate=42P01", "the class of the fault, and nothing that names the address")
	require.NotContains(t, buf.String(), "relation", "the store's own error text is never logged")
	require.NotContains(t, buf.String(), "getting user", "the store's wrapping names the address")
	for _, form := range []string{typed, "Staff@Test.Local", "staff@test.local", "Hunter2-Guess"} {
		require.NotContains(t, buf.String(), form, "the typed value is never logged")
	}
}

// An account read that faults is not a wrong password: it is a 500, and it is not
// counted against the sign-in budget. Otherwise a database incident turns every
// sign-in into a counted wrong guess, and the budget locks out the people who
// were right.
func TestLocalSignIn_AnAccountReadFaultIs500AndIsNotCounted(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 1)
	defer cleanup()
	s := &session{h: h}

	f := failStatement(h, "name: GetUserByEmail :one")
	for i := 0; i < 2; i++ {
		res, body := postSignIn(t, h, s, map[string]any{"email": "staff@test.local", "password": "password"})
		res.Body.Close()
		requireInternal(t, res.StatusCode, string(body))
	}
	require.Positive(t, f.hits)

	f.match = ""
	res, body := postSignIn(t, h, s, map[string]any{"email": "staff@test.local", "password": "not-the-password"})
	res.Body.Close()
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the budget was not spent by the faults: %s", string(body))
}

// An address with a NUL byte is a typed value no account can have. Postgres
// refuses it on the lookup (SQLSTATE 22021), which must not read as a fault: it
// is the usual wrong-password answer, and it is counted like one.
func TestLocalSignIn_ANULInTheAddressIsANoAndIsCounted(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 1)
	defer cleanup()
	buf := captureSignInLog(t)
	s := &session{h: h}

	res, body := postSignIn(t, h, s, map[string]any{"email": "staff\x00@test.local", "password": "password"})
	res.Body.Close()
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, string(body))
	require.Contains(t, string(body), "invalid_credentials")
	require.NotContains(t, buf.String(), "level=ERROR", "a NUL in the address is not a fault")
	require.Len(t, signInFailureLines(buf.String()), 1)
	require.Contains(t, signInFailureLines(buf.String())[0], "reason=invalid_credentials")

	res, _ = postSignIn(t, h, s, map[string]any{"email": "staff\x00@test.local", "password": "password"})
	res.Body.Close()
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, "the NUL attempt spent the budget")
}
