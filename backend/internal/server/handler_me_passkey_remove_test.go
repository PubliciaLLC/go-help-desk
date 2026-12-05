package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// #615: removing your own passkey ends your OTHER sessions, keeps the one you
// removed it from, and is audited, as a password change and a new factor
// already end the others. A key you remove may be the one somebody else is
// using.

// signedInWithKey is a session that has proved the account's key, so the factor
// guard lets it remove one, plus a second key to remove.
func signedInWithKey(t *testing.T) (*harness, *session, uuid.UUID) {
	t.Helper()
	h, s, key := cloneHarness(t, 0)
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)

	require.NoError(t, h.passkeyStore.Create(context.Background(), passkeyFor(h.staffID, "second-key")))
	creds, err := h.passkeyStore.ListByUser(context.Background(), h.staffID)
	require.NoError(t, err)
	require.Len(t, creds, 2)
	return h, s, creds[1].ID
}

// Case 3 (S1): the key this session signed in with is removed while another
// factor remains. The caller is restricted, not signed out: it proved a key
// that no longer exists. The other session that proved the same key no longer
// proves anything the account holds, so it is ended. The answer and the audit
// say so.
func TestDeleteOwnPasskey_RemovesTheKeyThisSessionUsed(t *testing.T) {
	h, s, key := cloneHarness(t, 0)
	secret := directTOTP(t, h) // another factor remains
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	other := signedInWithSoftKey(t, h, key)
	require.Equal(t, 2, sessionCount(t, h), "precondition: this session and another, both signed in with the key")
	id := keyIDOf(t, h, key.CredentialID)

	res, body = s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+id.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"sessions_ended":1,"caller_restricted":true}`, string(body))
	require.NotEmpty(t, res.Cookies(), "the caller was restricted, so its cookie is re-minted")

	require.Equal(t, 1, sessionCount(t, h), "the session that proved the removed key was not ended")
	require.True(t, isRestricted(t, s), "the caller that removed the key is not restricted")
	res, body = other.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the other session that proved the removed key survived; body: %s", body)

	entries, err := h.auditStore.ListByEntity(context.Background(), "user", h.staffID, 10, 0)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "passkey_removed", entries[0].Action)
	require.Equal(t, float64(1), entries[0].After["sessions_ended"])
	require.Equal(t, true, entries[0].After["caller_restricted"])

	proveTOTP(t, s, secret)
	require.Equal(t, http.StatusOK, ticketsStatus(t, s), "the restricted caller could not escape by verifying the remaining factor")
}

// Case 5 (S1): another key is removed; the caller proved a different one. The
// sessions that proved the removed key are deleted now, and the caller keeps
// its access and its cookie.
func TestDeleteOwnPasskey_RemovesAnotherKey(t *testing.T) {
	h, s, key := cloneHarness(t, 0)
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	gone := addSoftKey(t, h)
	tied := signedInWithSoftKey(t, h, gone)
	require.Equal(t, 2, sessionCount(t, h), "precondition: this session and one that proved the other key")
	id := keyIDOf(t, h, gone.CredentialID)

	res, body = s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+id.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"sessions_ended":1,"caller_restricted":false}`, string(body))
	require.Empty(t, res.Cookies(), "the caller proved another key, so its cookie is untouched")

	require.Equal(t, 1, sessionCount(t, h), "the session that proved the removed key survived")
	res, _ = tied.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode)
	require.Equal(t, http.StatusOK, ticketsStatus(t, s), "the caller lost access it should keep")

	entries, err := h.auditStore.ListByEntity(context.Background(), "user", h.staffID, 10, 0)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "passkey_removed", entries[0].Action)
	require.Equal(t, float64(1), entries[0].After["sessions_ended"])
}

// A removal that removes nothing ends nothing and records nothing.
func TestDeleteOwnPasskey_AnotherUsersKeyEndsNoSessionAndIsNotRecorded(t *testing.T) {
	h, s, _ := signedInWithKey(t)
	ctx := context.Background()
	theirs, _ := seedPasskeys(t, h, h.userID)
	other := staffPasswordLogin(t, h)

	res, body := s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+theirs.String(), nil)
	require.Equal(t, http.StatusNotFound, res.StatusCode, "body: %s", body)

	require.Equal(t, 2, sessionCount(t, h), "a removal that removed nothing ended a session")
	res, _ = other.send(t, http.MethodGet, "/api/v1/me", nil)
	require.NotEqual(t, http.StatusInternalServerError, res.StatusCode)
	n, err := h.passkeyStore.CountForUser(ctx, h.userID)
	require.NoError(t, err)
	require.EqualValues(t, 2, n)
	entries, err := h.auditStore.ListByEntity(ctx, "user", h.staffID, 10, 0)
	require.NoError(t, err)
	require.Empty(t, entries)
}

// The factor guard is unchanged: a session that has only proved the password is
// refused, and nothing ends.
func TestDeleteOwnPasskey_PasswordOnlySessionIsRefusedAndNothingEnds(t *testing.T) {
	h, _, _ := cloneHarness(t, 0)
	creds, err := h.passkeyStore.ListByUser(context.Background(), h.staffID)
	require.NoError(t, err)
	weak := staffPasswordLogin(t, h)
	before := sessionCount(t, h)

	res, body := weak.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+creds[0].ID.String(), nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), "mfa_required")
	require.Equal(t, before, sessionCount(t, h))
}

// Detached from the caller, as the admin removal is: hanging up after the
// removal commits must not suppress the entry or report a done removal as failed.
func TestRemoveOwnPasskey_SucceedsAndIsAuditedEvenIfTheCallerHasDisconnected(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	first, second := seedPasskeys(t, h, h.staffID)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	// The caller proved the key that stays, so it is not restricted by the
	// removal of the other one.
	h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true,
		FactorVerified: true, ProvedWith: "passkey:" + second.String()})
	var caller string
	require.NoError(t, h.tx.QueryRowContext(ctx, `SELECT id FROM sessions WHERE user_id = $1`, h.staffID).Scan(&caller))
	_, err := h.userSvc.RemoveOwnPasskey(canceled, h.staffID, first, caller, 0, false, false, user.FactorChangeEnds{})
	require.NoError(t, err)

	n, err := h.passkeyStore.CountForUser(ctx, h.staffID)
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	entries, err := h.auditStore.ListByEntity(ctx, "user", h.staffID, 10, 0)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "passkey_removed", entries[0].Action)
}
