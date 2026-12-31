package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

func (h *harness) openSignup(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeySelfSignupEnabled, true))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyOpenRegistrationEnabled, true))
}

func (h *harness) signupFor(t *testing.T, email string) {
	t.Helper()
	res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/signup", map[string]any{"email": email})
	res.Body.Close()
	require.Equal(t, http.StatusAccepted, res.StatusCode)
}

func (h *harness) lookupLink(t *testing.T, token string) (int, string) {
	t.Helper()
	res := h.doUnauth(t, http.MethodGet, "/api/v1/auth/verify-email?token="+token, nil)
	defer res.Body.Close()
	var out struct {
		Email string `json:"email"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.NewDecoder(res.Body).Decode(&out)
	if out.Error.Code != "" {
		return res.StatusCode, out.Error.Code
	}
	return res.StatusCode, out.Email
}

// C-17: a read of pending_registrations used to complete anybody's signup,
// because the link's token was stored as sent.
func TestSignup_LinkTokenIsHashedAtRest(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.openSignup(t)

	h.signupFor(t, "eve@signup.test")
	link := h.verifyMail.latest(t)
	require.Regexp(t, `^[0-9a-f]{64}$`, link, "256 random bits, not a UUID")

	var token *string
	var hash *string
	var whole string
	require.NoError(t, h.tx.QueryRow(
		`SELECT token::text, token_hash, pending_registrations::text FROM pending_registrations WHERE lower(email) = 'eve@signup.test'`).
		Scan(&token, &hash, &whole))
	require.Nil(t, token, "nothing writes the old column")
	require.NotNil(t, hash)
	require.Equal(t, auth.HashToken(link), *hash)
	require.NotContains(t, whole, link, "the raw token is nowhere in the row")

	status, email := h.lookupLink(t, link)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "eve@signup.test", email)

	t.Run("the stored hash is not a link", func(t *testing.T) {
		status, code := h.lookupLink(t, *hash)
		require.Equal(t, http.StatusUnprocessableEntity, status)
		require.Equal(t, "token_invalid", code)
	})
}

// validLinkToken accepts hex in either case, so a link that a mail client or a
// person has upper-cased must find the row, not be told it is invalid: the
// token is hashed as lower case, the form it was made in.
func TestSignup_UpperCaseLinkTokenWorks(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.openSignup(t)

	h.signupFor(t, "gus@signup.test")
	link := h.verifyMail.latest(t)
	require.Regexp(t, `^[0-9a-f]{64}$`, link)
	// A letter among the 64 digits is all but certain; make sure of it.
	require.NotEqual(t, link, strings.ToUpper(link), "the fixture needs a hex letter")

	status, email := h.lookupLink(t, strings.ToUpper(link))
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "gus@signup.test", email)

	res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/verify-email",
		map[string]any{"token": strings.ToUpper(link), "display_name": "Gus", "password": "gus-long-password"})
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	status, _ = h.lookupLink(t, link)
	require.Equal(t, http.StatusUnprocessableEntity, status, "and the link is used up, in either case")
}

// A repeat signup clears the hash, and the link of the new mail replaces it.
func TestSignup_RepeatInvalidatesOlderLink(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.openSignup(t)

	h.signupFor(t, "fay@signup.test")
	first := h.verifyMail.latest(t)
	h.signupFor(t, "fay@signup.test")
	second := h.verifyMail.latest(t)
	require.NotEqual(t, first, second)

	status, code := h.lookupLink(t, first)
	require.Equal(t, http.StatusUnprocessableEntity, status)
	require.Equal(t, "token_invalid", code)
	status, _ = h.lookupLink(t, second)
	require.Equal(t, http.StatusOK, status)
}

// A link mailed before the upgrade is a UUID in the old column, with no hash,
// and works for the rest of its 24 hours.
func TestSignup_LegacyUUIDLinkStillWorks(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.openSignup(t)
	legacy := uuid.New()
	_, err := h.tx.Exec(`INSERT INTO pending_registrations (email, token, expires_at) VALUES ('old@signup.test', $1, now() + interval '1 hour')`, legacy)
	require.NoError(t, err)

	status, email := h.lookupLink(t, legacy.String())
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "old@signup.test", email)

	res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/verify-email",
		map[string]any{"token": legacy.String(), "display_name": "Old", "password": "an-old-links-password"})
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	status, _ = h.lookupLink(t, legacy.String())
	require.Equal(t, http.StatusUnprocessableEntity, status, "and it is used up")
}

// The old column is only ever read for a row with no hash: once a row has one,
// its link is the hash and the UUID opens nothing.
func TestSignup_LegacyLookupIgnoredOnceHashed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.openSignup(t)
	legacy := uuid.New()
	raw, hashed, err := auth.GenerateToken()
	require.NoError(t, err)
	_, err = h.tx.Exec(`INSERT INTO pending_registrations (email, token, token_hash, expires_at) VALUES ('both@signup.test', $1, $2, now() + interval '1 hour')`, legacy, hashed)
	require.NoError(t, err)

	status, code := h.lookupLink(t, legacy.String())
	require.Equal(t, http.StatusUnprocessableEntity, status)
	require.Equal(t, "token_invalid", code)
	res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/verify-email",
		map[string]any{"token": legacy.String(), "display_name": "Both", "password": "both-links-password"})
	res.Body.Close()
	require.Equal(t, http.StatusUnprocessableEntity, res.StatusCode)

	status, _ = h.lookupLink(t, raw)
	require.Equal(t, http.StatusOK, status)
}

// A string that is neither a UUID nor 64 hex characters is refused before any
// lookup, on the GET and the POST alike.
func TestSignup_MalformedTokenIs422(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	for name, tok := range map[string]string{
		"empty": "", "word": "not-a-token", "63 hex": strings.Repeat("a", 63),
		"65 hex": strings.Repeat("a", 65), "64 non-hex": strings.Repeat("g", 64),
	} {
		t.Run(name, func(t *testing.T) {
			status, code := h.lookupLink(t, tok)
			require.Equal(t, http.StatusUnprocessableEntity, status)
			require.Equal(t, "token_invalid", code)
			res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/verify-email",
				map[string]any{"token": tok, "display_name": "X", "password": "a-long-enough-one"})
			defer res.Body.Close()
			require.Equal(t, http.StatusUnprocessableEntity, res.StatusCode)
		})
	}
}

// C-05: the lookup and the verification are guessable endpoints; they share a
// per-address budget with the other anonymous routes.
func TestVerifyEmail_Limited(t *testing.T) {
	const limit = 3
	token := strings.Repeat("a", 64)

	t.Run("GET", func(t *testing.T) {
		h, cleanup := newHarnessWithRateLimit(t, limit)
		defer cleanup()
		h.openSignup(t)
		for i := 0; i < limit; i++ {
			status, _ := h.lookupLink(t, token)
			require.Equal(t, http.StatusUnprocessableEntity, status, "attempt %d", i+1)
		}
		res := h.doUnauth(t, http.MethodGet, "/api/v1/auth/verify-email?token="+token, nil)
		defer res.Body.Close()
		require.Equal(t, http.StatusTooManyRequests, res.StatusCode)
		require.NotEmpty(t, res.Header.Get("Retry-After"))
	})
	t.Run("POST", func(t *testing.T) {
		h, cleanup := newHarnessWithRateLimit(t, limit)
		defer cleanup()
		h.openSignup(t)
		post := func() int {
			res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/verify-email",
				map[string]any{"token": token, "display_name": "X", "password": "a-long-enough-one"})
			defer res.Body.Close()
			return res.StatusCode
		}
		for i := 0; i < limit; i++ {
			require.Equal(t, http.StatusUnprocessableEntity, post(), "attempt %d", i+1)
		}
		require.Equal(t, http.StatusTooManyRequests, post())
	})
	t.Run("each address has its own budget", func(t *testing.T) {
		h, cleanup := newHarnessCfg(t, limit, "", func(c *config.Config) {
			c.TrustedProxies = config.PrefixList{netip.MustParsePrefix("192.0.2.1/32")}
		})
		defer cleanup()
		h.openSignup(t)
		get := func(xff string) int {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/verify-email?token="+token, nil)
			req.Header.Set("X-Forwarded-For", xff)
			rr := httptest.NewRecorder()
			h.srv.ServeHTTP(rr, req)
			return rr.Code
		}
		for i := 0; i < limit; i++ {
			require.Equal(t, http.StatusUnprocessableEntity, get("198.51.100.1"))
		}
		require.Equal(t, http.StatusTooManyRequests, get("198.51.100.1"))
		require.Equal(t, http.StatusUnprocessableEntity, get("198.51.100.2"), "another client behind the proxy is not refused")
	})
}

// The page sends the token in a header, so that no access log holds it. The
// query form (lookupLink) is what an older client sends.
func TestLookupVerification_TakesTheTokenFromAHeader(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.openSignup(t)
	h.signupFor(t, "hal@signup.test")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/verify-email", nil)
	req.Header.Set("X-Verification-Token", h.verifyMail.latest(t))
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Contains(t, rr.Body.String(), "hal@signup.test")
}
