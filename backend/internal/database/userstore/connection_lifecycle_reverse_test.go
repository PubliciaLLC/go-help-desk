package userstore_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// seedSession is a signed-in session of owner's: the one an approval is made
// from. It returns the session's id.
func seedSession(t *testing.T, ctx context.Context, ex execer, owner uuid.UUID) string {
	t.Helper()
	id := "sess-" + uuid.NewString()
	// The epoch is read from the account in the same statement, as a sign-in
	// reads it with the password it checks.
	_, err := ex.ExecContext(ctx, `INSERT INTO sessions (id, user_id, data, expires_at, account_epoch)
		SELECT $1, id, '\x00', now() + interval '1 hour', session_epoch FROM users WHERE id = $2`, id, owner)
	require.NoError(t, err)
	return id
}

// seedPending is a pending authorization request for app, not yet approved by
// anybody, with the handle and binding a browser would hold.
func seedPending(t *testing.T, ctx context.Context, ex execer, app uuid.UUID) (handle, binding string) {
	t.Helper()
	handle, binding = "handle-"+uuid.NewString(), "binding-"+uuid.NewString()
	challenge := sha256.Sum256([]byte(strings.Repeat("v", 43)))
	_, err := ex.ExecContext(ctx, `INSERT INTO oauth_authorization_requests
			(handle_hash, binding_hash, origin_key, client_id, redirect_uri, redirect_sent, code_challenge, scopes, resource, expires_at)
		VALUES ($1, $2, '', $3, 'https://app.example/cb', true, $4, ARRAY['tickets:read'], 'https://help.example/mcp',
			now() + interval '10 minutes')`,
		connection.HashSecret(handle), connection.HashSecret(binding), app,
		base64.RawURLEncoding.EncodeToString(challenge[:]))
	require.NoError(t, err)
	return handle, binding
}

// waitForLockWaiters returns once n backends of this database are waiting on a
// lock another holds. It polls the server's own record of who waits on what:
// a handshake with the database, not a guess at how long anything takes.
func waitForLockWaiters(t *testing.T, db *sql.DB, n int, what string) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting int
		if err := db.QueryRow(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND pid <> pg_backend_pid()`).Scan(&waiting); err != nil {
			return false
		}
		return waiting >= n
	}, 20*time.Second, 5*time.Millisecond, what)
}

// The change takes the account's row first; an approval from one of the
// account's sessions arrives meanwhile and queues behind it. When the change
// commits, the approval goes on: it must find that the session it was made
// from has ended with the change, and make nothing. Without that, every
// recovery that leaves the account usable (a reset, an unlock, a new password)
// could be followed by a fresh 90-day connection approved from the very session
// the recovery was meant to end.
//
// A third transaction (the gate) holds the row first, so both the change and
// the approval are seen waiting, in that order, before anything moves: Postgres
// hands a row lock to its waiters in the order they queued.
func TestLifecycle_AnApprovalQueuedBehindTheChangeMakesNothing(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	conns := connectionService(e.db)
	for _, op := range lifecycleOps {
		t.Run(op.name, func(t *testing.T) {
			target := e.person(t)
			app, _ := seedApp(t, ctx, e.db.SQL)
			session := seedSession(t, ctx, e.db.SQL, target.ID)
			handle, binding := seedPending(t, ctx, e.db.SQL, app)

			gate, err := e.db.SQL.BeginTx(ctx, nil)
			require.NoError(t, err)
			t.Cleanup(func() { _ = gate.Rollback() })
			_, err = gate.ExecContext(ctx, `SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE`, target.ID)
			require.NoError(t, err)

			changed := make(chan error, 1)
			go func() { changed <- op.do(e, target, e.admin) }()
			waitForLockWaiters(t, e.db.SQL, 1, "the change never waited for the account's row")

			// The role the page would show after a role change is the new one:
			// an attacker driving the approval sends whatever role it likes.
			shown := user.RoleStaff
			if op.roleAfter != "" {
				shown = op.roleAfter
			}
			approved := make(chan error, 1)
			go func() {
				_, err := conns.Approve(ctx, connection.ApproveInput{
					Handle: handle, Binding: binding, UserID: target.ID, SessionID: session,
					ShownRole: shown, Scopes: []string{"tickets:read"},
				})
				approved <- err
			}()
			waitForLockWaiters(t, e.db.SQL, 2, "the approval never queued behind the change")

			require.NoError(t, gate.Commit())
			require.NoError(t, <-changed)
			require.ErrorIs(t, <-approved, refusal(op), "the approval came after the change, from a session the change ended")

			require.Equal(t, none, e.held(t, target.ID), "no connection, token or code")
			var entries int
			require.NoError(t, e.db.SQL.QueryRow(`SELECT count(*) FROM audit_log
				WHERE action IN ('connection_approved', 'connections_revoked') AND (actor_id = $1 OR entity_id = $1)`,
				target.ID).Scan(&entries))
			require.Zero(t, entries, "the change found nothing to revoke, and nothing was approved")
		})
	}
}

// "Disconnect all" (the person's own, or an administrator's for one person)
// takes the account's row before it deletes: an approval holding the row with
// its connection written but not committed is waited for, and the connection
// goes with the rest. A delete that did not wait could not see the uncommitted
// row and left it behind.
func TestRevokeAllForUser_WaitsForAnApprovalInFlight(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	conns := connectionService(e.db)
	for _, reason := range []string{connection.ReasonOwner, connection.ReasonAdmin} {
		t.Run(reason, func(t *testing.T) {
			target := e.person(t)
			app, clientID := seedApp(t, ctx, e.db.SQL)

			approval, err := e.db.SQL.BeginTx(ctx, nil)
			require.NoError(t, err)
			t.Cleanup(func() { _ = approval.Rollback() })
			_, err = approval.ExecContext(ctx, `SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE`, target.ID)
			require.NoError(t, err)
			seedConnection(t, ctx, approval, target.ID, app, clientID)

			done := make(chan error, 1)
			go func() {
				_, err := conns.RevokeAllForUser(ctx, e.admin, target.ID, reason)
				done <- err
			}()
			waitForLockWaiters(t, e.db.SQL, 1, "disconnect all never waited for the account's row")
			require.NoError(t, approval.Commit())
			require.NoError(t, <-done)

			require.Equal(t, none, e.held(t, target.ID), "the connection approved while it waited went too")
		})
	}
}

// A role "change" to the role the account already holds changes nothing: it
// ends no connection, no session and no key, and writes no entry. The test is
// in the statement, not only in the handler's earlier read, so it holds when
// two administrators send the same change at once.
func TestRoleChange_ToTheSameRoleIsANoOp(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()

	t.Run("on its own", func(t *testing.T) {
		target := e.person(t)
		app, clientID := seedApp(t, ctx, e.db.SQL)
		seedConnection(t, ctx, e.db.SQL, target.ID, app, clientID)
		session := seedSession(t, ctx, e.db.SQL, target.ID)

		require.NoError(t, e.svc.SetRole(ctx, target.ID, user.RoleStaff, &e.admin))

		require.Equal(t, held{grants: 1, tokens: 2, requests: 1}, e.held(t, target.ID))
		require.Zero(t, connectionEntryCount(t, e, target.ID))
		var sessions int
		require.NoError(t, e.db.SQL.QueryRow(`SELECT count(*) FROM sessions WHERE id = $1`, session).Scan(&sessions))
		require.Equal(t, 1, sessions, "the session is not ended by a change that did not happen")
	})

	// The first administrator's change commits while the second's statement
	// waits for the row; the person approves a connection the moment the
	// first lands. The second statement then finds the role already set and
	// must leave that connection alone.
	t.Run("the second of two identical changes", func(t *testing.T) {
		target := e.person(t)
		app, clientID := seedApp(t, ctx, e.db.SQL)

		first, err := e.db.SQL.BeginTx(ctx, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = first.Rollback() })
		_, err = first.ExecContext(ctx, `UPDATE users SET role = 'user' WHERE id = $1`, target.ID)
		require.NoError(t, err)
		seedConnection(t, ctx, first, target.ID, app, clientID)

		second := make(chan error, 1)
		go func() { second <- e.svc.SetRole(ctx, target.ID, user.RoleUser, &e.admin) }()
		waitForLockWaiters(t, e.db.SQL, 1, "the second change never waited for the row")
		require.NoError(t, first.Commit())

		require.NoError(t, <-second, "the same role is not a refusal")
		require.Equal(t, held{grants: 1, tokens: 2, requests: 1}, e.held(t, target.ID), "a no-op ended a connection")
		require.Zero(t, connectionEntryCount(t, e, target.ID), "and wrote an entry for a change that did not happen")
	})

	t.Run("two at once", func(t *testing.T) {
		target := e.person(t)
		app, clientID := seedApp(t, ctx, e.db.SQL)
		seedConnection(t, ctx, e.db.SQL, target.ID, app, clientID)
		var a, b error
		together(
			func() { a = e.svc.SetRole(ctx, target.ID, user.RoleUser, &e.admin) },
			func() { b = e.svc.SetRole(ctx, target.ID, user.RoleUser, &e.admin) },
		)
		require.NoError(t, a)
		require.NoError(t, b)
		require.Equal(t, none, e.held(t, target.ID))
		require.Equal(t, 1, connectionEntryCount(t, e, target.ID), "one change, one entry")
	})
}

func connectionEntryCount(t *testing.T, e *lifecycleEnv, owner uuid.UUID) int {
	t.Helper()
	var n int
	require.NoError(t, e.db.SQL.QueryRow(`SELECT count(*) FROM audit_log
		WHERE entity_type = 'user' AND entity_id = $1 AND action = 'connections_revoked'`, owner).Scan(&n))
	return n
}

// The approving session is the approver's own, unexpired, and named: an empty
// id, another person's session and an expired one each approve nothing.
func TestApprove_TheSessionMustBeTheApproversOwnAndUnexpired(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	target := e.person(t)
	other := e.person(t)
	expired := "sess-" + uuid.NewString()
	_, err := e.db.SQL.ExecContext(ctx, `INSERT INTO sessions (id, user_id, data, expires_at)
		VALUES ($1, $2, '\x00', now() - interval '1 second')`, expired, target.ID)
	require.NoError(t, err)

	for name, session := range map[string]string{
		"no session id":            "",
		"another person's session": seedSession(t, ctx, e.db.SQL, other.ID),
		"an expired session":       expired,
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, e.approveFrom(t, lifecycleOp{}, target.ID, session), connection.ErrSessionEnded)
			require.Equal(t, none, e.held(t, target.ID))
		})
	}
	t.Run("the approver's own, live: approved", func(t *testing.T) {
		require.NoError(t, e.approveFrom(t, lifecycleOp{}, target.ID, seedSession(t, ctx, e.db.SQL, target.ID)))
	})
}
