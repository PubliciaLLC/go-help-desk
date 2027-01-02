package authstore_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// An OAuth client an administrator creates or rotates from a session is written
// only while the administrator's account still has the session's security
// epoch, read FOR SHARE first in the same transaction. A recovery of that
// account holding its row is waited for, and the write, seeing the epoch the
// recovery moved, writes nothing. Staged as
// TestCreateAPIKeyFromSession_WaitsForARecoveryOfItsCreator is.
func TestOAuthClientWritesFromSession_WaitForARecoveryOfTheActor(t *testing.T) {
	const rotated = "rotated-hash"
	cases := []struct {
		name string
		// write makes the write for c from the session of actor at epoch.
		write func(store *authstore.Store, c auth.OAuthClient, actor uuid.UUID, epoch int64) error
		// landed says whether the write for c is in the database, given the
		// secret stored before it (empty for a create).
		landed func(t *testing.T, db *sql.DB, c auth.OAuthClient, before string) bool
	}{
		{
			name: "create",
			write: func(store *authstore.Store, c auth.OAuthClient, actor uuid.UUID, epoch int64) error {
				return store.CreateOAuthClientFromSession(context.Background(), c, oauthEntry(actor, c, "oauth_client_created"), actor, epoch)
			},
			landed: func(t *testing.T, db *sql.DB, c auth.OAuthClient, _ string) bool {
				return countRows(t, db, `SELECT count(*) FROM oauth_clients WHERE id = $1`, c.ID) == 1
			},
		},
		{
			name: "rotate",
			write: func(store *authstore.Store, c auth.OAuthClient, actor uuid.UUID, epoch int64) error {
				return store.RotateOAuthClientSecretFromSession(context.Background(), c.ID, rotated, actor, epoch,
					func(before auth.OAuthClient) audit.Entry {
						return oauthEntry(actor, before, "oauth_client_secret_rotated")
					})
			},
			landed: func(t *testing.T, db *sql.DB, c auth.OAuthClient, before string) bool {
				return secretOf(t, db, c.ID) != before
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, closeDB := testutil.NewIsolatedDB(t)
			t.Cleanup(closeDB)
			ctx := context.Background()
			us := userstore.New(dbgen.New(db.SQL))
			actor := seed(t, us, user.RoleAdmin)
			store := authstore.NewWithDB(dbgen.New(db.SQL), db.SQL)

			c := oauthFixture()
			before := ""
			if tc.name == "rotate" {
				require.NoError(t, store.CreateOAuthClient(ctx, c)) // a fixture, made with no session
				before = secretOf(t, db.SQL, c.ID)
			}

			tx, err := db.SQL.BeginTx(ctx, nil)
			require.NoError(t, err)
			t.Cleanup(func() { _ = tx.Rollback() })
			require.NoError(t, userstore.New(dbgen.New(tx)).AdminSetPassword(ctx, actor.ID, "$2a$10$recovered", nil, false))

			done := make(chan error, 1)
			go func() { done <- tc.write(store, c, actor.ID, actor.SessionEpoch) }()
			require.Eventually(t, blocked(db, "LockUserForCredentialWrite"), 30*time.Second, 10*time.Millisecond,
				"the write never reached the administrator's row lock")
			select {
			case err := <-done:
				t.Fatalf("the write answered while the recovery held the administrator's row: %v", err)
			case <-time.After(200 * time.Millisecond):
			}
			require.NoError(t, tx.Commit())

			select {
			case err := <-done:
				require.ErrorIs(t, err, user.ErrSessionStale)
			case <-time.After(30 * time.Second):
				t.Fatal("the write did not wake after the recovery committed")
			}
			require.False(t, tc.landed(t, db.SQL, c, before), "a write landed after the recovery")
			require.Zero(t, countRows(t, db.SQL, `SELECT count(*) FROM audit_log WHERE entity_id = $1`, c.ID),
				"an audit entry was written for a write that did not happen")

			// From the epoch the recovery left, the same write goes through.
			after, err := us.GetByIDAdmin(ctx, actor.ID)
			require.NoError(t, err)
			require.NoError(t, tc.write(store, c, actor.ID, after.SessionEpoch))
			require.True(t, tc.landed(t, db.SQL, c, before), "the write from the current epoch did not land")
		})
	}
}

func oauthFixture() auth.OAuthClient {
	id := uuid.New()
	return auth.OAuthClient{ID: id, ClientID: id.String()[:16], HashedSecret: "h", Name: "epoch",
		Scopes: []string{"tickets:read"}, CreatedAt: time.Now(), UserID: uuid.New()}
}

func oauthEntry(actor uuid.UUID, c auth.OAuthClient, action string) audit.Entry {
	return audit.Entry{ActorID: &actor, EntityType: "oauth_client", EntityID: c.ID, Action: action}
}

func secretOf(t *testing.T, db *sql.DB, id uuid.UUID) string {
	t.Helper()
	var h string
	require.NoError(t, db.QueryRow(`SELECT hashed_secret FROM oauth_clients WHERE id = $1`, id).Scan(&h))
	return h
}

func countRows(t *testing.T, db *sql.DB, query string, arg uuid.UUID) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow(query, arg).Scan(&n))
	return n
}

// GetWithUser reveals the account's TOTP secret only under the store's key. A
// service user cannot hold a secret (users_service_account_inert), so this
// fixture hangs the client on an ordinary account, which the column allows, to
// pin the wiring of the key alone: keyed reveals, keyless reads it as unset.
func TestGetWithUser_RevealsTheAccountsSecretUnderItsKey(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	holder := seed(t, userstore.New(dbgen.New(db.SQL)), user.RoleUser)
	key := testAtRestKey()
	const plain = "HOLDER-TOTP-SECRET"
	sealed, err := key.Seal("users.mfa_secret/"+holder.ID.String(), plain)
	require.NoError(t, err)
	_, err = db.SQL.ExecContext(ctx, `UPDATE users SET mfa_enabled = true, mfa_secret = $2, mfa_fp = $3 WHERE id = $1`,
		holder.ID, sealed, auth.TOTPFingerprint(plain))
	require.NoError(t, err)
	c := oauthFixture()
	_, err = db.SQL.ExecContext(ctx, `INSERT INTO oauth_clients (id, client_id, hashed_secret, name, scopes, created_at, user_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, c.ID, c.ClientID, c.HashedSecret, c.Name, "{tickets:read}", c.CreatedAt, holder.ID)
	require.NoError(t, err)

	testutil.UseSecretsKey(t, db.SQL, key)
	keyed := authstore.NewWithDB(dbgen.New(db.SQL), db.SQL).WithKey(key)
	_, got, err := keyed.GetWithUser(ctx, c.ClientID)
	require.NoError(t, err)
	require.Equal(t, plain, got.MFASecret, "the keyed store reveals the secret")

	bare := authstore.NewWithDB(dbgen.New(db.SQL), db.SQL)
	_, got, err = bare.GetWithUser(ctx, c.ClientID)
	require.NoError(t, err)
	require.Empty(t, got.MFASecret, "a store with no key reads the sealed secret as unset")
}
