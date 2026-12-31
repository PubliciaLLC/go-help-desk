package userstore_test

import (
	"context"
	"database/sql"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/connectionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/passwordresetstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/passwordreset"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// These tests COMMIT, in a database of their own, because what they show is
// two connections waiting on one another's row locks, which one rolled-back
// transaction cannot.

type lifecycleOp struct {
	name string
	do   func(e *lifecycleEnv, u user.User, actor uuid.UUID) error
	// roleAfter is the account's role once the change is made, when it
	// changes one.
	roleAfter user.Role
}

// every change that must end an account's connections, as the server runs it.
var lifecycleOps = []lifecycleOp{
	{"role change", func(e *lifecycleEnv, u user.User, a uuid.UUID) error {
		return e.svc.SetRole(context.Background(), u.ID, user.RoleUser, &a)
	}, user.RoleUser},
	{"disable", func(e *lifecycleEnv, u user.User, a uuid.UUID) error {
		return e.svc.Disable(context.Background(), u.ID, &a)
	}, ""},
	{"delete", func(e *lifecycleEnv, u user.User, a uuid.UUID) error {
		return e.svc.SoftDelete(context.Background(), u.ID, &a)
	}, ""},
	{"password reset", func(e *lifecycleEnv, u user.User, a uuid.UUID) error {
		return e.svc.AdminSetPassword(context.Background(), u.ID, "a-new-long-passphrase", &a)
	}, ""},
	{"MFA reset", func(e *lifecycleEnv, u user.User, a uuid.UUID) error {
		return e.svc.ResetMFA(context.Background(), u.ID, &a)
	}, ""},
	{"unlock", func(e *lifecycleEnv, u user.User, _ uuid.UUID) error {
		return e.store.Unlock(context.Background(), u.ID, "$2a$04$unlockedpasswordhashunlockedpasswordhashunlockedpassw")
	}, ""},
	{"own password change", func(e *lifecycleEnv, u user.User, _ uuid.UUID) error {
		// From a session of the account's current epoch, with the password
		// it holds: the change itself, not a stale one.
		current, err := e.store.GetByID(context.Background(), u.ID)
		if err != nil {
			return err
		}
		_, err = e.svc.SetPassword(context.Background(), u.ID, "an-owner-chosen-passphrase", proofFrom(e.t, e.db.SQL, current), true)
		return err
	}, ""},
	{"emailed-link password reset", func(e *lifecycleEnv, u user.User, _ uuid.UUID) error {
		return e.emailedReset(u)
	}, ""},
	{"administrator removes a passkey", func(e *lifecycleEnv, u user.User, a uuid.UUID) error {
		return e.svc.AdminRemovePasskey(context.Background(), u.ID, e.passkey(u.ID), &a)
	}, ""},
	// The three that end sessions and connections together through the
	// connection service rather than an account statement.
	{"sign out everywhere with the box", func(e *lifecycleEnv, u user.User, _ uuid.UUID) error {
		_, err := connectionService(e.db).EndSessionsAndConnections(context.Background(), &u.ID, u.ID, connection.ReasonOwnerSignOut, nil)
		return err
	}, ""},
	{"suspected cloned passkey", func(e *lifecycleEnv, u user.User, _ uuid.UUID) error {
		_, err := connectionService(e.db).EndSessionsAndConnections(context.Background(), nil, u.ID, connection.ReasonPasskeySuspect, nil)
		return err
	}, ""},
	{"first second factor", func(e *lifecycleEnv, u user.User, _ uuid.UUID) error {
		// From a session of the account's current epoch.
		current, err := e.store.GetByID(context.Background(), u.ID)
		if err != nil {
			return err
		}
		_, err = connectionService(e.db).EndSessionsAndConnections(context.Background(), &u.ID, u.ID, connection.ReasonFactorEnrolled, &current.SessionEpoch)
		return err
	}, ""},
}

type lifecycleEnv struct {
	t     *testing.T
	db    *testutil.DB
	store *userstore.Store
	svc   *user.Service
	reset *passwordreset.Service
	admin uuid.UUID
}

// passkey gives the account one passkey and returns its id.
func (e *lifecycleEnv) passkey(id uuid.UUID) uuid.UUID {
	return seedPasskey(e.t, e.db.Queries, id)
}

// emailedReset is the "forgot password" flow from the link on: a link is issued
// for the account and spent with a new password.
func (e *lifecycleEnv) emailedReset(u user.User) error {
	raw, hash, err := auth.GenerateToken()
	if err != nil {
		return err
	}
	if err := passwordresetstore.NewWithDB(e.db.Queries, e.db.SQL).Issue(context.Background(), u.ID, hash, u.Email, time.Hour); err != nil {
		return err
	}
	_, err = e.reset.Reset(context.Background(), raw, "a-brand-new-passphrase")
	return err
}

func newLifecycleEnv(t *testing.T) *lifecycleEnv {
	t.Helper()
	db, closeDB := freshDatabase(t)
	t.Cleanup(closeDB)
	store := userstore.NewWithDB(db.Queries, db.SQL).WithKey(testAtRestKey())
	e := &lifecycleEnv{
		t: t, db: db, store: store,
		svc: user.NewService(store, auth.KeyCeiling, user.WithAuditStore(auditstore.New(db.Queries)), user.WithBcryptCost(4)),
	}
	// Two administrators, so no change here is the last-administrator refusal.
	e.reset = passwordreset.NewService(passwordresetstore.NewWithDB(db.Queries, db.SQL), e.svc, nil, nil,
		auditstore.New(db.Queries), nil, "https://help.example", nil)
	e.admin = seedAdmin(t, store)
	seedAdmin(t, store)
	return e
}

func (e *lifecycleEnv) person(t *testing.T) user.User {
	t.Helper()
	u := user.User{
		ID: uuid.New(), Email: "life-" + uuid.NewString() + "@test.local", DisplayName: "Life",
		PasswordHash: "$2a$04$seededpasswordhashseededpasswordhashseededpasswordha", Role: user.RoleStaff, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, e.store.Create(context.Background(), u))
	return u
}

func (e *lifecycleEnv) held(t *testing.T, owner uuid.UUID) held {
	t.Helper()
	var h held
	require.NoError(t, e.db.SQL.QueryRow(`SELECT
		(SELECT count(*) FROM oauth_grants WHERE user_id = $1),
		(SELECT count(*) FROM oauth_tokens t JOIN oauth_grants g ON g.id = t.grant_id WHERE g.user_id = $1),
		(SELECT count(*) FROM oauth_authorization_requests WHERE user_id = $1)`, owner).Scan(&h.grants, &h.tokens, &h.requests))
	return h
}

// The connection's entry and the change commit together: when the entry cannot
// be written, neither the account nor its connections change.
func TestLifecycle_AuditFailureUndoesTheChange(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	_, err := e.db.SQL.ExecContext(ctx, `
		CREATE FUNCTION refuse_connection_entry() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'audit refused'; END $$;
		CREATE TRIGGER refuse_connection_entry BEFORE INSERT ON audit_log
		FOR EACH ROW WHEN (NEW.action = 'connections_revoked') EXECUTE FUNCTION refuse_connection_entry();`)
	require.NoError(t, err)

	for _, op := range lifecycleOps {
		t.Run(op.name, func(t *testing.T) {
			target := e.person(t)
			app, clientID := seedApp(t, ctx, e.db.SQL)
			seedConnection(t, ctx, e.db.SQL, target.ID, app, clientID)

			require.Error(t, op.do(e, target, e.admin), "the entry could not be written, so the change fails")

			require.Equal(t, held{grants: 1, tokens: 2, requests: 1}, e.held(t, target.ID), "the connection is as it was")
			var role string
			var disabled bool
			var deleted sql.NullTime
			require.NoError(t, e.db.SQL.QueryRow(`SELECT role, disabled, deleted_at FROM users WHERE id = $1`, target.ID).Scan(&role, &disabled, &deleted))
			require.Equal(t, "staff", role)
			require.False(t, disabled)
			require.False(t, deleted.Valid, "and so is the account")
		})
	}
}

// The entry and the change are one commit, the other way round too: when the
// transaction cannot commit (a deferred constraint refuses it at the end), the
// entry written inside it is gone with the change, so the log never says
// "connections revoked" for an account whose connections are still there.
func TestLifecycle_EntryDoesNotOutliveAFailedCommit(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	_, err := e.db.SQL.ExecContext(ctx, `
		CREATE FUNCTION refuse_at_commit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'refused at commit'; END $$;
		CREATE CONSTRAINT TRIGGER refuse_at_commit AFTER UPDATE ON users
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
		WHEN (NEW.role = 'user' OR NEW.disabled) EXECUTE FUNCTION refuse_at_commit();`)
	require.NoError(t, err)

	for _, op := range lifecycleOps[:2] { // role change to user, disable
		t.Run(op.name, func(t *testing.T) {
			target := e.person(t)
			app, clientID := seedApp(t, ctx, e.db.SQL)
			seedConnection(t, ctx, e.db.SQL, target.ID, app, clientID)

			require.Error(t, op.do(e, target, e.admin))

			require.Equal(t, held{grants: 1, tokens: 2, requests: 1}, e.held(t, target.ID))
			var n int
			require.NoError(t, e.db.SQL.QueryRow(`SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'connections_revoked'`, target.ID).Scan(&n))
			require.Zero(t, n, "no entry for a change that did not happen")
		})
	}
}

// A link for an account that cannot take it (disabled after the mail went out)
// is spent all the same, and its connections stay as they are: the statement
// deletes the link and changes nothing else, and that has to COMMIT. A runner
// that rolled back on "no row" would give the link back.
func TestLifecycle_EmailedLinkForADisabledAccountIsSpentAndTouchesNothing(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	target := e.person(t)
	app, clientID := seedApp(t, ctx, e.db.SQL)
	seedConnection(t, ctx, e.db.SQL, target.ID, app, clientID)
	_, err := e.db.SQL.ExecContext(ctx, `UPDATE users SET disabled = true WHERE id = $1`, target.ID)
	require.NoError(t, err)

	require.ErrorIs(t, e.emailedReset(target), passwordreset.ErrTokenInvalid)

	var links int
	require.NoError(t, e.db.SQL.QueryRow(`SELECT count(*) FROM password_reset_tokens WHERE user_id = $1`, target.ID).Scan(&links))
	require.Zero(t, links, "the link is spent")
	require.Equal(t, held{grants: 1, tokens: 2, requests: 1}, e.held(t, target.ID))
}

// waitForLockWait returns once some backend of this database is waiting on a
// lock held by another.
func waitForLockWait(t *testing.T, db *sql.DB) {
	t.Helper()
	require.Eventually(t, func() bool {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND pid <> pg_backend_pid()`).Scan(&n); err != nil {
			return false
		}
		return n > 0
	}, 20*time.Second, 20*time.Millisecond, "the change never waited for the account's row")
}

// An approval holds the account's row (LockUserForGrant) while it writes the
// connection. A change that arrives meanwhile waits for it, and its statement's
// snapshot is older than the approval's commit, so its CTE cannot see the new
// connection. The sweep in the same transaction, which starts after the row is
// held, does: without it the person ends up with an assistant that outlived the
// change.
func TestLifecycle_SweepsAnApprovalThatWasInFlight(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	for _, op := range lifecycleOps {
		t.Run(op.name, func(t *testing.T) {
			target := e.person(t)
			app, clientID := seedApp(t, ctx, e.db.SQL)

			// The approval: the account's row, as LockUserForGrant takes it.
			approval, err := e.db.SQL.BeginTx(ctx, nil)
			require.NoError(t, err)
			t.Cleanup(func() { _ = approval.Rollback() })
			var id uuid.UUID
			var role string
			require.NoError(t, approval.QueryRowContext(ctx, `SELECT id, role FROM users WHERE id = $1 FOR NO KEY UPDATE`, target.ID).Scan(&id, &role))

			done := make(chan error, 1)
			go func() { done <- op.do(e, target, e.admin) }()
			waitForLockWait(t, e.db.SQL)

			seedConnection(t, ctx, approval, target.ID, app, clientID)
			require.NoError(t, approval.Commit())
			require.NoError(t, <-done)

			require.Equal(t, none, e.held(t, target.ID), "the connection approved while the change waited went with it")
			var n int
			require.NoError(t, e.db.SQL.QueryRow(`SELECT coalesce(sum((after->>'connections_revoked')::int), 0) FROM audit_log
				WHERE entity_type = 'user' AND entity_id = $1 AND action = 'connections_revoked'`, target.ID).Scan(&n))
			require.Equal(t, 1, n, "and the entry counts it")
		})
	}
}

// the Service over the real store, on committed transactions.
func connectionService(db *testutil.DB) *connection.Service {
	return connection.NewService(connectionstore.New(db.Queries), connectionstore.NewRunner(db.SQL),
		connection.Config{Issuer: "https://help.example"}, func() time.Time { return time.Now().UTC() })
}

// together runs each function at the same instant.
func together(fns ...func()) {
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, fn := range fns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			fn()
		}()
	}
	close(start)
	wg.Wait()
}

// A token spend and the change race: the app refreshes (or exchanges its code)
// at the instant the account is demoted, disabled, deleted, reset, unlocked or
// changes its password. Whoever wins, nothing fails, and the end state is the
// same: the person holds no connection, and whatever pair the spend issued is
// dead with it. This is an end-state check: the two take their locks in one
// order (a spend never takes the account's row), so no deadlock is expected
// and none is retried here.
func TestLifecycle_ConcurrentWithATokenSpend(t *testing.T) {
	e := newLifecycleEnv(t)
	ctx := context.Background()
	conns := connectionService(e.db)
	const rounds = 8

	spends := []struct {
		name  string
		spend func(c seeded) (connection.TokenPair, connection.Outcome, error)
	}{
		{"refresh", func(c seeded) (connection.TokenPair, connection.Outcome, error) {
			return conns.Refresh(ctx, connection.RefreshInput{RefreshToken: c.refresh, ClientID: c.clientID})
		}},
		{"code exchange", func(c seeded) (connection.TokenPair, connection.Outcome, error) {
			return conns.Exchange(ctx, connection.ExchangeInput{
				Code: c.code, ClientID: c.clientID, CodeVerifier: c.verifier, RedirectURI: c.redirect,
			})
		}},
	}
	for _, sp := range spends {
		for _, op := range lifecycleOps {
			t.Run(sp.name+" against "+op.name, func(t *testing.T) {
				for round := 0; round < rounds; round++ {
					target := e.person(t)
					app, clientID := seedApp(t, ctx, e.db.SQL)
					c := seedConnection(t, ctx, e.db.SQL, target.ID, app, clientID)

					var (
						pair   connection.TokenPair
						out    connection.Outcome
						spendE error
						opE    error
					)
					together(
						func() { pair, out, spendE = sp.spend(c) },
						func() { opE = op.do(e, target, e.admin) },
					)

					require.NoError(t, spendE, "round %d: the token request did not fail", round)
					require.NoError(t, opE, "round %d: the change did not fail", round)
					require.Equal(t, none, e.held(t, target.ID), "round %d: no connection, token or pending code survives", round)
					if out == connection.Issued {
						_, err := conns.LookupToken(ctx, pair.Access)
						require.ErrorIs(t, err, connection.ErrNotFound, "round %d: the issued access token died with its connection", round)
					}
				}
			})
		}
	}
}
