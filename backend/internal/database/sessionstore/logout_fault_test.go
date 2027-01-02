package sessionstore_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/sessions"
	"github.com/stretchr/testify/require"
)

// Logout that cannot delete the row still clears the browser's cookie: the
// browser must forget the id whatever happened to the row, and the row's fault
// is the caller's to report.
func TestSave_ADeleteThatFailsStillClearsTheCookie(t *testing.T) {
	st, q, _, cleanup := newStoreWithLifetime(t, 3600)
	defer cleanup()
	value := saveNew(t, st, seedUser(t, q))
	sess := load(t, st, value)
	require.False(t, sess.IsNew)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequest(http.MethodPost, "/", nil).WithContext(ctx)
	sess.Options = &sessions.Options{MaxAge: -1}
	w := httptest.NewRecorder()
	err := st.Save(r, w, sess)
	require.Error(t, err, "the row was not deleted, and that is reported")

	var cleared *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == cookieName {
			cleared = c
		}
	}
	require.NotNil(t, cleared, "the cookie is cleared whatever happened to the row")
	require.Empty(t, cleared.Value)
	require.Less(t, cleared.MaxAge, 0)
}
