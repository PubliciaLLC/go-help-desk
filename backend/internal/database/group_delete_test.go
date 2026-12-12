package database_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/groupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// Deleting a group (S-4, 1.3.0) deletes only a group no ticket holds. A group
// a ticket holds is refused as group.ErrInUse and nothing changes: no ticket
// loses its group, and no audit entry is written. The rows are committed (the
// race test needs two connections), so each test makes its own database.

// groupFixture is one group, one reporter and two tickets: f.ticket is held by
// f.group, f.spare is not.
type groupFixture struct {
	db       *testutil.DB
	ts       *ticketstore.Store
	group    group.Group
	ticket   ticket.Ticket
	spare    ticket.Ticket
	reporter user.User
}

func newGroupFixture(t *testing.T) *groupFixture {
	t.Helper()
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	q := db.Queries
	us, cs, ts, gs := userstore.New(q), categorystore.New(q), ticketstore.New(q), groupstore.New(q)

	f := &groupFixture{db: db, ts: ts}
	f.reporter = user.User{
		ID: uuid.New(), Email: "groupdel-" + uuid.NewString() + "@test.local",
		DisplayName: "Reporter", Role: user.RoleUser,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, us.Create(ctx, f.reporter))
	cat := category.Category{ID: uuid.New(), Name: "GroupDel " + uuid.NewString()[:8], SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, cat))
	f.group = group.Group{ID: uuid.New(), Name: "ghd-groupdel-" + uuid.NewString()[:8], Active: true}
	require.NoError(t, gs.Create(ctx, f.group))

	newSt, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)
	f.ticket = ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID: uuid.New(), TrackingNumber: ticket.TrackingNumber("GDEL-" + uuid.NewString()[:8]),
		Subject: "Held by a group", Description: "x", CategoryID: cat.ID,
		Priority: ticket.PriorityMedium, StatusID: newSt.ID, ReporterUserID: &f.reporter.ID,
		AssigneeGroupID: &f.group.ID,
		CreatedAt:       time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, ts.Create(ctx, f.ticket))
	f.spare = f.ticket
	f.spare.ID = uuid.New()
	f.spare.TrackingNumber = ticket.TrackingNumber("GDEL-" + uuid.NewString()[:8])
	f.spare.AssigneeGroupID = nil
	require.NoError(t, ts.Create(ctx, f.spare))
	return f
}

func (f *groupFixture) heldGroup(t *testing.T) *uuid.UUID {
	t.Helper()
	got, err := f.ts.GetByID(context.Background(), f.ticket.ID)
	require.NoError(t, err)
	return got.AssigneeGroupID
}

// TestGroupDelete_RefusesAGroupAnyTicketHolds: an open, a resolved and a closed
// ticket each block the delete on its own, and the refusal changes nothing.
func TestGroupDelete_RefusesAGroupAnyTicketHolds(t *testing.T) {
	f := newGroupFixture(t)
	ctx := context.Background()
	gs := groupstore.New(f.db.Queries)

	for _, name := range []string{ticket.StatusNameNew, ticket.StatusNameResolved, ticket.StatusNameClosed} {
		st, err := f.ts.GetStatusByName(ctx, name)
		require.NoError(t, err)
		tk, err := f.ts.GetByID(ctx, f.ticket.ID)
		require.NoError(t, err)
		tk.StatusID = st.ID
		require.NoError(t, f.ts.Update(ctx, tk))

		err = gs.Delete(ctx, f.group.ID, nil)
		require.ErrorIs(t, err, group.ErrInUse, "a %s ticket holds the group", name)
		require.Contains(t, err.Error(), "archive it instead")
		require.NotNil(t, f.heldGroup(t), "the ticket keeps its group")
	}
	_, err := gs.GetByID(ctx, f.group.ID)
	require.NoError(t, err, "the group is still there")
	entries, err := auditstore.New(f.db.Queries).ListByEntity(ctx, "group", f.group.ID, 10, 0)
	require.NoError(t, err)
	require.Empty(t, entries, "a refused delete writes no entry")
}

// TestGroupDelete_UnusedGroupGoesWithItsMembersAndScopesAndIsAudited: the
// group, its member and its scope row go; one group_deleted entry names it.
func TestGroupDelete_UnusedGroupGoesWithItsMembersAndScopesAndIsAudited(t *testing.T) {
	f := newGroupFixture(t)
	ctx := context.Background()
	gs := groupstore.New(f.db.Queries)
	unused := group.Group{ID: uuid.New(), Name: "Unused desk " + uuid.NewString()[:8], Active: true}
	require.NoError(t, gs.Create(ctx, unused))
	require.NoError(t, gs.AddMember(ctx, unused.ID, f.reporter.ID))
	require.NoError(t, gs.AddScope(ctx, group.GroupScope{GroupID: unused.ID, CategoryID: f.ticket.CategoryID}))
	actor := f.reporter.ID

	require.NoError(t, gs.Delete(ctx, unused.ID, &actor))

	_, err := gs.GetByID(ctx, unused.ID)
	require.ErrorIs(t, err, group.ErrNotFound)
	members, err := gs.ListMembers(ctx, unused.ID)
	require.NoError(t, err)
	require.Empty(t, members)
	scopes, err := gs.ListScopes(ctx, unused.ID)
	require.NoError(t, err)
	require.Empty(t, scopes)

	entries, err := auditstore.New(f.db.Queries).ListByEntity(ctx, "group", unused.ID, 10, 0)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "group_deleted", entries[0].Action)
	require.Equal(t, unused.Name, entries[0].Before["group_name"])
	require.Nil(t, entries[0].After)
	require.Equal(t, actor, *entries[0].ActorID)
}

func TestGroupDelete_UnknownGroupIsNotFound(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, _, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	require.ErrorIs(t, groupstore.New(q).Delete(context.Background(), uuid.New(), nil), group.ErrNotFound)
}

// TestGroupDelete_AnAssignmentDuringTheDeleteMakesItInUse: a ticket is assigned
// to the group while its delete waits on the group's lock. The delete runs after
// the assignment commits, so it sees the ticket and answers ErrInUse.
func TestGroupDelete_AnAssignmentDuringTheDeleteMakesItInUse(t *testing.T) {
	f := newGroupFixture(t)
	ctx := context.Background()
	gs := groupstore.NewWithDB(f.db.Queries, f.db.SQL)

	// Hold a ticket's assignment to the group open on one connection.
	partner, err := f.db.SQL.Begin()
	require.NoError(t, err)
	defer func() { _ = partner.Rollback() }()
	_, err = partner.ExecContext(ctx, `UPDATE tickets SET assignee_group_id = $1 WHERE id = $2`, f.group.ID, f.spare.ID)
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() { done <- gs.Delete(ctx, f.group.ID, nil) }()
	waitForLockWait(t, f.db.SQL)

	require.NoError(t, partner.Commit())
	select {
	case err := <-done:
		require.ErrorIs(t, err, group.ErrInUse, "the delete counts after the lock, so it sees the new ticket")
	case <-time.After(10 * time.Second):
		t.Fatal("the delete never returned after the assignment committed")
	}
	_, err = gs.GetByID(ctx, f.group.ID)
	require.NoError(t, err, "the group still exists")
	entries, err := auditstore.New(f.db.Queries).ListByEntity(ctx, "group", f.group.ID, 10, 0)
	require.NoError(t, err)
	require.Empty(t, entries, "no group_deleted entry for a refused delete")
}

// waitForLockWait returns once some statement on the database is blocked on a
// lock, so the test knows the delete is waiting behind the open transaction.
func waitForLockWait(t *testing.T, db *sql.DB) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		require.NoError(t, db.QueryRow(`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&n))
		if n > 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the delete never waited on a lock")
}

// TestGroupDelete_RolledBackWithTheChange: an audit entry the table refuses (an
// actor that is no user) fails the delete, and the unused group stays.
func TestGroupDelete_RolledBackWithTheChange(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	gs := groupstore.NewWithDB(db.Queries, db.SQL)
	g := group.Group{ID: uuid.New(), Name: "Ghost delete " + uuid.NewString()[:8], Active: true}
	require.NoError(t, gs.Create(ctx, g))
	ghost := uuid.New()

	require.Error(t, gs.Delete(ctx, g.ID, &ghost))
	_, err := gs.GetByID(ctx, g.ID)
	require.NoError(t, err, "the group survived the failed audit write")
}
