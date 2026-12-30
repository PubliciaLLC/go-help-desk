package server_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

// A provider that answers the code exchange without an ID token has not said
// who signed in. The answer names that, and there is no session.
func TestOIDCCallback_NoIDTokenIsRefused(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	oh.idp.tokenOverride = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"srv-access-token","token_type":"Bearer","expires_in":3600}`))
	}

	state, cookies := oh.startOIDCLogin(t, nil)
	resp := oh.callback(t, url.Values{"state": {state}, "code": {"c"}}, cookies)
	requireLoginRefused(t, oh.harness, resp, "missing_id_token")
}

// The sign-in budget belongs to the account, so every spelling of its address
// that would find the account spends the same budget.
func TestLoginThrottle_SpellingsOfAnAddressShareOneBudget(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 3)
	defer cleanup()

	signIn := func(email string) int {
		res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login",
			map[string]any{"email": email, "password": "wrong"})
		defer res.Body.Close()
		return res.StatusCode
	}
	for _, email := range []string{"staff@test.local", "STAFF@test.local", " staff@test.local "} {
		require.Equal(t, http.StatusUnauthorized, signIn(email), "%q", email)
	}
	require.Equal(t, http.StatusTooManyRequests, signIn("Staff@Test.Local"))
	require.Equal(t, http.StatusUnauthorized, signIn("admin@test.local"), "another account has its own budget")
}
