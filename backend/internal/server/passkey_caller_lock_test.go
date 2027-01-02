package server_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// B1 at the HTTP layer: a passkey registration that was authenticated before the
// owner changed the account's factors must not write its key, even though its
// body arrived late. The owner's change runs in the beforeWrite hook, after the
// handler has checked the session and finished the ceremony and before the
// credential is written, which is the window a dribbled body leaves open. The
// epoch does not move on either change, so only the caller's own row can refuse.

// A session that proved the TOTP the owner replaces is ended by the replacement,
// so its in-flight key add cannot add a key: 401 session_ended, nothing
// written, and the session is gone.
func TestPasskeyRegister_ARestrictedSessionThatDribblesItsBodyWritesNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	old := directTOTP(t, h)
	owner := staffPasswordLogin(t, h)
	proveTOTP(t, owner, old)
	attacker := staffPasswordLogin(t, h)
	proveTOTP(t, attacker, old)
	challenge := startRegistration(t, attacker)
	key := testutil.NewSoftKey(t, "help.test.local", "https://help.test.local")

	h.srv.SetPasskeyStoreForTest(racingStore{
		Store: h.passkeyStore,
		beforeWrite: func() {
			_, res, body := enrolWith(t, owner, nil)
			require.Equal(t, http.StatusOK, res.StatusCode, "owner's replacement body: %s", body)
		},
	})
	res, body := attacker.send(t, http.MethodPost, "/api/v1/me/passkeys/register/finish",
		json.RawMessage(key.Register(t, challenge)))
	requireEnded(t, res, body)
	require.Zero(t, passkeysOnAccount(t, h), "a key was written by a session the owner restricted")

	res, body = attacker.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the session that proved the replaced authenticator survived; body: %s", body)
}

// A session that ended without the epoch moving (a pre-upgrade session, which
// the owner's first own change deletes by id) cannot add a key either.
func TestPasskeyRegister_AnEndedSessionThatDribblesItsBodyWritesNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	old := directTOTP(t, h)
	owner := staffPasswordLogin(t, h)
	proveTOTP(t, owner, old)
	legacy := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, auth.SessionData{
		UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, FactorVerified: true, ProvedWith: "",
	}))}
	challenge := startRegistration(t, legacy)
	key := testutil.NewSoftKey(t, "help.test.local", "https://help.test.local")

	h.srv.SetPasskeyStoreForTest(racingStore{
		Store: h.passkeyStore,
		beforeWrite: func() {
			_, res, body := enrolWith(t, owner, nil)
			require.Equal(t, http.StatusOK, res.StatusCode, "owner's replacement body: %s", body)
		},
	})
	res, body := legacy.send(t, http.MethodPost, "/api/v1/me/passkeys/register/finish",
		json.RawMessage(key.Register(t, challenge)))
	requireEnded(t, res, body)
	require.Zero(t, passkeysOnAccount(t, h), "a key was written by a session the owner ended")
}
