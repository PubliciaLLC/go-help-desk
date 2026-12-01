package database_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/setupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// C-16: the category, the two settings and the administrator are one
// transaction. A failure on the last leaves none of the first three, and an
// instance that has any user, deleted or disabled ones included, is refused.
func TestSetupStore_AllOrNothing(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	s := setupstore.New(db.Queries, db.SQL)
	now := time.Now().UTC()
	admin := func(email string, role user.Role) setupstore.FirstAdmin {
		return setupstore.FirstAdmin{
			User:         user.User{ID: uuid.New(), Email: email, DisplayName: "A", Role: role, PasswordHash: "x", Theme: user.ThemeDevice, CreatedAt: now, UpdatedAt: now},
			CategoryName: "Hardware", UpdateCheck: true,
		}
	}
	count := func(q string) (n int) {
		require.NoError(t, db.SQL.QueryRow(q).Scan(&n))
		return n
	}

	// The role CHECK refuses the insert, after the category and settings were written.
	require.Error(t, s.Run(ctx, admin("bad@example.com", user.Role("bogus"))))
	require.Zero(t, count(`SELECT count(*) FROM users`))
	require.Zero(t, count(`SELECT count(*) FROM categories`), "the category must roll back with the user")
	require.Zero(t, count(`SELECT count(*) FROM settings WHERE key IN ('update_check_enabled', 'post_upgrade_130_seen')`),
		"the settings must roll back with the user")

	require.NoError(t, s.Run(ctx, admin("ok@example.com", user.RoleAdmin)))
	require.Equal(t, 1, count(`SELECT count(*) FROM users WHERE role = 'admin'`))
	require.Equal(t, 1, count(`SELECT count(*) FROM categories WHERE name = 'Hardware'`))
	require.Equal(t, 1, count(`SELECT count(*) FROM settings WHERE key = 'update_check_enabled' AND value = 'true'::jsonb`))
	require.Equal(t, 1, count(`SELECT count(*) FROM settings WHERE key = 'post_upgrade_130_seen' AND value = 'true'::jsonb`))

	// Even with every account gone, setup stays closed.
	_, err := db.SQL.Exec(`UPDATE users SET disabled = true, deleted_at = now()`)
	require.NoError(t, err)
	require.ErrorIs(t, s.Run(ctx, admin("again@example.com", user.RoleAdmin)), setupstore.ErrAlreadyConfigured)
	require.Equal(t, 1, count(`SELECT count(*) FROM categories`))
}

// A category that is already there is not duplicated (a retry, or an operator
// who made one first).
func TestSetupStore_KeepsAnExistingCategory(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	_, err := db.SQL.Exec(`INSERT INTO categories (id, name, description, sort_order, active) VALUES ($1, 'Mine', '', 0, true)`, uuid.New())
	require.NoError(t, err)
	now := time.Now().UTC()
	require.NoError(t, setupstore.New(db.Queries, db.SQL).Run(ctx, setupstore.FirstAdmin{
		User:         user.User{ID: uuid.New(), Email: "a@example.com", DisplayName: "A", Role: user.RoleAdmin, Theme: user.ThemeDevice, CreatedAt: now, UpdatedAt: now},
		CategoryName: "Other",
	}))
	var n int
	require.NoError(t, db.SQL.QueryRow(`SELECT count(*) FROM categories`).Scan(&n))
	require.Equal(t, 1, n)
}

// H6: the connections switch is written in the setup transaction, with the other
// two settings, and rolls back with them.
func TestSetupStore_WritesTheConnectionsSwitch(t *testing.T) {
	for _, on := range []bool{true, false} {
		t.Run(fmt.Sprintf("MCPConnections=%v", on), func(t *testing.T) {
			db, closeDB := testutil.NewIsolatedDB(t)
			defer closeDB()
			now := time.Now().UTC()
			in := setupstore.FirstAdmin{
				User:           user.User{ID: uuid.New(), Email: "a@example.com", DisplayName: "A", Role: user.RoleAdmin, Theme: user.ThemeDevice, CreatedAt: now, UpdatedAt: now},
				MCPConnections: on,
			}
			require.NoError(t, setupstore.New(db.Queries, db.SQL).Run(context.Background(), in))
			var n int
			require.NoError(t, db.SQL.QueryRow(`SELECT count(*) FROM settings WHERE key = 'mcp_connections_enabled' AND value = $1::jsonb`,
				fmt.Sprint(on)).Scan(&n))
			require.Equal(t, 1, n)
		})
	}
	t.Run("rolls back with the administrator", func(t *testing.T) {
		db, closeDB := testutil.NewIsolatedDB(t)
		defer closeDB()
		now := time.Now().UTC()
		require.Error(t, setupstore.New(db.Queries, db.SQL).Run(context.Background(), setupstore.FirstAdmin{
			User:           user.User{ID: uuid.New(), Email: "a@example.com", DisplayName: "A", Role: user.Role("bogus"), CreatedAt: now, UpdatedAt: now},
			MCPConnections: true,
		}))
		var n int
		require.NoError(t, db.SQL.QueryRow(`SELECT count(*) FROM settings WHERE key = 'mcp_connections_enabled'`).Scan(&n))
		require.Zero(t, n)
	})
}
