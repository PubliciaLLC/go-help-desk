package auditstore_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The masked views read the role an entry's person held when the entry was
// written: the stamp on the row, else audit_role_snapshot (migration 000098,
// audit_role_read). An old row has no stamp and reads the snapshot. These tests
// drive the page output and the search predicate of auditstore.Search.

// namedPerson creates an account whose display name the search can find.
func namedPerson(t *testing.T, store *userstore.Store, role user.Role) (uuid.UUID, string) {
	t.Helper()
	now := time.Now().UTC()
	name := "rd" + uuid.NewString()[:8]
	u := user.User{ID: uuid.New(), Email: name + "@test.local", DisplayName: name, Role: role, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, store.Create(context.Background(), u))
	return u.ID, name
}

// unstamp makes an audit row look as one written before migration 000098.
func unstamp(t *testing.T, tx *sql.Tx, id uuid.UUID) {
	t.Helper()
	_, err := tx.ExecContext(context.Background(),
		`UPDATE audit_log SET actor_role = NULL, named_roles = NULL, role_stamped = false WHERE id = $1`, id)
	require.NoError(t, err)
}

// TestSearch_MaskUsesTheRoleWhenWritten: a requester's name finds only the
// entries written while they were a requester, and the page says which role
// each entry was written with.
func TestSearch_MaskUsesTheRoleWhenWritten(t *testing.T) {
	q, tx := stampFixture(t)
	ctx := context.Background()
	store := userstore.New(q)
	s := auditstore.New(q)
	who, name := namedPerson(t, store, user.RoleUser)

	asRequester := uuid.New()
	require.NoError(t, s.Create(ctx, audit.Entry{ID: asRequester, ActorID: &who, EntityType: "ticket", EntityID: uuid.New(), Action: "created"}))
	_, err := tx.ExecContext(ctx, `UPDATE users SET role = 'staff' WHERE id = $1`, who)
	require.NoError(t, err)
	asStaff := uuid.New()
	require.NoError(t, s.Create(ctx, audit.Entry{ID: asStaff, ActorID: &who, EntityType: "ticket", EntityID: uuid.New(), Action: "created"}))

	masked, err := s.Search(ctx, audit.Filter{Q: name, MaskRequesterActors: true}, 50, 0)
	require.NoError(t, err)
	require.Len(t, masked.Entries, 1)
	require.Equal(t, asStaff, masked.Entries[0].ID)
	require.Equal(t, "staff", masked.Entries[0].ActorRole)

	all, err := s.Search(ctx, audit.Filter{Q: name}, 50, 0)
	require.NoError(t, err)
	require.Len(t, all.Entries, 2)
	roles := map[uuid.UUID]string{}
	for _, e := range all.Entries {
		roles[e.ID] = e.ActorRole
	}
	require.Equal(t, "user", roles[asRequester])
	require.Equal(t, "staff", roles[asStaff])
}

// TestSearch_OldRowReadsTheSnapshotNotUsers: an entry with no stamp reads the
// role its person held when the upgrade ran, even after a later role change.
func TestSearch_OldRowReadsTheSnapshotNotUsers(t *testing.T) {
	q, tx := stampFixture(t)
	ctx := context.Background()
	store := userstore.New(q)
	s := auditstore.New(q)
	who, name := namedPerson(t, store, user.RoleStaff)

	old := uuid.New()
	require.NoError(t, s.Create(ctx, audit.Entry{ID: old, ActorID: &who, EntityType: "ticket", EntityID: uuid.New(), Action: "created"}))
	unstamp(t, tx, old)
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_role_snapshot (id, role) VALUES ($1, 'staff')`, who)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `UPDATE users SET role = 'user' WHERE id = $1`, who)
	require.NoError(t, err)

	masked, err := s.Search(ctx, audit.Filter{Q: name, MaskRequesterActors: true}, 50, 0)
	require.NoError(t, err)
	require.Len(t, masked.Entries, 1, "the snapshot says staff, so the old entry is named")
	require.Equal(t, "staff", masked.Entries[0].ActorRole)
}

// TestSearch_NoStampAndNoSnapshotIsARequester: with the mask on, an actor whose
// role is unknown is treated as a requester and does not match by name.
func TestSearch_NoStampAndNoSnapshotIsARequester(t *testing.T) {
	q, tx := stampFixture(t)
	ctx := context.Background()
	who, name := namedPerson(t, userstore.New(q), user.RoleStaff)

	old := uuid.New()
	require.NoError(t, auditstore.New(q).Create(ctx, audit.Entry{ID: old, ActorID: &who, EntityType: "ticket", EntityID: uuid.New(), Action: "created"}))
	unstamp(t, tx, old)
	_, err := tx.ExecContext(ctx, `DELETE FROM audit_role_snapshot WHERE id = $1`, who)
	require.NoError(t, err)

	masked, err := auditstore.New(q).Search(ctx, audit.Filter{Q: name, MaskRequesterActors: true}, 50, 0)
	require.NoError(t, err)
	require.Empty(t, masked.Entries)
	unmasked, err := auditstore.New(q).Search(ctx, audit.Filter{Q: name}, 50, 0)
	require.NoError(t, err)
	require.Len(t, unmasked.Entries, 1)
	require.Equal(t, "", unmasked.Entries[0].ActorRole)
}

// TestSearch_NamedRolesReadTheStampOrTheSnapshot: a named person's role on the
// page is the stamp on the row when there is one, else the snapshot, and a
// person with no account gets no role.
func TestSearch_NamedRolesReadTheStampOrTheSnapshot(t *testing.T) {
	q, tx := stampFixture(t)
	ctx := context.Background()
	store := userstore.New(q)
	s := auditstore.New(q)
	req, _ := namedPerson(t, store, user.RoleUser)
	staff, _ := namedPerson(t, store, user.RoleStaff)
	ghost := uuid.New() // no account

	diff := func(reporter, assignee uuid.UUID) map[string]any {
		return map[string]any{"reporter_user_id": reporter.String(), "assignee_user_id": assignee.String()}
	}
	stamped := uuid.New()
	require.NoError(t, s.Create(ctx, audit.Entry{ID: stamped, EntityType: "ticket", EntityID: uuid.New(), Action: "reassigned",
		After: diff(req, staff)}))
	old := uuid.New()
	require.NoError(t, s.Create(ctx, audit.Entry{ID: old, EntityType: "ticket", EntityID: uuid.New(), Action: "reassigned",
		After: diff(req, staff)}))
	unstamp(t, tx, old)
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_role_snapshot (id, role) VALUES ($1, 'user'), ($2, 'staff')`, req, staff)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `UPDATE users SET role = 'staff' WHERE id = $1`, req)
	require.NoError(t, err)
	ghostEntry := uuid.New()
	require.NoError(t, s.Create(ctx, audit.Entry{ID: ghostEntry, EntityType: "ticket", EntityID: uuid.New(), Action: "reassigned",
		After: map[string]any{"assignee_user_id": ghost.String()}}))

	page, err := s.Search(ctx, audit.Filter{}, 50, 0)
	require.NoError(t, err)
	byID := map[uuid.UUID]audit.Entry{}
	for _, e := range page.Entries {
		byID[e.ID] = e
	}
	require.Equal(t, "user", byID[stamped].NamedRoles[req.String()], "the stamp, from the write")
	require.Equal(t, "staff", byID[stamped].NamedRoles[staff.String()])
	require.Equal(t, "user", byID[old].NamedRoles[req.String()], "no stamp: the snapshot, not users")
	require.Equal(t, "staff", byID[old].NamedRoles[staff.String()])
	require.Empty(t, byID[ghostEntry].NamedRoles[ghost.String()])
}

// ListByEntity and ListByEntityActions (a ticket's feed) read an unstamped row
// through the snapshot too, for the actor and for each person it names, and not
// through users.role.
func TestListByEntity_UnstampedRowsReadTheSnapshot(t *testing.T) {
	q, tx := stampFixture(t)
	ctx := context.Background()
	store := userstore.New(q)
	s := auditstore.New(q)
	req, _ := namedPerson(t, store, user.RoleUser)
	staff, _ := namedPerson(t, store, user.RoleStaff)
	ent := uuid.New()

	old := uuid.New()
	require.NoError(t, s.Create(ctx, audit.Entry{ID: old, ActorID: &req, EntityType: "ticket", EntityID: ent, Action: "reassigned",
		After: map[string]any{"assignee_user_id": staff.String()}}))
	unstamp(t, tx, old)
	// The snapshot says the actor was staff and the named person a requester;
	// the current roles are the reverse.
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_role_snapshot (id, role) VALUES ($1, 'staff'), ($2, 'user')`, req, staff)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `UPDATE users SET role = 'user' WHERE id = $1`, req)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `UPDATE users SET role = 'staff' WHERE id = $1`, staff)
	require.NoError(t, err)

	check := func(es []audit.Entry) {
		t.Helper()
		require.Len(t, es, 1)
		require.Equal(t, "staff", es[0].ActorRole, "the snapshot, not users.role")
		require.Equal(t, "user", es[0].NamedRoles[staff.String()], "the snapshot, not users.role")
	}
	byEntity, err := s.ListByEntity(ctx, "ticket", ent, 50, 0)
	require.NoError(t, err)
	check(byEntity)
	feed, err := s.ListByEntityActions(ctx, "ticket", ent, audit.ActionFilter{}, 50, 0)
	require.NoError(t, err)
	check(feed)
}
