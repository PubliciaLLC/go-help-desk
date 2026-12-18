package server_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

func preLoginRows(t *testing.T, h *harness) int {
	t.Helper()
	var n int
	require.NoError(t, h.tx.QueryRowContext(context.Background(),
		`SELECT count(*) FROM sessions WHERE user_id IS NULL`).Scan(&n))
	return n
}

// C-05: GET /auth/oidc/login has no per-address limit, because it is every OIDC
// user's sign-in and a limit would refuse an organisation behind one address.
// What it costs is a pre-login session row, so the row is what is bounded: a
// visitor whose browser already holds one reuses it.
func TestOIDCLogin_ReusesTheVisitorsSession(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	before := preLoginRows(t, oh.harness)

	state1, _, cookies := oh.startOIDCLoginFull(t, nil)
	require.Equal(t, before+1, preLoginRows(t, oh.harness))

	// The row is rotated (writeSession deletes the old one and mints a new id),
	// so each call carries the cookie the last one answered with: one browser,
	// one row, however often it starts a sign-in.
	state2, _, cookies2 := oh.startOIDCLoginFull(t, cookies)
	state3, _, _ := oh.startOIDCLoginFull(t, cookies2)
	require.Equal(t, before+1, preLoginRows(t, oh.harness),
		"two more calls with the cookie must reuse the row, not add two")
	require.NotEqual(t, state1, state2, "each call still gets its own state")
	require.NotEqual(t, state2, state3)

	// A browser without the cookie is a new visitor and gets a row of its own.
	oh.startOIDCLoginFull(t, nil)
	require.Equal(t, before+2, preLoginRows(t, oh.harness))
}

// The rows that bound is left to the existing sweep: a pre-login session past
// its ten minutes is deleted, and a signed-in one is not.
func TestSweep_DeletesExpiredPreLoginSessions(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	h := oh.harness
	ctx := context.Background()
	before := preLoginRows(t, h)

	oh.startOIDCLoginFull(t, nil)
	oh.startOIDCLoginFull(t, nil)
	require.Equal(t, before+2, preLoginRows(t, h))
	// A signed-in session exists beside them, to prove the sweep leaves it.
	h.sessionCookieFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true})

	_, err := h.tx.ExecContext(ctx, `UPDATE sessions SET expires_at = clock_timestamp() - interval '1 minute' WHERE user_id IS NULL`)
	require.NoError(t, err)
	var signedIn int
	require.NoError(t, h.tx.QueryRowContext(ctx, `SELECT count(*) FROM sessions WHERE user_id IS NOT NULL`).Scan(&signedIn))

	n, err := h.sessions.DeleteExpired(ctx)
	require.NoError(t, err)
	require.GreaterOrEqual(t, n, int64(2))
	require.Zero(t, preLoginRows(t, h), "expired pre-login rows are swept")
	var after int
	require.NoError(t, h.tx.QueryRowContext(ctx, `SELECT count(*) FROM sessions WHERE user_id IS NOT NULL`).Scan(&after))
	require.Equal(t, signedIn, after, "a live session is not touched")
}
