package database_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/passwordresetstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/passwordreset"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// resetRig is a transaction with a user service, the reset store and a way to
// read back what a redeem left behind.
type resetRig struct {
	ctx   context.Context
	users *user.Service
	store *passwordresetstore.Store
	query func(q string, args ...any) *scanner
}

type scanner struct{ scan func(dest ...any) error }

func newResetRig(t *testing.T) *resetRig {
	t.Helper()
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	t.Cleanup(rollback)
	return &resetRig{
		ctx:   context.Background(),
		users: user.NewService(userstore.New(q), auth.KeyCeiling, user.WithBcryptCost(4)),
		store: passwordresetstore.New(q),
		query: func(sql string, args ...any) *scanner {
			return &scanner{scan: func(dest ...any) error { return tx.QueryRow(sql, args...).Scan(dest...) }}
		},
	}
}

func (r *resetRig) account(t *testing.T, email string) user.User {
	t.Helper()
	u, err := r.users.Create(r.ctx, user.CreateUserInput{
		Email: email, DisplayName: "Ada", Role: user.RoleUser, Password: "the-old-password"})
	require.NoError(t, err)
	return u
}

func (r *resetRig) hashOf(t *testing.T, id uuid.UUID) string {
	t.Helper()
	var h string
	require.NoError(t, r.query(`SELECT password_hash FROM users WHERE id = $1`, id).scan(&h))
	return h
}

func (r *resetRig) session(t *testing.T, id uuid.UUID) {
	t.Helper()
	require.NoError(t, r.query(
		`INSERT INTO sessions (id, user_id, data, expires_at) VALUES ($1, $2, '\x00', now() + interval '1 day') RETURNING id`,
		uuid.NewString(), id).scan(new(string)))
}

// links is how many reset links the account holds.
func (r *resetRig) links(t *testing.T, id uuid.UUID) int {
	t.Helper()
	var n int
	require.NoError(t, r.query(`SELECT count(*) FROM password_reset_tokens WHERE user_id = $1`, id).scan(&n))
	return n
}

func (r *resetRig) sessions(t *testing.T, id uuid.UUID) int {
	t.Helper()
	var n int
	require.NoError(t, r.query(`SELECT count(*) FROM sessions WHERE user_id = $1`, id).scan(&n))
	return n
}

// #451: spending a link, setting the password and ending every session are one
// statement. A link that works once must change the password, clear a pending
// forced change, and leave no session behind; and only that account's.
func TestPasswordResetStore_RedeemSetsThePasswordAndEndsEverySession(t *testing.T) {
	r := newResetRig(t)
	ada, bob := r.account(t, "ada@reset.test"), r.account(t, "bob@reset.test")
	r.session(t, ada.ID)
	r.session(t, ada.ID)
	r.session(t, bob.ID)
	require.NoError(t, r.query(`UPDATE users SET must_change_password = true WHERE id = $1 RETURNING id`, ada.ID).scan(new(uuid.UUID)))
	before := r.hashOf(t, ada.ID)
	require.NoError(t, r.store.Issue(r.ctx, ada.ID, "hash-a", ada.Email, passwordreset.TokenTTL))

	got, err := r.store.Redeem(r.ctx, "hash-a", "new-hash")

	require.NoError(t, err)
	require.Equal(t, ada.ID, got.UserID)
	require.NotEqual(t, before, r.hashOf(t, ada.ID))
	require.Equal(t, "new-hash", r.hashOf(t, ada.ID))
	require.Zero(t, r.sessions(t, ada.ID), "a session survived the password change")
	require.Equal(t, 1, r.sessions(t, bob.ID), "someone else's session was ended")
	var must bool
	require.NoError(t, r.query(`SELECT must_change_password FROM users WHERE id = $1`, ada.ID).scan(&must))
	require.False(t, must, "choosing a password is what a forced change waits for")
}

func TestPasswordResetStore_ALinkWorksOnce(t *testing.T) {
	r := newResetRig(t)
	ada := r.account(t, "ada@reset.test")
	require.NoError(t, r.store.Issue(r.ctx, ada.ID, "hash-a", ada.Email, passwordreset.TokenTTL))

	_, err := r.store.Redeem(r.ctx, "hash-a", "first")
	require.NoError(t, err)
	_, err = r.store.Redeem(r.ctx, "hash-a", "second")

	require.ErrorIs(t, err, passwordreset.ErrTokenInvalid)
	require.Equal(t, "first", r.hashOf(t, ada.ID), "a spent link changed the password again")
}

func TestPasswordResetStore_ANewLinkReplacesTheOldOne(t *testing.T) {
	r := newResetRig(t)
	ada := r.account(t, "ada@reset.test")
	require.NoError(t, r.store.Issue(r.ctx, ada.ID, "first", ada.Email, passwordreset.TokenTTL))
	require.NoError(t, r.store.Issue(r.ctx, ada.ID, "second", ada.Email, passwordreset.TokenTTL))

	_, err := r.store.Redeem(r.ctx, "first", "x")
	require.ErrorIs(t, err, passwordreset.ErrTokenInvalid, "the replaced link must not work")
	_, err = r.store.Redeem(r.ctx, "second", "y")
	require.NoError(t, err)
}

func TestPasswordResetStore_AnExpiredLinkDoesNotWork(t *testing.T) {
	r := newResetRig(t)
	ada := r.account(t, "ada@reset.test")
	before := r.hashOf(t, ada.ID)
	r.session(t, ada.ID)
	require.NoError(t, r.store.Issue(r.ctx, ada.ID, "late", ada.Email, -time.Minute))

	_, err := r.store.Redeem(r.ctx, "late", "x")

	require.ErrorIs(t, err, passwordreset.ErrTokenInvalid)
	require.Equal(t, before, r.hashOf(t, ada.ID))
	require.Equal(t, 1, r.sessions(t, ada.ID), "an expired link ended a session")
}

func TestPasswordResetStore_AnUnknownLinkChangesNothing(t *testing.T) {
	r := newResetRig(t)
	ada := r.account(t, "ada@reset.test")
	before := r.hashOf(t, ada.ID)
	require.NoError(t, r.store.Issue(r.ctx, ada.ID, "real", ada.Email, passwordreset.TokenTTL))

	_, err := r.store.Redeem(r.ctx, "guess", "x")

	require.ErrorIs(t, err, passwordreset.ErrTokenInvalid)
	require.Equal(t, before, r.hashOf(t, ada.ID))
	_, err = r.store.Redeem(r.ctx, "real", "y")
	require.NoError(t, err, "a wrong guess used up the real link")
}

// An account that was disabled or deleted after the mail went out gets nothing
// from the link, and the link is spent either way: Redeem deletes the link
// whether or not the account can take the change, and Reset reaches Redeem for
// such a link (TestPasswordReset_ALinkForAnAccountThatCannotTakeItIsSpent).
func TestPasswordResetStore_ADisabledOrDeletedAccountIsNotChanged(t *testing.T) {
	for name, stmt := range map[string]string{
		"disabled": `UPDATE users SET disabled = true WHERE id = $1 RETURNING id`,
		"deleted":  `UPDATE users SET deleted_at = now() WHERE id = $1 RETURNING id`,
	} {
		t.Run(name, func(t *testing.T) {
			r := newResetRig(t)
			ada := r.account(t, "ada@reset.test")
			before := r.hashOf(t, ada.ID)
			require.NoError(t, r.store.Issue(r.ctx, ada.ID, "tok", ada.Email, passwordreset.TokenTTL))
			require.NoError(t, r.query(stmt, ada.ID).scan(new(uuid.UUID)))

			_, err := r.store.Redeem(r.ctx, "tok", "x")

			require.ErrorIs(t, err, passwordreset.ErrTokenInvalid)
			require.Equal(t, before, r.hashOf(t, ada.ID))
			require.Zero(t, r.links(t, ada.ID), "the link was not spent")
		})
	}
}

// #451: an account with no password (it signs in through an identity provider)
// is not given one by a link. The link is spent and the password stays empty,
// even if the account lost its password after the link was made.
func TestPasswordResetStore_AnAccountWithNoPasswordIsNotChanged(t *testing.T) {
	r := newResetRig(t)
	ada := r.account(t, "ada@reset.test")
	r.session(t, ada.ID)
	require.NoError(t, r.store.Issue(r.ctx, ada.ID, "tok", ada.Email, passwordreset.TokenTTL))
	require.NoError(t, r.query(
		`UPDATE users SET password_hash = '', oidc_provider = 'https://idp.test', oidc_subject = 'oidc-ada' WHERE id = $1 RETURNING id`, ada.ID).scan(new(uuid.UUID)))

	_, err := r.store.Redeem(r.ctx, "tok", "new-hash")

	require.ErrorIs(t, err, passwordreset.ErrTokenInvalid)
	require.Empty(t, r.hashOf(t, ada.ID), "the account was given a password")
	require.Equal(t, 1, r.sessions(t, ada.ID), "a refused link ended a session")
	_, err = r.store.Redeem(r.ctx, "tok", "again")
	require.ErrorIs(t, err, passwordreset.ErrTokenInvalid)
	var left int
	require.NoError(t, r.query(`SELECT count(*) FROM password_reset_tokens WHERE user_id = $1`, ada.ID).scan(&left))
	require.Zero(t, left, "the link was not spent")
}

// C-05: Reset asks IsLive before it pays for a bcrypt hash. IsLive speaks for
// the LINK only: is there an unexpired link for this hash. Whether the account
// can take the change is Redeem's to decide, and Redeem spends the link either
// way, so a link for an account that lost its password or was switched off is
// used up by the attempt (docs/DESIGN.md, Password reset). Asking never spends.
func TestPasswordResetStore_IsLiveAgreesWithRedeem(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, r *resetRig, id uuid.UUID)
		ttl   time.Duration
		live  bool // what IsLive says
		works bool // whether Redeem changes the password
	}{
		{name: "a live link", ttl: passwordreset.TokenTTL, live: true, works: true},
		{name: "an expired link", ttl: -time.Minute, live: false, works: false},
		{name: "a disabled account", ttl: passwordreset.TokenTTL, live: true, setup: func(t *testing.T, r *resetRig, id uuid.UUID) {
			require.NoError(t, r.query(`UPDATE users SET disabled = true WHERE id = $1 RETURNING id`, id).scan(new(uuid.UUID)))
		}},
		{name: "a deleted account", ttl: passwordreset.TokenTTL, live: true, setup: func(t *testing.T, r *resetRig, id uuid.UUID) {
			require.NoError(t, r.query(`UPDATE users SET deleted_at = now() WHERE id = $1 RETURNING id`, id).scan(new(uuid.UUID)))
		}},
		{name: "an account with no password", ttl: passwordreset.TokenTTL, live: true, setup: func(t *testing.T, r *resetRig, id uuid.UUID) {
			require.NoError(t, r.query(`UPDATE users SET password_hash = '', oidc_provider = 'https://idp.test', oidc_subject = 'oidc-ada' WHERE id = $1 RETURNING id`, id).scan(new(uuid.UUID)))
		}},
		{name: "a service account", ttl: passwordreset.TokenTTL, live: true, setup: func(t *testing.T, r *resetRig, id uuid.UUID) {
			// users_service_account_inert forbids a password on a service
			// account, so the hash goes with the flag; the schema, not this
			// test, ties them together.
			require.NoError(t, r.query(`UPDATE users SET service_account = true, password_hash = '' WHERE id = $1 RETURNING id`, id).scan(new(uuid.UUID)))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newResetRig(t)
			ada := r.account(t, "ada@reset.test")
			require.NoError(t, r.store.Issue(r.ctx, ada.ID, "tok", ada.Email, tc.ttl))
			if tc.setup != nil {
				tc.setup(t, r, ada.ID)
			}
			before := r.hashOf(t, ada.ID)

			got, err := r.store.IsLive(r.ctx, "tok")
			require.NoError(t, err)
			require.Equal(t, tc.live, got)
			again, err := r.store.IsLive(r.ctx, "tok")
			require.NoError(t, err)
			require.Equal(t, tc.live, again, "asking used the link up")
			require.Equal(t, 1, r.links(t, ada.ID), "asking used the link up")

			_, err = r.store.Redeem(r.ctx, "tok", "new-hash")
			require.Equal(t, tc.works, err == nil, "Redeem: %v", err)
			if tc.works {
				require.Equal(t, "new-hash", r.hashOf(t, ada.ID))
			} else {
				require.ErrorIs(t, err, passwordreset.ErrTokenInvalid)
				require.Equal(t, before, r.hashOf(t, ada.ID))
			}
			if tc.live {
				require.Zero(t, r.links(t, ada.ID), "a link IsLive found is spent by the attempt, whether or not it worked")
			}
		})
	}

	t.Run("an unknown link", func(t *testing.T) {
		r := newResetRig(t)
		ada := r.account(t, "ada@reset.test")
		require.NoError(t, r.store.Issue(r.ctx, ada.ID, "real", ada.Email, passwordreset.TokenTTL))
		got, err := r.store.IsLive(r.ctx, "guess")
		require.NoError(t, err)
		require.False(t, got)
	})
	t.Run("a spent link", func(t *testing.T) {
		r := newResetRig(t)
		ada := r.account(t, "ada@reset.test")
		require.NoError(t, r.store.Issue(r.ctx, ada.ID, "tok", ada.Email, passwordreset.TokenTTL))
		_, err := r.store.Redeem(r.ctx, "tok", "x")
		require.NoError(t, err)
		got, err := r.store.IsLive(r.ctx, "tok")
		require.NoError(t, err)
		require.False(t, got)
	})
}

// Through the service, as the endpoint calls it: a link for an account that
// cannot take the change is refused AND spent, as the documented behaviour has
// always been. An IsLive that also judged the account would refuse it early and
// leave the link in the table, to work again if the account came back inside
// the 30 minutes.
func TestPasswordReset_ALinkForAnAccountThatCannotTakeItIsSpent(t *testing.T) {
	for name, stmt := range map[string]string{
		"disabled":    `UPDATE users SET disabled = true WHERE id = $1 RETURNING id`,
		"deleted":     `UPDATE users SET deleted_at = now() WHERE id = $1 RETURNING id`,
		"no password": `UPDATE users SET password_hash = '', oidc_provider = 'https://idp.test', oidc_subject = 'oidc-ada' WHERE id = $1 RETURNING id`,
		"service":     `UPDATE users SET service_account = true, password_hash = '' WHERE id = $1 RETURNING id`,
	} {
		t.Run(name, func(t *testing.T) {
			r := newResetRig(t)
			ada := r.account(t, "ada@reset.test")
			raw, hashed, err := auth.GenerateToken()
			require.NoError(t, err)
			require.NoError(t, r.store.Issue(r.ctx, ada.ID, hashed, ada.Email, passwordreset.TokenTTL))
			require.NoError(t, r.query(stmt, ada.ID).scan(new(uuid.UUID)))
			svc := passwordreset.NewService(r.store, r.users, nil, nil, nil, nil, "https://help.test", nil)

			_, err = svc.Reset(r.ctx, raw, "a-fine-new-password")

			require.ErrorIs(t, err, passwordreset.ErrTokenInvalid)
			require.Zero(t, r.links(t, ada.ID), "the link survived the attempt")
		})
	}
}

// The address a link was mailed to is kept with it, and Redeem returns it with
// the account's address as it is when the link is spent. The comparison is the
// domain's (Reset); the store reports both.
func TestRedeem_ReturnsTheAddressMailedAndTheCurrentOne(t *testing.T) {
	r := newResetRig(t)
	ada := r.account(t, "ada@sentto.test")
	require.NoError(t, r.store.Issue(r.ctx, ada.ID, "hash-sent", "ada@sentto.test", passwordreset.TokenTTL))

	got, err := r.store.Redeem(r.ctx, "hash-sent", "new-hash")

	require.NoError(t, err)
	require.Equal(t, passwordreset.Spent{UserID: ada.ID, SentTo: "ada@sentto.test", Email: "ada@sentto.test"}, got)
}

// A recovery moves the account's security epoch, and a link mailed before it
// must not replace the password that recovery left behind.
func TestRedeem_ALinkMailedBeforeARecoveryIsRefused(t *testing.T) {
	r := newResetRig(t)
	ada := r.account(t, "ada@epoch.test")
	before := r.hashOf(t, ada.ID)
	require.NoError(t, r.store.Issue(r.ctx, ada.ID, "hash-old", ada.Email, passwordreset.TokenTTL))
	require.NoError(t, r.query(`UPDATE users SET session_epoch = session_epoch + 1 WHERE id = $1 RETURNING id`, ada.ID).scan(new(uuid.UUID)))

	_, err := r.store.Redeem(r.ctx, "hash-old", "new-hash")

	require.ErrorIs(t, err, passwordreset.ErrTokenInvalid)
	require.Equal(t, before, r.hashOf(t, ada.ID))
	require.Zero(t, r.links(t, ada.ID), "the dead link is still spent")

	// A link asked for since carries the new epoch, also when it replaces a
	// stale row for the same account.
	require.NoError(t, r.store.Issue(r.ctx, ada.ID, "hash-stale", ada.Email, passwordreset.TokenTTL))
	require.NoError(t, r.query(`UPDATE users SET session_epoch = session_epoch + 1 WHERE id = $1 RETURNING id`, ada.ID).scan(new(uuid.UUID)))
	require.NoError(t, r.store.Issue(r.ctx, ada.ID, "hash-new", ada.Email, passwordreset.TokenTTL))

	_, err = r.store.Redeem(r.ctx, "hash-new", "new-hash")

	require.NoError(t, err)
	require.Equal(t, "new-hash", r.hashOf(t, ada.ID))
}

// A link proves the mailbox it was sent to. Once the account's address is
// another one it is refused, and spent like any other refused link. A link with
// no recorded address proves none.
func TestRedeem_ALinkSentToAnotherAddressIsRefused(t *testing.T) {
	for _, tc := range []struct {
		name, sentTo, now string
		works             bool
	}{
		{"the address changed since", "ada@moved.test", "new@moved.test", false},
		{"no address recorded", "", "ada@moved.test", false},
		{"the same address in another case", "Ada@Moved.test", "ada@moved.test", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newResetRig(t)
			ada := r.account(t, "ada@moved.test")
			before := r.hashOf(t, ada.ID)
			require.NoError(t, r.store.Issue(r.ctx, ada.ID, "tok", tc.sentTo, passwordreset.TokenTTL))
			require.NoError(t, r.query(`UPDATE users SET email = $2 WHERE id = $1 RETURNING id`, ada.ID, tc.now).scan(new(uuid.UUID)))

			_, err := r.store.Redeem(r.ctx, "tok", "new-hash")

			require.Zero(t, r.links(t, ada.ID), "spent either way")
			if tc.works {
				require.NoError(t, err)
				require.Equal(t, "new-hash", r.hashOf(t, ada.ID))
				return
			}
			require.ErrorIs(t, err, passwordreset.ErrTokenInvalid)
			require.Equal(t, before, r.hashOf(t, ada.ID))
		})
	}
}

// imported is an account as the CSV import's Choose mode makes it: no
// password, and allowed to choose a first one.
func imported(t *testing.T, ctx context.Context, users *user.Service, email string) user.User {
	t.Helper()
	// The import's audit entries need an actor with an account (its role).
	actor, err := users.Create(ctx, user.CreateUserInput{Email: "importer-" + email, DisplayName: "Importer", Role: user.RoleAdmin})
	require.NoError(t, err)
	done, err := users.Import(ctx, user.ImportBatch{ActorID: actor.ID, ImportID: uuid.New(), Mode: user.PasswordChoose,
		Rows: []user.ImportRow{{Email: email, DisplayName: "Ada", Role: user.RoleUser}}})
	require.NoError(t, err)
	require.Equal(t, user.ImportCreated, done[0].Outcome)
	u, err := users.GetByID(ctx, done[0].UserID)
	require.NoError(t, err)
	return u
}

// #876: a link sets the first password of an account that is allowed to choose
// one, and that permission is then gone.
func TestPasswordResetStore_RedeemSetsAFirstPasswordAndEndsThePermission(t *testing.T) {
	r := newResetRig(t)
	ada := imported(t, r.ctx, r.users, "ada@first.test")
	require.Empty(t, r.hashOf(t, ada.ID))
	require.NoError(t, r.store.Issue(r.ctx, ada.ID, "first-link", ada.Email, passwordreset.TokenTTL))

	got, err := r.store.Redeem(r.ctx, "first-link", "new-hash")

	require.NoError(t, err)
	require.Equal(t, ada.ID, got.UserID)
	require.Equal(t, "new-hash", r.hashOf(t, ada.ID))
	var allowed bool
	require.NoError(t, r.query(`SELECT first_password_allowed FROM users WHERE id = $1`, ada.ID).scan(&allowed))
	require.False(t, allowed)
}

// linkFn binds an SSO subject to an account, the way a first sign-in does.
var ssoLinkers = map[string]func(ctx context.Context, s *userstore.Store, u user.User) (bool, error){
	"saml": func(ctx context.Context, s *userstore.Store, u user.User) (bool, error) {
		_, ok, err := s.LinkSAMLSubject(ctx, u.ID, u.Email, "https://idp.test", "subject-"+u.ID.String(), "")
		return ok, err
	},
	"oidc": func(ctx context.Context, s *userstore.Store, u user.User) (bool, error) {
		ok, _, err := s.AdoptOIDCSubject(ctx, u.ID, u.Email, "https://idp.test", "subject-"+u.ID.String(), "")
		return ok, err
	},
}

// A link mailed before the account was bound to single sign-on must not give it
// a password afterwards.
func TestPasswordResetStore_AFirstPasswordLinkDiesWithAnSSOLink(t *testing.T) {
	for name, link := range ssoLinkers {
		t.Run(name, func(t *testing.T) {
			db, closeDB := testutil.NewIsolatedDB(t)
			t.Cleanup(closeDB)
			ctx := context.Background()
			q := dbgen.New(db.SQL)
			users := userstore.NewWithDB(q, db.SQL)
			resets := passwordresetstore.New(q)
			ada := imported(t, ctx, user.NewService(users, auth.KeyCeiling), "ada@linked.test")
			require.NoError(t, resets.Issue(ctx, ada.ID, "mailed", ada.Email, passwordreset.TokenTTL))

			ok, err := link(ctx, users, ada)
			require.NoError(t, err)
			require.True(t, ok)
			_, err = resets.Redeem(ctx, "mailed", "new-hash")

			require.ErrorIs(t, err, passwordreset.ErrTokenInvalid)
			got, err := users.GetByID(ctx, ada.ID)
			require.NoError(t, err)
			require.Empty(t, got.PasswordHash)
			require.False(t, got.FirstPasswordAllowed)
		})
	}
}

// The same while the link is still being written: the redeem waits for the
// account's row and then judges the row as it was committed.
func TestPasswordResetStore_ARedeemWaitingOnAnSSOLinkIsRefused(t *testing.T) {
	for name, link := range ssoLinkers {
		t.Run(name, func(t *testing.T) {
			db, closeDB := testutil.NewIsolatedDB(t)
			t.Cleanup(closeDB)
			ctx := context.Background()
			q := dbgen.New(db.SQL)
			users := userstore.NewWithDB(q, db.SQL)
			resets := passwordresetstore.New(q)
			ada := imported(t, ctx, user.NewService(users, auth.KeyCeiling), "ada@race.test")
			require.NoError(t, resets.Issue(ctx, ada.ID, "mailed", ada.Email, passwordreset.TokenTTL))

			tx, err := db.SQL.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback() }()
			ok, err := link(ctx, userstore.New(q.WithTx(tx)), ada)
			require.NoError(t, err)
			require.True(t, ok)

			done := make(chan error, 1)
			go func() {
				_, err := resets.Redeem(ctx, "mailed", "new-hash")
				done <- err
			}()
			waitForLockWait(t, db.SQL)
			require.NoError(t, tx.Commit())

			require.ErrorIs(t, <-done, passwordreset.ErrTokenInvalid)
			got, err := users.GetByID(ctx, ada.ID)
			require.NoError(t, err)
			require.Empty(t, got.PasswordHash)
		})
	}
}
