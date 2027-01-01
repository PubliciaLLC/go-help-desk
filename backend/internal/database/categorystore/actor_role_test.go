package categorystore_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The category-node delete writes its custom_field_detached entries in one SQL
// statement (a CTE), not through auditstore. The stamp still comes from the
// database trigger, so the entries carry the deleting administrator's role.
func TestCategoryDelete_CustomFieldEntriesStampTheActorsRole(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	ctx := context.Background()

	admin := uuid.New()
	now := time.Now().UTC()
	require.NoError(t, userstore.New(q).Create(ctx, user.User{ID: admin, Email: "cat-" + admin.String() + "@test.local",
		DisplayName: "Cat", Role: user.RoleAdmin, CreatedAt: now, UpdatedAt: now}))

	s := categorystore.New(q)
	cat := category.Category{ID: uuid.New(), Name: "Stamp " + uuid.NewString(), Active: true}
	require.NoError(t, s.CreateCategory(ctx, cat))
	var def uuid.UUID
	require.NoError(t, tx.QueryRow(`INSERT INTO custom_field_defs (name, field_type) VALUES ($1, 'text') RETURNING id`, "F "+uuid.NewString()).Scan(&def))
	_, err := tx.Exec(`INSERT INTO custom_field_assignments (field_def_id, scope_type, scope_id) VALUES ($1, 'category', $2)`, def, cat.ID)
	require.NoError(t, err)

	require.NoError(t, s.DeleteCategory(ctx, cat.ID, &admin))

	var role sql.NullString
	var n int
	require.NoError(t, tx.QueryRow(`SELECT count(*), min(actor_role) FROM audit_log WHERE action = 'custom_field_detached' AND actor_id = $1`, admin).Scan(&n, &role))
	require.Equal(t, 1, n)
	require.Equal(t, "admin", role.String)
}
