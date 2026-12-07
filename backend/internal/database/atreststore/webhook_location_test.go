package atreststore

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// insertWebhookSecret writes a hook whose secret column holds value as given:
// legacy plaintext, or an envelope.
func insertWebhookSecret(t *testing.T, db *testutil.DB, id uuid.UUID, value string) {
	t.Helper()
	_, err := db.SQL.Exec(`INSERT INTO webhook_configs (id, url, events, secret, enabled, created_at, payload_format, ticket_filter)
		VALUES ($1, 'https://example.com/h', ARRAY['*'], $2, true, now(), 'raw', '{}')`, id, value)
	require.NoError(t, err)
}

func storedWebhookSecret(t *testing.T, db *testutil.DB, id uuid.UUID) string {
	t.Helper()
	var s string
	require.NoError(t, db.SQL.QueryRow(`SELECT secret FROM webhook_configs WHERE id = $1`, id).Scan(&s))
	return s
}

// A webhook secret still in clear is sealed at the start, bound to its hook,
// and an empty one stays empty.
func TestOpen_SealsWebhookSecretsAtStart(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := mustKey(t, secretA)
	plain, unsigned := uuid.New(), uuid.New()
	insertWebhookSecret(t, db, plain, "a-plain-signing-secret-here")
	insertWebhookSecret(t, db, unsigned, "")

	rep, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	require.Equal(t, 1, rep.Sealed)
	require.Empty(t, rep.Unreadable)

	stored := storedWebhookSecret(t, db, plain)
	require.True(t, atrest.IsSealed(stored))
	got, err := key.Open("webhook_configs.secret/"+plain.String(), stored)
	require.NoError(t, err, "the location is the hook's own id")
	require.Equal(t, "a-plain-signing-secret-here", got)
	require.Equal(t, "", storedWebhookSecret(t, db, unsigned))

	rep, err = Open(ctx, db.SQL, key)
	require.NoError(t, err)
	require.Equal(t, 0, rep.Sealed, "a second start has nothing left to seal")
}

// A webhook envelope moved to another hook does not open at its new row, and is
// reported by location, so the start says which hook needs a new secret.
func TestOpen_ReportsAMovedWebhookSecretByLocation(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := mustKey(t, secretA)
	from, to := uuid.New(), uuid.New()
	sealed, err := key.Seal("webhook_configs.secret/"+from.String(), "a-signing-secret-of-the-first-hook")
	require.NoError(t, err)
	insertWebhookSecret(t, db, to, sealed)

	rep, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	require.Equal(t, []string{"webhook_configs.secret/" + to.String()}, rep.Unreadable)
	require.Equal(t, sealed, storedWebhookSecret(t, db, to), "an unreadable value is left as it is")
}
