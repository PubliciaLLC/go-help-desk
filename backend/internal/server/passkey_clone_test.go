package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// #616(b): a passkey sign-in whose counter did not advance is refused, ends the
// account's sessions, and is audited.
//
// The harness relying party is testPasskeys' (https://help.test.local).
func cloneHarness(t *testing.T, storedCount int64) (*harness, *session, *testutil.SoftKey) {
	t.Helper()
	h, cleanup := newHarness(t)
	t.Cleanup(cleanup)
	mfaOptionalForStaff(t, h)

	key := testutil.NewSoftKey(t, "help.test.local", "https://help.test.local")
	cred := passkeyFor(h.staffID, "unused")
	cred.CredentialID = key.CredentialID
	cred.PublicKey = key.PublicKey(t)
	cred.SignCount = storedCount
	require.NoError(t, h.passkeyStore.Create(context.Background(), cred))

	return h, staffPasswordLogin(t, h), key
}

// signInWithKey runs start and finish with the key reporting counter.
func signInWithKey(t *testing.T, h *harness, s *session, key *testutil.SoftKey, counter uint32) (*http.Response, []byte) {
	t.Helper()
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/passkey/start", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var opts struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	require.NoError(t, json.Unmarshal(body, &opts))

	handle := [16]byte(h.staffID)
	res, body = s.send(t, http.MethodPost, "/api/v1/auth/local/passkey/finish",
		json.RawMessage(key.Assert(t, opts.PublicKey.Challenge, handle[:], counter)))
	// A sign-in records the key's last use in the background, on the harness's
	// one connection. Wait for it here, so no test query can meet it.
	h.srv.WaitBackgroundForTest()
	return res, body
}

// keepLastCookies does what a browser does with two Set-Cookie headers for one
// name: the last wins. The passkey finish route writes the session twice (once
// to take the challenge, once to sign in) and the harness jar keeps both.
func keepLastCookies(s *session) {
	last := map[string]*http.Cookie{}
	for _, c := range s.jar {
		last[c.Name] = c
	}
	s.jar = s.jar[:0]
	for _, c := range last {
		s.jar = append(s.jar, c)
	}
}

func sessionCount(t *testing.T, h *harness) int {
	t.Helper()
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM sessions WHERE user_id = $1`, h.staffID).Scan(&n))
	return n
}

func TestPasskeySignIn_CounterThatDidNotAdvanceIsRefusedAndAudited(t *testing.T) {
	h, s, key := cloneHarness(t, 5)
	other := staffPasswordLogin(t, h) // a second session, which must go too
	require.Equal(t, 2, sessionCount(t, h), "precondition: two sessions")

	res, body := signInWithKey(t, h, s, key, 5)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), "passkey_suspect")

	require.Zero(t, sessionCount(t, h), "a refused clone left a session alive")
	res, _ = other.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode)

	entries, err := h.auditStore.ListByEntity(context.Background(), "user", h.staffID, 10, 0)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "passkey_clone_suspected", entries[0].Action)
	creds, err := h.passkeyStore.ListByUser(context.Background(), h.staffID)
	require.NoError(t, err)
	require.Equal(t, creds[0].ID.String(), entries[0].After["passkey_id"], "the entry does not say which key")
	require.EqualValues(t, 5, creds[0].SignCount, "the refused assertion moved the stored counter")
}

// The same key, honestly used, is not touched by any of this.
func TestPasskeySignIn_AdvancingCounterStillSignsIn(t *testing.T) {
	h, s, key := cloneHarness(t, 5)

	res, body := signInWithKey(t, h, s, key, 6)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	res, body = s.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	entries, err := h.auditStore.ListByEntity(context.Background(), "user", h.staffID, 10, 0)
	require.NoError(t, err)
	require.Empty(t, entries)
}

// Most authenticators report zero forever, and refusing them is refusing
// honest sign-ins.
func TestPasskeySignIn_ZeroCounterForeverStillSignsIn(t *testing.T) {
	h, s, key := cloneHarness(t, 0)

	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
}

// A client that hangs up must not stop the sessions from ending or the audit
// entry from being written: both run on a context that is not the request's.
func TestPasskeySignIn_CloneRefusalSurvivesTheClientHangingUp(t *testing.T) {
	h, _, _ := cloneHarness(t, 5)
	require.Equal(t, 1, sessionCount(t, h), "precondition: one session")
	creds, err := h.passkeyStore.ListByUser(context.Background(), h.staffID)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/local/passkey/finish", nil).WithContext(ctx)
	rr := httptest.NewRecorder()
	h.srv.RefuseSuspectedCloneForTest(rr, req, h.staffID, creds[0].ID)

	require.Equal(t, http.StatusUnauthorized, rr.Code, "body: %s", rr.Body.String())
	require.Zero(t, sessionCount(t, h), "hanging up left a session alive")
	entries, err := h.auditStore.ListByEntity(context.Background(), "user", h.staffID, 10, 0)
	require.NoError(t, err)
	require.Len(t, entries, 1, "hanging up suppressed the audit entry")
	require.Equal(t, "passkey_clone_suspected", entries[0].Action)
}

// connectionEntriesOf is the connections_revoked entries on the account:
// connection_reason of each and whether it names an actor.
func connectionEntriesOf(t *testing.T, h *harness, owner uuid.UUID) []string {
	t.Helper()
	rows, err := h.tx.Query(`SELECT after->>'connection_reason', actor_id IS NOT NULL FROM audit_log
		WHERE entity_type = 'user' AND entity_id = $1 AND action = 'connections_revoked' ORDER BY created_at`, owner)
	require.NoError(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var reason string
		var actor bool
		require.NoError(t, rows.Scan(&reason, &actor))
		if actor {
			reason += " (actor)"
		}
		out = append(out, reason)
	}
	require.NoError(t, rows.Err())
	return out
}

func connectionCount(t *testing.T, h *harness, owner uuid.UUID) int {
	t.Helper()
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_grants WHERE user_id = $1`, owner).Scan(&n))
	return n
}

// Whoever holds the other copy of the key may have approved an assistant from a
// session of their own. The refusal ends the account's connections with its
// sessions, says so with its own reason, and names no actor: the server
// decided.
func TestPasskeySignIn_SuspectedCloneEndsConnections(t *testing.T) {
	h, s, key := cloneHarness(t, 5)
	mintConnection(t, h, h.staffID, user.RoleStaff, "tickets:read")
	require.Equal(t, 1, connectionCount(t, h, h.staffID))

	res, body := signInWithKey(t, h, s, key, 5)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "body: %s", body)

	require.Zero(t, connectionCount(t, h, h.staffID), "the connection outlived a suspected clone")
	require.Zero(t, sessionCount(t, h))
	require.Equal(t, []string{"passkey_suspect"}, connectionEntriesOf(t, h, h.staffID))
}

// S-24. The clone refusal is logged at the boundary, once, naming the account,
// the key and the stored count. The domain returns ErrCloneSuspected and logs
// nothing.
func TestPasskeySignIn_CloneRefusalIsLoggedByTheHandler(t *testing.T) {
	cases := []struct {
		name     string
		asserted uint32
	}{
		{"same counter", 5},
		{"lower counter", 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, s, key := cloneHarness(t, 5)
			buf := captureLog(t) // after the harness, which resets the default logger
			res, body := signInWithKey(t, h, s, key, tc.asserted)
			require.Equal(t, http.StatusUnauthorized, res.StatusCode, "body: %s", body)
			creds, err := h.passkeyStore.ListByUser(context.Background(), h.staffID)
			require.NoError(t, err)

			var lines []string
			for _, l := range strings.Split(buf.String(), "\n") {
				if strings.Contains(l, "signature counter did not advance") {
					lines = append(lines, l)
				}
			}
			require.Len(t, lines, 1, "logged once: %s", buf.String())
			require.Contains(t, lines[0], "level=WARN")
			require.Contains(t, lines[0], "user_id="+h.staffID.String())
			require.Contains(t, lines[0], "passkey_id="+creds[0].ID.String())
			require.Contains(t, lines[0], "stored=5")
		})
	}
}
