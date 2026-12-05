package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// #333: "nothing was owed at login" is not "a second factor was proved".
//
// With MFA on but optional for the account's role, a password-only login
// gets MFAPassed=true because nothing was owed. The add/remove-factor guard
// and enrolment's re-enrol check both read MFAPassed, so a session like that
// was treated as having proved a factor it never had. Each test below is one
// way an attacker holding only the password turned that into replacing the
// owner's second factor.

// mfaOptionalForStaff turns MFA on but enforces it only for administrators,
// so the seeded staff account may enrol and is not made to.
func mfaOptionalForStaff(t *testing.T, h *harness) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, true))
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyMFAEnforcedRoles, []byte(`["admin"]`)))
}

func staffPasswordLogin(t *testing.T, h *harness) *session {
	t.Helper()
	s := &session{h: h}
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email": "staff@test.local", "password": "password",
	})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	return s
}

// enrolTOTP runs the whole enrolment from a session and returns the secret.
func enrolTOTP(t *testing.T, s *session) string {
	t.Helper()
	res, body := s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var staged map[string]string
	require.NoError(t, json.Unmarshal(body, &staged))
	code, err := totp.GenerateCode(staged["secret"], time.Now())
	require.NoError(t, err)
	res, body = s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll/confirm", map[string]any{"code": code})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	return staged["secret"]
}

// The #327 race, in the configuration #327's fix did not cover.
func TestMFA_OptionalRole_ConfirmCannotOverwriteAFactorAddedDuringEnrollment(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)

	attacker := staffPasswordLogin(t, h)
	res, body := attacker.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var staged map[string]string
	require.NoError(t, json.Unmarshal(body, &staged))

	victimSecret := enrolTOTP(t, staffPasswordLogin(t, h))

	code, err := totp.GenerateCode(staged["secret"], time.Now())
	require.NoError(t, err)
	res, body = attacker.send(t, http.MethodPost, "/api/v1/me/mfa/enroll/confirm", map[string]any{"code": code})
	require.NotEqual(t, http.StatusNoContent, res.StatusCode, "the attacker's stale enrolment was adopted; body: %s", body)

	after, err := h.userSvc.GetByID(context.Background(), h.staffID)
	require.NoError(t, err)
	require.Equal(t, victimSecret, after.MFASecret, "the victim's secret was overwritten")
}

// Worse than the race: no timing needed. A session opened before the owner
// enrolled still carried MFAPassed=true afterwards, and that alone let it
// start a fresh enrolment and replace the owner's factor whenever it liked.
func TestMFA_OptionalRole_AnOldSessionCannotReplaceTheFactorLater(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)

	attacker := staffPasswordLogin(t, h)
	victimSecret := enrolTOTP(t, staffPasswordLogin(t, h))

	res, body := attacker.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.NotEqual(t, http.StatusOK, res.StatusCode,
		"a session that never proved a factor started re-enrolment over one; body: %s", body)

	after, err := h.userSvc.GetByID(context.Background(), h.staffID)
	require.NoError(t, err)
	require.Equal(t, victimSecret, after.MFASecret)
}

// The session-shape half, apart from revocation: a session that proved nothing
// must not be able to replace an existing factor. The owner still has a TOTP,
// so a password sign-in is asked for it (World B, whatever the setting says),
// and this session never answers that. When MFA is switched back on, whoever
// replaced the secret would hold the account.
func TestMFA_ASessionThatProvedNoFactorCannotReplaceOne(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	mfaOptionalForStaff(t, h)
	victimSecret := enrolTOTP(t, staffPasswordLogin(t, h))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, false))

	// The password sign-in proved no factor, and the account has a TOTP, so the
	// factor guard (requireFactorOrFirstEnrolment) refuses the re-enrolment.
	s := staffPasswordLogin(t, h)
	res, body := s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), "this account already has a second factor",
		"refused by something other than the factor guard")

	after, err := h.userSvc.GetByID(ctx, h.staffID)
	require.NoError(t, err)
	require.Equal(t, victimSecret, after.MFASecret)
}

// And the way back in for the owner: proving the factor they have.
func TestMFA_ProvingTheFactorAllowsRotation(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	mfaOptionalForStaff(t, h)
	secret := enrolTOTP(t, staffPasswordLogin(t, h))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, false))

	s := staffPasswordLogin(t, h)
	code, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	res, body = s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "a session that proved its factor was refused; body: %s", body)
}

// The first factor signs out every other session that did not use a second
// step (S1, rule F, World B): a session opened with the password alone before
// the owner protected the account is ended, not restricted, and cannot be
// freed by verifying the new factor. The session that added the factor keeps
// working.
func TestMFA_FirstFactorSignsOutUnprovenSessions(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)

	other := staffPasswordLogin(t, h)
	res, _ := other.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "precondition: the other session works")

	owner := staffPasswordLogin(t, h)
	enrolTOTP(t, owner)

	res, body := other.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the password-only session survived the first factor; body: %s", body)

	res, body = owner.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "the session that added the factor was signed out; body: %s", body)
	require.False(t, isRestricted(t, owner))
	require.Equal(t, http.StatusOK, ticketsStatus(t, owner))
}

// The passkey half of the first-factor rule: a first passkey signs out the
// session that signed in with the password alone, and the session that
// registered the key keeps working.
func TestMFA_FirstPasskeySignsOutUnprovenSessions(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)

	other := staffPasswordLogin(t, h)
	res, _ := other.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "precondition: the other session works")

	owner := staffPasswordLogin(t, h)
	res, body := registerKey(t, owner)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	res, body = other.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the password-only session survived the first passkey; body: %s", body)

	res, body = owner.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "the session that added the passkey was signed out; body: %s", body)
	require.False(t, isRestricted(t, owner))
	require.Equal(t, http.StatusOK, ticketsStatus(t, owner))
}

// #327's own check — re-run the guard at confirm, not only at stage — on its
// own. Ending other sessions (above) now refuses the attacker first in the
// end-to-end race, so here the factor appears without any session ending:
// written straight to the account, as a concurrent request on another
// replica or an administrator's tooling could. Only the confirm-time
// re-check stands between the staged secret and the account.
func TestMFA_ConfirmReChecksEvenWhenTheSessionSurvives(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, true))
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyMFAEnforcedRoles, []byte(`["staff","admin"]`)))

	attacker := staffPasswordLogin(t, h)
	res, body := attacker.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var staged map[string]string
	require.NoError(t, json.Unmarshal(body, &staged))

	enrollMFA(t, ctx, h.userSvc, h.staffID) // the factor appears; no session ends
	before, err := h.userSvc.GetByID(ctx, h.staffID)
	require.NoError(t, err)

	code, err := totp.GenerateCode(staged["secret"], time.Now())
	require.NoError(t, err)
	res, body = attacker.send(t, http.MethodPost, "/api/v1/me/mfa/enroll/confirm", map[string]any{"code": code})
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)

	after, err := h.userSvc.GetByID(ctx, h.staffID)
	require.NoError(t, err)
	require.Equal(t, before.MFASecret, after.MFASecret)
}

// The add/remove-factor guard on its own. TOTP enrolment start also has the
// service's re-enrol check behind the guard, so it cannot show the guard
// alone; the passkey routes have nothing else. A session that proved nothing
// on an account with a TOTP must not be able to start registering a passkey.
func TestPasskeys_ASessionThatProvedNoFactorCannotAddOne(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	mfaOptionalForStaff(t, h)
	enrolTOTP(t, staffPasswordLogin(t, h))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, false))

	// The password sign-in proved no factor, and the account has a TOTP, so the
	// factor guard (requireFactorOrFirstEnrolment) refuses the registration.
	// The route sits outside RequireMFA, so no second-step gate is in front of
	// it. mfa_required is the code both the guard and the gate use, so the
	// message is what shows which one refused.
	s := staffPasswordLogin(t, h)
	res, body := s.send(t, http.MethodPost, "/api/v1/me/passkeys/register/start", nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), `"code":"mfa_required"`)
	require.Contains(t, string(body), "this account already has a second factor",
		"refused by something other than the factor guard")
}

// Changing the password re-issues the session. It must carry FactorVerified
// across, or a user who just proved their factor and then changed their
// password would be refused at the next factor change for no reason.
func TestMFA_PasswordChangeKeepsAProvedFactor(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	s := staffPasswordLogin(t, h)
	enrolTOTP(t, s) // this session has now proved a factor

	res, body := s.send(t, http.MethodPatch, "/api/v1/me/password", map[string]any{
		"current_password": "password", "new_password": "a-much-longer-new-password",
	})
	require.Less(t, res.StatusCode, 300, "body: %s", body)

	res, body = s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "the proved factor was lost with the password change; body: %s", body)
}

// #333's reason holds for connections too, and S1 keeps it for the apps box: a
// first second factor leaves the person's connections alone unless the owner
// ticks "Also disconnect connected apps" (the apps-box case is in
// handler_factor_change_test.go). A later factor change is the owner's, not a
// recovery, and ends nothing either.
func TestFirstSecondFactor_LeavesConnectionsAlone_AndALaterChangeEndsNoneEither(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	mintConnection(t, h, h.staffID, user.RoleStaff, "tickets:read")

	owner := staffPasswordLogin(t, h)
	enrolTOTP(t, owner)

	require.Equal(t, 1, connectionCount(t, h, h.staffID), "the first second factor ended a connection without the apps box")
	require.Empty(t, connectionEntriesOf(t, h, h.staffID))

	enrolTOTP(t, owner) // a rotation, from the session that proved the first
	require.Equal(t, 1, connectionCount(t, h, h.staffID), "a later factor change is the owner's, not a recovery")
	require.Empty(t, connectionEntriesOf(t, h, h.staffID))
}

// The same for a passkey: the first key, registered from a session that has
// proved no factor, leaves the person's connections alone unless the apps box is
// ticked; a second key, from the session that proved the first, leaves them too.
func TestFirstPasskey_LeavesConnectionsAlone_AndALaterKeyEndsNoneEither(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	mintConnection(t, h, h.staffID, user.RoleStaff, "tickets:read")

	owner := staffPasswordLogin(t, h)
	res, body := registerKey(t, owner)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	require.Equal(t, 1, connectionCount(t, h, h.staffID), "the first passkey ended a connection without the apps box")
	require.Empty(t, connectionEntriesOf(t, h, h.staffID))

	res, body = registerKey(t, owner) // a second key, from the session that proved the first
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	require.Equal(t, 1, connectionCount(t, h, h.staffID), "a later key is the owner's, not a recovery")
	require.Empty(t, connectionEntriesOf(t, h, h.staffID))
}
