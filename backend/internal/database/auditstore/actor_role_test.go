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
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The role an audit row and a status row carry is stamped by the database when
// the row is inserted (migration 000098), from the role its actor held then. The
// tests below drive each writer path and read the stamp back. Each runs in a
// rolled-back transaction.

// stampFixture is one transaction with the generated queries on it.
func stampFixture(t *testing.T) (*dbgen.Queries, *sql.Tx) {
	t.Helper()
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	t.Cleanup(rollback)
	return q, tx
}

// person creates an account with the role and returns its id.
func person(t *testing.T, store *userstore.Store, role user.Role) uuid.UUID {
	t.Helper()
	now := time.Now().UTC()
	u := user.User{ID: uuid.New(), Email: "stamp-" + uuid.NewString() + "@test.local", DisplayName: "Stamp", Role: role, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, store.Create(context.Background(), u))
	return u.ID
}

// stamps are the stamp columns of one audit row, NULL as "".
func stamps(t *testing.T, tx *sql.Tx, id uuid.UUID) (role, named string) {
	t.Helper()
	var r, n sql.NullString
	require.NoError(t, tx.QueryRowContext(context.Background(),
		`SELECT actor_role, named_roles::text FROM audit_log WHERE id = $1`, id).Scan(&r, &n))
	return r.String, n.String
}

// insertTicket inserts a ticket for status rows to hang from.
func insertTicket(t *testing.T, tx *sql.Tx) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	cat, id := uuid.New(), uuid.New()
	_, err := tx.ExecContext(ctx, `INSERT INTO categories (id, name) VALUES ($1, $2)`, cat, "SH-"+cat.String())
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `INSERT INTO tickets (id, tracking_number, subject, category_id, status_id, guest_email, description_format, source_channel)
		VALUES ($1, $2, 'x', $3, (SELECT id FROM statuses LIMIT 1), 'g@example.test', 'plain', 'web')`, id, "SH-"+id.String(), cat)
	require.NoError(t, err)
	return id
}

// TestCreate_StampsTheRoleAtWrite: the stamp is the role at the write. A later
// change to the account changes what that account's next entry says, and never
// what an earlier entry says.
func TestCreate_StampsTheRoleAtWrite(t *testing.T) {
	q, tx := stampFixture(t)
	ctx := context.Background()
	staff := person(t, userstore.New(q), user.RoleStaff)
	s := auditstore.New(q)

	first := uuid.New()
	require.NoError(t, s.Create(ctx, audit.Entry{ID: first, ActorID: &staff, EntityType: "ticket", EntityID: uuid.New(), Action: "x"}))
	role, _ := stamps(t, tx, first)
	require.Equal(t, "staff", role)

	_, err := tx.ExecContext(ctx, `UPDATE users SET role = 'user' WHERE id = $1`, staff)
	require.NoError(t, err)

	role, _ = stamps(t, tx, first)
	require.Equal(t, "staff", role, "an earlier entry keeps the role it was written with")
	second := uuid.New()
	require.NoError(t, s.Create(ctx, audit.Entry{ID: second, ActorID: &staff, EntityType: "ticket", EntityID: uuid.New(), Action: "x"}))
	role, _ = stamps(t, tx, second)
	require.Equal(t, "user", role, "a later entry carries the role it is written with")
}

// TestEveryInsertPathIsStamped: each way a row reaches audit_log or
// ticket_status_history gets its stamp, and no writer passes a role to get it.
func TestEveryInsertPathIsStamped(t *testing.T) {
	q, tx := stampFixture(t)
	ctx := context.Background()
	store := userstore.New(q)
	admin := person(t, store, user.RoleAdmin)
	requester := person(t, store, user.RoleUser)
	s := auditstore.New(q)

	t.Run("auditstore.Create", func(t *testing.T) {
		id := uuid.New()
		require.NoError(t, s.Create(ctx, audit.Entry{ID: id, ActorID: &admin, EntityType: "ticket", EntityID: uuid.New(), Action: "x"}))
		role, _ := stamps(t, tx, id)
		require.Equal(t, "admin", role)
	})
	t.Run("a raw insert", func(t *testing.T) {
		id := uuid.New()
		_, err := tx.ExecContext(ctx, `INSERT INTO audit_log (id, actor_id, entity_type, entity_id, action) VALUES ($1, $2, 'ticket', $3, 'x')`,
			id, requester, uuid.New())
		require.NoError(t, err)
		role, _ := stamps(t, tx, id)
		require.Equal(t, "user", role)
	})
	t.Run("no actor, no stamp", func(t *testing.T) {
		id := uuid.New()
		require.NoError(t, s.Create(ctx, audit.Entry{ID: id, EntityType: "ticket", EntityID: uuid.New(), Action: "scheduled"}))
		role, named := stamps(t, tx, id)
		require.Empty(t, role)
		require.Empty(t, named)
	})
	t.Run("an API key acts as its owner", func(t *testing.T) {
		key := uuid.New()
		_, err := tx.ExecContext(ctx, `INSERT INTO api_keys (id, name, hashed_token, user_id, scopes, created_at)
			VALUES ($1, 'k', $2, $3, '{}', now())`, key, "h-"+key.String(), admin)
		require.NoError(t, err)
		id := uuid.New()
		require.NoError(t, s.Create(ctx, audit.Entry{ID: id, ActorID: &admin, EntityType: "ticket", EntityID: uuid.New(), Action: "x",
			CredentialKind: audit.CredentialAPIKey, CredentialID: &key}))
		role, _ := stamps(t, tx, id)
		require.Equal(t, "admin", role, "the owner's role")
	})
	t.Run("an OAuth client acts as its service user", func(t *testing.T) {
		service := person(t, store, user.RoleStaff)
		id := uuid.New()
		require.NoError(t, s.Create(ctx, audit.Entry{ID: id, ActorID: &service, EntityType: "ticket", EntityID: uuid.New(), Action: "x"}))
		role, _ := stamps(t, tx, id)
		require.Equal(t, "staff", role)
	})
	t.Run("a status row takes its changer's role", func(t *testing.T) {
		ticket := insertTicket(t, tx)
		_, err := tx.ExecContext(ctx, `INSERT INTO ticket_status_history (id, ticket_id, to_status_id, changed_by_user_id)
			VALUES ($1, $2, (SELECT id FROM statuses LIMIT 1), $3)`, uuid.New(), ticket, admin)
		require.NoError(t, err)
		var got sql.NullString
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT changed_by_role FROM ticket_status_history WHERE ticket_id = $1`, ticket).Scan(&got))
		require.Equal(t, "admin", got.String)
	})
	t.Run("a status row with no changer stays NULL", func(t *testing.T) {
		ticket := insertTicket(t, tx)
		_, err := tx.ExecContext(ctx, `INSERT INTO ticket_status_history (id, ticket_id, to_status_id)
			VALUES ($1, $2, (SELECT id FROM statuses LIMIT 1))`, uuid.New(), ticket)
		require.NoError(t, err)
		var got sql.NullString
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT changed_by_role FROM ticket_status_history WHERE ticket_id = $1`, ticket).Scan(&got))
		require.False(t, got.Valid)
	})
}

// TestTrigger_DisabledWriterIsRefusedByTheCheck: with the stamping trigger off
// (a session that skips user triggers), an entry naming an actor and carrying
// no stamp is refused by the CHECK, so a writer that forgets cannot lose the
// stamp silently.
func TestTrigger_DisabledWriterIsRefusedByTheCheck(t *testing.T) {
	q, tx := stampFixture(t)
	ctx := context.Background()
	staff := person(t, userstore.New(q), user.RoleStaff)

	_, err := tx.ExecContext(ctx, `SET LOCAL session_replication_role = 'replica'`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `SAVEPOINT forgot`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_log (id, actor_id, entity_type, entity_id, action) VALUES ($1, $2, 'ticket', $3, 'x')`,
		uuid.New(), staff, uuid.New())
	require.Error(t, err)
	require.Contains(t, err.Error(), "audit_log_actor_role_present")
	_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT forgot`)
	require.NoError(t, err)
}

// TestNamedRoles_KeysMatchAuditUserIDKeys: each key audit.UserIDKeys names is
// stamped with the role of the person it names, and a key outside that list
// (replaced_by_user_id) is not. The SQL function and the Go list must agree.
func TestNamedRoles_KeysMatchAuditUserIDKeys(t *testing.T) {
	q, tx := stampFixture(t)
	ctx := context.Background()
	staff := person(t, userstore.New(q), user.RoleStaff)
	s := auditstore.New(q)

	require.NotEmpty(t, audit.UserIDKeys)
	for _, key := range audit.UserIDKeys {
		id := uuid.New()
		require.NoError(t, s.Create(ctx, audit.Entry{ID: id, EntityType: "ticket", EntityID: uuid.New(), Action: "x",
			After: map[string]any{key: staff.String()}}))
		_, named := stamps(t, tx, id)
		require.JSONEq(t, `{"`+staff.String()+`": "staff"}`, named, "key %s", key)
	}

	id := uuid.New()
	require.NoError(t, s.Create(ctx, audit.Entry{ID: id, EntityType: "ticket", EntityID: uuid.New(), Action: "x",
		After: map[string]any{"replaced_by_user_id": staff.String()}}))
	_, named := stamps(t, tx, id)
	require.Empty(t, named, "replaced_by_user_id names a user but is not a stamped key")
}

// TestNamedRoles_NeverSearched: the stamps are not part of what search reads.
// The uuid of a person named only through a stamp finds no entry.
func TestNamedRoles_NeverSearched(t *testing.T) {
	q, tx := stampFixture(t)
	ctx := context.Background()
	staff := person(t, userstore.New(q), user.RoleStaff)
	s := auditstore.New(q)

	// staff is named in the entry's after by a key the stamp covers, and its
	// actor is nobody. The stamp holds the id. Search reads the id only from the
	// page's own columns and the searchable keys, never from named_roles, and a
	// search with no date range does not read details at all.
	id := uuid.New()
	require.NoError(t, s.Create(ctx, audit.Entry{ID: id, EntityType: "ticket", EntityID: uuid.New(), Action: "zz888-quiet",
		After: map[string]any{"assignee_user_id": staff.String()}}))
	_, named := stamps(t, tx, id)
	require.Contains(t, named, staff.String(), "the stamp is there")

	page, err := s.Search(ctx, audit.Filter{Q: staff.String()}, 50, 0)
	require.NoError(t, err)
	for _, e := range page.Entries {
		require.NotEqual(t, id, e.ID, "a stamped id is not searched")
	}
}
