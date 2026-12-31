package userstore_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The account's security epoch. A change that ends an account's sessions for a
// recovery or a lifecycle reason can delete only the session rows that exist
// when its delete runs. Two kinds escape a delete:
//
//   - a row written while the change waits for the account's row: the change
//     statement's snapshot was taken before the wait, so its delete cannot see
//     it;
//   - a row minted after the change commits, by a request that was
//     authenticated before it (writeSession deletes the old id and inserts a
//     new one carrying the old payload).
//
// Each change adds one to users.session_epoch in the same statement, a session
// carries the epoch of the credential check that minted it (a re-mint copies
// the epoch of the session it replaces), and a session whose epoch is not the
// account's does not load and cannot approve. These tests are the two escapes,
// once per change.

// proofOf is what a caller who just checked u's current password, from a
// session of u's current epoch, holds.
func proofOf(u user.User) user.PasswordProof {
	return user.PasswordProof{VerifiedHash: u.PasswordHash, SessionEpoch: u.SessionEpoch}
}

// proofFrom is proofOf for a change made from a session of u's: the session row
// is the caller the change checks under the lock (PasswordProof.CallerSession).
// The row is a legacy one, which Restricted trusts at load.
func proofFrom(t *testing.T, ex execer, u user.User) user.PasswordProof {
	t.Helper()
	caller := insertSessionRow(t, ex, u.ID, verified(u, ""))
	return user.PasswordProof{VerifiedHash: u.PasswordHash, SessionEpoch: u.SessionEpoch, CallerSession: caller}
}

// seedSessionAt is a session of owner's carrying epoch: what writeSession
// leaves when it re-mints a session that was loaded with that epoch.
func seedSessionAt(t *testing.T, ctx context.Context, ex execer, owner uuid.UUID, epoch int64) string {
	t.Helper()
	id := "sess-" + uuid.NewString()
	_, err := ex.ExecContext(ctx, `INSERT INTO sessions (id, user_id, data, expires_at, account_epoch)
		VALUES ($1, $2, '\x00', now() + interval '1 hour', $3)`, id, owner, epoch)
	require.NoError(t, err)
	return id
}

// sessionEpoch is the epoch a session row carries.
func sessionEpoch(t *testing.T, db *sql.DB, id string) int64 {
	t.Helper()
	var epoch int64
	require.NoError(t, db.QueryRow(`SELECT account_epoch FROM sessions WHERE id = $1`, id).Scan(&epoch))
	return epoch
}

// loads reports whether the session loads, through the read the
// authentication middleware makes on every request.
func (e *lifecycleEnv) loads(t *testing.T, id string) bool {
	t.Helper()
	_, err := e.db.Queries.GetSession(context.Background(), id)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	require.NoError(t, err)
	return true
}

// refusal is what an approval from a session the change ended must fail with:
// the session check, except for disable and delete, which the account row's
// own filter refuses first.
func refusal(op lifecycleOp) error {
	if op.name == "disable" || op.name == "delete" {
		return connection.ErrUserNotEligible
	}
	return connection.ErrSessionEnded
}

func (e *lifecycleEnv) approveFrom(t *testing.T, op lifecycleOp, owner uuid.UUID, session string) error {
	t.Helper()
	ctx := context.Background()
	app, _ := seedApp(t, ctx, e.db.SQL)
	handle, binding := seedPending(t, ctx, e.db.SQL, app)
	shown := user.RoleStaff
	if op.roleAfter != "" {
		shown = op.roleAfter
	}
	_, err := connectionService(e.db).Approve(ctx, connection.ApproveInput{
		Handle: handle, Binding: binding, UserID: owner, SessionID: session,
		ShownRole: shown, Scopes: []string{"tickets:read"},
	})
	return err
}

// A session row written and committed while the change waits for the
// account's row (a sign-in finishing, a step-up rotating its id) is not in the
// change statement's snapshot, so the statement's delete cannot end it. It
// read the account's epoch before the change committed, so the change's bump
// leaves it behind: it does not load and it cannot approve.
func TestEpoch_ASessionWrittenWhileTheChangeWaitsIsDead(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	for _, op := range lifecycleOps {
		t.Run(op.name, func(t *testing.T) {
			target := e.person(t)

			gate, err := e.db.SQL.BeginTx(ctx, nil)
			require.NoError(t, err)
			t.Cleanup(func() { _ = gate.Rollback() })
			_, err = gate.ExecContext(ctx, `SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE`, target.ID)
			require.NoError(t, err)

			changed := make(chan error, 1)
			go func() { changed <- op.do(e, target, e.admin) }()
			waitForLockWaiters(t, e.db.SQL, 1, "the change never waited for the account's row")

			// Minted now, with the epoch the account has now: the change has
			// not committed.
			session := seedSession(t, ctx, e.db.SQL, target.ID)

			require.NoError(t, gate.Commit())
			require.NoError(t, <-changed)

			require.False(t, e.loads(t, session), "a session written while %s waited still loads", op.name)
			require.ErrorIs(t, e.approveFrom(t, op, target.ID, session), refusal(op))
			require.Equal(t, none, e.held(t, target.ID), "no connection, token or code")
		})
	}
}

// A request authenticated with session S before the change, whose handler
// re-mints S after the change has committed (writeSession: delete S, insert
// S' carrying S's payload and S's epoch), leaves a session that is dead on
// arrival: it does not load and it cannot approve.
func TestEpoch_ASessionReMintedAfterTheChangeIsDead(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	for _, op := range lifecycleOps {
		t.Run(op.name, func(t *testing.T) {
			target := e.person(t)
			loaded := seedSession(t, ctx, e.db.SQL, target.ID)
			require.True(t, e.loads(t, loaded), "precondition: the request's session loads")
			epoch := sessionEpoch(t, e.db.SQL, loaded)

			require.NoError(t, op.do(e, target, e.admin))

			reminted := seedSessionAt(t, ctx, e.db.SQL, target.ID, epoch)
			require.False(t, e.loads(t, reminted), "a session re-minted after %s still loads", op.name)
			require.ErrorIs(t, e.approveFrom(t, op, target.ID, reminted), refusal(op))
			require.Equal(t, none, e.held(t, target.ID), "no connection, token or code")
		})
	}
}

// Disable and delete are refused by the account's own state while it lasts;
// the epoch is what keeps a session from before them dead once the account
// is enabled or restored again.
func TestEpoch_ASessionFromBeforeADisableOrDeleteStaysDeadAfterwards(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	cases := []struct {
		name   string
		change func(u user.User) error
		undo   func(u user.User) error
	}{
		{"disable, then enable", func(u user.User) error { return e.svc.Disable(ctx, u.ID, &e.admin) },
			func(u user.User) error { return e.store.Enable(ctx, u.ID) }},
		{"delete, then restore", func(u user.User) error { return e.svc.SoftDelete(ctx, u.ID, &e.admin) },
			func(u user.User) error { testutil.RestoreUser(t, e.db.SQL, u.ID); return nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := e.person(t)
			loaded := seedSession(t, ctx, e.db.SQL, target.ID)
			epoch := sessionEpoch(t, e.db.SQL, loaded)

			require.NoError(t, tc.change(target))
			reminted := seedSessionAt(t, ctx, e.db.SQL, target.ID, epoch)
			require.NoError(t, tc.undo(target))

			require.False(t, e.loads(t, reminted), "a session from before the change came back with the account")
			require.ErrorIs(t, e.approveFrom(t, lifecycleOp{}, target.ID, reminted), connection.ErrSessionEnded)
			fresh := seedSession(t, ctx, e.db.SQL, target.ID)
			require.True(t, e.loads(t, fresh), "a sign-in after the account is back works")
		})
	}
}

// The own password change writes only over what its caller proved: the hash
// the current password was checked against, from a session of the account's
// current epoch. Either one moved, and nothing changes: not the password, not
// the epoch, no session and no connection (the box was ticked).
func TestEpoch_AnOwnPasswordChangeWritesOnlyOverWhatItProved(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	cases := []struct {
		name  string
		proof func(u user.User) user.PasswordProof
		want  error
	}{
		{"the hash moved", func(u user.User) user.PasswordProof {
			return user.PasswordProof{VerifiedHash: "$2a$04$thehashthecallercheckedthehashthecallercheckedthehash", SessionEpoch: u.SessionEpoch}
		}, user.ErrCurrentPasswordChanged},
		{"the epoch moved", func(u user.User) user.PasswordProof {
			return user.PasswordProof{VerifiedHash: u.PasswordHash, SessionEpoch: u.SessionEpoch - 1}
		}, user.ErrSessionStale},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := e.person(t)
			_, err := e.db.SQL.ExecContext(ctx, `UPDATE users SET session_epoch = 5 WHERE id = $1`, target.ID)
			require.NoError(t, err)
			app, clientID := seedApp(t, ctx, e.db.SQL)
			seedConnection(t, ctx, e.db.SQL, target.ID, app, clientID)
			session := seedSession(t, ctx, e.db.SQL, target.ID)
			current, err := e.store.GetByID(ctx, target.ID)
			require.NoError(t, err)

			_, err = e.store.SetPasswordHash(ctx, target.ID, "$2a$04$theattackersnewhashtheattackersnewhashtheattackersne", tc.proof(current), true)
			require.ErrorIs(t, err, tc.want)

			after, err := e.store.GetByID(ctx, target.ID)
			require.NoError(t, err)
			require.Equal(t, current.PasswordHash, after.PasswordHash, "the password is as it was")
			require.Equal(t, int64(5), after.SessionEpoch, "and the epoch")
			require.True(t, e.loads(t, session), "and the sessions")
			require.Equal(t, held{grants: 1, tokens: 2, requests: 1}, e.held(t, target.ID), "and the connections")
		})
	}
	t.Run("both as proved: the change, and the new epoch", func(t *testing.T) {
		target := e.person(t)
		current, err := e.store.GetByID(ctx, target.ID)
		require.NoError(t, err)
		epoch, err := e.store.SetPasswordHash(ctx, target.ID, "$2a$04$theownersnewhashtheownersnewhashtheownersnewhashthe", proofFrom(t, e.db.SQL, current), false)
		require.NoError(t, err)
		require.Equal(t, current.SessionEpoch+1, epoch)
	})
}

// The first second factor ends the sessions only while the account still has
// the epoch of the session asking; from an older one nothing changes.
func TestEpoch_TheFirstSecondFactorFromAStaleSessionChangesNothing(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	target := e.person(t)
	app, clientID := seedApp(t, ctx, e.db.SQL)
	seedConnection(t, ctx, e.db.SQL, target.ID, app, clientID)
	session := seedSession(t, ctx, e.db.SQL, target.ID)
	_, err := e.db.SQL.ExecContext(ctx, `UPDATE users SET session_epoch = 2 WHERE id = $1`, target.ID)
	require.NoError(t, err)
	_, err = e.db.SQL.ExecContext(ctx, `UPDATE sessions SET account_epoch = 2 WHERE id = $1`, session)
	require.NoError(t, err)
	stale := int64(1)

	_, err = connectionService(e.db).EndSessionsAndConnections(ctx, &target.ID, target.ID, connection.ReasonFactorEnrolled, &stale)
	require.ErrorIs(t, err, connection.ErrSessionEnded)

	require.True(t, e.loads(t, session), "no session ended")
	require.Equal(t, held{grants: 1, tokens: 2, requests: 1}, e.held(t, target.ID), "no connection ended")
	var epoch int64
	require.NoError(t, e.db.SQL.QueryRow(`SELECT session_epoch FROM users WHERE id = $1`, target.ID).Scan(&epoch))
	require.Equal(t, int64(2), epoch)
}

// An administrator's password reset is all or nothing: when the account's
// sessions cannot be ended, nothing of the reset happens. The password, the
// epoch, the sessions, the connections and the keys are as they were.
func TestAdminPasswordReset_ASessionEndThatFailsChangesNothing(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	target := e.person(t)
	app, clientID := seedApp(t, ctx, e.db.SQL)
	seedConnection(t, ctx, e.db.SQL, target.ID, app, clientID)
	session := seedSession(t, ctx, e.db.SQL, target.ID)
	_, err := e.db.SQL.ExecContext(ctx, `INSERT INTO api_keys (id, name, hashed_token, user_id, scopes, created_at)
		VALUES ($1, 'k', $2, $3, '{tickets:read}', now())`, uuid.New(), "h-"+uuid.NewString(), target.ID)
	require.NoError(t, err)
	_, err = e.db.SQL.ExecContext(ctx, `
		CREATE FUNCTION refuse_session_end() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'session end refused'; END $$;
		CREATE TRIGGER refuse_session_end BEFORE DELETE ON sessions
		FOR EACH ROW EXECUTE FUNCTION refuse_session_end();`)
	require.NoError(t, err)
	before, err := e.store.GetByID(ctx, target.ID)
	require.NoError(t, err)

	require.Error(t, e.svc.AdminSetPassword(ctx, target.ID, "the-administrators-choice", &e.admin))

	after, err := e.store.GetByID(ctx, target.ID)
	require.NoError(t, err)
	require.Equal(t, before.PasswordHash, after.PasswordHash, "the password is as it was")
	require.Equal(t, before.SessionEpoch, after.SessionEpoch, "and the epoch")
	require.True(t, e.loads(t, session), "and the session")
	require.Equal(t, held{grants: 1, tokens: 2, requests: 1}, e.held(t, target.ID), "and the connection")
	var keys int
	require.NoError(t, e.db.SQL.QueryRow(`SELECT count(*) FROM api_keys WHERE user_id = $1`, target.ID).Scan(&keys))
	require.Equal(t, 1, keys, "and the key")
}

// "Also revoke API keys" is part of the reset's transaction:
// a key revocation that fails undoes the password, the epoch, the session and
// the connection with it, and the administrator is told the reset failed.
// It used to be a step after the committed reset, which a failure skipped.
func TestAdminPasswordReset_AKeyRevocationThatFailsChangesNothing(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	target := e.person(t)
	app, clientID := seedApp(t, ctx, e.db.SQL)
	seedConnection(t, ctx, e.db.SQL, target.ID, app, clientID)
	session := seedSession(t, ctx, e.db.SQL, target.ID)
	_, err := e.db.SQL.ExecContext(ctx, `INSERT INTO api_keys (id, name, hashed_token, user_id, scopes, created_at)
		VALUES ($1, 'k', $2, $3, '{tickets:read}', now())`, uuid.New(), "h-"+uuid.NewString(), target.ID)
	require.NoError(t, err)
	_, err = e.db.SQL.ExecContext(ctx, `
		CREATE FUNCTION refuse_key_delete() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'key delete refused'; END $$;
		CREATE TRIGGER refuse_key_delete BEFORE DELETE ON api_keys
		FOR EACH ROW EXECUTE FUNCTION refuse_key_delete();`)
	require.NoError(t, err)
	before, err := e.store.GetByID(ctx, target.ID)
	require.NoError(t, err)

	require.Error(t, e.svc.AdminResetPassword(ctx, target.ID, "the-administrators-choice", &e.admin, true))

	after, err := e.store.GetByID(ctx, target.ID)
	require.NoError(t, err)
	require.Equal(t, before.PasswordHash, after.PasswordHash, "the password is as it was")
	require.Equal(t, before.SessionEpoch, after.SessionEpoch, "and the epoch")
	require.True(t, e.loads(t, session), "and the session")
	require.Equal(t, held{grants: 1, tokens: 2, requests: 1}, e.held(t, target.ID), "and the connection")
	var keys int
	require.NoError(t, e.db.SQL.QueryRow(`SELECT count(*) FROM api_keys WHERE user_id = $1`, target.ID).Scan(&keys))
	require.Equal(t, 1, keys, "and the key")
}

// And the forward case on a committed database: the keys go with the
// password, and the api_keys_revoked entry with them, naming the reason.
func TestAdminPasswordReset_RevokesKeysInItsTransaction(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	target := e.person(t)
	_, err := e.db.SQL.ExecContext(ctx, `INSERT INTO api_keys (id, name, hashed_token, user_id, scopes, created_at)
		VALUES ($1, 'k', $2, $3, '{tickets:read}', now())`, uuid.New(), "h-"+uuid.NewString(), target.ID)
	require.NoError(t, err)

	require.NoError(t, e.svc.AdminResetPassword(ctx, target.ID, "the-administrators-choice", &e.admin, true))

	var keys, entries int
	require.NoError(t, e.db.SQL.QueryRow(`SELECT count(*) FROM api_keys WHERE user_id = $1`, target.ID).Scan(&keys))
	require.Zero(t, keys)
	require.NoError(t, e.db.SQL.QueryRow(`SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'api_keys_revoked'
		AND after->>'keys_revoked' = '1' AND after->>'key_revocation_reason' = 'password_reset'`, target.ID).Scan(&entries))
	require.Equal(t, 1, entries)
}
