package database

import (
	"context"
	"testing"
	"testing/fstest"
	"time"

	"github.com/golang-migrate/migrate/v4/database/stub"
	"github.com/stretchr/testify/require"
)

// Once ctx is done no further file is marked as started, and one that has
// already run can still be marked clean. No database needed.
func TestStoppable_RefusesOnlyToStartAMigration(t *testing.T) {
	inner, err := stub.WithInstance(nil, &stub.Config{})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	drv := stoppable{Driver: inner, ctx: ctx}

	require.NoError(t, drv.SetVersion(1, true))
	cancel()
	require.NoError(t, drv.SetVersion(1, false))
	require.ErrorIs(t, drv.SetVersion(2, true), context.Canceled)

	v, dirty, err := inner.Version()
	require.NoError(t, err)
	require.Equal(t, 1, v)
	require.False(t, dirty)
}

var threeMigrations = fstest.MapFS{
	"000001_one.up.sql":   {Data: []byte(`CREATE TABLE one (i int);`)},
	"000002_two.up.sql":   {Data: []byte(`SELECT pg_sleep(1); CREATE TABLE two (i int);`)},
	"000003_three.up.sql": {Data: []byte(`CREATE TABLE three (i int);`)},
}

// A stop signal during an upgrade lets the running file finish and starts no
// other, so the next start carries on with no hand edit of schema_migrations.
func TestMigrate_StopsBetweenFilesAndStaysClean(t *testing.T) {
	dsn := scratchMigrateDB(t)
	db := openScratch(t, dsn)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		_, err := migrateReport(ctx, threeMigrations, MigrateURL(dsn))
		done <- err
	}()

	// Cancel while file 2 is running, however long it took to get there.
	require.Eventually(t, func() bool {
		var n int
		err := db.QueryRow(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND pid <> pg_backend_pid()
			AND state = 'active' AND query LIKE '%pg_sleep(1)%'`).Scan(&n)
		return err == nil && n > 0
	}, 10*time.Second, 20*time.Millisecond)
	cancel()

	err := <-done
	require.ErrorIs(t, err, context.Canceled)
	require.Contains(t, err.Error(), "stopped at schema 2")
	v, dirty := versionOf(t, db)
	require.Equal(t, 2, v)
	require.False(t, dirty)
	var three *string
	require.NoError(t, db.QueryRow(`SELECT to_regclass('three')::text`).Scan(&three))
	require.Nil(t, three, "file 3 must not have run")

	got, err := migrateReport(context.Background(), threeMigrations, MigrateURL(dsn))
	require.NoError(t, err)
	require.Equal(t, Migration{From: 2, To: 3}, got)
}

// The server announces an upgrade before it starts, and only when there is one
// to run.
func TestMigrateNotify_AnnouncesOnlyWorkToDo(t *testing.T) {
	ctx := context.Background()
	dsn := scratchMigrateDB(t)
	var calls []Migration
	starting := func(m Migration) { calls = append(calls, m) }

	_, err := migrateNotify(ctx, threeMigrations, MigrateURL(dsn), starting)
	require.NoError(t, err)
	require.Equal(t, []Migration{{From: 0, To: 3}}, calls)

	_, err = migrateNotify(ctx, threeMigrations, MigrateURL(dsn), starting)
	require.NoError(t, err)
	require.Len(t, calls, 1, "nothing to do, nothing to announce")

	// A dirty database runs nothing, so it announces nothing either.
	_, err = openScratch(t, dsn).Exec(`UPDATE schema_migrations SET version = 2, dirty = true`)
	require.NoError(t, err)
	_, err = migrateNotify(ctx, threeMigrations, MigrateURL(dsn), starting)
	require.ErrorContains(t, err, "000002_two")
	require.Len(t, calls, 1)
}

// The whole path on golang-migrate's in-memory driver: what the caller is told
// when the signal arrived first. No database needed.
func TestMigrate_StoppedErrorSaysWhereAndWraps(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := migrateReport(ctx, threeMigrations, "stub://")
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorContains(t, err, "stopped at schema 0; start the server again to continue")
}
