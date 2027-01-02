package server_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// Fable S2: the apps box on a passkey registration needs the connection
// service. A server without it refuses the request before the challenge is
// taken and before anything is written, rather than storing the key and then
// answering 500 with the key kept.
func TestPasskeyRegister_AppsBoxWithoutTheConnectionServiceWritesNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	directTOTP(t, h)
	s := verifiedSession(t, h, h.staffID, user.RoleStaff)
	before := passkeysOnAccount(t, h)

	challenge := startRegistration(t, s)
	key := testutil.NewSoftKey(t, "help.test.local", "https://help.test.local")
	answer := key.Register(t, challenge)

	h.srv.WithoutConnectionsForTest()
	res, body := finishRegistration(t, s, "name=Laptop&disconnect_apps=true", answer)
	require.Equal(t, http.StatusInternalServerError, res.StatusCode, "body: %s", body)
	require.Equal(t, before, passkeysOnAccount(t, h), "the key was stored although the apps box could not run")
}
