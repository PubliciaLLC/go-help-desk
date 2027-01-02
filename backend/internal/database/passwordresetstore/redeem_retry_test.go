package passwordresetstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/passwordresetstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// Redeem is one transaction retried on a deadlock. Nothing in the server is
// known to close a cycle with it (a token spend never takes the account's
// row), so the retry is insurance; this stages the deadlock it insures
// against, so that the insurance is shown to work and cannot be dropped
// unnoticed.
//
// Staged, not raced. A partner transaction holds the account's row; Redeem's
// statement spends the link (locking its row) and then waits for the
// account's; the partner then reaches for the link's row and closes the cycle.
// The partner's deadlock detector is switched off (SET LOCAL deadlock_timeout,
// which needs a superuser role, as the test role is), so Redeem is always the
// one Postgres kills. Its retry must then succeed, once the partner has rolled
// back.
func TestRedeem_SurvivesADeadlock(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()

	id := uuid.New()
	email := "redeem-" + id.String() + "@test.local"
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, password_hash)
		VALUES ($1, $2, 'Redeemer', 'staff', '$2a$04$seededpasswordhashseededpasswordhashseededpasswordha')`,
		id, email)
	require.NoError(t, err)
	store := passwordresetstore.NewWithDB(db.Queries, db.SQL)
	_, hash, err := auth.GenerateToken()
	require.NoError(t, err)
	require.NoError(t, store.Issue(ctx, id, hash, email, time.Hour))

	var superuser bool
	require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&superuser))
	if !superuser {
		t.Skip("staging the deadlock sets deadlock_timeout, which needs a superuser role; this one is not")
	}
	partner, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = partner.Rollback() })
	_, err = partner.ExecContext(ctx, `SET LOCAL deadlock_timeout = '1h'`)
	require.NoError(t, err)
	_, err = partner.ExecContext(ctx, `SELECT id FROM users WHERE id = $1 FOR SHARE`, id)
	require.NoError(t, err)

	type answer struct {
		id  uuid.UUID
		err error
	}
	redeemed := make(chan answer, 1)
	go func() {
		got, err := store.Redeem(ctx, hash, "$2a$04$redeemedpasswordhashredeemedpasswordhashredeemedpas")
		redeemed <- answer{got.UserID, err}
	}()

	// Redeem has spent the link's row and waits for the account's.
	require.Eventually(t, func() bool {
		var n int
		if err := db.SQL.QueryRow(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'
			  AND query LIKE '%password_reset_tokens%'`).Scan(&n); err != nil {
			return false
		}
		return n == 1
	}, 30*time.Second, 5*time.Millisecond, "Redeem never waited for the account's row")

	// Close the cycle: this waits for Redeem's lock on the link until Postgres
	// kills Redeem, then lets go of everything.
	closed := make(chan error, 1)
	go func() {
		_, err := partner.ExecContext(ctx, `SELECT user_id FROM password_reset_tokens WHERE token_hash = $1 FOR UPDATE`, hash)
		_ = partner.Rollback()
		closed <- err
	}()

	select {
	case a := <-redeemed:
		require.NoError(t, a.err, "the reset was killed to break a lock cycle and reported as a failure")
		require.Equal(t, id, a.id)
	case <-time.After(60 * time.Second):
		t.Fatal("Redeem never finished")
	}
	require.NoError(t, <-closed, "the partner was killed instead of Redeem, so the retry was not exercised")

	var stored string
	require.NoError(t, db.SQL.QueryRow(`SELECT password_hash FROM users WHERE id = $1`, id).Scan(&stored))
	require.Equal(t, "$2a$04$redeemedpasswordhashredeemedpasswordhashredeemedpas", stored, "the reset was lost")
}
