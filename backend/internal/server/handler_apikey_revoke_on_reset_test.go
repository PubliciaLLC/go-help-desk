package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// "Also revoke this person's API keys" on an administrator's password reset
// (#450). Unticked by default. Only an administrator resetting someone else's
// password can do it; nothing else touches keys.

func (h *harness) resetPassword(t *testing.T, cookie string, id uuid.UUID, body map[string]any) (int, []byte) {
	t.Helper()
	res := h.doSession(t, cookie, http.MethodPost, "/api/v1/admin/users/"+id.String()+"/password", body)
	b := readAll(t, res)
	return res.StatusCode, b
}

func (h *harness) keyCount(t *testing.T, userID uuid.UUID) int {
	t.Helper()
	keys, err := h.authStore.ListByUser(context.Background(), userID)
	require.NoError(t, err)
	return len(keys)
}

func TestAdminPasswordReset_LeavesKeysAloneUnlessAsked(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	admin := h.session(t, asAdmin)
	before := h.keyCount(t, h.staffID)
	require.Equal(t, 1, before, "the harness gives staff one key")

	for name, body := range map[string]map[string]any{
		"flag absent": {"new_password": "a-brand-new-password"},
		"flag false":  {"new_password": "a-brand-new-password", "revoke_api_keys": false},
	} {
		code, b := h.resetPassword(t, admin, h.staffID, body)
		require.Equal(t, http.StatusNoContent, code, "%s: %s", name, b)
		require.Equal(t, before, h.keyCount(t, h.staffID), name)
	}
	// And no key entry: nothing was revoked.
	entries, err := h.auditStore.ListByEntity(context.Background(), "user", h.staffID, 20, 0)
	require.NoError(t, err)
	for _, e := range entries {
		require.NotEqual(t, "api_keys_revoked", e.Action)
	}
}

func TestAdminPasswordReset_CanRevokeEveryKeyAndSaysHowMany(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.allowStaffKeys(t)
	h.setMaxYears(t, -1)
	staffKey := h.mintMine(t, h.session(t, asStaff), "tickets:read")
	adminKey := h.mintMine(t, h.session(t, asAdmin), "tickets:read")
	require.Equal(t, 2, h.keyCount(t, h.staffID))

	code, b := h.resetPassword(t, h.session(t, asAdmin), h.staffID,
		map[string]any{"new_password": "a-brand-new-password", "revoke_api_keys": true})
	require.Equal(t, http.StatusNoContent, code, "body: %s", b)

	require.Zero(t, h.keyCount(t, h.staffID))
	r := requestWithKey(t, h, staffKey.Token, "/api/v1/tickets")
	r.Body.Close()
	require.Equal(t, http.StatusUnauthorized, r.StatusCode, "the key stops working")
	r = requestWithKey(t, h, h.apiKey, "/api/v1/tickets")
	r.Body.Close()
	require.Equal(t, http.StatusUnauthorized, r.StatusCode, "the one that existed before too")

	require.Equal(t, 2, h.keyCount(t, h.adminID), "someone else's keys are untouched")
	_ = adminKey

	entries, err := h.auditStore.ListByEntity(context.Background(), "user", h.staffID, 20, 0)
	require.NoError(t, err)
	var found bool
	for _, e := range entries {
		if e.Action != "api_keys_revoked" {
			continue
		}
		found = true
		require.NotNil(t, e.ActorID)
		require.Equal(t, h.adminID, *e.ActorID)
		require.EqualValues(t, 2, e.After["keys_revoked"], "how many")
	}
	require.True(t, found, "revoking keys is audited, on the person's own record")
}

// A refused reset must not have taken the keys with it.
func TestAdminPasswordReset_AWeakPasswordRevokesNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	code, _ := h.resetPassword(t, h.session(t, asAdmin), h.staffID,
		map[string]any{"new_password": "x", "revoke_api_keys": true})
	require.Equal(t, http.StatusBadRequest, code)
	require.Equal(t, 1, h.keyCount(t, h.staffID))
}

// Nobody resets their own password to get rid of their keys, and the console
// commands are about getting back in, not about credentials.
func TestOwnPasswordChange_NeverTouchesKeys(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := loggedIn(t, h)
	// The flag belongs to the administrator's reset. Here it used to be ignored;
	// since 1.3.0 (C-12) the request is refused for it, the password is not
	// changed and the keys stay.
	res, b := s.send(t, http.MethodPatch, "/api/v1/me/password", map[string]any{
		"current_password": "password", "new_password": "a-brand-new-password", "revoke_api_keys": true,
	})
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", b)
	// The flag is why, not a weak password or a wrong current one.
	require.Equal(t, "unknown_field", errCode(t, b))
	require.Contains(t, string(b), "revoke_api_keys")
	require.Equal(t, 1, h.keyCount(t, h.staffID), "the flag means nothing on a person's own change")

	res, b = s.send(t, http.MethodPatch, "/api/v1/me/password", map[string]any{
		"current_password": "password", "new_password": "a-brand-new-password",
	})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", b)
	require.Equal(t, 1, h.keyCount(t, h.staffID), "a person's own change never takes their keys")
}

// The revoke is detached from the request, as the audit write is: a client that
// hangs up after the password changed must not leave the keys it asked to have
// revoked (pgx reports "context canceled" even for a write that completed).
func TestAdminPasswordReset_TheRevokeIsDetachedFromTheRequest(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	require.NoError(t, h.srv.RevokeUserKeysForTest(cancelled, h.adminID, h.staffID))
	require.Zero(t, h.keyCount(t, h.staffID), "the keys went although the request context was cancelled")
}

// If the password was reset and the keys could not be revoked, the answer says
// exactly that. A plain 500 would read as "nothing happened", and the person
// who asked for the keys to go would believe they were still there to revoke
// another way, or that the reset itself failed.
func TestAdminPasswordReset_AFailedRevokeIsNotReportedAsAFailedReset(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	admin := h.session(t, asAdmin)

	// Make only the key statement fail.
	_, err := h.tx.Exec(`ALTER TABLE api_keys RENAME TO api_keys_gone`)
	require.NoError(t, err)

	code, b := h.resetPassword(t, admin, h.staffID,
		map[string]any{"new_password": "a-brand-new-password", "revoke_api_keys": true})
	require.Equal(t, http.StatusInternalServerError, code, "body: %s", b)
	require.Equal(t, "keys_not_revoked", errCode(t, b))
	require.Contains(t, string(b), "The password was reset, but the API keys were NOT revoked.")
}

// Everything after the password is set is detached, not just the revoke: the
// sessions go first, and a client that hangs up there must not stop the keys it
// asked to have revoked from being revoked.
func TestAdminPasswordReset_SessionsAndKeysGoEvenIfTheRequestWasCancelled(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	cookie := h.session(t, asStaff)
	res := h.doSession(t, cookie, http.MethodGet, "/api/v1/me", nil)
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode, "precondition: the session works")

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	require.NoError(t, h.srv.FinishAdminResetForTest(cancelled, h.adminID, h.staffID, true))

	res = h.doSession(t, cookie, http.MethodGet, "/api/v1/me", nil)
	res.Body.Close()
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the session was ended")
	require.Zero(t, h.keyCount(t, h.staffID), "and the keys revoked, although the request context was cancelled")
}

// If the password was reset and the sessions could not be ended, the answer
// says that, and says the keys were not revoked either when they were asked
// for. A generic internal_error would read as "the reset did not happen".
func TestAdminPasswordReset_AFailedSessionEndIsNotReportedAsAFailedReset(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	admin := h.session(t, asAdmin)
	h.session(t, asStaff) // a session row for the trigger to trip on

	_, err := h.tx.Exec(`CREATE FUNCTION ghd_fail_session_delete() RETURNS trigger AS $$
		BEGIN RAISE EXCEPTION 'injected'; END $$ LANGUAGE plpgsql`)
	require.NoError(t, err)
	_, err = h.tx.Exec(`CREATE TRIGGER ghd_fail_session_delete BEFORE DELETE ON sessions
		FOR EACH ROW EXECUTE FUNCTION ghd_fail_session_delete()`)
	require.NoError(t, err)

	code, b := h.resetPassword(t, admin, h.staffID, map[string]any{"new_password": "a-brand-new-password"})
	require.Equal(t, http.StatusInternalServerError, code, "body: %s", b)
	require.Equal(t, "sessions_not_ended", errCode(t, b))
	require.Contains(t, string(b), "The password was reset, but existing sessions were NOT ended.")
	require.NotContains(t, string(b), "API keys")
}

// The same, when keys were asked to go too: the answer says neither happened.
func TestAdminPasswordReset_AFailedSessionEndSaysTheKeysWereNotRevokedEither(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	admin := h.session(t, asAdmin)
	h.session(t, asStaff)

	_, err := h.tx.Exec(`CREATE FUNCTION ghd_fail_session_delete() RETURNS trigger AS $$
		BEGIN RAISE EXCEPTION 'injected'; END $$ LANGUAGE plpgsql`)
	require.NoError(t, err)
	_, err = h.tx.Exec(`CREATE TRIGGER ghd_fail_session_delete BEFORE DELETE ON sessions
		FOR EACH ROW EXECUTE FUNCTION ghd_fail_session_delete()`)
	require.NoError(t, err)

	code, b := h.resetPassword(t, admin, h.staffID,
		map[string]any{"new_password": "a-brand-new-password", "revoke_api_keys": true})
	require.Equal(t, http.StatusInternalServerError, code, "body: %s", b)
	require.Equal(t, "sessions_not_ended", errCode(t, b))
	require.Contains(t, string(b), "The password was reset, but existing sessions were NOT ended and API keys were NOT revoked.")
}
