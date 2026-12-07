package database_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/gob"
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/atreststore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/sessionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migration078Up   = "migrations/000078_secrets_at_rest.up.sql"
	migration078Down = "migrations/000078_secrets_at_rest.down.sql"
)

// Migration 000078 adds the check row that guards SESSION_SECRET and the TOTP
// fingerprint column. Existing TOTP rows get their fingerprint from the
// plaintext secret, with the expression sessions.sql has always used, so no
// restricted-session decision changes on upgrade.
func TestMigration078_BackfillsFingerprintOverPlaintext(t *testing.T) {
	ctx := context.Background()
	dsn := scratchDatabase(t)

	// Bring the database to 76 by hand, write plaintext TOTP rows at that
	// schema, then let the server's own path run 78.
	src, err := iofs.New(database.MigrationFiles(), ".")
	require.NoError(t, err)
	m, err := migrate.NewWithSourceInstance("iofs", src, database.MigrateURL(dsn))
	require.NoError(t, err)
	require.NoError(t, m.Migrate(76))
	_, _ = m.Close()

	db := openTestSQL(t, dsn)
	const secret = "JBSWY3DPEHPK3PXP"
	enrolled, unenrolled := uuid.New(), uuid.New()
	_, err = db.Exec(`INSERT INTO users (id, email, display_name, role, mfa_secret, mfa_enabled)
		VALUES ($1, 'totp@example.com', 'T', 'user', $2, true),
		       ($3, 'none@example.com', 'N', 'user', '', false)`, enrolled, secret, unenrolled)
	require.NoError(t, err)
	var before string
	require.NoError(t, db.QueryRow(`SELECT updated_at::text FROM users WHERE id = $1`, enrolled).Scan(&before))

	_, err = database.MigrateReport(ctx, database.MigrateURL(dsn))
	require.NoError(t, err)

	sum := sha256.Sum256([]byte(secret))
	want := hex.EncodeToString(sum[:])[:16]
	var gotFP string
	require.NoError(t, db.QueryRow(`SELECT mfa_fp FROM users WHERE id = $1`, enrolled).Scan(&gotFP))
	require.Equal(t, want, gotFP, "the fingerprint is over the plaintext, as sessions.sql computed it")

	var noFP string
	require.NoError(t, db.QueryRow(`SELECT mfa_fp FROM users WHERE id = $1`, unenrolled).Scan(&noFP))
	require.Empty(t, noFP, "a user with no TOTP secret has no fingerprint")

	var after string
	require.NoError(t, db.QueryRow(`SELECT updated_at::text FROM users WHERE id = $1`, enrolled).Scan(&after))
	require.Equal(t, before, after, "the backfill does not touch updated_at")
}

// The check row is one row, keyed by a constant, with a key id that is 16 lower
// hex digits and a canary that is an envelope. Anything else is refused.
func TestMigration078_SecretKeyCheckRow(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	refused := func(msg, stmt string, args ...any) {
		t.Helper()
		_, err := tx.ExecContext(ctx, `SAVEPOINT s`)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, stmt, args...)
		require.Error(t, err, msg)
		_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT s`)
		require.NoError(t, err)
	}
	const insert = `INSERT INTO secret_key_check (id, key_id, canary) VALUES ($1, $2, $3)`
	keyID := strings.Repeat("a", 16)
	canary := "enc:v1:" + keyID + ":AAAA"

	refused("id other than true", insert, false, keyID, canary)
	refused("key id of 15 hex", insert, true, keyID[:15], canary)
	refused("key id in upper case", insert, true, strings.ToUpper(keyID), canary)
	refused("canary without the envelope prefix", insert, true, keyID, "ghd key check")

	_, err = tx.ExecContext(ctx, insert, true, keyID, canary)
	require.NoError(t, err)
	refused("a second row", insert, true, keyID, canary)
}

// The down migration removes the column and the table once nothing is sealed.
// Sealing needs the key, which a migration does not have, so it refuses while
// any stored secret carries the envelope prefix.
func TestMigration078_DownRefusesWhileSealed(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('oidc_client_secret', '"enc:v1:0123456789abcdef:AAAA"')
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`)
	require.NoError(t, err)

	// The down file is one string, as golang-migrate runs it. Its RAISE aborts
	// the transaction, so it runs inside a savepoint that is rolled back.
	_, err = tx.ExecContext(ctx, `SAVEPOINT down`)
	require.NoError(t, err)
	b, err := os.ReadFile(migration078Down)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, string(b))
	require.Error(t, err)
	require.Contains(t, err.Error(), "stored secrets are sealed")
	_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT down`)
	require.NoError(t, err)

	// The refusal dropped nothing: the column and the table are still there.
	var n int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'users' AND column_name = 'mfa_fp'`).Scan(&n))
	require.Equal(t, 1, n)
}

// Once every stored value is plaintext again (what unseal-secrets leaves, and
// what a database that never had a key holds) the down migration runs, and the
// up migration runs again over it.
func TestMigration078_DownAfterUnsealSucceeds(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('oidc_client_secret', '"plain"')
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`)
	require.NoError(t, err)

	execMigrationFile(t, ctx, tx, migration078Down, nil)
	var n int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'users' AND column_name = 'mfa_fp'`).Scan(&n))
	require.Zero(t, n, "the column is gone")
	var exists bool
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT to_regclass('secret_key_check') IS NOT NULL`).Scan(&exists))
	require.False(t, exists, "the check row is gone")

	execMigrationFile(t, ctx, tx, migration078Up, nil)
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT to_regclass('secret_key_check') IS NOT NULL`).Scan(&exists))
	require.True(t, exists, "up again creates the check row")
}

// openTestSQL opens a plain database/sql handle on the scratch database, closed
// at cleanup.
func openTestSQL(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// AR-34: a TOTP-proved session stays unrestricted across the upgrade and the
// start that seals the secret. The fingerprint is backfilled over the
// plaintext at 78, so the load that follows still matches the proof the
// session carried at 77, and sealing does not change it.
func TestMigration078_TOTPSessionStaysUnrestrictedAcrossUpgradeAndSealing(t *testing.T) {
	ctx := context.Background()
	dsn := scratchDatabase(t)
	src, err := iofs.New(database.MigrationFiles(), ".")
	require.NoError(t, err)
	m, err := migrate.NewWithSourceInstance("iofs", src, database.MigrateURL(dsn))
	require.NoError(t, err)
	require.NoError(t, m.Migrate(76))
	_, _ = m.Close()

	db := openTestSQL(t, dsn)
	const secret = "JBSWY3DPEHPK3PXP"
	userID := uuid.New()
	_, err = db.Exec(`INSERT INTO users (id, email, display_name, role, mfa_secret, mfa_enabled)
		VALUES ($1, 'proved@example.com', 'P', 'user', $2, true)`, userID, secret)
	require.NoError(t, err)

	// The session a sign-in wrote at 76: it proved the authenticator.
	gob.Register(auth.SessionData{})
	sd := auth.SessionData{
		UserID: userID, Role: user.RoleUser, MFAPassed: true, FactorVerified: true,
		ProvedWith: "totp:" + auth.TOTPFingerprint(secret),
	}
	var buf bytes.Buffer
	require.NoError(t, gob.NewEncoder(&buf).Encode(map[any]any{auth.SessionDataKey: sd}))
	sessionID := "ar34-" + uuid.NewString()
	_, err = db.Exec(`INSERT INTO sessions (id, user_id, data, expires_at, account_epoch)
		SELECT $1, id, $3, now() + interval '1 hour', session_epoch FROM users WHERE id = $2`, sessionID, userID, buf.Bytes())
	require.NoError(t, err)

	_, err = database.MigrateReport(ctx, database.MigrateURL(dsn))
	require.NoError(t, err)

	key, err := atrest.DeriveKey("0123456789abcdef0123456789abcdef-ar34-session-test")
	require.NoError(t, err)
	_, err = atreststore.Open(ctx, db, key)
	require.NoError(t, err)
	var stored string
	require.NoError(t, db.QueryRow(`SELECT mfa_secret FROM users WHERE id = $1`, userID).Scan(&stored))
	require.True(t, atrest.IsSealed(stored), "the start sealed the secret, so the load below runs over a sealed value")

	row, err := dbgen.New(db).GetSession(ctx, sessionID)
	require.NoError(t, err)
	loaded, err := sessionstore.DecodeData(row.Session.Data)
	require.NoError(t, err)
	restricted := auth.Restricted(loaded, auth.AccountFactors{
		TOTP: row.MfaEnabled, TOTPFingerprint: row.TotpFp, Passkeys: row.PasskeyIds,
	})
	require.False(t, restricted, "a TOTP-proved session is not restricted by the upgrade or the seal")
}
