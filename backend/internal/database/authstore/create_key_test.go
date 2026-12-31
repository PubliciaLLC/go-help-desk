package authstore_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// C-03 / C-13: the key insert reads its owner FOR SHARE, refuses an owner who
// may not hold a key, and refuses the 26th key. Refusals come back as the
// domain's own errors, so the handler's existing answers apply.

func newKey(owner uuid.UUID) auth.APIKey {
	return auth.APIKey{
		ID: uuid.New(), Name: "k", HashedToken: "h-" + uuid.NewString(), UserID: owner,
		Scopes: []string{"tickets:read"}, CreatedAt: time.Now().UTC(),
	}
}

func seed(t *testing.T, us *userstore.Store, role user.Role) user.User {
	t.Helper()
	now := time.Now().UTC()
	u := user.User{
		ID: uuid.New(), Email: "ck-" + uuid.NewString() + "@test.local", DisplayName: "CK",
		Role: role, CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, us.Create(context.Background(), u))
	return u
}

func countKeys(t *testing.T, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, owner uuid.UUID) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT count(*) FROM api_keys WHERE user_id = $1`, owner).Scan(&n))
	return n
}

func TestCreateAPIKey_CapAt25(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	ctx := context.Background()
	as, us := authstore.New(q), userstore.New(q)
	owner, other := seed(t, us, user.RoleStaff), seed(t, us, user.RoleStaff)

	require.Equal(t, 25, auth.MaxKeysPerAccount)
	var first auth.APIKey
	for i := 0; i < auth.MaxKeysPerAccount; i++ {
		k := newKey(owner.ID)
		if i == 0 {
			first = k
		}
		require.NoError(t, as.CreateAPIKey(ctx, k, user.RoleStaff), "key %d", i+1)
	}
	err := as.CreateAPIKey(ctx, newKey(owner.ID), user.RoleStaff)
	require.ErrorIs(t, err, auth.ErrTooManyKeys, "the 26th")
	require.Equal(t, 25, countKeys(t, tx, owner.ID))

	// The count is the account's own.
	require.NoError(t, as.CreateAPIKey(ctx, newKey(other.ID), user.RoleStaff))

	// Revoking one makes room for one.
	require.NoError(t, as.Delete(ctx, first.ID))
	require.NoError(t, as.CreateAPIKey(ctx, newKey(owner.ID), user.RoleStaff))
	require.ErrorIs(t, as.CreateAPIKey(ctx, newKey(owner.ID), user.RoleStaff), auth.ErrTooManyKeys)
}

// An expired key still counts until it is revoked: the row is still there, and
// so is the list an administrator has to read.
func TestCreateAPIKey_ExpiredKeysCount(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, _, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	ctx := context.Background()
	as, us := authstore.New(q), userstore.New(q)
	owner := seed(t, us, user.RoleStaff)

	yesterday := time.Now().UTC().Add(-24 * time.Hour)
	for i := 0; i < auth.MaxKeysPerAccount; i++ {
		k := newKey(owner.ID)
		k.ExpiresAt = &yesterday
		require.NoError(t, as.CreateAPIKey(ctx, k, user.RoleStaff), "key %d", i+1)
	}
	require.ErrorIs(t, as.CreateAPIKey(ctx, newKey(owner.ID), user.RoleStaff), auth.ErrTooManyKeys)
}

// The cap in the SQL, the constant and the message are one number.
func TestCreateAPIKey_CapIsOneNumberInThreePlaces(t *testing.T) {
	sqlText, err := os.ReadFile("../../../queries/auth.sql")
	require.NoError(t, err)
	m := regexp.MustCompile(`(?s)-- name: CreateAPIKey :execrows.*?< (\d+);`).FindSubmatch(sqlText)
	require.NotNil(t, m, "the CreateAPIKey statement must end in the cap")
	require.Equal(t, "25", string(m[1]))
	require.Contains(t, auth.ErrTooManyKeys.Error(), string(m[1]))
	require.Equal(t, 25, auth.MaxKeysPerAccount)
}

// An owner who cannot hold a key at the moment of the insert gets none, and the
// error says why, with the errors the handler already answers.
func TestCreateAPIKey_RefusesAnOwnerWhoCannotHoldOne(t *testing.T) {
	cases := []struct {
		name  string
		role  user.Role // what the caller checked the scopes against
		setup func(t *testing.T, us *userstore.Store, tx *sql.Tx) uuid.UUID
		want  error
	}{
		{"an administrator is fine", user.RoleAdmin, func(t *testing.T, us *userstore.Store, _ *sql.Tx) uuid.UUID { return seed(t, us, user.RoleAdmin).ID }, nil},
		{"a staff member is fine", user.RoleStaff, func(t *testing.T, us *userstore.Store, _ *sql.Tx) uuid.UUID { return seed(t, us, user.RoleStaff).ID }, nil},
		{"a requester", user.RoleStaff, func(t *testing.T, us *userstore.Store, _ *sql.Tx) uuid.UUID { return seed(t, us, user.RoleUser).ID }, auth.ErrRequesterCannotOwnKey},
		{"a disabled account", user.RoleStaff, func(t *testing.T, us *userstore.Store, tx *sql.Tx) uuid.UUID {
			u := seed(t, us, user.RoleStaff)
			_, err := tx.Exec(`UPDATE users SET disabled = TRUE WHERE id = $1`, u.ID)
			require.NoError(t, err)
			return u.ID
		}, user.ErrUserDisabled},
		{"a deleted account", user.RoleStaff, func(t *testing.T, us *userstore.Store, tx *sql.Tx) uuid.UUID {
			u := seed(t, us, user.RoleStaff)
			_, err := tx.Exec(`UPDATE users SET deleted_at = now() WHERE id = $1`, u.ID)
			require.NoError(t, err)
			return u.ID
		}, user.ErrNotFound},
		{"an account that never existed", user.RoleStaff, func(*testing.T, *userstore.Store, *sql.Tx) uuid.UUID { return uuid.New() }, user.ErrNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, closeDB := testutil.NewDB(t)
			defer closeDB()
			q, tx, rollback := testutil.TxQueriesTx(t, db)
			defer rollback()
			as, us := authstore.New(q), userstore.New(q)
			owner := tc.setup(t, us, tx)

			err := as.CreateAPIKey(context.Background(), newKey(owner), tc.role)
			if tc.want == nil {
				require.NoError(t, err)
				require.Equal(t, 1, countKeys(t, tx, owner))
				return
			}
			require.ErrorIs(t, err, tc.want)
			require.False(t, errors.Is(err, auth.ErrTooManyKeys), "the owner is why, not the count")
			require.Zero(t, countKeys(t, tx, owner))
		})
	}
}

// blocked reports whether a backend of this database is waiting on a lock in a
// statement containing text. A bool, never a failed assertion: it runs inside
// require.Eventually, whose condition is not on the test's goroutine.
func blocked(db *testutil.DB, text string) func() bool {
	return func() bool {
		var n int
		if err := db.SQL.QueryRow(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%' || $1 || '%'`, text).Scan(&n); err != nil {
			return false
		}
		return n > 0
	}
}

// lifecycle is one of the changes that takes an account's keys: what it does
// to the account, and what a key created beside it should find.
type lifecycle struct {
	name string
	// owner is the role the owner starts with, and scope the one scope the
	// key carries (the owner's role holds it).
	owner user.Role
	scope string
	// apply runs the change on s.
	apply func(ctx context.Context, s *userstore.Store, id uuid.UUID) (bool, int64, error)
	// createRefusedWith is what a create that WAITS for the change is told.
	createRefusedWith error
	// keysLeft is how many keys the account holds after a create that was
	// already in flight when the change began: the change deletes the keys
	// the new role may not hold, and the key that was in flight is one of them
	// unless the new role may hold it.
	keysLeft int
}

func lifecycles() []lifecycle {
	return []lifecycle{
		{"disable", user.RoleStaff, "tickets:read",
			func(ctx context.Context, s *userstore.Store, id uuid.UUID) (bool, int64, error) {
				return s.DisableUnlessLastAdmin(ctx, id, nil, nil)
			}, user.ErrUserDisabled, 0},
		{"delete", user.RoleStaff, "tickets:read",
			func(ctx context.Context, s *userstore.Store, id uuid.UUID) (bool, int64, error) {
				return s.SoftDeleteUnlessLastAdmin(ctx, id, nil, nil)
			}, user.ErrNotFound, 0},
		{"demotion to requester", user.RoleStaff, "tickets:read",
			func(ctx context.Context, s *userstore.Store, id uuid.UUID) (bool, int64, error) {
				return s.SetRoleUnlessLastAdmin(ctx, id, "user", nil, nil, nil)
			}, auth.ErrRequesterCannotOwnKey, 0},
		{"demotion of an administrator to staff, key outside staff's ceiling", user.RoleAdmin, "settings:write",
			func(ctx context.Context, s *userstore.Store, id uuid.UUID) (bool, int64, error) {
				return s.SetRoleUnlessLastAdmin(ctx, id, "staff", auth.KeyCeiling(user.RoleStaff), nil, nil)
			}, user.ErrRoleChanged, 0},
		// The residual, and correct: a key the new role could have been issued
		// is the key of a person who still holds that role.
		{"demotion of an administrator to staff, key within staff's ceiling", user.RoleAdmin, "tickets:read",
			func(ctx context.Context, s *userstore.Store, id uuid.UUID) (bool, int64, error) {
				return s.SetRoleUnlessLastAdmin(ctx, id, "staff", auth.KeyCeiling(user.RoleStaff), nil, nil)
			}, user.ErrRoleChanged, 1},
	}
}

// A create that meets a lifecycle change which is already holding the owner's
// row waits for it and is refused: the owner's row is read FOR SHARE, so the
// insert cannot run beside the statement that deleted the other keys. Without
// the lock the create reads the row as it was, inserts, and the account is
// disabled (or deleted, or demoted) with a key beside the statement that
// deleted the others, which a later re-enable would revive.
//
// Two real transactions, staged: the change is held open, the create is shown
// to be blocked (not merely slow), and only then is the change committed.
func TestCreateAPIKey_WaitsForConcurrentLifecycleChange(t *testing.T) {
	for _, lc := range lifecycles() {
		t.Run(lc.name, func(t *testing.T) {
			db, closeDB := testutil.NewIsolatedDB(t)
			t.Cleanup(closeDB)
			ctx := context.Background()
			us := userstore.New(dbgen.New(db.SQL))
			seed(t, us, user.RoleAdmin) // so the change is never the last-admin refusal
			owner := seed(t, us, lc.owner)

			tx, err := db.SQL.BeginTx(ctx, nil)
			require.NoError(t, err)
			t.Cleanup(func() { _ = tx.Rollback() })
			applied, _, err := lc.apply(ctx, userstore.New(dbgen.New(tx)), owner.ID)
			require.NoError(t, err)
			require.True(t, applied)

			k := newKey(owner.ID)
			k.Scopes = []string{lc.scope}
			done := make(chan error, 1)
			go func() { done <- authstore.New(dbgen.New(db.SQL)).CreateAPIKey(ctx, k, lc.owner) }()

			require.Eventually(t, blocked(db, "INSERT INTO api_keys"), 30*time.Second, 10*time.Millisecond,
				"the create never reached the owner's row lock")
			select {
			case err := <-done:
				t.Fatalf("the create answered (%v) while the change still held the owner's row", err)
			default:
			}

			require.NoError(t, tx.Commit())
			select {
			case err := <-done:
				require.ErrorIs(t, err, lc.createRefusedWith, "it saw the account as the change left it")
			case <-time.After(30 * time.Second):
				t.Fatal("the create did not wake after the change committed")
			}
			require.Zero(t, countKeys(t, db.SQL, owner.ID), "no key was written beside the change")
		})
	}
}

// The other order, which the row lock cannot cover: a change that STARTS while
// a create is mid-statement has taken its snapshot before the key committed, so
// the statement's own DELETE never sees the key. The change deletes in a second
// statement of the same transaction, with a snapshot of its own, taken after
// the row lock has been won, that is, after the create has committed.
//
// Staged the other way round from the test above: the create is held open
// (its key written, uncommitted), the change is shown to be blocked on the
// owner's row, and then the create commits.
func TestLifecycleChangeStartingDuringACreate_DeletesTheNewKey(t *testing.T) {
	for _, lc := range lifecycles() {
		t.Run(lc.name, func(t *testing.T) {
			db, closeDB := testutil.NewIsolatedDB(t)
			t.Cleanup(closeDB)
			ctx := context.Background()
			us := userstore.NewWithDB(dbgen.New(db.SQL), db.SQL)
			seed(t, us, user.RoleAdmin)
			owner := seed(t, us, lc.owner)

			tx, err := db.SQL.BeginTx(ctx, nil)
			require.NoError(t, err)
			t.Cleanup(func() { _ = tx.Rollback() })
			k := newKey(owner.ID)
			k.Scopes = []string{lc.scope}
			require.NoError(t, authstore.New(dbgen.New(tx)).CreateAPIKey(ctx, k, lc.owner))

			type answer struct {
				applied bool
				revoked int64
				err     error
			}
			done := make(chan answer, 1)
			go func() {
				a, n, err := lc.apply(ctx, us, owner.ID)
				done <- answer{a, n, err}
			}()
			require.Eventually(t, blocked(db, "UPDATE users AS t"), 30*time.Second, 10*time.Millisecond,
				"the change never reached the owner's row lock")

			require.NoError(t, tx.Commit())
			select {
			case a := <-done:
				require.NoError(t, a.err)
				require.True(t, a.applied)
				require.EqualValues(t, 1-lc.keysLeft, a.revoked, "the key the create committed is counted")
			case <-time.After(30 * time.Second):
				t.Fatal("the change did not wake after the create committed")
			}
			require.Equal(t, lc.keysLeft, countKeys(t, db.SQL, owner.ID))
		})
	}
}

// C-03 / SF: the scopes were checked against a role, and the insert says so.
// A demotion that lands between the handler's check and the insert leaves an
// owner whose role no longer holds the scopes; the insert is refused, not
// written onto an account of a different role. Simulated by handing the store
// the role the handler would have read before the demotion.
func TestCreateAPIKey_RefusesAKeyCheckedAgainstAnotherRole(t *testing.T) {
	cases := []struct {
		name         string
		now, checked user.Role
		want         error
	}{
		{"admin demoted to staff after the scopes were checked", user.RoleStaff, user.RoleAdmin, user.ErrRoleChanged},
		{"staff promoted to admin after the scopes were checked", user.RoleAdmin, user.RoleStaff, user.ErrRoleChanged},
		{"the role is what it was checked against", user.RoleAdmin, user.RoleAdmin, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, closeDB := testutil.NewDB(t)
			defer closeDB()
			q, tx, rollback := testutil.TxQueriesTx(t, db)
			defer rollback()
			as, us := authstore.New(q), userstore.New(q)
			owner := seed(t, us, tc.now)
			k := newKey(owner.ID)
			k.Scopes = []string{"settings:write"}
			if tc.now == user.RoleStaff {
				k.Scopes = []string{"tickets:read"}
			}

			err := as.CreateAPIKey(context.Background(), k, tc.checked)
			if tc.want == nil {
				require.NoError(t, err)
				require.Equal(t, 1, countKeys(t, tx, owner.ID))
				return
			}
			require.ErrorIs(t, err, tc.want)
			require.False(t, errors.Is(err, auth.ErrTooManyKeys))
			require.Zero(t, countKeys(t, tx, owner.ID))
		})
	}
}

// A service user (an OAuth client's identity) has its own credential and never
// holds an API key: the statement says so itself, so the handler's check is
// not the only thing between a client's identity and a key.
func TestCreateAPIKey_RefusesAServiceAccount(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	us := userstore.New(q)
	owner := seed(t, us, user.RoleStaff)
	_, err := tx.Exec(`UPDATE users SET service_account = TRUE WHERE id = $1`, owner.ID)
	require.NoError(t, err)

	err = authstore.New(q).CreateAPIKey(context.Background(), newKey(owner.ID), user.RoleStaff)
	require.ErrorIs(t, err, user.ErrServiceAccount)
	require.False(t, errors.Is(err, auth.ErrTooManyKeys))
	require.Zero(t, countKeys(t, tx, owner.ID))
}
