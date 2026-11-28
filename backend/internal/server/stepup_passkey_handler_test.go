package server_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// C-02 at handler level: a passkey assertion from a key the account already had
// is a proof, and registering a key is not. Both through the real routes with a
// software authenticator, so reverting a handler to set the fields inline
// without ProvedAt fails here (the helper-level test cannot see that).

func TestProvedAt_PasskeySignInHandlerIsAProof(t *testing.T) {
	h, _, key := cloneHarness(t, 5)
	s, stale := h.staleSessionFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})

	res, body := signInWithKey(t, h, s, key, 6)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	sd := sessionFrom(t, h, s.jar)
	require.True(t, sd.ProvedAt.After(stale))
	requireJustNow(t, sd.ProvedAt, "an assertion from a key the account already had proves it")
}

func TestProvedAt_PasskeyRegisterHandlerNeverRefreshesIt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	s, aged := h.agedSessionFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})

	res, body := registerKey(t, s)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	sd := sessionFrom(t, h, s.jar)
	require.True(t, sd.FactorVerified, "the key was registered")
	require.True(t, sd.ProvedAt.Equal(aged), "a key added by a borrowed session is not a proof: ProvedAt %v, want the earlier %v", sd.ProvedAt, aged)
}
