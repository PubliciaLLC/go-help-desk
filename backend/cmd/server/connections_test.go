package main

import (
	"bytes"
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The console's two recovery commands end the account's MCP connections:
// whoever held the account must not keep an assistant connected through the
// owner's recovery. Each runs the change, the sweep and the connections_revoked
// entry in one transaction: unlock in the command's own (it holds the unlock
// too), reset-factors in the store's (userstore.NewWithDB).

// connectionOf gives owner one connection with an access token.
func connectionOf(t *testing.T, db *sql.DB, owner uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	app, grant := uuid.New(), uuid.New()
	_, hash, err := connection.NewSecret(connection.AccessPrefix)
	require.NoError(t, err)
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO oauth_public_clients (id, client_id, metadata_hash, client_name, redirect_uris)
			VALUES ($1::uuid, 'ghd_pc_' || replace($1::text, '-', ''), $2, 'App', ARRAY['https://app.example/cb'])`,
			[]any{app.String(), connection.HashSecret(app.String())}},
		{`INSERT INTO oauth_grants (id, user_id, client_id, scopes, resource, redirect_uri, expires_at)
			VALUES ($1, $2, $3, ARRAY['tickets:read'], 'https://help.example/mcp', 'https://app.example/cb', now() + interval '90 days')`, []any{grant, owner, app}},
		{`INSERT INTO oauth_tokens (token_hash, grant_id, kind, scopes, expires_at)
			VALUES ($1, $2, 'access', ARRAY['tickets:read'], now() + interval '1 hour')`, []any{hash, grant}},
	} {
		_, err := db.ExecContext(ctx, q.sql, q.args...)
		require.NoError(t, err)
	}
}

func connectionsHeldBy(t *testing.T, db *sql.DB, owner uuid.UUID) (n int) {
	t.Helper()
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM oauth_grants WHERE user_id = $1`, owner).Scan(&n))
	return n
}

func TestUnlock_EndsTheAccountsConnections(t *testing.T) {
	f := newUnlockFixture(t)
	ctx := context.Background()
	u, _ := f.lockedOutAdmin(t)
	other := user.User{ID: uuid.New(), Email: "bystander-" + uuid.NewString() + "@test.local",
		DisplayName: "Bystander", Role: user.RoleStaff, PasswordHash: "$2a$10$x"}
	require.NoError(t, f.users.Create(ctx, other))
	connectionOf(t, f.sqlDB, u.ID)
	connectionOf(t, f.sqlDB, other.ID)

	var out bytes.Buffer
	require.NoError(t, unlock(ctx, u.Email, &out))

	require.Zero(t, connectionsHeldBy(t, f.sqlDB, u.ID), "an assistant connected before the lockout survived the unlock")
	require.Equal(t, 1, connectionsHeldBy(t, f.sqlDB, other.ID), "somebody else's connection went")
	entries, err := auditstore.New(f.q).ListByEntity(ctx, "user", u.ID, 10, 0)
	require.NoError(t, err)
	var seen []map[string]any
	for _, e := range entries {
		if e.Action == "connections_revoked" {
			require.Nil(t, e.ActorID, "nobody was signed in")
			seen = append(seen, e.After)
		}
	}
	require.Len(t, seen, 1, "one entry for the lot, in the command's transaction")
	require.EqualValues(t, 1, seen[0]["connections_revoked"])
	require.Equal(t, "unlocked", seen[0]["connection_reason"])
}

func TestResetFactors_EndsTheAccountsConnections(t *testing.T) {
	f := newUnlockFixture(t)
	ctx := context.Background()
	u, _ := f.lockedOutAdmin(t)
	connectionOf(t, f.sqlDB, u.ID)

	require.NoError(t, resetFactors(ctx, u.Email))

	require.Zero(t, connectionsHeldBy(t, f.sqlDB, u.ID))
	entries, err := auditstore.New(f.q).ListByEntity(ctx, "user", u.ID, 10, 0)
	require.NoError(t, err)
	var reasons []any
	for _, e := range entries {
		if e.Action == "connections_revoked" {
			reasons = append(reasons, e.After["connection_reason"])
		}
	}
	require.Equal(t, []any{"mfa_reset"}, reasons)
}

// The entry and the change are one transaction for reset-factors too: when the
// connections_revoked entry cannot be written, the command fails and nothing
// has changed: the factors, the sessions and the connection are as they were.
// Run with a store that had no database handle, the statement, the sweep and
// the entry were three autocommits, and a completed recovery was reported as a
// failure with no entry of it at all.
func TestResetFactors_AnEntryThatCannotBeWrittenChangesNothing(t *testing.T) {
	f := newUnlockFixture(t)
	ctx := context.Background()
	u, sid := f.lockedOutAdmin(t)
	connectionOf(t, f.sqlDB, u.ID)
	_, err := f.sqlDB.ExecContext(ctx, `
		CREATE FUNCTION refuse_connection_entry() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'audit refused'; END $$;
		CREATE TRIGGER refuse_connection_entry BEFORE INSERT ON audit_log
		FOR EACH ROW WHEN (NEW.action = 'connections_revoked') EXECUTE FUNCTION refuse_connection_entry();`)
	require.NoError(t, err)

	require.Error(t, resetFactors(ctx, u.Email))

	require.Equal(t, 1, connectionsHeldBy(t, f.sqlDB, u.ID), "the connection is as it was")
	require.Equal(t, 1, f.sessionRows(t, sid), "and the session")
	after, err := f.users.GetByID(ctx, u.ID)
	require.NoError(t, err)
	require.True(t, after.MFAEnabled, "and the factors")
	var passkeys int
	require.NoError(t, f.sqlDB.QueryRow(`SELECT count(*) FROM webauthn_credentials WHERE user_id = $1`, u.ID).Scan(&passkeys))
	require.Equal(t, 1, passkeys)
}
