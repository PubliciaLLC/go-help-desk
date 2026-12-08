package main

import (
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/config"
)

func TestSecretsKey_MinimumLength(t *testing.T) {
	cases := []struct {
		name    string
		secret  string
		wantErr error
	}{
		{"31 characters is refused", strings.Repeat("a", 31), atrest.ErrSecretTooShort},
		{"32 characters is accepted", strings.Repeat("a", 32), nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key, err := secretsKey(&config.Config{SessionSecret: tc.secret})
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Nil(t, key)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, key)
		})
	}
}

// A short SESSION_SECRET must stop the start before the migrations run: the
// key is derived from the secret alone, so a database that was never migrated
// has to be left that way. run() is driven against an empty database of the
// test's own. A run that keeps starting instead of refusing is reported after
// a timeout, with the state the database was left in.
func TestRun_ShortSessionSecretRefusesBeforeMigrating(t *testing.T) {
	dsn := freshEmptyDSN(t)
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("BASE_URL", "http://localhost:8080")
	t.Setenv("SESSION_SECRET", strings.Repeat("s", 31))

	done := make(chan error, 1)
	go func() { done <- run() }()

	select {
	case err := <-done:
		require.False(t, schemaMigrationsExist(t, dsn), "run migrated the database before refusing the short secret")
		require.ErrorIs(t, err, atrest.ErrSecretTooShort)
	case <-time.After(30 * time.Second):
		migrated := schemaMigrationsExist(t, dsn)
		t.Fatalf("run kept starting instead of refusing the short secret (database migrated: %v)", migrated)
	}
}

// freshEmptyDSN is a DSN for an empty database of the test's own, dropped at
// cleanup. It is not migrated, which is the state under test.
func freshEmptyDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set — skipping integration test")
	}
	name := "ghd_order_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	admin, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	_, err = admin.Exec("CREATE DATABASE " + name)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.Exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)")
		_ = admin.Close()
	})
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	u.Path = "/" + name
	return u.String()
}

// schemaMigrationsExist reports whether the migrator has created its table in
// the database at dsn.
func schemaMigrationsExist(t *testing.T, dsn string) bool {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	defer db.Close()
	var exists bool
	require.NoError(t, db.QueryRow(`SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&exists))
	return exists
}
