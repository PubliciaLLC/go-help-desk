package database_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// Migration 000101 deletes the outbox rows of the `sla` channel (#1163). The
// channel is gone, so no worker would ever claim them again. Every state goes:
// waiting, claimed and given up on. Rows of other channels stay.
func TestMigration000101_DropsSLAOutboxRows(t *testing.T) {
	ctx := context.Background()
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `DELETE FROM notification_outbox`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `
		INSERT INTO notification_outbox (id, channel, event, claimed_until, failed_at) VALUES
			(gen_random_uuid(), 'sla',     '{}', NULL, NULL),
			(gen_random_uuid(), 'sla',     '{}', now() + interval '10 minutes', NULL),
			(gen_random_uuid(), 'sla',     '{}', NULL, now()),
			(gen_random_uuid(), 'email',   '{}', NULL, NULL),
			(gen_random_uuid(), 'webhook', '{}', NULL, now())`)
	require.NoError(t, err)

	runMigration(t, tx, 101, "up")

	var left string
	require.NoError(t, tx.QueryRowContext(ctx,
		`SELECT string_agg(channel, ',' ORDER BY channel) FROM notification_outbox`).Scan(&left))
	require.Equal(t, "email,webhook", left)

	runMigration(t, tx, 101, "down")
}
