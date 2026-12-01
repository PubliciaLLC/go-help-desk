package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The property: a session that predates a recovery of the account can never
// approve a connection or act after it, even one minted by a request that was
// in flight across the recovery. The statements are tested against Postgres in
// userstore; here is each way a handler mints a session, with the recovery
// forced into the gap between the request's authentication and its mint.
//
// The recovery is an administrator's password reset throughout: it ends every
// session of the account and moves its security epoch, like every other.

// recoverStaff is the recovery: the administrator resets the staff member's
// password.
func recoverStaff(t *testing.T, h *harness) func() {
	return func() {
		require.NoError(t, h.userSvc.AdminSetPassword(context.Background(), h.staffID, "the-owner-recovered-it", &h.adminID))
	}
}

// requireDeadSession: the session the conversation now holds does not
// authenticate, and its row (the only session the account has: the recovery
// ended the rest) approves no connection.
func requireDeadSession(t *testing.T, h *harness, s *session) {
	t.Helper()
	res, body := s.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the session minted across the recovery still works: %s", body)

	var ids []string
	rows, err := h.tx.QueryContext(context.Background(), `SELECT id FROM sessions WHERE user_id = $1`, h.staffID)
	require.NoError(t, err)
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		ids = append(ids, id)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.Len(t, ids, 1, "the minted row is there, stale")

	connectionsOn(t, h)
	app := h.newApp(t, "Claude "+uuid.NewString()[:8])
	handle, binding := handleAndBinding(t, h.oauthAuthorize(t, authQuery(app)))
	_, err = h.connections.Approve(context.Background(), connection.ApproveInput{
		Handle: handle, Binding: binding, UserID: h.staffID, SessionID: ids[0],
		ShownRole: user.RoleStaff, Scopes: []string{"tickets:read"},
	})
	require.ErrorIs(t, err, connection.ErrSessionEnded)
	require.Zero(t, connectionCount(t, h, h.staffID))
}

// Every route that re-mints the signed-in session with no new credential:
// the request was authenticated before the recovery and its handler mints
// after it. The handler cannot know; the session it mints carries the epoch of
// the one it replaced, and is dead on arrival.
func TestEpoch_ASessionReMintedByARequestInFlightAcrossARecoveryIsDead(t *testing.T) {
	cases := []struct {
		name, method, path string
		body               any
		setup              func(t *testing.T, h *harness)
	}{
		{"POST /me/reauth", http.MethodPost, "/api/v1/me/reauth", map[string]any{"password": "password"}, nil},
		{"POST /me/mfa/enroll", http.MethodPost, "/api/v1/me/mfa/enroll", nil, nil},
		{"POST /me/passkeys/register/start", http.MethodPost, "/api/v1/me/passkeys/register/start", nil, nil},
		{"POST /auth/local/passkey/start", http.MethodPost, "/api/v1/auth/local/passkey/start", nil, func(t *testing.T, h *harness) {
			require.NoError(t, h.passkeyStore.Create(context.Background(), passkeyFor(h.staffID, "key-"+uuid.NewString())))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			mfaOptionalForStaff(t, h)
			if tc.setup != nil {
				tc.setup(t, h)
			}
			s := h.sessionFor(t, h.staffID, user.RoleStaff)

			h.srv.AfterSessionLoadForTest(recoverStaff(t, h))
			res, body := s.send(t, tc.method, tc.path, tc.body)
			require.Less(t, res.StatusCode, 300, "the handler finished as usual: %s", body)

			requireDeadSession(t, h, s)
		})
	}
}

// signInRacing swaps in a user service whose account reads run hook right
// after the row is read: the read a credential check is made against is
// then older than the recovery.
type racingUsers struct {
	user.Store
	afterEmailRead func()
	afterClear     func()
}

func (r *racingUsers) GetByEmail(ctx context.Context, email string) (user.User, error) {
	u, err := r.Store.GetByEmail(ctx, email)
	if fn := r.afterEmailRead; fn != nil {
		r.afterEmailRead = nil
		fn()
	}
	return u, err
}

func (r *racingUsers) ClearMFAFailures(ctx context.Context, id uuid.UUID) error {
	if fn := r.afterClear; fn != nil {
		r.afterClear = nil
		fn()
	}
	return r.Store.ClearMFAFailures(ctx, id)
}

func (h *harness) racingUsers(r *racingUsers) {
	r.Store = h.userStore
	h.srv.SetUsersForTest(user.NewService(r, auth.KeyCeiling, user.WithBcryptCost(bcrypt.MinCost), user.WithAuditStore(h.auditStore)))
}

// A password sign-in reads the hash, spends the bcrypt cost, and mints. A
// reset that commits in between leaves the old password correct for the hash
// that was read; the session minted carries the epoch read in the same row,
// so it is dead.
func TestEpoch_APasswordSignInAcrossARecoveryMintsADeadSession(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	h.racingUsers(&racingUsers{afterEmailRead: recoverStaff(t, h)})

	s := &session{h: h}
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email": "staff@test.local", "password": "password",
	})
	require.Equal(t, http.StatusOK, res.StatusCode, "the password was right for the hash read: %s", body)

	requireDeadSession(t, h, s)
}

// The own password change checks the current password and then writes. An
// administrator's reset that lands between the two wins: the change is
// refused as a wrong current password, the administrator's password stands,
// and nothing else of the account changes (no session, connection or epoch).
func TestEpoch_AnOwnPasswordChangeInFlightAcrossAResetChangesNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	attacker := h.sessionFor(t, h.staffID, user.RoleStaff)

	// After the reset: the owner signs in with the new password and connects
	// an app. The attacker's change must leave both alone.
	var owner *session
	var access string
	h.racingUsers(&racingUsers{afterEmailRead: func() {
		recoverStaff(t, h)()
		owner = h.sessionFor(t, h.staffID, user.RoleStaff)
		access = mintConnection(t, h, h.staffID, user.RoleStaff, "tickets:read").Access
	}})
	epoch := func() int64 { return h.epochOf(t, h.staffID) }

	res, body := attacker.send(t, http.MethodPatch, "/api/v1/me/password", map[string]any{
		"current_password": "password", "new_password": "the-attackers-own-password", "disconnect_apps": true,
	})
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
	require.Equal(t, "invalid_current_password", errCodeOf(t, body))
	after := epoch()

	_, err := h.userSvc.VerifyPassword(context.Background(), "staff@test.local", "the-owner-recovered-it")
	require.NoError(t, err, "the administrator's password stands")
	_, err = h.userSvc.VerifyPassword(context.Background(), "staff@test.local", "the-attackers-own-password")
	require.Error(t, err)
	require.True(t, h.accessWorks(t, access), "the owner's connection is untouched")
	res, _ = owner.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "the owner's session is untouched")
	require.Equal(t, after, epoch())
	res, _ = attacker.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "and the attacker's session is gone")
}

// The first second factor ends every session and connection and hands its
// caller a new session under the epoch that produced. From a request that was
// in flight across a recovery, the caller's session is already ended: 401, and
// nothing is ended a second time.
func TestEpoch_AFirstSecondFactorFromAnEndedSessionIsRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	s := h.sessionFor(t, h.staffID, user.RoleStaff)
	res, body := s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var staged map[string]string
	require.NoError(t, json.Unmarshal(body, &staged))
	code, err := totp.GenerateCode(staged["secret"], time.Now())
	require.NoError(t, err)

	var access string
	var recovered int64
	h.racingUsers(&racingUsers{afterClear: func() {
		recoverStaff(t, h)()
		recovered = h.epochOf(t, h.staffID)
		access = mintConnection(t, h, h.staffID, user.RoleStaff, "tickets:read").Access
	}})
	res, body = s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll/confirm", map[string]any{"code": code})
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "body: %s", body)
	require.Equal(t, "session_ended", errCodeOf(t, body))

	require.True(t, h.accessWorks(t, access), "the connection approved after the recovery is the owner's: nothing ended it")
	require.Equal(t, recovered, h.epochOf(t, h.staffID), "nothing was ended a second time")
	res, _ = s.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode)
}

// Sign out everywhere WITHOUT the box (H6-FIX2 Opus S2): it ends every
// session, so it moves the epoch too. A session re-minted by a request in
// flight across it (a passkey sign-in step needs no fresh proof) is dead and
// approves nothing. With the box it always did.
func TestEpoch_ASessionReMintedAcrossAPlainSignOutEverywhereIsDead(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	require.NoError(t, h.passkeyStore.Create(context.Background(), passkeyFor(h.staffID, "key-"+uuid.NewString())))
	owner := h.sessionFor(t, h.staffID, user.RoleStaff)
	attacker := h.sessionFor(t, h.staffID, user.RoleStaff)
	before := h.epochOf(t, h.staffID)

	h.srv.AfterSessionLoadForTest(func() {
		res, body := owner.send(t, http.MethodPost, "/api/v1/me/sessions/revoke", nil)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	})
	res, body := attacker.send(t, http.MethodPost, "/api/v1/auth/local/passkey/start", nil)
	require.Less(t, res.StatusCode, 300, "the handler finished as usual: %s", body)

	require.Equal(t, before+1, h.epochOf(t, h.staffID), "a plain sign-out everywhere moves the epoch")
	requireDeadSession(t, h, attacker)
}
