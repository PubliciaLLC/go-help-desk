package database_test

import (
	"context"
	"database/sql"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// countingTx counts the statements that reach the database.
type countingTx struct {
	tx *sql.Tx
	n  atomic.Int64
}

func (c *countingTx) ExecContext(ctx context.Context, q string, a ...interface{}) (sql.Result, error) {
	c.n.Add(1)
	return c.tx.ExecContext(ctx, q, a...)
}
func (c *countingTx) PrepareContext(ctx context.Context, q string) (*sql.Stmt, error) {
	c.n.Add(1)
	return c.tx.PrepareContext(ctx, q)
}
func (c *countingTx) QueryContext(ctx context.Context, q string, a ...interface{}) (*sql.Rows, error) {
	c.n.Add(1)
	return c.tx.QueryContext(ctx, q, a...)
}
func (c *countingTx) QueryRowContext(ctx context.Context, q string, a ...interface{}) *sql.Row {
	c.n.Add(1)
	return c.tx.QueryRowContext(ctx, q, a...)
}

// The viewer asks five settings questions per request. Through the real store
// that is one statement, however many answers are read from the snapshot.
func TestAdminSnapshot_OneStatementThroughTheRealStore(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	_, tx, rollback := testutil.TxQueriesTx(t, db)
	t.Cleanup(rollback)
	ctx := context.Background()

	counter := &countingTx{tx: tx}
	store := adminstore.New(dbgen.New(counter))
	svc := admin.NewService(store)

	require.NoError(t, store.Set(ctx, admin.KeyGuestSubmissionEnabled, []byte("true")))
	require.NoError(t, store.Set(ctx, admin.KeyGuestsShowTypes, []byte("true")))
	require.NoError(t, store.Set(ctx, admin.KeyTicketScopeEnforced, []byte("true")))
	require.NoError(t, store.Set(ctx, admin.KeyUsersShowItems, []byte("false")))
	// guests_show_items has no row in the test database... unless a migration seeded one.
	_, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = $1`, admin.KeyGuestsShowItems)
	require.NoError(t, err)

	counter.n.Store(0)
	snap, err := svc.Snapshot(ctx,
		admin.KeyGuestSubmissionEnabled, admin.KeyGuestsShowTypes, admin.KeyGuestsShowItems,
		admin.KeyUsersShowItems, admin.KeyTicketScopeEnforced)
	require.NoError(t, err)

	for _, who := range []catalogue.Who{catalogue.Unknown, catalogue.Guest, catalogue.Requester, catalogue.Staff} {
		_ = catalogue.VisibleLevels(ctx, snap, who)
	}
	require.True(t, snap.TicketScopeEnforced(ctx))
	require.Equal(t, int64(1), counter.n.Load(), "one statement for the whole snapshot, and none for the answers")

	require.Equal(t, catalogue.Levels{Types: true, Items: false}, catalogue.VisibleLevels(ctx, snap, catalogue.Guest))
	require.True(t, snap.GuestSubmissionEnabled(ctx))
	require.False(t, snap.GuestsShowItems(ctx), "no row reads as off")
}

func TestAdminStoreGetMany(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	q, rollback := testutil.TxQueries(t, db)
	t.Cleanup(rollback)
	store := adminstore.New(q)
	ctx := context.Background()

	require.NoError(t, store.Set(ctx, "snap_a", []byte(`"x"`)))
	require.NoError(t, store.Set(ctx, "snap_b", []byte(`true`)))

	got, err := store.GetMany(ctx, []string{"snap_a", "snap_b", "snap_absent"})
	require.NoError(t, err)
	require.Len(t, got, 2, "only the keys that have a row")
	require.JSONEq(t, `"x"`, string(got["snap_a"]))
	require.JSONEq(t, `true`, string(got["snap_b"]))

	none, err := store.GetMany(ctx, nil)
	require.NoError(t, err)
	require.Empty(t, none)

	var _ admin.ManyGetter = store

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = store.GetMany(cancelled, []string{"snap_a"})
	require.Error(t, err, "a fault is an error, not an empty map")
}
