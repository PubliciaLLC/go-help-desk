package database_test

import (
	"database/sql"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
)

// Migration 000080 deletes the four settings rows of the beta-only attachment
// keys retired in 1.3.0 (they never shipped, but a beta database may hold one,
// sealed or plaintext). It runs through the real runner on a database at 000079
// that holds those four rows and one live key, which must survive. The down
// migration is a no-op, so a second up and a down change nothing.
func TestMigration080_DeletesRetiredBetaKeysOnly(t *testing.T) {
	url := scratchDatabase(t)
	src, err := iofs.New(database.MigrationFiles(), ".")
	require.NoError(t, err)
	m, err := migrate.NewWithSourceInstance("iofs", src, database.MigrateURL(url))
	require.NoError(t, err)
	defer func() { _, _ = m.Close() }()
	require.NoError(t, m.Migrate(79))

	db, err := sql.Open("pgx", url)
	require.NoError(t, err)
	defer db.Close()

	retired := []string{
		"attachment_vt_lookup",
		"attachment_vt_api_key",
		"attachment_reputation_provider",
		"attachment_reputation_api_key",
	}
	const live = "attachment_reputation_polyswarm_key"
	for _, k := range append(append([]string{}, retired...), live) {
		_, err := db.Exec(`INSERT INTO settings (key, value) VALUES ($1, $2)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, k, `"beta-value"`)
		require.NoError(t, err, k)
	}
	// A sealed value is stored like any other row; the migration does not care.
	_, err = db.Exec(`UPDATE settings SET value = '"enc:v1:abc"' WHERE key = 'attachment_vt_api_key'`)
	require.NoError(t, err)

	present := func(key string) bool {
		t.Helper()
		var n int
		require.NoError(t, db.QueryRow(`SELECT count(*) FROM settings WHERE key = $1`, key).Scan(&n))
		return n == 1
	}

	require.NoError(t, m.Migrate(80))
	for _, k := range retired {
		require.False(t, present(k), "%s is deleted", k)
	}
	require.True(t, present(live), "a live key is untouched")
	var value string
	require.NoError(t, db.QueryRow(`SELECT value::text FROM settings WHERE key = $1`, live).Scan(&value))
	require.JSONEq(t, `"beta-value"`, value)

	require.NoError(t, m.Migrate(79), "the down migration runs and changes nothing")
	for _, k := range retired {
		require.False(t, present(k), "%s is not restored", k)
	}
	require.True(t, present(live))

	require.NoError(t, m.Migrate(80), "a second up finds nothing to delete")
	require.True(t, present(live))
}
