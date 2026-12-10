package connectionstore_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// An approval that holds the account's row and has inserted its connection
// but not committed it is the race the administrator's org-wide disconnect
// must wait out. The approval holds the row as LockUserForGrant does (FOR NO
// KEY UPDATE). A delete that does not take the row first runs its statement
// against the snapshot it had, misses the uncommitted connection, and returns;
// the connection then commits and survives the disconnect. The delete must
// queue behind the approval and remove the connection once it commits.
//
// Staged, not raced: the approval is held open, the delete is started, and
// the test waits until the delete has either finished (no lock taken) or
// queued behind the approval (lock taken), then commits the approval.
func TestRevokeAll_WaitsForAnApprovalInFlight(t *testing.T) {
	cases := []struct {
		name   string
		revoke func(r *raceEnv) (int64, error)
	}{
		{"every connection", func(r *raceEnv) (int64, error) {
			return r.svc.RevokeAll(r.ctx, r.owner)
		}},
		{"everyone's connections to one app", func(r *raceEnv) (int64, error) {
			return r.svc.RevokeAllForClient(r.ctx, r.owner, r.client.ID)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRaceEnv(t)

			// The approval's transaction, up to its commit. The owner has no
			// connection yet: this is the first one, which the delete must
			// still wait for.
			approval, err := r.db.SQL.BeginTx(r.ctx, nil)
			require.NoError(t, err)
			defer approval.Rollback() //nolint:errcheck // already committed on the happy path
			_, err = approval.ExecContext(r.ctx, `SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE`, r.owner)
			require.NoError(t, err)
			_, err = approval.ExecContext(r.ctx, `INSERT INTO oauth_grants (id, user_id, client_id, scopes, resource, redirect_uri, expires_at)
				VALUES ($1, $2, $3, ARRAY['tickets:read'], 'https://help.example.test', $4, now() + interval '1 hour')`,
				uuid.New(), r.owner, r.client.ID, e2eRedirect)
			require.NoError(t, err)

			var finished atomic.Bool
			var n int64
			var revokeErr error
			done := make(chan struct{})
			go func() {
				defer close(done)
				n, revokeErr = tc.revoke(r)
				finished.Store(true)
			}()

			// Either the delete has returned without waiting (the bug), or it
			// is queued behind the approval's row lock (the fix).
			require.Eventually(t, func() bool {
				if finished.Load() {
					return true
				}
				// Only the disconnect's own lock statement counts as queued: the
				// first statement of both paths is the lock on every account's
				// row (LockAllUsersForConnectionEnd). Any other waiter in the
				// database is not this delete.
				var waiting int
				if err := r.db.SQL.QueryRowContext(r.ctx, `SELECT count(*) FROM pg_stat_activity
					WHERE datname = current_database() AND wait_event_type = 'Lock' AND pid <> pg_backend_pid()
					AND query LIKE '%FROM users ORDER BY id FOR NO KEY UPDATE%'`).Scan(&waiting); err != nil {
					return false
				}
				return waiting >= 1
			}, 20*time.Second, 5*time.Millisecond, "the delete queues behind the approval")

			require.NoError(t, approval.Commit())
			<-done
			require.NoError(t, revokeErr)

			require.Zero(t, r.count(`SELECT count(*) FROM oauth_grants WHERE user_id = $1`, r.owner),
				"the approval's connection, committed during the disconnect, must not survive it")
			require.EqualValues(t, 1, n, "the disconnect counts the connection the approval committed")
		})
	}
}
