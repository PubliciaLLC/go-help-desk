package userstore_test

import (
	"bytes"
	"context"
	"encoding/gob"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// S1 WP4, at the store: EndRestrictedSessions on a real pool, where its
// transaction is real. The server harness runs the store without one, so the
// all-or-nothing and the refusal are pinned here.

type endRig struct {
	t      *testing.T
	db     *testutil.DB
	store  *userstore.Store
	userID uuid.UUID
}

func newEndRig(t *testing.T, factor bool) *endRig {
	t.Helper()
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	r := &endRig{t: t, db: db, store: userstore.NewWithDB(dbgen.New(db.SQL), db.SQL)}
	turnMFAOn(t, db.SQL)
	r.userID = seedUserForClaim(t, r.store)
	if factor {
		_, err := db.SQL.Exec(`UPDATE users SET mfa_enabled = true, mfa_secret = 'END-UNVERIFIED-SECRET' WHERE id = $1`, r.userID)
		require.NoError(t, err)
	}
	return r
}

// session writes a session of the account that carries sd, and returns its id.
func (r *endRig) session(sd auth.SessionData) string {
	r.t.Helper()
	gob.Register(auth.SessionData{})
	var buf bytes.Buffer
	require.NoError(r.t, gob.NewEncoder(&buf).Encode(map[any]any{auth.SessionDataKey: sd}))
	id := "end-" + uuid.NewString()
	_, err := r.db.SQL.Exec(`INSERT INTO sessions (id, user_id, data, expires_at, account_epoch)
		SELECT $1, id, $3, now() + interval '1 hour', session_epoch FROM users WHERE id = $2`, id, r.userID, buf.Bytes())
	require.NoError(r.t, err)
	return id
}

func (r *endRig) exists(id string) bool {
	r.t.Helper()
	var n int
	require.NoError(r.t, r.db.SQL.QueryRow(`SELECT count(*) FROM sessions WHERE id = $1`, id).Scan(&n))
	return n == 1
}

func (r *endRig) sd(proved string) auth.SessionData {
	return auth.SessionData{UserID: r.userID, Role: user.RoleStaff, MFAPassed: true, FactorVerified: proved != "", ProvedWith: proved}
}

// An account with no second factor is refused under the lock, and nothing
// ends: the refusal is the account's state, not a list the caller brought.
func TestEndRestrictedSessions_NoSecondFactorIsRefusedAndEndsNothing(t *testing.T) {
	r := newEndRig(t, false)
	password := r.session(auth.SessionData{UserID: r.userID, Role: user.RoleStaff, MFAPassed: true})

	_, err := r.store.EndRestrictedSessions(context.Background(), r.userID, password, true)

	require.ErrorIs(t, err, user.ErrNoSecondFactor)
	require.True(t, r.exists(password), "a refused end ended a session")
}

// A failure after the sessions were deleted and before the answer goes ends
// nothing: the transaction rolls back, sessions included. The failure is an
// audit insert the database refuses, scoped to this account.
func TestEndRestrictedSessions_FailureEndsNothing(t *testing.T) {
	r := newEndRig(t, true)
	caller := r.session(r.sd("totp:0000000000000000")) // restricted: its proof is not the account's
	other := r.session(r.sd("totp:0000000000000000"))
	verified := r.session(r.sd("sso"))

	fn := "fail_end_" + uuid.NewString()[:8]
	_, err := r.db.SQL.Exec(`CREATE FUNCTION ` + fn + `() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'injected audit failure'; END $$`)
	require.NoError(t, err)
	_, err = r.db.SQL.Exec(`CREATE TRIGGER ` + fn + ` BEFORE INSERT ON audit_log
		FOR EACH ROW WHEN (NEW.action = 'sessions_revoked_by_owner' AND NEW.entity_id = '` + r.userID.String() + `')
		EXECUTE FUNCTION ` + fn + `()`)
	require.NoError(t, err)

	_, err = r.store.EndRestrictedSessions(context.Background(), r.userID, caller, true)

	require.Error(t, err)
	require.True(t, r.exists(caller), "the caller was ended by a transaction that failed")
	require.True(t, r.exists(other), "a session was ended by a transaction that failed")
	require.True(t, r.exists(verified))
}

// The same end, with the audit insert allowed, does end the restricted
// sessions: the trigger above is what made the difference.
func TestEndRestrictedSessions_SucceedsWithoutTheFailure(t *testing.T) {
	r := newEndRig(t, true)
	caller := r.session(r.sd("totp:0000000000000000"))
	verified := r.session(r.sd("sso"))

	res, err := r.store.EndRestrictedSessions(context.Background(), r.userID, caller, false)

	require.NoError(t, err)
	require.Equal(t, 1, res.SessionsEnded)
	require.True(t, res.CallerEnded)
	require.False(t, r.exists(caller))
	require.True(t, r.exists(verified))
}

// A caller that has ended (its row is gone, an owner's change ended it while the
// request was in flight) ends nothing: ErrSessionStale, and the restricted
// sessions the account still holds survive.
func TestEndRestrictedSessions_EndedCallerEndsNothing(t *testing.T) {
	r := newEndRig(t, true)
	restricted := r.session(r.sd("totp:0000000000000000"))
	ended := "end-gone-" + uuid.NewString()

	_, err := r.store.EndRestrictedSessions(context.Background(), r.userID, ended, true)

	require.ErrorIs(t, err, user.ErrSessionStale)
	require.True(t, r.exists(restricted), "a refused end ended a session")
}
