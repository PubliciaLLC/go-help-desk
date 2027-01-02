package database_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
)

// Migration 000081 adds groups.active (every group active) and makes the ticket
// FK ON DELETE RESTRICT, so a group a ticket holds cannot be deleted by the
// database. The down migration puts SET NULL back and drops the column.
func TestMigration081_GroupsActiveAndRestrict(t *testing.T) {
	url := scratchDatabase(t)
	src, err := iofs.New(database.MigrationFiles(), ".")
	require.NoError(t, err)
	m, err := migrate.NewWithSourceInstance("iofs", src, database.MigrateURL(url))
	require.NoError(t, err)
	defer func() { _, _ = m.Close() }()
	require.NoError(t, m.Migrate(80))

	db, err := sql.Open("pgx", url)
	require.NoError(t, err)
	defer db.Close()

	var held, free string
	require.NoError(t, db.QueryRow(`INSERT INTO groups (name) VALUES ('Held') RETURNING id::text`).Scan(&held))
	require.NoError(t, db.QueryRow(`INSERT INTO groups (name) VALUES ('Free') RETURNING id::text`).Scan(&free))
	var cat string
	require.NoError(t, db.QueryRow(`INSERT INTO categories (name) VALUES ('Hardware') RETURNING id::text`).Scan(&cat))
	_, err = db.Exec(`INSERT INTO tickets (tracking_number, subject, category_id, status_id, guest_email, description_format, source_channel, assignee_group_id)
		VALUES ('M81-1', 'x', $1, (SELECT id FROM statuses LIMIT 1), 'g@example.test', 'plain', 'web', $2)`, cat, held)
	require.NoError(t, err)

	require.NoError(t, m.Migrate(81))

	var active bool
	require.NoError(t, db.QueryRow(`SELECT active FROM groups WHERE id = $1`, held).Scan(&active))
	require.True(t, active, "an existing group is active")
	require.NoError(t, db.QueryRow(`SELECT active FROM groups WHERE id = $1`, free).Scan(&active))
	require.True(t, active, "an existing group is active")

	var confdeltype string
	require.NoError(t, db.QueryRow(`SELECT confdeltype::text FROM pg_constraint WHERE conname = 'tickets_assignee_group_id_fkey'`).Scan(&confdeltype))
	require.Equal(t, "r", confdeltype, "ON DELETE RESTRICT")

	_, err = db.Exec(`DELETE FROM groups WHERE id = $1`, held)
	require.Error(t, err)
	var pgErr *pgconn.PgError
	require.True(t, errors.As(err, &pgErr), "the database refuses to delete a group a ticket holds")
	require.Equal(t, "23503", pgErr.Code)

	_, err = db.Exec(`DELETE FROM groups WHERE id = $1`, free)
	require.NoError(t, err, "a group no ticket holds still deletes")

	require.NoError(t, m.Migrate(80), "the down migration runs")

	var n int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'groups' AND column_name = 'active'`).Scan(&n))
	require.Equal(t, 0, n, "groups.active is dropped")
	require.NoError(t, db.QueryRow(`SELECT confdeltype::text FROM pg_constraint WHERE conname = 'tickets_assignee_group_id_fkey'`).Scan(&confdeltype))
	require.Equal(t, "n", confdeltype, "ON DELETE SET NULL again")
	_, err = db.Exec(`DELETE FROM groups WHERE id = $1`, held)
	require.NoError(t, err, "a held group deletes again after the down migration")
	var assignee sql.NullString
	require.NoError(t, db.QueryRow(`SELECT assignee_group_id::text FROM tickets WHERE tracking_number = 'M81-1'`).Scan(&assignee))
	require.False(t, assignee.Valid, "the ticket's group is cleared, as 000001 did")
}
