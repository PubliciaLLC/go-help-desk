package database_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// TestReset_NoDeadlockWithFactorWrite: a reset converts copy rows after its own
// transaction has committed. A factor write (S1's LockForFactorWrite) holds the
// account's users row while it writes. The conversion takes no lock on that row
// of its own, so it can only wait for the factor write to finish, and the factor
// write, which never touches a copy row, cannot wait for the conversion. Both
// finish, in either order.
func TestReset_NoDeadlockWithFactorWrite(t *testing.T) {
	f := newConvertFixture(t)
	ctx := context.Background()
	addr := "factor-" + uuid.NewString()[:8] + "@example.test"
	f.addAccount(t, addr)
	_, err := f.ts.UpsertCC(ctx, ccRowFor(f.tk.ID, addr))
	require.NoError(t, err)

	factor, err := f.db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = factor.Rollback() }()
	_, err = factor.ExecContext(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, f.acctID)
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		_, err := f.svc.ConvertEmailOnlyCCs(ctx, f.acctID, addr, ticket.ConvertedByPasswordReset)
		done <- err
	}()
	require.NoError(t, factor.Commit(), "the factor write finishes without waiting for the conversion")

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(15 * time.Second):
		t.Fatal("the conversion did not finish after the factor write committed")
	}
	rows, err := f.ts.ListCCs(ctx, f.tk.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.True(t, rows[0].UserID.Valid && rows[0].UserID.UUID == f.acctID, "the copy row is linked")
}
