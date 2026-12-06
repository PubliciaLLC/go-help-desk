package atreststore

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	secretA = "0123456789abcdef0123456789abcdef-first-session-secret"
	secretB = "fedcba9876543210fedcba9876543210-second-session-secret"
)

// testLocations stands in for the production location list, which is empty
// until the settings location lands. It lets the refusal path see a sealed
// value in the settings table.
var testLocations = []location{
	{name: "settings", query: `SELECT value #>> '{}' FROM settings WHERE key = 'oidc_client_secret'`},
}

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
	sealed, err := k.Seal("settings/oidc_client_secret", plaintext)
	require.NoError(t, err)
	raw, err := json.Marshal(sealed)
	require.NoError(t, err)
	_, err = db.SQL.Exec(`INSERT INTO settings (key, value) VALUES ('oidc_client_secret', $1::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, string(raw))
	require.NoError(t, err)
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

	_, err := open(ctx, db.SQL, keyA, testLocations)
	require.NoError(t, err)
	seedSealedSetting(t, db, keyA, "client-secret")
	before := snapshot(t, db)

	_, err = open(ctx, db.SQL, keyB, testLocations)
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

func TestOpen_ConcurrentFirstStartsWriteOneCanary(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := mustKey(t, secretA)

	// A gate releases all starts at once, so they really race for the lock. Six
	// connections are opened first and kept idle, so no start queues behind
	// connection setup and lets the first one finish alone.
	const starts = 6
	db.SQL.SetMaxIdleConns(starts)
	conns := make([]*sql.Conn, starts)
	for i := range conns {
		c, err := db.SQL.Conn(ctx)
		require.NoError(t, err)
		conns[i] = c
	}
	for _, c := range conns {
		require.NoError(t, c.Close())
	}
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
	wg.Wait()

	created := 0
	for i := range starts {
		require.NoError(t, errs[i], "start %d", i)
		if reps[i].Created {
			created++
		}
	}
	require.Equal(t, 1, created, "exactly one start writes the canary")

	var n int
	require.NoError(t, db.SQL.QueryRow(`SELECT count(*) FROM secret_key_check`).Scan(&n))
	require.Equal(t, 1, n)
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

	_, err := open(ctx, db.SQL, keyB, testLocations)
	require.Error(t, err)
	require.Equal(t, before, snapshot(t, db))
}

func TestOpen_RefusalMessageNamesTheCommandsAndNoSecret(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	keyA, keyB := mustKey(t, secretA), mustKey(t, secretB)

	_, err := open(ctx, db.SQL, keyA, testLocations)
	require.NoError(t, err)
	seedSealedSetting(t, db, keyA, "client-secret")

	_, err = open(ctx, db.SQL, keyB, testLocations)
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
