package database_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migrationTokenHashUp   = "migrations/000073_pending_registration_token_hash.up.sql"
	migrationTokenHashDown = "migrations/000073_pending_registration_token_hash.down.sql"
)

// Migration 000073 (1.3.0 hardening, C-17) runs here, verbatim, against a TEMP
// stand-in for pending_registrations shaped as 000011 and 000033 left it, as
// 000071's test does: an ALTER TABLE on the real table holds an ACCESS
// EXCLUSIVE lock until the transaction ends.
//
//   - a link mailed before the upgrade keeps its UUID token and has no hash, so
//     it still works for its 24 hours;
//   - a row may now have no token, and an INSERT that does not name it gets none
//     (the default is gone: nothing makes a token before the mail is sent);
//   - a hash is unique among the rows that have one, and any number have none;
//   - the down migration discards the rows that have no UUID token (they cannot
//     be kept: the old column is NOT NULL) and restores the old shape.
func TestMigration073_TokenHash(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	for _, stmt := range []string{
		`CREATE TEMP TABLE pending_registrations (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			email TEXT NOT NULL,
			token UUID NOT NULL DEFAULT gen_random_uuid(),
			expires_at TIMESTAMPTZ NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now()
		) ON COMMIT DROP`,
		`CREATE UNIQUE INDEX pending_registrations_email_idx ON pending_registrations (lower(email))`,
		`CREATE UNIQUE INDEX pending_registrations_token_idx ON pending_registrations (token)`,
	} {
		_, err := tx.ExecContext(ctx, stmt)
		require.NoError(t, err)
	}
	legacy := uuid.New()
	_, err = tx.ExecContext(ctx, `INSERT INTO pending_registrations (email, token, expires_at) VALUES ('legacy@test.local', $1, now() + interval '1 hour')`, legacy)
	require.NoError(t, err)

	execMigrationFile(t, ctx, tx, migrationTokenHashUp, nil)

	var tok uuid.NullUUID
	var hash *string
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT token, token_hash FROM pending_registrations WHERE email = 'legacy@test.local'`).Scan(&tok, &hash))
	require.Equal(t, uuid.NullUUID{UUID: legacy, Valid: true}, tok, "a link already mailed keeps its token")
	require.Nil(t, hash, "and has no hash")

	exp := time.Now().Add(time.Hour)
	_, err = tx.ExecContext(ctx, `INSERT INTO pending_registrations (email, expires_at) VALUES ('a@test.local', $1)`, exp)
	require.NoError(t, err, "an INSERT that names no token works")
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT token FROM pending_registrations WHERE email = 'a@test.local'`).Scan(&tok))
	require.False(t, tok.Valid, "nothing makes a token before the mail is sent")
	_, err = tx.ExecContext(ctx, `INSERT INTO pending_registrations (email, expires_at) VALUES ('b@test.local', $1)`, exp)
	require.NoError(t, err, "any number of rows have no hash")

	refused := func(stmt string, args ...any) {
		t.Helper()
		_, err := tx.ExecContext(ctx, `SAVEPOINT s`)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, stmt, args...)
		require.Error(t, err, stmt)
		_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT s`)
		require.NoError(t, err)
	}
	_, err = tx.ExecContext(ctx, `UPDATE pending_registrations SET token_hash = 'h1' WHERE email = 'a@test.local'`)
	require.NoError(t, err)
	refused(`UPDATE pending_registrations SET token_hash = 'h1' WHERE email = 'b@test.local'`)

	execMigrationFile(t, ctx, tx, migrationTokenHashDown, nil)
	var n int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM pending_registrations`).Scan(&n))
	require.Equal(t, 1, n, "the rows without a UUID token are discarded, the legacy one stays")
	_, err = tx.ExecContext(ctx, `INSERT INTO pending_registrations (email, expires_at) VALUES ('c@test.local', $1)`, exp)
	require.NoError(t, err, "the old default is back")
	refused(`INSERT INTO pending_registrations (email, token, expires_at) VALUES ('d@test.local', NULL, now())`)
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = (SELECT nspname FROM pg_namespace WHERE oid = pg_my_temp_schema())
		AND table_name = 'pending_registrations' AND column_name = 'token_hash'`).Scan(&n))
	require.Zero(t, n, "the down migration removes the column")
}

// The migration also ran on this database when the schema was built.
func TestMigration073_RanOnTheRealSchema(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	var n int
	require.NoError(t, db.SQL.QueryRow(`SELECT count(*) FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'pending_registrations' AND column_name = 'token_hash'`).Scan(&n))
	require.Equal(t, 1, n)
	require.NoError(t, db.SQL.QueryRow(`SELECT count(*) FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'pending_registrations' AND column_name = 'token' AND is_nullable = 'YES'`).Scan(&n))
	require.Equal(t, 1, n, "token may be null")
}
