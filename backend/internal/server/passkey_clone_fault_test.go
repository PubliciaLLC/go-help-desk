package server_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// When the sessions cannot be ended after a suspected copied key, the answer is a
// 500. "You have been signed out" would be false, and whoever holds the copy may
// still be signed in.
func TestPasskeySignIn_SuspectedCloneWhoseSessionsCannotEndIsA500(t *testing.T) {
	h, s, key := cloneHarness(t, 5)
	h.connAtomic.(*joiningConnectionTx).fail = errors.New("the database is down")

	res, body := signInWithKey(t, h, s, key, 5)

	require.Equal(t, http.StatusInternalServerError, res.StatusCode, "body: %s", body)
	require.Equal(t, "internal_error", errorCodeOfBody(t, body))
	require.NotContains(t, string(body), "signed out")
	require.Equal(t, 1, sessionCount(t, h), "nothing was ended, which is what the 500 says")
}
