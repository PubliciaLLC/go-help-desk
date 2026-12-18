package database_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const migration082 = "migrations/000082_cti_levels_on_upgrade.up.sql"

var ctiLevelKeys = []string{"users_show_items", "guests_show_types", "guests_show_items"}

func levels082(t *testing.T, ctx context.Context, tx *sql.Tx) map[string]string {
	t.Helper()
	rows, err := tx.QueryContext(ctx, `SELECT key, value::text FROM settings
		WHERE key IN ('users_show_items', 'guests_show_types', 'guests_show_items')`)
	require.NoError(t, err)
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var k, v string
		require.NoError(t, rows.Scan(&k, &v))
		got[k] = v
	}
	require.NoError(t, rows.Err())
	return got
}

// An upgraded install (a person exists when 000082 runs) keeps what 1.2 served:
// the three level switches are stored on. A fresh install, which migrates with
// no people, stores nothing and so reads off. This is the test that encodes the
// upgrade default (#711).
func TestMigration082_ShowLevelsOnUpgrade(t *testing.T) {
	allTrue := map[string]string{"users_show_items": "true", "guests_show_types": "true", "guests_show_items": "true"}
	cases := []struct {
		name   string
		person bool
		svc    bool
		delete bool
		stored map[string]string
		want   map[string]string
	}{
		{name: "fresh install", want: map[string]string{}},
		{name: "only a service account", svc: true, want: map[string]string{}},
		{name: "upgraded install", person: true, want: allTrue},
		{name: "soft-deleted person still means upgraded", person: true, delete: true, want: allTrue},
		{
			name: "an admin's saved value wins", person: true,
			stored: map[string]string{"users_show_items": "false"},
			want:   map[string]string{"users_show_items": "false", "guests_show_types": "true", "guests_show_items": "true"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, closeDB := testutil.NewDB(t)
			defer closeDB()
			ctx := context.Background()
			tx, err := db.SQL.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback() }()
			shadow052(t, ctx, tx)
			if tc.person {
				seedUser052(t, ctx, tx, false)
			}
			if tc.svc {
				seedUser052(t, ctx, tx, true)
			}
			if tc.delete {
				_, err = tx.ExecContext(ctx, `UPDATE users SET deleted_at = now()`)
				require.NoError(t, err)
			}
			for k, v := range tc.stored {
				_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)`, k, v)
				require.NoError(t, err)
			}

			execMigrationFile(t, ctx, tx, migration082, nil)

			require.Equal(t, tc.want, levels082(t, ctx, tx))
		})
	}
}

// stored3 answers catalogue.Settings from the rows the migration left, the way
// admin.Service does: a missing row reads false.
type stored3 map[string]string

func (s stored3) GuestSubmissionEnabled(context.Context) bool {
	return s["guest_submission_enabled"] == "true"
}
func (s stored3) GuestsShowTypes(context.Context) bool { return s["guests_show_types"] == "true" }
func (s stored3) GuestsShowItems(context.Context) bool { return s["guests_show_items"] == "true" }
func (s stored3) UsersShowItems(context.Context) bool  { return s["users_show_items"] == "true" }

// The rows the migration stores are enough, with the existing rule, for an
// upgraded install to show requesters and (with guest submission on) guests the
// Type and Item levels 1.2 served.
func TestMigration082_UpgradedInstallSeesThe12Levels(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	shadow052(t, ctx, tx)
	seedUser052(t, ctx, tx, false)

	execMigrationFile(t, ctx, tx, migration082, nil)

	s := stored3(levels082(t, ctx, tx))
	s["guest_submission_enabled"] = "true"
	require.Equal(t, catalogue.Levels{Types: true, Items: true}, catalogue.VisibleLevels(ctx, s, catalogue.Requester))
	require.Equal(t, catalogue.Levels{Types: true, Items: true}, catalogue.VisibleLevels(ctx, s, catalogue.Guest))
}
