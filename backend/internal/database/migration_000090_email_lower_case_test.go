package database_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migration090Up   = "migrations/000090_email_lower_case.up.sql"
	migration090Down = "migrations/000090_email_lower_case.down.sql"
)

// preEmailLower puts users into the shape it had before 000090: a TEMP table
// that shadows the real one for this transaction, with the columns and
// defaults but no unique index and no check (an ALTER TABLE on the real table
// holds a lock other packages would deadlock on, and the real table already
// carries the rule the migration adds). The up file's own ALTER TABLE then
// lands on the shadow.
func preEmailLower(t *testing.T, ctx context.Context, tx *sql.Tx) {
	t.Helper()
	_, err := tx.ExecContext(ctx, `CREATE TEMP TABLE users (LIKE public.users INCLUDING DEFAULTS) ON COMMIT DROP`)
	require.NoError(t, err)
}

type row090 struct {
	email, saml string
	deleted     bool
	role        string
	age         int // days old; a larger number is older
}

func seed090(t *testing.T, ctx context.Context, tx *sql.Tx, r row090) uuid.UUID {
	t.Helper()
	id := uuid.New()
	role := r.role
	if role == "" {
		role = "user"
	}
	created := time.Now().Add(-time.Duration(r.age) * 24 * time.Hour)
	_, err := tx.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, password_hash, saml_subject, oidc_subject, created_at, updated_at)
		VALUES ($1, $2, 'Name', $3, 'hash', $4, '', $5, $5)`, id, r.email, role, r.saml, created)
	require.NoError(t, err)
	if r.deleted {
		_, err = tx.ExecContext(ctx, `UPDATE users SET deleted_at = now() WHERE id = $1`, id)
		require.NoError(t, err)
	}
	return id
}

// runMigrationFile runs a migration file's statements and returns the first
// error, for the cases where the migration is meant to refuse. Comment lines
// are dropped and the statements split dollar-quote aware, as execMigrationFile
// does.
func runMigrationFile(ctx context.Context, tx *sql.Tx, path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var kept strings.Builder
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue
		}
		kept.WriteString(line)
		kept.WriteByte('\n')
	}
	for _, stmt := range splitSQLStatements(kept.String()) {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func emailOf090(t *testing.T, ctx context.Context, tx *sql.Tx, id uuid.UUID) string {
	t.Helper()
	var e string
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT email FROM users WHERE id = $1`, id).Scan(&e))
	return e
}

func beginIso090(t *testing.T) (context.Context, *sql.Tx) {
	t.Helper()
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	return ctx, tx
}

// Migration 000090 lower-cases every legacy address and changes nothing else on
// the row, updated_at included: nobody changed the account.
func TestMigration090_LowerCasesLegacyAddresses(t *testing.T) {
	ctx, tx := beginIso090(t)
	preEmailLower(t, ctx, tx)
	boss := seed090(t, ctx, tx, row090{email: "Boss@Example.com", role: "admin", age: 400})
	old := seed090(t, ctx, tx, row090{email: "Old@Example.com", deleted: true, age: 300})
	plain := seed090(t, ctx, tx, row090{email: "plain@example.com", age: 10})

	type snap struct {
		Display, Role string
		Created, Upd  time.Time
		Deleted       *time.Time
	}
	read := func(id uuid.UUID) (s snap) {
		require.NoError(t, tx.QueryRowContext(ctx,
			`SELECT display_name, role, created_at, updated_at, deleted_at FROM users WHERE id = $1`, id).
			Scan(&s.Display, &s.Role, &s.Created, &s.Upd, &s.Deleted))
		return s
	}
	before := map[uuid.UUID]snap{boss: read(boss), old: read(old), plain: read(plain)}

	require.NoError(t, runMigrationFile(ctx, tx, migration090Up))

	require.Equal(t, "boss@example.com", emailOf090(t, ctx, tx, boss))
	require.Equal(t, "old@example.com", emailOf090(t, ctx, tx, old))
	require.Equal(t, "plain@example.com", emailOf090(t, ctx, tx, plain))
	for id, was := range before {
		require.Equal(t, was, read(id), "nothing but the address changes, updated_at included")
	}
	var n int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM audit_log WHERE entity_id = ANY($1)`, []uuid.UUID{boss, old, plain}).Scan(&n))
	require.Zero(t, n, "lower-casing is not a change of address: no audit entry")
}

// A second live row on an address, in other capitals, stops the migration and
// leaves every row as it was. Disabled counts as live.
func TestMigration090_RefusesLiveTwins(t *testing.T) {
	cases := []struct {
		name string
		b    func(*sql.Tx, context.Context, uuid.UUID) error
	}{
		{name: "two live"},
		{name: "live and disabled", b: func(tx *sql.Tx, ctx context.Context, id uuid.UUID) error {
			_, err := tx.ExecContext(ctx, `UPDATE users SET disabled = TRUE WHERE id = $1`, id)
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, tx := beginIso090(t)
			preEmailLower(t, ctx, tx)
			a := seed090(t, ctx, tx, row090{email: "Boss@Example.com", role: "admin", age: 20})
			b := seed090(t, ctx, tx, row090{email: "boss@example.com", age: 10})
			if tc.b != nil {
				require.NoError(t, tc.b(tx, ctx, b))
			}
			// A second pair, so the message counts groups, not rows.
			seed090(t, ctx, tx, row090{email: "Two@Example.com"})
			seed090(t, ctx, tx, row090{email: "TWO@example.com"})

			_, err := tx.ExecContext(ctx, `SAVEPOINT s`)
			require.NoError(t, err)
			err = runMigrationFile(ctx, tx, migration090Up)
			require.Error(t, err)
			require.Contains(t, err.Error(), "email-twins")
			require.Contains(t, err.Error(), "Nothing was changed")
			require.Contains(t, err.Error(), "2 email address")
			_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT s`)
			require.NoError(t, err)

			require.Equal(t, "Boss@Example.com", emailOf090(t, ctx, tx, a))
			require.Equal(t, "boss@example.com", emailOf090(t, ctx, tx, b))
		})
	}
}

// A deleted twin gives its address up, as a create over a deleted address
// already does, and the row that holds the address today is the row kept.
func TestMigration090_RetiresDeletedTwinsAndAuditsEach(t *testing.T) {
	ctx, tx := beginIso090(t)
	preEmailLower(t, ctx, tx)

	// live mixed + deleted lower: the live row holds it, whatever the spelling.
	liveHolder := seed090(t, ctx, tx, row090{email: "Alice@X.example", age: 5})
	deadLower := seed090(t, ctx, tx, row090{email: "alice@x.example", deleted: true, age: 50})
	// deleted lower + deleted mixed: the lower-case spelling holds it.
	bobLower := seed090(t, ctx, tx, row090{email: "bob@x.example", deleted: true, age: 5})
	bobMixed := seed090(t, ctx, tx, row090{email: "Bob@X.example", deleted: true, age: 50})
	// neither lower: the row SAML did not create holds it, even though it is newer.
	carlSAML := seed090(t, ctx, tx, row090{email: "Carl@X.example", saml: "name-id-carl", deleted: true, age: 50})
	carlLocal := seed090(t, ctx, tx, row090{email: "CARL@x.example", deleted: true, age: 5})
	// three deleted, none lower, none SAML: the oldest holds it.
	danOld := seed090(t, ctx, tx, row090{email: "Dan@X.example", deleted: true, age: 90})
	danMid := seed090(t, ctx, tx, row090{email: "DAN@x.example", deleted: true, age: 60})
	danNew := seed090(t, ctx, tx, row090{email: "dAn@x.example", deleted: true, age: 30})
	// a clean row, untouched.
	clean := seed090(t, ctx, tx, row090{email: "clean@x.example"})

	require.NoError(t, runMigrationFile(ctx, tx, migration090Up))

	retired := map[uuid.UUID]uuid.UUID{ // retired row -> the row that keeps the address
		deadLower: liveHolder, bobMixed: bobLower, carlSAML: carlLocal, danMid: danOld, danNew: danOld,
	}
	for id, holder := range retired {
		require.Equal(t, "deleted-"+id.String()+"@invalid", emailOf090(t, ctx, tx, id))
		var saml, oidc string
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT saml_subject, oidc_subject FROM users WHERE id = $1`, id).Scan(&saml, &oidc))
		require.Empty(t, saml, "subjects are cleared")
		require.Empty(t, oidc)

		var entries int
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM audit_log WHERE entity_type = 'user' AND entity_id = $1 AND action = 'email_released'`, id).Scan(&entries))
		require.Equal(t, 1, entries, "one entry per retired row")
		var actor sql.NullString
		var via sql.NullString
		var after []byte
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT actor_id::text, via, after FROM audit_log WHERE entity_id = $1 AND action = 'email_released'`, id).Scan(&actor, &via, &after))
		require.False(t, actor.Valid, "no actor: no person is behind a migration")
		require.False(t, via.Valid)
		var got map[string]string
		require.NoError(t, json.Unmarshal(after, &got))
		require.Equal(t, map[string]string{"replaced_by_user_id": holder.String(), "email_release_reason": "upgrade_case_twin"}, got,
			"ids and the reason, and neither an address nor a subject")
	}

	kept := map[uuid.UUID]string{
		liveHolder: "alice@x.example", bobLower: "bob@x.example", carlLocal: "carl@x.example",
		danOld: "dan@x.example", clean: "clean@x.example",
	}
	for id, want := range kept {
		require.Equal(t, want, emailOf090(t, ctx, tx, id), "the holder keeps the address, in lower case")
	}
	var total int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM audit_log WHERE action = 'email_released' AND entity_id = ANY($1)`,
		[]uuid.UUID{liveHolder, bobLower, carlLocal, danOld, clean}).Scan(&total))
	require.Zero(t, total, "a row that keeps its address gets no entry")

	// The deleted rows are still deleted, still the same rows.
	var del int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE id = ANY($1) AND deleted_at IS NOT NULL`,
		[]uuid.UUID{deadLower, bobLower, bobMixed, carlSAML, carlLocal, danOld, danMid, danNew}).Scan(&del))
	require.Equal(t, 8, del)
}

// After the migration the schema itself refuses another spelling, on insert and
// on update, with a check violation.
func TestMigration090_SchemaRefusesAMixedCaseAddress(t *testing.T) {
	ctx, tx := beginIso090(t)
	preEmailLower(t, ctx, tx)
	id := seed090(t, ctx, tx, row090{email: "ok@example.com"})
	require.NoError(t, runMigrationFile(ctx, tx, migration090Up))

	attempt := func(name, stmt string, args ...any) {
		t.Helper()
		_, err := tx.ExecContext(ctx, `SAVEPOINT s`)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, stmt, args...)
		var pgErr *pgconn.PgError
		require.ErrorAs(t, err, &pgErr, name)
		require.Equal(t, "23514", pgErr.Code, name)
		require.Equal(t, "users_email_lower", pgErr.ConstraintName, name)
		_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT s`)
		require.NoError(t, err)
	}
	attempt("insert", `INSERT INTO users (id, email, display_name, role) VALUES ($1, 'X@Example.com', 'x', 'user')`, uuid.New())
	attempt("update", `UPDATE users SET email = 'X@Example.com' WHERE id = $1`, id)
}

// The unique index is on users.email as written, and the check makes every
// address lower case, so an address is unique ignoring case over every row,
// deleted ones included. Runs on the real table.
func TestMigration090_UniqueIgnoringCaseOverDeletedRows(t *testing.T) {
	ctx, tx := beginIso090(t)
	addr := "dup-" + uuid.NewString()[:8] + "@example.com"
	_, err := tx.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, deleted_at) VALUES ($1, $2, 'Dup', 'user', now())`, uuid.New(), addr)
	require.NoError(t, err)

	attempt := func(name, email string) {
		t.Helper()
		_, err := tx.ExecContext(ctx, `SAVEPOINT s`)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'Dup', 'user')`, uuid.New(), email)
		var pgErr *pgconn.PgError
		require.ErrorAs(t, err, &pgErr, name)
		require.Contains(t, []string{"23505", "23514"}, pgErr.Code, name)
		_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT s`)
		require.NoError(t, err)
	}
	attempt("the same address", addr)
	attempt("the same address in capitals", strings.ToUpper(addr))
}

// Down drops the rule and nothing else: the data stays lower case.
func TestMigration090_DownDropsOnlyTheRule(t *testing.T) {
	ctx, tx := beginIso090(t)
	preEmailLower(t, ctx, tx)
	id := seed090(t, ctx, tx, row090{email: "Boss@Example.com"})
	require.NoError(t, runMigrationFile(ctx, tx, migration090Up))
	require.NoError(t, runMigrationFile(ctx, tx, migration090Down))

	require.Equal(t, "boss@example.com", emailOf090(t, ctx, tx, id), "the original spelling is not brought back")
	_, err := tx.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, 'Mixed@Example.com', 'x', 'user')`, uuid.New())
	require.NoError(t, err, "a mixed-case row is accepted again")
}
