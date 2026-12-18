package database_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// G5 r2 (S1): a send that races a conversion must not leave a live link on the
// converted row. The conversion holds the copy row's lock and not the ticket's,
// so the send has to take the copy row's lock too: it then waits for the
// conversion and sees the row linked, or it runs first and the conversion's
// revoke covers the new link.
func TestIssueCCLink_NoLiveLinkOnARowConvertedDuringTheSend(t *testing.T) {
	f := newConvertFixture(t)
	ctx := context.Background()
	require.NoError(t, f.svc.LoadSystemStatuses(ctx))
	addr := "send-race-" + uuid.NewString()[:8] + "@example.test"
	f.addAccount(t, addr)
	row := ccRowFor(f.tk.ID, addr)
	_, err := f.ts.UpsertCC(ctx, row)
	require.NoError(t, err)
	_, oldHash, err := auth.GenerateToken()
	require.NoError(t, err)
	require.NoError(t, f.ts.CreateCCGuestToken(ctx, uuid.New(), f.tk.ID, row.ID, oldHash, time.Now().Add(time.Hour)))

	// The conversion of this row, as ConvertEmailOnlyCCs runs it, held open.
	tx, err := f.db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	txs := ticketstore.New(f.db.Queries.WithTx(tx))
	locked, err := txs.EmailOnlyCCsForUpdate(ctx, addr)
	require.NoError(t, err)
	require.Len(t, locked, 1)
	linked, err := txs.LinkCC(ctx, row.ID, f.acctID)
	require.NoError(t, err)
	require.True(t, linked)
	require.NoError(t, txs.RevokeCCTokens(ctx, row.ID))

	type sent struct {
		ok  bool
		err error
	}
	done := make(chan sent, 1)
	go func() {
		_, ok, err := f.svc.IssueCCLink(ctx, notification.Event{TicketID: f.tk.ID}, row.ID)
		done <- sent{ok, err}
	}()

	// Wait until the send has either finished or is queued behind the conversion's
	// row lock. Either way it cannot have decided before the conversion commits
	// unless it ignores the lock.
	waiting := func() bool {
		var n int
		require.NoError(t, f.db.SQL.QueryRowContext(ctx, `
			SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'
			  AND query ILIKE '%ticket_ccs%'`).Scan(&n))
		return n > 0
	}
	for i := 0; i < 500 && len(done) == 0 && !waiting(); i++ {
		time.Sleep(10 * time.Millisecond)
	}

	require.NoError(t, tx.Commit())
	var got sent
	select {
	case got = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the send did not return after the conversion committed")
	}
	require.NoError(t, got.err)
	require.False(t, got.ok, "a row converted during the send gets no link")

	var live int
	require.NoError(t, f.db.SQL.QueryRowContext(ctx,
		`SELECT count(*) FROM guest_access_tokens WHERE cc_id = $1 AND revoked_at IS NULL`, row.ID).Scan(&live))
	require.Zero(t, live, "a linked row holds no live guest link")
}
