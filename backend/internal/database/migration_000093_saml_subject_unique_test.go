package database_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
	"github.com/stretchr/testify/require"
)

// Migration 000093 leaves a NameID on one live account, an enabled one before a
// disabled one and then the administrator where there is one, records what it cleared, and leaves deleted rows alone.
func TestMigration093_OneSAMLSubjectPerLiveAccount(t *testing.T) {
	// A database of its own: the down and up files lock the users table.
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	execMigrationFile(t, ctx, tx, down096, nil) // its rows predate the provider
	execMigrationFile(t, ctx, tx, "migrations/000093_saml_subject_unique.down.sql", nil)

	seed := func(role, subject string, age int, deleted bool) uuid.UUID {
		id := uuid.New()
		created := time.Now().Add(-time.Duration(age) * 24 * time.Hour)
		_, err := tx.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, password_hash, saml_subject, created_at, updated_at, deleted_at)
			VALUES ($1, $2, 'N', $3, 'hash', $4, $5, $5, CASE WHEN $6 THEN now() END)`,
			id, id.String()+"@test.local", role, subject, created, deleted)
		require.NoError(t, err)
		return id
	}
	// The older account loses to the administrator.
	older := seed("user", "shared", 30, false)
	admin := seed("admin", "shared", 10, false)
	gone := seed("user", "shared", 90, true)
	// Between two non-administrators the oldest keeps it.
	first := seed("staff", "pair", 20, false)
	second := seed("staff", "pair", 5, false)

	// A disabled account loses to an active one, though it is the older
	// administrator: it could not sign in with the NameID it kept.
	off := seed("admin", "off", 60, false)
	_, err = tx.ExecContext(ctx, `UPDATE users SET disabled = TRUE WHERE id = $1`, off)
	require.NoError(t, err)
	active := seed("user", "off", 2, false)

	execMigrationFile(t, ctx, tx, "migrations/000093_saml_subject_unique.up.sql", nil)

	subject := func(id uuid.UUID) (s string) {
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT saml_subject FROM users WHERE id = $1`, id).Scan(&s))
		return s
	}
	require.Equal(t, "shared", subject(admin))
	require.Empty(t, subject(older))
	require.Equal(t, "shared", subject(gone), "a deleted row is untouched")
	require.Equal(t, "pair", subject(first))
	require.Empty(t, subject(second))
	require.Equal(t, "off", subject(active))
	require.Empty(t, subject(off))

	for cleared, holder := range map[uuid.UUID]uuid.UUID{older: admin, second: first, off: active} {
		var got string
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT after->>'replaced_by_user_id' FROM audit_log
			WHERE entity_id = $1 AND action = 'saml_subject_cleared' AND actor_id IS NULL`, cleared).Scan(&got))
		require.Equal(t, holder.String(), got)
	}
	var n int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM audit_log WHERE action = 'saml_subject_cleared'`).Scan(&n))
	require.Equal(t, 3, n)
}
