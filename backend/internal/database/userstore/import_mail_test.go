package userstore_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The account-created mail's outbox row is written with the account (#876). That
// they commit together or not at all is TestImportUsers_AFaultCreatesNothing.

func (e *samlEnv) queuedFor(t *testing.T, id uuid.UUID) int {
	t.Helper()
	var n int
	require.NoError(t, e.db.QueryRowContext(e.ctx,
		`SELECT count(*) FROM notification_outbox WHERE channel = 'welcome'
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
	for _, mode := range []user.PasswordMode{user.PasswordNone, user.PasswordChoose} {
		in := importInput{Email: uniqueAddr("import-mail"), DisplayName: "Ada Person", Role: user.RoleUser, Mode: mode, Notify: true}
		u, _ := e.importRow(t, actor, in)
		require.Equal(t, 1, e.queuedFor(t, u.ID))

		// The same row sent again, as a file imported twice does: nothing more.
		_, outcome := e.importRow(t, actor, in)
		require.Equal(t, user.ImportExists, outcome)
		require.Equal(t, 1, e.queuedFor(t, u.ID))
	}
	require.Equal(t, 2, e.queuedAll(t))

	quiet, _ := e.importRow(t, actor, importInput{Email: uniqueAddr("import-quiet"), DisplayName: "Q", Role: user.RoleUser, Mode: user.PasswordNone})
	require.Equal(t, 0, e.queuedFor(t, quiet.ID))
}
