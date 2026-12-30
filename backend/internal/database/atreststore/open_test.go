package atreststore

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	secretA = "0123456789abcdef0123456789abcdef-first-session-secret"
	secretB = "fedcba9876543210fedcba9876543210-second-session-secret"
)

func mustKey(t *testing.T, secret string) *atrest.Key {
	t.Helper()
	k, err := atrest.DeriveKey(secret)
	require.NoError(t, err)
	return k
}

// snapshot returns every row of the check table and the settings table as
// text, so a test can prove a refused start wrote nothing.
func snapshot(t *testing.T, db *testutil.DB) string {
	t.Helper()
	var out string
	require.NoError(t, db.SQL.QueryRow(`SELECT
		coalesce((SELECT string_agg(id::text || '|' || key_id || '|' || canary || '|' || coalesce(rotated_at::text, ''), ',' ORDER BY id) FROM secret_key_check), '')
		|| ' ~ ' ||
		coalesce((SELECT string_agg(key || '=' || value::text, ',' ORDER BY key) FROM settings), '')`).Scan(&out))
	return out
}

// seedSealedSetting writes a settings row sealed under k, the way a stored
// secret looks once the key that sealed it is the one that matters.
func seedSealedSetting(t *testing.T, db *testutil.DB, k *atrest.Key, plaintext string) {
	t.Helper()
	text, err := json.Marshal(plaintext)
	require.NoError(t, err)
	sealed, err := k.Seal("settings/oidc_client_secret", string(text))
	require.NoError(t, err)
	raw, err := json.Marshal(sealed)
	require.NoError(t, err)
	_, err = db.SQL.Exec(`INSERT INTO settings (key, value) VALUES ('oidc_client_secret', $1::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, string(raw))
	require.NoError(t, err)
}

// seedPlainSetting writes a settings row as it was before the seal existed.
func seedPlainSetting(t *testing.T, db *testutil.DB, key, plaintext string) {
	t.Helper()
	raw, err := json.Marshal(plaintext)
	require.NoError(t, err)
	_, err = db.SQL.Exec(`INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, key, string(raw))
	require.NoError(t, err)
}

// storedSetting returns the stored JSON string of a settings row.
func storedSetting(t *testing.T, db *testutil.DB, key string) string {
	t.Helper()
	var v string
	require.NoError(t, db.SQL.QueryRow(`SELECT value #>> '{}' FROM settings WHERE key = $1`, key).Scan(&v))
	return v
}

func TestOpen_FirstStartWritesCanary(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := mustKey(t, secretA)

	rep, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	require.True(t, rep.Created)
	require.False(t, rep.Rekeyed)
	require.Equal(t, key.ID(), rep.KeyID)

	var keyID, canary string
	require.NoError(t, db.SQL.QueryRow(`SELECT key_id, canary FROM secret_key_check`).Scan(&keyID, &canary))
	require.Equal(t, key.ID(), keyID)
	got, err := key.Open(canaryLocation, canary)
	require.NoError(t, err)
	require.Equal(t, canaryPlain, got)
}

// The first start seals every legacy plaintext secret it finds, in the same
// transaction as the canary, and says how many it sealed.
func TestOpen_FirstStartWritesCanaryAndSealsEveryLocation(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := mustKey(t, secretA)
	seedPlainSetting(t, db, "oidc_client_secret", "client-secret")
	seedPlainSetting(t, db, "saml_key_pem", "key-pem")
	seedPlainSetting(t, db, "site_name", "Acme Desk")

	rep, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	require.True(t, rep.Created)
	require.Equal(t, 2, rep.Sealed)
	require.Empty(t, rep.Unreadable)

	for _, c := range []struct{ setting, want string }{
		{"oidc_client_secret", `"client-secret"`},
		{"saml_key_pem", `"key-pem"`},
	} {
		stored := storedSetting(t, db, c.setting)
		require.True(t, atrest.IsSealed(stored), "%s is sealed", c.setting)
		got, err := key.Open("settings/"+c.setting, stored)
		require.NoError(t, err, c.setting)
		require.JSONEq(t, c.want, got, "the sealed text is the setting's JSON")
	}
	require.Equal(t, "Acme Desk", storedSetting(t, db, "site_name"), "a plain setting stays plain")
}

// A plaintext secret written after the first start is sealed at the next start.
func TestOpen_PlaintextWrittenLaterIsSealedAtNextStart(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := mustKey(t, secretA)

	_, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	seedPlainSetting(t, db, "oidc_client_secret", "client-secret")

	rep, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	require.Equal(t, 1, rep.Sealed)
	require.True(t, atrest.IsSealed(storedSetting(t, db, "oidc_client_secret")))

	rep, err = Open(ctx, db.SQL, key)
	require.NoError(t, err)
	require.Equal(t, 0, rep.Sealed, "a second start has nothing left to seal")
}

// A sealed value under this key that does not open at its location is counted
// as unreadable, by location, and does not stop the start.
func TestOpen_ReportCountsUnreadableAndPlaintext(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := mustKey(t, secretA)
	_, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)

	seedSealedSetting(t, db, key, "client-secret")
	moved, err := key.Seal("settings/some_other_key", "moved-value")
	require.NoError(t, err)
	raw, err := json.Marshal(moved)
	require.NoError(t, err)
	_, err = db.SQL.Exec(`INSERT INTO settings (key, value) VALUES ('saml_key_pem', $1::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, string(raw))
	require.NoError(t, err)
	seedPlainSetting(t, db, "attachment_reputation_polyswarm_key", "vt-plain")

	rep, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	require.Equal(t, 1, rep.Sealed, "the plaintext one is sealed")
	require.Equal(t, []string{"settings/saml_key_pem"}, rep.Unreadable)
}

func TestOpen_SecondStartIsANoOp(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := mustKey(t, secretA)

	_, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	before := snapshot(t, db)

	rep, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	require.False(t, rep.Created)
	require.False(t, rep.Rekeyed)
	require.Equal(t, before, snapshot(t, db))
}

func TestOpen_WrongKeyRefusesAndWritesNothing(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	keyA, keyB := mustKey(t, secretA), mustKey(t, secretB)

	_, err := open(ctx, db.SQL, keyA, settingsLocations())
	require.NoError(t, err)
	seedSealedSetting(t, db, keyA, "client-secret")
	before := snapshot(t, db)

	_, err = open(ctx, db.SQL, keyB, settingsLocations())
	require.Error(t, err)
	require.Equal(t, before, snapshot(t, db), "a refused start changes nothing")
}

func TestOpen_WrongKeyWithNothingSealedRekeysCanary(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	keyA, keyB := mustKey(t, secretA), mustKey(t, secretB)

	_, err := Open(ctx, db.SQL, keyA)
	require.NoError(t, err)

	rep, err := Open(ctx, db.SQL, keyB)
	require.NoError(t, err)
	require.True(t, rep.Rekeyed)
	require.False(t, rep.Created)

	var keyID, canary string
	require.NoError(t, db.SQL.QueryRow(`SELECT key_id, canary FROM secret_key_check`).Scan(&keyID, &canary))
	require.Equal(t, keyB.ID(), keyID)
	got, err := keyB.Open(canaryLocation, canary)
	require.NoError(t, err, "the canary now opens under the new key")
	require.Equal(t, canaryPlain, got)
}

// concurrentStarts runs starts Opens at once against db and returns how many
// wrote the canary. A gate releases them together so they race for the lock.
// The whole run is bounded: if a start is still blocked after 30 seconds the
// test fails with the reason, rather than hanging until the package timeout.
func concurrentStarts(t *testing.T, db *testutil.DB, starts int) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	key := mustKey(t, secretA)

	var wg sync.WaitGroup
	gate := make(chan struct{})
	reps := make([]Report, starts)
	errs := make([]error, starts)
	for i := range starts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			reps[i], errs[i] = Open(ctx, db.SQL, key)
		}()
	}
	close(gate)
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatalf("concurrent starts did not finish within 30s: a start is blocked on a connection or the advisory lock")
	}

	created := 0
	for i := range starts {
		require.NoError(t, errs[i], "start %d", i)
		if reps[i].Created {
			created++
		}
	}
	return created
}

// The database/sql pool is capped by the test so that the number of
// connections does not depend on the CI machine. pgxpool's own default is
// max(4, NumCPU), so a 4-vCPU runner holds 4 connections, not 6.
func TestOpen_ConcurrentFirstStartsWriteOneCanary(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	const starts = 6
	db.SQL.SetMaxOpenConns(starts)

	created := concurrentStarts(t, db, starts)
	require.Equal(t, 1, created, "exactly one start writes the canary")

	var n int
	require.NoError(t, db.SQL.QueryRow(`SELECT count(*) FROM secret_key_check`).Scan(&n))
	require.Equal(t, 1, n)
}

// Open holds one transaction connection for its whole run, so a start must not
// need a second connection from the pool. With two connections, six starts
// still all finish: the lock holder completes on its own connection.
func TestOpen_TwoConnectionPoolStartsAllFinish(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	const starts = 6
	db.SQL.SetMaxOpenConns(2)

	created := concurrentStarts(t, db, starts)
	require.Equal(t, 1, created, "exactly one start writes the canary")
}

func TestOpen_TamperedCanaryRefuses(t *testing.T) {
	ctx := context.Background()
	key := mustKey(t, secretA)
	elsewhere, err := key.Seal("secret_key_check/other", canaryPlain)
	require.NoError(t, err)

	cases := []struct {
		name   string
		canary string
	}{
		{name: "canary sealed for another location", canary: elsewhere},
		{name: "canary with a damaged payload", canary: "enc:v1:" + key.ID() + ":AAAA"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, closeDB := testutil.NewIsolatedDB(t)
			defer closeDB()
			_, err := Open(ctx, db.SQL, key)
			require.NoError(t, err)
			_, err = db.SQL.Exec(`UPDATE secret_key_check SET canary = $1 WHERE id = true`, tc.canary)
			require.NoError(t, err)
			before := snapshot(t, db)

			_, err = Open(ctx, db.SQL, key)
			require.Error(t, err)
			require.Contains(t, err.Error(), "secret_key_check")
			require.Equal(t, before, snapshot(t, db))
		})
	}
}

func TestOpen_NoCheckRowButForeignSealedValueRefuses(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	keyA, keyB := mustKey(t, secretA), mustKey(t, secretB)
	seedSealedSetting(t, db, keyA, "client-secret")
	before := snapshot(t, db)

	_, err := open(ctx, db.SQL, keyB, settingsLocations())
	require.Error(t, err)
	require.Equal(t, before, snapshot(t, db))
}

func TestOpen_RefusalMessageNamesTheCommandsAndNoSecret(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	keyA, keyB := mustKey(t, secretA), mustKey(t, secretB)

	_, err := open(ctx, db.SQL, keyA, settingsLocations())
	require.NoError(t, err)
	seedSealedSetting(t, db, keyA, "client-secret")

	_, err = open(ctx, db.SQL, keyB, settingsLocations())
	require.Error(t, err)
	msg := err.Error()
	for _, want := range []string{
		keyA.ID(), keyB.ID(),
		"server rotate-secrets",
		"server adopt-secrets-key",
		"Nothing was changed",
	} {
		require.Contains(t, msg, want)
	}
	for _, secret := range []string{secretA, secretB, "client-secret"} {
		require.False(t, strings.Contains(msg, secret), "the message carries no secret material")
	}
}

// DESIGN 5.2: a start that seals anything writes a secrets_sealed audit entry
// (counts only, Via system). A start that seals nothing writes none.
func TestOpen_SealingWritesAnAuditEntry(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := mustKey(t, secretA)

	_, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	require.Equal(t, 0, countSealedAudit(t, db), "a first start with nothing to seal writes no entry")

	seedPlainSetting(t, db, "oidc_client_secret", "client-secret")
	rep, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	require.Equal(t, 1, rep.Sealed)

	var via, after string
	require.NoError(t, db.SQL.QueryRow(`SELECT via, after::text FROM audit_log
		WHERE entity_type = 'secrets' AND action = 'secrets_sealed'`).Scan(&via, &after))
	require.Equal(t, "system", via, "the start is the server's own work, not an operator's command")
	require.JSONEq(t, `{"sealed": 1}`, after, "counts only, never a value")

	_, err = Open(ctx, db.SQL, key)
	require.NoError(t, err)
	require.Equal(t, 1, countSealedAudit(t, db), "a start that seals nothing adds no entry")
}

func countSealedAudit(t *testing.T, db *testutil.DB) int {
	t.Helper()
	var n int
	require.NoError(t, db.SQL.QueryRow(`SELECT count(*) FROM audit_log
		WHERE entity_type = 'secrets' AND action = 'secrets_sealed'`).Scan(&n))
	return n
}

// storedSettingJSON is the row's JSON text, as the database holds it.
func storedSettingJSON(t *testing.T, db *testutil.DB, key string) string {
	t.Helper()
	var v string
	require.NoError(t, db.SQL.QueryRow(`SELECT value::text FROM settings WHERE key = $1`, key).Scan(&v))
	return v
}
