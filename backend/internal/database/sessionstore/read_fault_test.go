package sessionstore_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// A session row that cannot be read is a fault, not a fresh session: the caller
// must not treat the browser as signed out. A row that is simply not there (or a
// cookie that does not decode) stays the fresh session it always was.
func TestNew_AReadFaultIsAnError(t *testing.T) {
	st, q, _, cleanup := newStoreWithLifetime(t, 3600)
	defer cleanup()
	value := saveNew(t, st, seedUser(t, q))

	// Healthy: the saved session loads.
	require.False(t, load(t, st, value).IsNew)

	// The same cookie on a request whose context is already cancelled: the row
	// cannot be read, and that is not "no session".
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
	r.AddCookie(&http.Cookie{Name: cookieName, Value: value})
	sess, err := st.New(r, cookieName)
	require.Error(t, err)
	require.NotNil(t, sess, "the session is never nil: the registry sets its name on it")
	require.True(t, sess.IsNew)
}

func TestNew_ANotFoundRowIsStillAFreshSession(t *testing.T) {
	st, _, _, cleanup := newStoreWithLifetime(t, 3600)
	defer cleanup()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(&http.Cookie{Name: cookieName, Value: "not-a-signed-value"})
	sess, err := st.New(r, cookieName)
	require.NoError(t, err)
	require.True(t, sess.IsNew)
}
