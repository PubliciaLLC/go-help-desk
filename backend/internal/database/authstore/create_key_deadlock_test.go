package authstore_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The key insert share-locks its creator's row and then its owner's; a
// lifecycle statement locks every administrator's row in id order and then
// its target. With the owner another administrator whose id sorts below the
// creator's, the two cross. No route issues such a key (the handler refuses
// cannot_issue_for_administrator), so the retry is insurance; this stages the
// cycle so the insurance is shown to work and cannot be dropped unnoticed.
//
// The partner stands in for a lifecycle statement part-way through the
// administrators: it holds the owner's row; the insert takes the creator's row
// and waits for the owner's; the partner then runs a real
// DisableUserUnlessLastAdmin of a third administrator, which reaches for the
// creator's row and closes the cycle. The partner's detector is off (SET LOCAL
// deadlock_timeout, which needs a superuser), so Postgres always kills the
// insert. Its retry must succeed once the partner has committed.
func TestCreateAPIKeyFromSession_SurvivesADeadlock(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	var superuser bool
	require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&superuser))
	if !superuser {
		t.Skip("staging the deadlock sets deadlock_timeout, which needs a superuser role; this one is not")
	}
	us := userstore.New(dbgen.New(db.SQL))
	owner, creator := seed(t, us, user.RoleAdmin), seed(t, us, user.RoleAdmin)
	if bytes.Compare(owner.ID[:], creator.ID[:]) > 0 {
		owner, creator = creator, owner // the lifecycle's ORDER BY id reaches the owner first
	}
	third := seed(t, us, user.RoleAdmin) // disabled by the partner; two administrators remain

	partner, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = partner.Rollback() })
	_, err = partner.ExecContext(ctx, `SET LOCAL deadlock_timeout = '1h'`)
	require.NoError(t, err)
	_, err = partner.ExecContext(ctx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, owner.ID)
	require.NoError(t, err)

	k := newKey(owner.ID)
	k.CreatedBy = &creator.ID
	created := make(chan error, 1)
	go func() {
		created <- authstore.New(dbgen.New(db.SQL)).CreateAPIKeyFromSession(ctx, k, user.RoleAdmin, creator.SessionEpoch)
	}()
	require.Eventually(t, blocked(db, "INSERT INTO api_keys"), 30*time.Second, 5*time.Millisecond,
		"the insert never waited for the owner's row")

	closed := make(chan error, 1)
	go func() {
		_, err := dbgen.New(partner).DisableUserUnlessLastAdmin(ctx, dbgen.DisableUserUnlessLastAdminParams{ID: third.ID, CanSignIn: []uuid.UUID{}})
		if err == nil {
			err = partner.Commit()
		}
		closed <- err
	}()

	select {
	case err := <-created:
		require.NoError(t, err, "the key insert was killed to break a lock cycle and reported as a failure")
	case <-time.After(60 * time.Second):
		t.Fatal("the key insert never finished")
	}
	require.NoError(t, <-closed, "the partner was killed instead of the insert, so the retry was not exercised")
	require.Equal(t, 1, countKeys(t, db.SQL, owner.ID))
}
