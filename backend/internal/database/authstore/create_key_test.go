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
		require.NoError(t, as.CreateAPIKey(ctx, k), "key %d", i+1)
	}
	err := as.CreateAPIKey(ctx, newKey(owner.ID))
	require.ErrorIs(t, err, auth.ErrTooManyKeys, "the 26th")
	require.Equal(t, 25, countKeys(t, tx, owner.ID))

	// The count is the account's own.
	require.NoError(t, as.CreateAPIKey(ctx, newKey(other.ID)))

	// Revoking one makes room for one.
	require.NoError(t, as.Delete(ctx, first.ID))
	require.NoError(t, as.CreateAPIKey(ctx, newKey(owner.ID)))
	require.ErrorIs(t, as.CreateAPIKey(ctx, newKey(owner.ID)), auth.ErrTooManyKeys)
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
		setup func(t *testing.T, us *userstore.Store, tx *sql.Tx) uuid.UUID
		want  error
	}{
		{"an administrator is fine", func(t *testing.T, us *userstore.Store, _ *sql.Tx) uuid.UUID { return seed(t, us, user.RoleAdmin).ID }, nil},
		{"a staff member is fine", func(t *testing.T, us *userstore.Store, _ *sql.Tx) uuid.UUID { return seed(t, us, user.RoleStaff).ID }, nil},
		{"a requester", func(t *testing.T, us *userstore.Store, _ *sql.Tx) uuid.UUID { return seed(t, us, user.RoleUser).ID }, auth.ErrRequesterCannotOwnKey},
		{"a disabled account", func(t *testing.T, us *userstore.Store, tx *sql.Tx) uuid.UUID {
			u := seed(t, us, user.RoleStaff)
			_, err := tx.Exec(`UPDATE users SET disabled = TRUE WHERE id = $1`, u.ID)
			require.NoError(t, err)
			return u.ID
		}, user.ErrUserDisabled},
		{"a deleted account", func(t *testing.T, us *userstore.Store, tx *sql.Tx) uuid.UUID {
			u := seed(t, us, user.RoleStaff)
			_, err := tx.Exec(`UPDATE users SET deleted_at = now() WHERE id = $1`, u.ID)
			require.NoError(t, err)
			return u.ID
		}, user.ErrNotFound},
		{"an account that never existed", func(*testing.T, *userstore.Store, *sql.Tx) uuid.UUID { return uuid.New() }, user.ErrNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, closeDB := testutil.NewDB(t)
			defer closeDB()
			q, tx, rollback := testutil.TxQueriesTx(t, db)
			defer rollback()
			as, us := authstore.New(q), userstore.New(q)
			owner := tc.setup(t, us, tx)

			err := as.CreateAPIKey(context.Background(), newKey(owner))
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

// TestCreateAPIKey_WaitsForConcurrentDisable: the owner's row is read FOR SHARE,
// so a create that arrives while a disable holds that row waits for it, then
// sees the disabled account and inserts nothing. Without the lock the create
// reads the row as it was, inserts, and the account is disabled with a key
// beside the statement that deleted the others, which comes back when the
// account is enabled.
//
// Two real transactions, staged: the disable is held open, the create is shown
// to be blocked (not merely slow), and only then is the disable committed.
func TestCreateAPIKey_WaitsForConcurrentDisable(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	us := userstore.New(dbgen.New(db.SQL))
	seed(t, us, user.RoleAdmin) // so disabling the owner is not the last-admin refusal
	owner := seed(t, us, user.RoleStaff)

	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	applied, _, err := userstore.New(dbgen.New(tx)).DisableUnlessLastAdmin(ctx, owner.ID)
	require.NoError(t, err)
	require.True(t, applied)

	done := make(chan error, 1)
	go func() { done <- authstore.New(dbgen.New(db.SQL)).CreateAPIKey(ctx, newKey(owner.ID)) }()

	// Blocked: Postgres says a backend is waiting on a lock in the insert.
	require.Eventually(t, func() bool {
		var n int
		require.NoError(t, db.SQL.QueryRow(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%INSERT INTO api_keys%'`).Scan(&n))
		return n > 0
	}, 30*time.Second, 10*time.Millisecond, "the create never reached the owner's row lock")
	select {
	case err := <-done:
		t.Fatalf("the create answered (%v) while the disable still held the owner's row", err)
	default:
	}

	require.NoError(t, tx.Commit())
	select {
	case err := <-done:
		require.ErrorIs(t, err, user.ErrUserDisabled, "it saw the disabled account")
	case <-time.After(30 * time.Second):
		t.Fatal("the create did not wake after the disable committed")
	}
	require.Zero(t, countKeys(t, db.SQL, owner.ID), "no key was written beside the disable")
}
