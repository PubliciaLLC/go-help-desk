package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// A passkey name Postgres cannot store is refused before the challenge is taken,
// so the same authenticator answer finishes once the name is right.
func TestPasskeyRegisterFinish_ANameWithANULIs400AndTheChallengeSurvives(t *testing.T) {
	for _, query := range []string{"name=a%00b", "name=a%FFb"} {
		t.Run(query, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			mfaOptionalForStaff(t, h)
			s := staffPasswordLogin(t, h)

			logs := captureSignInLog(t)
			challenge := startRegistration(t, s)
			answer := testutil.NewSoftKey(t, "help.test.local", "https://help.test.local").Register(t, challenge)

			res, body := finishRegistration(t, s, query, answer)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
			require.Contains(t, string(body), "bad_request")
			require.Zero(t, passkeysOnAccount(t, h), "a refused name wrote a key")
			require.NotContains(t, logs.String(), "level=ERROR")

			res, body = finishRegistration(t, s, "name=Laptop", answer)
			require.Equal(t, http.StatusOK, res.StatusCode, "the refused finish used up the challenge; body: %s", body)
			require.EqualValues(t, 1, passkeysOnAccount(t, h))
			keys, err := h.passkeyStore.ListByUser(context.Background(), h.staffID)
			require.NoError(t, err)
			require.Len(t, keys, 1)
			require.Equal(t, "Laptop", keys[0].Name)
		})
	}
}
