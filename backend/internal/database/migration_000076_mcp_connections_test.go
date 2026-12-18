package database_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migration076Up   = "migrations/000076_mcp_connections.up.sql"
	migration076Down = "migrations/000076_mcp_connections.down.sql"
)

// Migration 000076 creates the MCP connection tables. Every constraint the
// code leans on is exercised against the real tables, and the down migration
// removes all four so the up migration can run again.
//
// Run in a database of its own, in a transaction that is rolled back: the down
// migration locks the tables exclusively until it ends.
func TestMigration076_MCPConnections(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	refused := func(msg, stmt string, args ...any) {
		t.Helper()
		_, err := tx.ExecContext(ctx, `SAVEPOINT s`)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, stmt, args...)
		require.Error(t, err, msg)
		_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT s`)
		require.NoError(t, err)
	}
	must := func(stmt string, args ...any) {
		t.Helper()
		_, err := tx.ExecContext(ctx, stmt, args...)
		require.NoError(t, err, stmt)
	}
	count := func(table string) (n int) {
		t.Helper()
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&n))
		return n
	}
	tables := []string{"oauth_public_clients", "oauth_grants", "oauth_authorization_requests", "oauth_tokens"}
	exists := func(table string) (ok bool) {
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&ok))
		return ok
	}

	hex32 := strings.Repeat("a", 32)
	hex64 := strings.Repeat("b", 64)
	chal := strings.Repeat("c", 43)
	const insertClient = `INSERT INTO oauth_public_clients (id, client_id, metadata_hash, client_name, redirect_uris, software_id, software_version)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`
	uris := `{https://app.example/cb}`

	for _, table := range tables {
		require.True(t, exists(table), "%s exists after the migration", table)
		require.Zero(t, count(table))
	}

	userID := uuid.New()
	must(`INSERT INTO users (id, email, display_name, role) VALUES ($1, 'o@example.com', 'O', 'user')`, userID)

	clientID := uuid.New()
	t.Run("clients", func(t *testing.T) {
		refused("client_id without the prefix", insertClient, uuid.New(), "pc_"+hex32, hex64, nil, uris, nil, nil)
		refused("client_id of 31 hex", insertClient, uuid.New(), "ghd_pc_"+hex32[:31], hex64, nil, uris, nil, nil)
		refused("client_id in upper case", insertClient, uuid.New(), "ghd_pc_"+strings.ToUpper(hex32), hex64, nil, uris, nil, nil)
		refused("metadata_hash of 63", insertClient, uuid.New(), "ghd_pc_"+hex32, hex64[:63], nil, uris, nil, nil)
		refused("empty name", insertClient, uuid.New(), "ghd_pc_"+hex32, hex64, "", uris, nil, nil)
		refused("name of 101", insertClient, uuid.New(), "ghd_pc_"+hex32, hex64, strings.Repeat("n", 101), uris, nil, nil)
		refused("no redirect uris", insertClient, uuid.New(), "ghd_pc_"+hex32, hex64, nil, `{}`, nil, nil)
		refused("eleven redirect uris", insertClient, uuid.New(), "ghd_pc_"+hex32, hex64, nil,
			`{a,b,c,d,e,f,g,h,i,j,k}`, nil, nil)
		refused("software_id of 201 bytes", insertClient, uuid.New(), "ghd_pc_"+hex32, hex64, nil, uris, strings.Repeat("s", 201), nil)
		refused("software_version of 201 bytes", insertClient, uuid.New(), "ghd_pc_"+hex32, hex64, nil, uris, nil, strings.Repeat("v", 201))

		must(insertClient, clientID, "ghd_pc_"+hex32, hex64, strings.Repeat("n", 100), uris, strings.Repeat("s", 200), nil)
		refused("client_id twice", insertClient, uuid.New(), "ghd_pc_"+hex32, strings.Repeat("d", 64), nil, uris, nil, nil)
		refused("metadata_hash twice", insertClient, uuid.New(), "ghd_pc_"+strings.Repeat("e", 32), hex64, nil, uris, nil, nil)

		var lastUsed *string
		require.NoError(t, tx.QueryRowContext(ctx,
			`SELECT last_used_at::text FROM oauth_public_clients WHERE id = $1`, clientID).Scan(&lastUsed))
		require.Nil(t, lastUsed, "a new client is never used")
		var trust int
		require.NoError(t, tx.QueryRowContext(ctx,
			`SELECT count(*) FROM information_schema.columns WHERE table_name = 'oauth_public_clients' AND column_name = 'redeemed_at'`).Scan(&trust))
		require.Zero(t, trust, "no client is trusted for having been used: there is no column to say so")
	})

	grantID := uuid.New()
	const insertGrant = `INSERT INTO oauth_grants (id, user_id, client_id, scopes, resource, redirect_uri, expires_at)
		VALUES ($1, $2, $3, $4, 'https://h.example/mcp', 'https://app.example/cb', now() + interval '90 days')`
	const insertGrantTo = `INSERT INTO oauth_grants (id, user_id, client_id, scopes, resource, redirect_uri, expires_at)
		VALUES ($1, $2, $3, '{tickets:read}', 'https://h.example/mcp', $4, now() + interval '90 days')`
	t.Run("grants", func(t *testing.T) {
		// Where the connection returns is stored with it, and is an absolute
		// http(s) URI with a host.
		refused("no redirect", insertGrantTo, uuid.New(), userID, clientID, nil)
		refused("a relative redirect", insertGrantTo, uuid.New(), userID, clientID, "/cb")
		refused("a redirect with no host", insertGrantTo, uuid.New(), userID, clientID, "https:///cb")
		refused("a redirect of another scheme", insertGrantTo, uuid.New(), userID, clientID, "javascript://x/%0aalert(1)")
		refused("a redirect with userinfo", insertGrantTo, uuid.New(), userID, clientID, "https://me@app.example/cb")
		refused("a redirect over 2,000 bytes", insertGrantTo, uuid.New(), userID, clientID, "https://app.example/"+strings.Repeat("a", 2000))
		refused("a redirect with a port and no host", insertGrantTo, uuid.New(), userID, clientID, "http://:80/cb")
		refused("a redirect with an empty port and no host", insertGrantTo, uuid.New(), userID, clientID, "https://:/")
		must(insertGrantTo, uuid.New(), userID, clientID, "http://127.0.0.1:6274/oauth/callback")
		must(insertGrantTo, uuid.New(), userID, clientID, "http://[::1]:6274/oauth/callback")
		must(insertGrantTo, uuid.New(), userID, clientID, "https://app.example")
		_, err := tx.ExecContext(ctx, `DELETE FROM oauth_grants`)
		require.NoError(t, err)
		refused("no scopes", insertGrant, uuid.New(), userID, clientID, `{}`)
		refused("a scope outside the grantable set", insertGrant, uuid.New(), userID, clientID, `{tickets:read,admin:all}`)
		refused("an unknown user", insertGrant, uuid.New(), uuid.New(), clientID, `{tickets:read}`)
		refused("an unknown client", insertGrant, uuid.New(), userID, uuid.New(), `{tickets:read}`)
		must(insertGrant, grantID, userID, clientID, `{tickets:read,tickets:write}`)
		must(insertGrant, uuid.New(), userID, clientID, `{tickets:read}`) // several per person and app
		require.Equal(t, 2, count("oauth_grants"))
	})

	reqID := uuid.New()
	// The handle, binding and code columns hold SHA-256 hex, whatever the test says.
	h1, bind, code := strings.Repeat("1", 64), strings.Repeat("2", 64), strings.Repeat("3", 64)
	errHandle := func(i int) string { return strings.Repeat(string(rune('a'+i)), 64) }
	insertRequest := `INSERT INTO oauth_authorization_requests
		(id, handle_hash, binding_hash, client_id, origin_key, redirect_uri, redirect_sent, state, error_code,
		 code_challenge, scopes, resource, expires_at)
		VALUES ($1, $2, '` + bind + `', $3, 'o', 'https://app.example/cb', true, $4, $5, $6, $7, $8, now() + interval '10 minutes')`
	t.Run("requests", func(t *testing.T) {
		res := "https://h.example/mcp"
		refused("pending without a challenge", insertRequest, uuid.New(), h1, clientID, nil, nil, nil, `{tickets:read}`, res)
		refused("pending without scopes", insertRequest, uuid.New(), h1, clientID, nil, nil, chal, nil, res)
		refused("pending without a resource", insertRequest, uuid.New(), h1, clientID, nil, nil, chal, `{tickets:read}`, nil)
		refused("a challenge of 42", insertRequest, uuid.New(), h1, clientID, nil, nil, chal[:42], `{tickets:read}`, res)
		refused("a challenge that is not base64url", insertRequest, uuid.New(), h1, clientID, nil, nil, strings.Repeat("+", 43), `{tickets:read}`, res)
		refused("an unknown error code", insertRequest, uuid.New(), h1, clientID, nil, "access_denied", nil, nil, nil)
		refused("a state of 1025 bytes", insertRequest, uuid.New(), h1, clientID, strings.Repeat("s", 1025), nil, chal, `{tickets:read}`, res)

		refused("an origin key of 101", `INSERT INTO oauth_authorization_requests
			(id, handle_hash, binding_hash, client_id, origin_key, redirect_uri, redirect_sent, code_challenge, scopes, resource, expires_at)
			VALUES ($1, '`+hex64+`', '`+bind+`', $2, $3, 'https://app.example/cb', true, $4, '{tickets:read}', $5, now() + interval '1 minute')`,
			uuid.New(), clientID, strings.Repeat("o", 101), chal, res)
		refused("no origin key", `INSERT INTO oauth_authorization_requests
			(id, handle_hash, binding_hash, client_id, redirect_uri, redirect_sent, code_challenge, scopes, resource, expires_at)
			VALUES ($1, '`+hex64+`', '`+bind+`', $2, 'https://app.example/cb', true, $3, '{tickets:read}', $4, now() + interval '1 minute')`,
			uuid.New(), clientID, chal, res)

		refused("a handle that is not a SHA-256", insertRequest, uuid.New(), "h1", clientID, nil, nil, chal, `{tickets:read}`, res)
		refused("a handle in upper case", insertRequest, uuid.New(), strings.Repeat("A", 64), clientID, nil, nil, chal, `{tickets:read}`, res)
		refused("a binding that is not a SHA-256", `INSERT INTO oauth_authorization_requests
			(id, handle_hash, binding_hash, client_id, origin_key, redirect_uri, redirect_sent, code_challenge, scopes, resource, expires_at)
			VALUES ($1, $2, 'bind', $3, 'o', 'https://app.example/cb', true, $4, '{tickets:read}', $5, now() + interval '1 minute')`,
			uuid.New(), hex64, clientID, chal, res)

		must(insertRequest, reqID, h1, clientID, strings.Repeat("s", 1024), nil, chal, `{tickets:read}`, res)
		for i, code := range []string{"unsupported_response_type", "invalid_request", "invalid_scope", "invalid_target"} {
			must(insertRequest, uuid.New(), errHandle(i), clientID, nil, code, nil, nil, nil)
		}
		refused("handle twice", insertRequest, uuid.New(), h1, clientID, nil, nil, chal, `{tickets:read}`, res)

		refused("an error request that names a user", `UPDATE oauth_authorization_requests SET user_id = $1, code_hash = '`+code+`', code_expires_at = now() WHERE handle_hash = '`+errHandle(0)+`'`, userID)
		refused("a code without an expiry", `UPDATE oauth_authorization_requests SET user_id = $1, code_hash = '`+code+`' WHERE id = $2`, userID, reqID)
		refused("a code without a user", `UPDATE oauth_authorization_requests SET code_hash = '`+code+`', code_expires_at = now() WHERE id = $1`, reqID)
		refused("a user without a code", `UPDATE oauth_authorization_requests SET user_id = $1 WHERE id = $2`, userID, reqID)
		refused("used without a code", `UPDATE oauth_authorization_requests SET code_used_at = now() WHERE id = $1`, reqID)

		must(`UPDATE oauth_authorization_requests SET user_id = $1, grant_id = $2, code_hash = '`+code+`', code_expires_at = now() WHERE id = $3`, userID, grantID, reqID)
		must(`UPDATE oauth_authorization_requests SET code_used_at = now() WHERE id = $1`, reqID)
		refused("a code that is not a SHA-256", `UPDATE oauth_authorization_requests SET user_id = $1, code_hash = 'x', code_expires_at = now() WHERE handle_hash = '`+errHandle(2)+`'`, userID)
		refused("code_hash twice", `UPDATE oauth_authorization_requests SET user_id = $1, code_hash = '`+code+`', code_expires_at = now() WHERE handle_hash = '`+errHandle(1)+`'`, userID)
	})

	t.Run("tokens", func(t *testing.T) {
		const insertToken = `INSERT INTO oauth_tokens (token_hash, grant_id, kind, scopes, expires_at, used_at)
			VALUES ($1, $2, $3, '{tickets:read}', now() + interval '1 hour', $4)`
		refused("a hash of 63", insertToken, hex64[:63], grantID, "access", nil)
		refused("a hash in upper case", insertToken, strings.ToUpper(hex64), grantID, "access", nil)
		refused("an unknown kind", insertToken, hex64, grantID, "id", nil)
		refused("an unknown grant", insertToken, hex64, uuid.New(), "access", nil)
		refused("a scope outside the grantable set", `INSERT INTO oauth_tokens (token_hash, grant_id, kind, scopes, expires_at)
			VALUES ($1, $2, 'access', '{tickets:read,admin:all}', now() + interval '1 hour')`, hex64, grantID)
		refused("no scopes", `INSERT INTO oauth_tokens (token_hash, grant_id, kind, scopes, expires_at)
			VALUES ($1, $2, 'access', '{}', now() + interval '1 hour')`, hex64, grantID)
		refused("a spent access token", insertToken, hex64, grantID, "access", "2026-01-01T00:00:00Z")
		must(insertToken, hex64, grantID, "refresh", "2026-01-01T00:00:00Z")
		must(insertToken, strings.Repeat("0", 64), grantID, "access", nil)
		refused("the same hash twice", insertToken, hex64, grantID, "refresh", nil)
	})

	t.Run("the cleanup's probe has its index", func(t *testing.T) {
		var def string
		require.NoError(t, tx.QueryRowContext(ctx,
			`SELECT indexdef FROM pg_indexes WHERE indexname = 'oauth_tokens_live_refresh_idx'`).Scan(&def))
		require.Contains(t, def, "(grant_id)")
		require.Contains(t, def, "kind = 'refresh'")
		require.Contains(t, def, "used_at IS NULL")
	})

	t.Run("deleting a grant", func(t *testing.T) {
		must(`DELETE FROM oauth_grants WHERE id = $1`, grantID)
		require.Zero(t, count("oauth_tokens"), "tokens go with their grant")
		var n int
		require.NoError(t, tx.QueryRowContext(ctx,
			`SELECT count(*) FROM oauth_authorization_requests WHERE id = $1 AND grant_id IS NULL`, reqID).Scan(&n))
		require.Equal(t, 1, n, "the request outlives its grant with grant_id cleared (the replay check needs the row)")
	})

	t.Run("deleting a user and a client", func(t *testing.T) {
		must(`DELETE FROM users WHERE id = $1`, userID)
		require.Zero(t, count("oauth_grants"), "grants go with their person")
		var n int
		require.NoError(t, tx.QueryRowContext(ctx,
			`SELECT count(*) FROM oauth_authorization_requests WHERE user_id IS NOT NULL`).Scan(&n))
		require.Zero(t, n, "approved requests go with their person")
		must(`DELETE FROM oauth_public_clients WHERE id = $1`, clientID)
		require.Zero(t, count("oauth_authorization_requests"), "requests go with their client")
	})

	// The security epoch: a column on each side, zero for every row that
	// existed before (a session minted before the upgrade still loads).
	epochs := func() (account, session bool) {
		t.Helper()
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT
			EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'users' AND column_name = 'session_epoch'),
			EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'sessions' AND column_name = 'account_epoch')`).Scan(&account, &session))
		return account, session
	}
	t.Run("the epoch columns", func(t *testing.T) {
		account, session := epochs()
		require.True(t, account, "users.session_epoch")
		require.True(t, session, "sessions.account_epoch")
		someone := uuid.New()
		must(`INSERT INTO users (id, email, display_name, role) VALUES ($1, 'epoch@example.com', 'E', 'user')`, someone)
		var epoch int64
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT session_epoch FROM users WHERE id = $1`, someone).Scan(&epoch))
		require.Zero(t, epoch)
		refused("an epoch cannot be null", `UPDATE users SET session_epoch = NULL WHERE id = $1`, someone)
	})

	t.Run("down, and up again", func(t *testing.T) {
		// A session a recovery ended but could not delete (minted by a request
		// in flight: its epoch is behind its account's) must not come back to
		// life when the columns go: 1.2.0 would load it, and so would 1.3.0
		// after down and up, both sides 0 again. A live session stays, and so
		// does one not yet signed in (no user).
		owner := uuid.New()
		must(`INSERT INTO users (id, email, display_name, role, session_epoch) VALUES ($1, 'rollback@example.com', 'R', 'user', 3)`, owner)
		must(`INSERT INTO sessions (id, user_id, data, expires_at, account_epoch) VALUES ('stale', $1, '\x00', now() + interval '1 hour', 2)`, owner)
		must(`INSERT INTO sessions (id, user_id, data, expires_at, account_epoch) VALUES ('live', $1, '\x00', now() + interval '1 hour', 3)`, owner)
		must(`INSERT INTO sessions (id, user_id, data, expires_at) VALUES ('anonymous', NULL, '\x00', now() + interval '1 hour')`)

		execMigrationFile(t, ctx, tx, migration076Down, nil)
		var left []string
		rows, err := tx.QueryContext(ctx, `SELECT id FROM sessions WHERE id IN ('stale', 'live', 'anonymous') ORDER BY id`)
		require.NoError(t, err)
		for rows.Next() {
			var id string
			require.NoError(t, rows.Scan(&id))
			left = append(left, id)
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
		require.Equal(t, []string{"anonymous", "live"}, left, "the ended session is gone before the epoch is")
		for _, table := range tables {
			require.False(t, exists(table), "%s is gone", table)
		}
		account, session := epochs()
		require.False(t, account, "users.session_epoch is gone")
		require.False(t, session, "sessions.account_epoch is gone")
		// The down runs again cleanly: every statement in it is guarded, the
		// session delete included, so an operator who re-runs a rollback is
		// not stopped by a column the first run already dropped.
		execMigrationFile(t, ctx, tx, migration076Down, nil)
		execMigrationFile(t, ctx, tx, migration076Up, nil)
		for _, table := range tables {
			require.True(t, exists(table), "%s is back", table)
			require.Zero(t, count(table), "up again starts empty")
		}
		account, session = epochs()
		require.True(t, account && session, "the epoch columns are back")
		must(insertClient, uuid.New(), "ghd_pc_"+hex32, hex64, nil, uris, nil, nil)
	})
}

// The down migration must find sessions and users the way its DELETE does,
// through the whole search_path. A schema named after the role sits ahead of
// public on the default path; the tables are in public. The guard used to
// look in current_schema() (the role's schema), found nothing, and skipped
// the delete, so an ended session survived the rollback.
func TestMigration076_DownFindsSessionsThroughSearchPath(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	var role string
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT quote_ident(current_user)`).Scan(&role))
	_, err = tx.ExecContext(ctx, `CREATE SCHEMA `+role)
	require.NoError(t, err)
	var current string
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT current_schema()`).Scan(&current))
	require.NotEqual(t, "public", current, "the role's schema is first on the path")

	owner := uuid.New()
	_, err = tx.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, session_epoch) VALUES ($1, 'path@example.com', 'P', 'user', 3)`, owner)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `INSERT INTO sessions (id, user_id, data, expires_at, account_epoch) VALUES ('ended', $1, '\x00', now() + interval '1 hour', 2)`, owner)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `INSERT INTO sessions (id, user_id, data, expires_at, account_epoch) VALUES ('current', $1, '\x00', now() + interval '1 hour', 3)`, owner)
	require.NoError(t, err)

	execMigrationFile(t, ctx, tx, migration076Down, nil)

	var left []string
	rows, err := tx.QueryContext(ctx, `SELECT id FROM public.sessions ORDER BY id`)
	require.NoError(t, err)
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		left = append(left, id)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.Equal(t, []string{"current"}, left, "the ended session is deleted even when the role's schema is first on the path")
}
