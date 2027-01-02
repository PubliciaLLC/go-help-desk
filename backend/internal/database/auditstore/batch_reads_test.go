package auditstore_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A batch of audit entries must not look up users once per entry on its own
// account (#876). Such a read is harmless while it uses the primary key, but the
// planner may read the whole table instead, and a large import then costs entries
// times accounts. Index scans are switched off here to force that case, so every
// lookup of users is a counted sequential scan. The one lookup per entry that is
// left is Postgres's own check of the actor_id foreign key; the stamp trigger's
// actor lookup or its named-people lookup would each add another.
func TestCreateBatch_DoesNotReadUsersOncePerEntry(t *testing.T) {
	q, tx := stampFixture(t)
	ctx := context.Background()
	admin := person(t, userstore.New(q), user.RoleAdmin)
	for _, setting := range []string{"enable_indexscan", "enable_indexonlyscan", "enable_bitmapscan"} {
		_, err := tx.ExecContext(ctx, `SET LOCAL `+setting+` = off`)
		require.NoError(t, err)
	}
	scans := func() (n int64) {
		require.NoError(t, tx.QueryRowContext(ctx,
			`SELECT coalesce(sum(seq_scan), 0) FROM pg_stat_xact_user_tables WHERE relname = 'users'`).Scan(&n))
		return n
	}
	entries := make([]audit.Entry, 50)
	for i := range entries {
		entries[i] = audit.Entry{ID: uuid.New(), ActorID: &admin, EntityType: "user", EntityID: uuid.New(),
			Action: "user_created", After: map[string]any{"auth": "local"}}
	}

	before := scans()
	require.NoError(t, auditstore.New(q).CreateBatch(ctx, entries))
	require.LessOrEqual(t, scans()-before, int64(len(entries)+1), "scans of users for %d entries", len(entries))

	role, named := stamps(t, tx, entries[0].ID)
	require.Equal(t, "admin", role)
	require.Empty(t, named)

	// An entry that names a person still gets that person's role.
	naming := audit.Entry{ID: uuid.New(), ActorID: &admin, EntityType: "ticket", EntityID: uuid.New(), Action: "x",
		After: map[string]any{"assignee_user_id": admin.String(), "reporter_user_id": uuid.NewString()}}
	require.NoError(t, auditstore.New(q).CreateBatch(ctx, []audit.Entry{naming}))
	_, named = stamps(t, tx, naming.ID)
	require.JSONEq(t, `{"`+admin.String()+`":"admin"}`, named)
}
