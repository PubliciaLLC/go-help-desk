package userstore_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The account-created mail's outbox row and the account are one transaction
// (#876, PR3). The databases here are isolated and committed, because the
// rollback is the point.

func (e *samlEnv) queuedFor(t *testing.T, id uuid.UUID) int {
	t.Helper()
	var n int
	require.NoError(t, e.db.QueryRowContext(e.ctx,
		`SELECT count(*) FROM notification_outbox WHERE channel = 'verification'
		   AND event->>'type' = 'account.created' AND event->'payload'->>'user_id' = $1`, id.String()).Scan(&n))
	return n
}

func (e *samlEnv) queuedAll(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, e.db.QueryRowContext(e.ctx, `SELECT count(*) FROM notification_outbox`).Scan(&n))
	return n
}

func TestImport_NotifyQueuesOneRowPerCreatedAccount(t *testing.T) {
	e := newCommittedSAMLEnv(t)
	actor := e.localUser(t, uniqueAddr("import-admin")).ID
	for _, mode := range []user.PasswordMode{user.PasswordNone, user.PasswordGenerated} {
		in := user.ImportInput{Email: uniqueAddr("import-mail"), DisplayName: "Ada Person", Role: user.RoleUser, Mode: mode, Notify: true}
		u, _ := e.importRow(t, actor, in)
		require.Equal(t, 1, e.queuedFor(t, u.ID))

		// The same row sent again, as a resent chunk does: nothing more.
		_, outcome := e.importRow(t, actor, in)
		require.Equal(t, user.ImportExists, outcome)
		require.Equal(t, 1, e.queuedFor(t, u.ID))
	}
	require.Equal(t, 2, e.queuedAll(t))

	quiet, _ := e.importRow(t, actor, user.ImportInput{Email: uniqueAddr("import-quiet"), DisplayName: "Q", Role: user.RoleUser, Mode: user.PasswordNone})
	require.Equal(t, 0, e.queuedFor(t, quiet.ID))
}

// A row that cannot be queued takes the account with it.
func TestImport_AccountAndItsMailCommitTogether(t *testing.T) {
	e := newCommittedSAMLEnv(t)
	addr := uniqueAddr("import-atomic")
	u := user.User{ID: uuid.New(), Email: addr, DisplayName: "Ada", Role: user.RoleUser}
	_, err := e.store.CreateReleasingDeleted(e.ctx, u, user.ReleaseAnyDeleted,
		notification.NewRow{ID: uuid.New(), Channel: notification.ChannelVerification, Event: []byte("not json")})
	require.Error(t, err)
	_, err = e.store.GetByEmailAnyState(e.ctx, addr)
	require.ErrorIs(t, err, user.ErrNotFound)
}
