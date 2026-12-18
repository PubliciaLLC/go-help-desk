package database_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// ctiFixture is a Hardware › Laptop › Dell path in the rolled-back harness,
// with a real administrator as the actor.
type ctiFixture struct {
	t     *testing.T
	tx    *sql.Tx
	svc   *category.Service
	store *categorystore.Store
	admin uuid.UUID
	cat   category.Category
	tp    category.Type
	it    category.Item
}

func newCTIFixture(t *testing.T, tx *sql.Tx, store *categorystore.Store) *ctiFixture {
	t.Helper()
	ctx := context.Background()
	f := &ctiFixture{t: t, tx: tx, store: store, svc: category.NewService(store), admin: uuid.New()}
	_, err := tx.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'Admin', 'admin')`,
		f.admin, "cti-"+uuid.NewString()+"@test.local")
	require.NoError(t, err)
	f.cat = category.Category{ID: uuid.New(), Name: "Hardware", SortOrder: 1, Active: true}
	require.NoError(t, store.CreateCategory(ctx, f.cat))
	f.tp = category.Type{ID: uuid.New(), CategoryID: f.cat.ID, Name: "Laptop", SortOrder: 1, Active: true}
	require.NoError(t, store.CreateType(ctx, f.tp))
	f.it = category.Item{ID: uuid.New(), TypeID: f.tp.ID, Name: "Dell", SortOrder: 1, Active: true}
	require.NoError(t, store.CreateItem(ctx, f.it))
	return f
}

func (f *ctiFixture) count(q string, args ...any) (n int) {
	f.t.Helper()
	require.NoError(f.t, f.tx.QueryRowContext(context.Background(), q, args...).Scan(&n))
	return n
}

func (f *ctiFixture) str(q string, args ...any) (s string) {
	f.t.Helper()
	require.NoError(f.t, f.tx.QueryRowContext(context.Background(), q, args...).Scan(&s))
	return s
}

// TestCTIArchive_WritesOneEntryOnATransition: archive, restore, archive again,
// a rename alone and a rename with the archive, for each level.
func TestCTIArchive_WritesOneEntryOnATransition(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	f := newCTIFixture(t, tx, categorystore.New(q))
	ctx := context.Background()
	admin := &f.admin

	entries := func(entity string, id uuid.UUID, action string) int {
		return f.count(`SELECT count(*) FROM audit_log WHERE entity_type = $1 AND entity_id = $2 AND action = $3`, entity, id, action)
	}

	// Archive each level: one entry, by the admin, with its path after.
	cat := f.cat
	cat.Active = false
	require.NoError(t, f.svc.UpdateCategory(ctx, cat, admin))
	require.Equal(t, 1, entries("category", f.cat.ID, "category_archived"))
	require.Equal(t, "Hardware", f.str(`SELECT after->>'cti_path' FROM audit_log WHERE entity_id = $1 AND action = 'category_archived'`, f.cat.ID))
	require.Equal(t, f.admin.String(), f.str(`SELECT actor_id::text FROM audit_log WHERE entity_id = $1 AND action = 'category_archived'`, f.cat.ID))

	tp := f.tp
	tp.Active = false
	require.NoError(t, f.svc.UpdateType(ctx, tp, admin))
	require.Equal(t, 1, entries("type", f.tp.ID, "type_archived"))
	require.Equal(t, "Hardware › Laptop", f.str(`SELECT after->>'cti_path' FROM audit_log WHERE entity_id = $1 AND action = 'type_archived'`, f.tp.ID))

	it := f.it
	it.Active = false
	require.NoError(t, f.svc.UpdateItem(ctx, it, admin))
	require.Equal(t, 1, entries("item", f.it.ID, "item_archived"))
	require.Equal(t, "Hardware › Laptop › Dell", f.str(`SELECT after->>'cti_path' FROM audit_log WHERE entity_id = $1 AND action = 'item_archived'`, f.it.ID))

	// Archiving an archived category again writes nothing.
	require.NoError(t, f.svc.UpdateCategory(ctx, cat, admin))
	require.Equal(t, 1, entries("category", f.cat.ID, "category_archived"))

	// Restore: one entry.
	cat.Active = true
	require.NoError(t, f.svc.UpdateCategory(ctx, cat, admin))
	require.Equal(t, 1, entries("category", f.cat.ID, "category_restored"))

	// A rename alone writes nothing.
	cat.Name = "Hardware Renamed"
	require.NoError(t, f.svc.UpdateCategory(ctx, cat, admin))
	require.Equal(t, 0, f.count(`SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action NOT IN ('category_archived', 'category_restored')`, f.cat.ID))

	// A rename with the archive is one entry whose before and after paths differ.
	cat.Name = "Hardware Again"
	cat.Active = false
	require.NoError(t, f.svc.UpdateCategory(ctx, cat, admin))
	require.Equal(t, 2, entries("category", f.cat.ID, "category_archived"))
	require.Equal(t, "Hardware Renamed", f.str(`SELECT before->>'cti_path' FROM audit_log WHERE entity_id = $1 AND action = 'category_archived' ORDER BY created_at DESC LIMIT 1`, f.cat.ID))
	require.Equal(t, "Hardware Again", f.str(`SELECT after->>'cti_path' FROM audit_log WHERE entity_id = $1 AND action = 'category_archived' ORDER BY created_at DESC LIMIT 1`, f.cat.ID))
}

// TestCTIDelete_WritesADeletedEntryAndARefusalWritesNone: an unused item is
// deleted with one entry; a used type and an unknown id write nothing.
func TestCTIDelete_WritesADeletedEntryAndARefusalWritesNone(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	f := newCTIFixture(t, tx, categorystore.New(q))
	ctx := context.Background()

	require.NoError(t, f.svc.DeleteItem(ctx, f.it.ID, &f.admin))
	require.Equal(t, 1, f.count(`SELECT count(*) FROM audit_log WHERE entity_type = 'item' AND entity_id = $1 AND action = 'item_deleted'`, f.it.ID))
	require.Equal(t, "Hardware › Laptop › Dell", f.str(`SELECT before->>'cti_path' FROM audit_log WHERE entity_id = $1 AND action = 'item_deleted'`, f.it.ID))
	require.Equal(t, 0, f.count(`SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'item_deleted' AND after IS NOT NULL`, f.it.ID))

	// An unused type is deleted with one entry, the same as an item.
	spare := category.Type{ID: uuid.New(), CategoryID: f.cat.ID, Name: "Tablet", SortOrder: 2, Active: true}
	require.NoError(t, f.store.CreateType(ctx, spare))
	require.NoError(t, f.svc.DeleteType(ctx, spare.ID, &f.admin))
	require.Equal(t, 1, f.count(`SELECT count(*) FROM audit_log WHERE entity_type = 'type' AND entity_id = $1 AND action = 'type_deleted'`, spare.ID))

	// A type a ticket holds is refused, and writes no entry.
	f.insertTicketOn(f.tp.ID)
	err := f.svc.DeleteType(ctx, f.tp.ID, &f.admin)
	require.ErrorIs(t, err, category.ErrTypeInUse)
	require.Equal(t, 0, f.count(`SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'type_deleted'`, f.tp.ID))

	// An unknown id is not found, and writes no entry.
	unknown := uuid.New()
	require.ErrorIs(t, f.svc.DeleteItem(ctx, unknown, &f.admin), category.ErrNotFound)
	require.Equal(t, 0, f.count(`SELECT count(*) FROM audit_log WHERE entity_id = $1`, unknown))
}

// insertTicketOn holds a type on a ticket, the way a ticket that uses it does.
func (f *ctiFixture) insertTicketOn(typeID uuid.UUID) {
	f.t.Helper()
	_, err := f.tx.ExecContext(context.Background(), `
		INSERT INTO tickets (tracking_number, subject, category_id, type_id, status_id, guest_email, description_format, source_channel)
		VALUES ($1, 'x', $2, $3, (SELECT id FROM statuses LIMIT 1), 'g@example.test', 'plain', 'web')`,
		"CTI-"+uuid.NewString()[:8], f.cat.ID, typeID)
	require.NoError(f.t, err)
}

// TestCTIAudit_RolledBackWithTheChange: on a database that really commits, an
// entry the audit table refuses (an actor that is no user) fails the change,
// and the change is not made. The entry is in the same transaction.
func TestCTIAudit_RolledBackWithTheChange(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	store := categorystore.NewWithDB(db.Queries, db.SQL)
	admin := uuid.New()
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'Admin', 'admin')`,
		admin, "cti-rb-"+uuid.NewString()+"@test.local")
	require.NoError(t, err)
	cat := category.Category{ID: uuid.New(), Name: "Rollback " + uuid.NewString()[:8], SortOrder: 1, Active: true}
	require.NoError(t, store.CreateCategory(ctx, cat))
	ghost := uuid.New()

	cat.Active = false
	require.Error(t, store.UpdateCategory(ctx, cat, &ghost), "an entry the audit table refuses fails the archive")
	var active bool
	require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT active FROM categories WHERE id = $1`, cat.ID).Scan(&active))
	require.True(t, active, "the archive was rolled back with the refused entry")

	require.Error(t, store.DeleteCategory(ctx, cat.ID, &ghost), "an entry the audit table refuses fails the delete")
	var n int
	require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT count(*) FROM categories WHERE id = $1`, cat.ID).Scan(&n))
	require.Equal(t, 1, n, "the category still exists")
}

// TestCTIArchive_ARaceWritesOneEntry: a partner transaction archives the
// category first and holds its lock; the store's archive waits, then finds
// nothing to change, so it writes no entry of its own.
func TestCTIArchive_ARaceWritesOneEntry(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	store := categorystore.NewWithDB(db.Queries, db.SQL)
	admin := uuid.New()
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'Admin', 'admin')`,
		admin, "cti-race-"+uuid.NewString()+"@test.local")
	require.NoError(t, err)
	cat := category.Category{ID: uuid.New(), Name: "Race " + uuid.NewString()[:8], SortOrder: 1, Active: true}
	require.NoError(t, store.CreateCategory(ctx, cat))

	partner, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	var id uuid.UUID
	require.NoError(t, partner.QueryRowContext(ctx, `SELECT id FROM categories WHERE id = $1 FOR UPDATE`, cat.ID).Scan(&id))
	_, err = partner.ExecContext(ctx, `UPDATE categories SET active = FALSE WHERE id = $1`, cat.ID)
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		c := cat
		c.Active = false
		done <- store.UpdateCategory(ctx, c, &admin)
	}()
	require.Eventually(t, func() bool {
		var waiting int
		_ = db.SQL.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%categories%'`).Scan(&waiting)
		return waiting > 0
	}, 60*time.Second, 20*time.Millisecond, "the store's archive waits on the partner's lock")
	require.NoError(t, partner.Commit())
	require.NoError(t, <-done)

	var n int
	require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'category_archived'`, cat.ID).Scan(&n))
	require.Zero(t, n, "the partner made the change; the store found nothing to change")
}
