package database_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migration075Up   = "migrations/000075_audit_provenance.up.sql"
	migration075Down = "migrations/000075_audit_provenance.down.sql"
)

// Migration 000075 gives audit_log the three provenance columns and the three
// named CHECKs that keep them honest. Run here, verbatim, against a TEMP
// stand-in with the minimal columns (see 000067's and 000074's tests): the
// migration's ALTER TABLE takes ACCESS EXCLUSIVE, and doing that to the shared
// audit_log would stall, or deadlock with, every other package's writes. The
// index and constraints then live in pg_temp. Up, down, up, in a transaction
// that is rolled back.
func TestMigration075_AuditProvenance(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	for _, stmt := range []string{
		`SET LOCAL lock_timeout = '20s'`,
		`CREATE TEMP TABLE audit_log (id uuid PRIMARY KEY, entity_type text, entity_id uuid, action text, created_at timestamptz NOT NULL DEFAULT now()) ON COMMIT DROP`,
	} {
		_, err := tx.ExecContext(ctx, stmt)
		require.NoError(t, err)
	}
	// A row written before the migration has none of the three, and up keeps it.
	old := uuid.New()
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_log (id, entity_type, entity_id, action) VALUES ($1, 'migration_test', $1, 'old')`, old)
	require.NoError(t, err)

	columns := func() (n int) {
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
			WHERE table_schema = (SELECT nspname FROM pg_namespace WHERE oid = pg_my_temp_schema())
			AND table_name = 'audit_log' AND column_name IN ('via', 'credential_kind', 'credential_id')`).Scan(&n))
		return n
	}
	constraints := func() (n int) {
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM pg_constraint
			WHERE conrelid = 'pg_temp.audit_log'::regclass AND conname IN
			('audit_log_via_check', 'audit_log_credential_kind_check', 'audit_log_credential_pair_check')`).Scan(&n))
		return n
	}
	indexed := func() bool {
		var ok bool
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT to_regclass('pg_temp.audit_log_credential_idx') IS NOT NULL`).Scan(&ok))
		return ok
	}
	require.Zero(t, columns())

	execMigrationFile(t, ctx, tx, migration075Up, nil)
	require.Equal(t, 3, columns(), "up adds the columns")
	require.Equal(t, 3, constraints(), "and the constraints, under the names the connection migration relies on")
	require.True(t, indexed(), "and the index")
	var via, kind *string
	var cid *uuid.UUID
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT via, credential_kind, credential_id FROM audit_log WHERE id = $1`, old).Scan(&via, &kind, &cid))
	require.Nil(t, via, "an old row stays NULL: there is no provenance to invent")
	require.Nil(t, kind)
	require.Nil(t, cid)

	insert := func(via, kind, cid any) error {
		_, err := tx.ExecContext(ctx, `SAVEPOINT p`)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `INSERT INTO audit_log (id, entity_type, entity_id, action, via, credential_kind, credential_id)
			VALUES (gen_random_uuid(), 'migration_test', gen_random_uuid(), 'x', $1, $2, $3)`, via, kind, cid)
		if err != nil {
			_, rerr := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT p`)
			require.NoError(t, rerr)
		}
		return err
	}
	id := uuid.New()
	for _, v := range []string{"web", "api", "mcp", "guest", "system", "cli"} {
		require.NoError(t, insert(v, nil, nil), "via %q is admitted", v)
	}
	require.NoError(t, insert(nil, nil, nil), "no provenance is NULL")
	for _, k := range []string{"api_key", "oauth_client", "oauth_token"} {
		require.NoError(t, insert("api", k, id), "credential kind %q is admitted (oauth_token for MCP connections)", k)
	}
	require.Error(t, insert("browser", nil, nil), "via is a closed set")
	require.Error(t, insert("api", "session", id), "a session has no credential")
	require.Error(t, insert("api", "api_key", nil), "a kind without an id")
	require.Error(t, insert("api", nil, id), "an id without a kind")

	execMigrationFile(t, ctx, tx, migration075Down, nil)
	require.Zero(t, columns(), "down drops the columns")
	require.Zero(t, constraints(), "and the constraints")
	require.False(t, indexed(), "and the index")
	// Down is not run a second time here: its DROP INDEX IF EXISTS would then
	// resolve to the SHARED table's index, and drop it.

	execMigrationFile(t, ctx, tx, migration075Up, nil)
	require.Equal(t, 3, columns(), "up again")
	require.Equal(t, 3, constraints())
	require.True(t, indexed())

	// The point of the stand-in: nothing above touched the shared table. Any lock
	// this transaction holds on the real audit_log is a lock every other
	// package's audit writes would queue behind.
	var shared int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM pg_locks
		WHERE pid = pg_backend_pid() AND locktype = 'relation' AND relation = 'public.audit_log'::regclass`).Scan(&shared))
	require.Zero(t, shared, "the migration test must not lock the shared audit_log")
}
