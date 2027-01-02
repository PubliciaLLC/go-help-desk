package atreststore

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// fenceSetup seeds a database with values sealed under A and returns it with
// the two keys. The waiting connection is held by the caller.
func fenceSetup(t *testing.T) (*testutil.DB, func(), *keyPair) {
	t.Helper()
	db, closeDB := testutil.NewIsolatedDB(t)
	ctx := context.Background()
	keyA, keyB := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, keyA)
	require.NoError(t, err)
	seedSealedSetting(t, db, keyA, "client-secret")
	return db, closeDB, &keyPair{a: keyA, b: keyB}
}

type keyPair struct{ a, b *atrest.Key }

// TestFence_WaitingServerDoesNotBlockRotateOrAdopt: a server waiting in
// maintenance may stay connected while the secrets are rotated or adopted.
// Those are the two commands that release it.
func TestFence_WaitingServerDoesNotBlockRotateOrAdopt(t *testing.T) {
	ctx := context.Background()

	db, closeDB, keys := fenceSetup(t)
	defer closeDB()
	defer holdConnection(t, db.SQL, MaintenanceAppName)()
	rep, err := Rotate(ctx, db.SQL, keys.a, keys.b, true)
	require.NoError(t, err)
	require.True(t, rep.Applied)

	db2, closeDB2, keys2 := fenceSetup(t)
	defer closeDB2()
	defer holdConnection(t, db2.SQL, MaintenanceAppName)()
	areport, err := Adopt(ctx, db2.SQL, keys2.b, true)
	require.NoError(t, err)
	require.True(t, areport.Applied)
}

// TestFence_WaitingServerDoesNotBlockUnseal: unseal no longer waits for a
// waiting server to disconnect. The marker it leaves keeps that server from
// sealing the values again, so it can stay connected.
func TestFence_WaitingServerDoesNotBlockUnseal(t *testing.T) {
	ctx := context.Background()
	db, closeDB, keys := fenceSetup(t)
	defer closeDB()
	defer holdConnection(t, db.SQL, MaintenanceAppName)()

	rep, err := Unseal(ctx, db.SQL, keys.a, true)
	require.NoError(t, err)
	require.True(t, rep.Applied)
	_, err = Open(ctx, db.SQL, keys.b)
	require.ErrorIs(t, err, ErrUnsealed)
}

// TestFence_RunningServerBlocksUnseal: a running server connected under the old
// key would be left reading every secret as unset, so unseal refuses.
func TestFence_RunningServerBlocksUnseal(t *testing.T) {
	ctx := context.Background()
	db, closeDB, keys := fenceSetup(t)
	defer closeDB()
	defer holdConnection(t, db.SQL, ServerAppName)()

	_, err := Unseal(ctx, db.SQL, keys.a, true)
	require.ErrorIs(t, err, ErrServerConnected)
	_, err = Unseal(ctx, db.SQL, keys.a, false)
	require.ErrorIs(t, err, ErrServerConnected, "a dry run is fenced too")
}

// CheckFence is the read-only form of the fence: it refuses while a running
// server is connected, and not for a waiting one. A command calls it before it
// asks for a secret.
func TestCheckFence_RefusesOnlyWhileAServerRuns(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	require.NoError(t, CheckFence(ctx, db.SQL))

	release := holdConnection(t, db.SQL, MaintenanceAppName)
	require.NoError(t, CheckFence(ctx, db.SQL), "a waiting server does not count")
	release()

	release = holdConnection(t, db.SQL, ServerAppName)
	require.ErrorIs(t, CheckFence(ctx, db.SQL), ErrServerConnected)
	release()
}
