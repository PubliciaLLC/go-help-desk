package server_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// POST /auth/oauth/token hands out a bearer token for a client id and secret.
// Only the success path had a test; these are the refusals.
func TestOAuthToken_Refusals(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "token-refusals", "tickets:read")

	post := func(body map[string]any) (int, string, string) {
		res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/oauth/token", body)
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		var env struct {
			Error struct{ Code string } `json:"error"`
		}
		_ = json.Unmarshal(raw, &env)
		return res.StatusCode, env.Error.Code, string(raw)
	}
	grant := func(clientID, secret string) map[string]any {
		return map[string]any{"grant_type": "client_credentials", "client_id": clientID, "client_secret": secret}
	}

	t.Run("the right secret is accepted", func(t *testing.T) {
		status, _, body := post(grant(c.ClientID, c.Secret))
		require.Equal(t, http.StatusOK, status, body)
		require.Contains(t, body, "access_token")
	})

	var wrongSecretBody string
	t.Run("a wrong secret is refused", func(t *testing.T) {
		status, code, body := post(grant(c.ClientID, c.Secret+"x"))
		require.Equal(t, http.StatusUnauthorized, status)
		require.Equal(t, "invalid_client", code)
		require.NotContains(t, body, "access_token")
		wrongSecretBody = body
	})
	t.Run("an empty secret is refused", func(t *testing.T) {
		status, code, _ := post(grant(c.ClientID, ""))
		require.Equal(t, http.StatusUnauthorized, status)
		require.Equal(t, "invalid_client", code)
	})
	t.Run("an unknown client is refused with the same answer as a wrong secret", func(t *testing.T) {
		status, code, body := post(grant("no-such-client", c.Secret))
		require.Equal(t, http.StatusUnauthorized, status)
		require.Equal(t, "invalid_client", code)
		require.Equal(t, wrongSecretBody, body, "the answer must not say which half was wrong")
	})
	t.Run("another grant type is refused", func(t *testing.T) {
		for _, gt := range []string{"password", "authorization_code", "refresh_token", ""} {
			status, code, body := post(map[string]any{
				"grant_type": gt, "client_id": c.ClientID, "client_secret": c.Secret,
			})
			require.Equal(t, http.StatusBadRequest, status, "grant_type %q: %s", gt, body)
			require.Equal(t, "unsupported_grant_type", code)
			require.NotContains(t, body, "access_token")
		}
	})
}

// A client_id Postgres cannot hold (a NUL, or bytes that are not UTF-8) names no
// client, so it is the usual invalid_client refusal and not a fault: a 500 with
// an ERROR line on a healthy database, as it was before the lookup guard.
func TestOAuthToken_AClientIDPostgresCannotHoldIsInvalidClient(t *testing.T) {
	cases := []struct {
		name     string
		in       tokenReq
		wantAuth bool // the Basic challenge: only when Basic named the client
	}{
		{"JSON NUL", tokenReq{contentType: "application/json",
			body: `{"grant_type":"client_credentials","client_id":"c\u0000","client_secret":"s"}`}, false},
		{"form NUL", tokenReq{contentType: formType,
			body: form("grant_type", "client_credentials", "client_id", "c\x00", "client_secret", "s")}, false},
		{"form bad UTF-8", tokenReq{contentType: formType,
			body: form("grant_type", "client_credentials", "client_id", "c\xff", "client_secret", "s")}, false},
		{"Basic NUL", tokenReq{contentType: formType, body: form("grant_type", "client_credentials"),
			basic: "Basic " + base64.StdEncoding.EncodeToString([]byte("c%00:s"))}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			logs := captureSignInLog(t)

			res := h.postToken(t, tc.in)

			require.Equal(t, http.StatusUnauthorized, res.status, res.body)
			require.Equal(t, "invalid_client", res.code, res.body)
			require.NotContains(t, logs.String(), "level=ERROR")
			if tc.wantAuth {
				require.True(t, strings.HasPrefix(res.header.Get("WWW-Authenticate"), "Basic"))
			} else {
				require.Empty(t, res.header.Get("WWW-Authenticate"))
			}
		})
	}
}
