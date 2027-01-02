package sessionstore_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/sessions"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/sessionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// rotateStore is a store on a database of the test's own, so two connections
// can contend for the account's row the way a factor write and a re-mint do.
// Committed rows are fine here: nothing else shares this database.
func rotateStore(t *testing.T) (*sessionstore.Store, *dbgen.Queries, *testutil.DB, func()) {
	t.Helper()
	db, closeDB := testutil.NewIsolatedDB(t)
	q := dbgen.New(db.SQL)
	st := sessionstore.New(q, hashKey, blockKey, &sessions.Options{
		Path: "/", MaxAge: 3600, HttpOnly: true,
	}).WithDB(db.SQL)
	return st, q, db, closeDB
}

func sessionRowsOf(t *testing.T, db *testutil.DB, userID string) int {
	t.Helper()
	var n int
	require.NoError(t, db.SQL.QueryRow("SELECT count(*) FROM sessions WHERE user_id = $1", userID).Scan(&n))
	return n
}

// TestRotate_ReplacesTheRowAndTheOldIdStopsLoading is the ordinary case: the
// caller's row is there, so the rotation leaves one row, under a new id, and
// the old id no longer authenticates.
func TestRotate_ReplacesTheRowAndTheOldIdStopsLoading(t *testing.T) {
	st, q, db, closeDB := rotateStore(t)
	defer closeDB()
	uid := seedUser(t, q)
	old := saveNew(t, st, uid)
	sess := load(t, st, old)
	oldID := sess.ID
	require.NotEmpty(t, oldID)

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	ok, err := st.Rotate(r, w, sess)
	require.NoError(t, err)
	require.True(t, ok, "a live row must rotate")
	require.NotEqual(t, oldID, sess.ID, "the rotated session carries a new id")

	require.Equal(t, 1, sessionRowsOf(t, db, uid.String()), "exactly the new row remains")
	require.True(t, load(t, st, cookieValueOf(t, w)).IsNew == false, "the new cookie loads")
	require.True(t, load(t, st, old).IsNew, "the old cookie no longer loads")
}

// TestMint_WaitsForAnOwnerFactorWriteAndRefusesAnEndedRow stages the rotation
// race (N-1): a factor write holds the account's row, the re-mint queues behind
// it, and the write ends the caller's session and commits. The re-mint must
// answer ended and leave no row, so a restricted session cannot come back on
// an account with no factor.
func TestMint_WaitsForAnOwnerFactorWriteAndRefusesAnEndedRow(t *testing.T) {
	st, q, db, closeDB := rotateStore(t)
	defer closeDB()
	ctx := context.Background()
	uid := seedUser(t, q)
	old := saveNew(t, st, uid)
	sess := load(t, st, old)
	oldID := sess.ID
	require.NotEmpty(t, oldID)

	// The factor write: it takes the account's row first, as a factor change does.
	writer, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = writer.Rollback() }()
	_, err = writer.ExecContext(ctx, "SELECT id FROM users WHERE id = $1 FOR UPDATE", uid)
	require.NoError(t, err)

	type result struct {
		ok  bool
		err error
	}
	done := make(chan result, 1)
	go func() {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()
		ok, err := st.Rotate(r, w, sess)
		done <- result{ok, err}
	}()

	// The re-mint must be queued behind the write, not racing past it.
	require.Eventually(t, func() bool {
		var n int
		err := db.SQL.QueryRow(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
		return err == nil && n > 0
	}, 10*time.Second, 10*time.Millisecond, "the re-mint should queue behind the factor write")

	// The write ends the caller's row, then commits.
	_, err = writer.ExecContext(ctx, "DELETE FROM sessions WHERE id = $1", oldID)
	require.NoError(t, err)
	require.NoError(t, writer.Commit())

	var res result
	select {
	case res = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the re-mint did not return after the factor write committed")
	}
	require.NoError(t, res.err)
	require.False(t, res.ok, "a re-mint whose row the write ended must refuse")
	require.Equal(t, 0, sessionRowsOf(t, db, uid.String()), "a refused re-mint writes no row")
}

// cookieValueOf returns the value of the first Set-Cookie on w.
func cookieValueOf(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	cs := w.Result().Cookies()
	require.Len(t, cs, 1)
	return cs[0].Value
}

// A session that ran out while the request was in flight is ended, like one
// whose row is gone: the rotation refuses and writes nothing.
func TestRotate_RefusesARowThatHasExpired(t *testing.T) {
	st, q, db, closeDB := rotateStore(t)
	defer closeDB()
	uid := seedUser(t, q)
	sess := load(t, st, saveNew(t, st, uid))
	_, err := db.SQL.Exec(`UPDATE sessions SET expires_at = clock_timestamp() - interval '1 second' WHERE id = $1`, sess.ID)
	require.NoError(t, err)

	w := httptest.NewRecorder()
	ok, err := st.Rotate(httptest.NewRequest(http.MethodGet, "/", nil), w, sess)
	require.NoError(t, err)
	require.False(t, ok)
	require.Empty(t, w.Result().Cookies())
	require.LessOrEqual(t, sessionRowsOf(t, db, uid.String()), 1, "no new row")
}
