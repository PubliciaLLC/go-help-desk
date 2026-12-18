package database_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/groupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// TestGroupArchive_WritesOneEntryOnATransition: archive, archive again, restore,
// a rename alone, and a rename with the archive (rolled-back harness).
func TestGroupArchive_WritesOneEntryOnATransition(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	ctx := context.Background()
	admin := uuid.New()
	_, err := tx.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'Admin', 'admin')`,
		admin, "grp-"+uuid.NewString()+"@test.local")
	require.NoError(t, err)
	gs := groupstore.New(q)
	g := group.Group{ID: uuid.New(), Name: "Ops " + uuid.NewString()[:8], Active: true}
	require.NoError(t, gs.Create(ctx, g))

	count := func(action string) int {
		var n int
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM audit_log WHERE entity_type = 'group' AND entity_id = $1 AND action = $2`, g.ID, action).Scan(&n))
		return n
	}
	g.Active = false
	require.NoError(t, gs.Update(ctx, g, &admin))
	require.Equal(t, 1, count("group_archived"))
	g.Active = false
	require.NoError(t, gs.Update(ctx, g, &admin))
	require.Equal(t, 1, count("group_archived"), "archiving an archived group writes nothing")
	g.Active = true
	require.NoError(t, gs.Update(ctx, g, &admin))
	require.Equal(t, 1, count("group_restored"))
	g.Name += " renamed"
	require.NoError(t, gs.Update(ctx, g, &admin))
	var total int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM audit_log WHERE entity_id = $1`, g.ID).Scan(&total))
	require.Equal(t, 2, total, "archived and restored, and a rename alone adds nothing")
	g.Name = g.Name + " again"
	g.Active = false
	require.NoError(t, gs.Update(ctx, g, &admin))
	require.Equal(t, 2, count("group_archived"))
}

// TestGroupAudit_RolledBackWithTheChange: an entry the audit table refuses (an
// actor that is no user) fails the archive, and the group stays active.
func TestGroupAudit_RolledBackWithTheChange(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	gs := groupstore.NewWithDB(db.Queries, db.SQL)
	g := group.Group{ID: uuid.New(), Name: "Rollback " + uuid.NewString()[:8], Active: true}
	require.NoError(t, gs.Create(ctx, g))

	ghost := uuid.New()
	g.Active = false
	require.Error(t, gs.Update(ctx, g, &ghost))
	var active bool
	require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT active FROM groups WHERE id = $1`, g.ID).Scan(&active))
	require.True(t, active, "the archive was rolled back with the refused entry")
}

// TestGroupArchive_ARaceWritesOneEntry: a partner archives first and holds the
// lock; the store's archive waits, finds nothing to change, and writes no entry.
func TestGroupArchive_ARaceWritesOneEntry(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	gs := groupstore.NewWithDB(db.Queries, db.SQL)
	admin := uuid.New()
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'Admin', 'admin')`,
		admin, "grp-race-"+uuid.NewString()+"@test.local")
	require.NoError(t, err)
	g := group.Group{ID: uuid.New(), Name: "Race " + uuid.NewString()[:8], Active: true}
	require.NoError(t, gs.Create(ctx, g))

	partner, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	var id uuid.UUID
	require.NoError(t, partner.QueryRowContext(ctx, `SELECT id FROM groups WHERE id = $1 FOR UPDATE`, g.ID).Scan(&id))
	_, err = partner.ExecContext(ctx, `UPDATE groups SET active = FALSE WHERE id = $1`, g.ID)
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		c := g
		c.Active = false
		done <- gs.Update(ctx, c, &admin)
	}()
	require.Eventually(t, func() bool {
		var waiting int
		_ = db.SQL.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%groups%'`).Scan(&waiting)
		return waiting > 0
	}, 60*time.Second, 20*time.Millisecond, "the store's archive waits on the partner's lock")
	require.NoError(t, partner.Commit())
	require.NoError(t, <-done)

	var n int
	require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'group_archived'`, g.ID).Scan(&n))
	require.Zero(t, n)

}
