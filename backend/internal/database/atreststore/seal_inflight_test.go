package atreststore

import (
	"context"
	"database/sql"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// TestSealedWrite_WaitsForARotationInFlight: a save that starts while a rotation
// holds the check row waits for it, and is then refused under the new key. The
// rotation is held after its first write, inside its transaction.
func TestSealedWrite_WaitsForARotationInFlight(t *testing.T) {
	ctx := context.Background()
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	sqlDB := testutil.WidePool(t, db)
	keyA, keyB := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, sqlDB, keyA)
	require.NoError(t, err)
	seedSealedSetting(t, db, keyA, "client-secret")

	written := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	closeRelease := func() { releaseOnce.Do(func() { close(release) }) }
	// A failing assertion must not leave the rotation parked on release.
	t.Cleanup(closeRelease)
	rotateErr := make(chan error, 1)
	go func() {
		var once sync.Once
		_, err := rotate(ctx, sqlDB, keyA, keyB, allLocations(), true, func(int) error {
			once.Do(func() {
				close(written)
				<-release
			})
			return nil
		})
		rotateErr <- err
	}()
	select {
	case <-written:
	case <-time.After(10 * time.Second):
		t.Fatal("the rotation never reached its first write")
	}

	saveErr := make(chan error, 1)
	go func() {
		saveErr <- adminstore.NewWithDB(dbgen.New(sqlDB), sqlDB).WithKey(keyA).
			Set(ctx, admin.KeyAttachmentReputationVirusTotalKey, []byte(`"vt-key"`))
	}()
	requireWaitingOn(t, sqlDB, "secret_key_check")
	closeRelease()
	require.NoError(t, <-rotateErr)
	require.ErrorIs(t, <-saveErr, admin.ErrSecretKeyChanged)
}

// requireWaitingOn polls until a statement that names relation is waiting for a
// lock. It waits for the wait itself, not for a delay.
func requireWaitingOn(t *testing.T, db *sql.DB, relation string) {
	t.Helper()
	// A row lock is waited on through the holder's transaction id, so the wait
	// shows in pg_stat_activity, by the statement that waits, not in pg_locks.
	const q = `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()
		AND pid <> pg_backend_pid() AND wait_event_type = 'Lock' AND query LIKE '%' || $1 || '%'`
	deadline := time.Now().Add(10 * time.Second)
	for {
		var n int
		require.NoError(t, db.QueryRowContext(context.Background(), q, relation).Scan(&n))
		if n > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no connection waits on %s", relation)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
