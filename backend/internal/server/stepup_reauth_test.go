package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/webauthn"
)

const reauthPath = "/api/v1/me/reauth"

func errCodeOf(t *testing.T, body []byte) string {
	t.Helper()
	var env struct {
		Error struct{ Code string } `json:"error"`
	}
	require.NoError(t, json.Unmarshal(body, &env), string(body))
	return env.Error.Code
}

func TestReauth_Password_ProvesAndCarriesEverythingElse(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s, stale := h.staleSessionFor(t, auth.SessionData{
		UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, FactorVerified: true,
	})
	before := sessionFrom(t, h, s.jar)

	res, body := s.send(t, http.MethodPost, reauthPath, map[string]any{"password": "password"})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	after := sessionFrom(t, h, s.jar)
	require.True(t, after.ProvedAt.After(stale))
	requireJustNow(t, after.ProvedAt, "the password is a proof")
	// Everything else is as it was.
	after.ProvedAt = before.ProvedAt
	require.Equal(t, before, after)

	// And the session still works: it is the same person, one rewrite later.
	me, mebody := s.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, me.StatusCode, "body: %s", mebody)
}

func TestReauth_Password_WrongIsA400SpentAgainstTheChangePasswordBudget(t *testing.T) {
	// Two wrong guesses a minute, shared between the two routes.
	h, cleanup := newHarnessWithRateLimit(t, 2)
	defer cleanup()
	s, stale := h.staleSessionFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})

	res, body := s.send(t, http.MethodPost, reauthPath, map[string]any{"password": "wrong-1"})
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "never 401: the SPA reads that as signed out (#555). body: %s", body)
	require.Equal(t, "invalid_current_password", errCodeOf(t, body))
	require.True(t, sessionFrom(t, h, s.jar).ProvedAt.Equal(stale), "a wrong password proves nothing")

	// The change form spends the same budget.
	res, body = s.send(t, http.MethodPatch, "/api/v1/me/password", map[string]any{
		"current_password": "wrong-2", "new_password": "a-fresh-password-1",
	})
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)

	res, body = s.send(t, http.MethodPost, reauthPath, map[string]any{"password": "wrong-3"})
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode,
		"two wrongs on PATCH /me/password and POST /me/reauth are one budget. body: %s", body)

	// Over budget only slows the check: the right password always works.
	res, body = s.send(t, http.MethodPost, reauthPath, map[string]any{"password": "password"})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
}

func TestReauth_Password_ReadsOnlyThePassword(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})

	res, body := s.send(t, http.MethodPost, reauthPath, map[string]any{"password": "password", "extra": 1})
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
	require.Equal(t, "unknown_field", errCodeOf(t, body))
}

func TestReauth_Password_NoPasswordIs409(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	_, err := h.tx.Exec(`UPDATE users SET password_hash = '' WHERE id = $1`, h.staffID)
	require.NoError(t, err)
	s, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})

	res, body := s.send(t, http.MethodPost, reauthPath, map[string]any{"password": "anything"})
	require.Equal(t, http.StatusConflict, res.StatusCode, "body: %s", body)
	require.Equal(t, "no_password", errCodeOf(t, body))
}

func TestReauth_Password_RefusedWhereSignInRefusesAPassword(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))

	staff, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})
	res, body := staff.send(t, http.MethodPost, reauthPath, map[string]any{"password": "password"})
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
	require.Equal(t, "password_not_allowed", errCodeOf(t, body))

	// An administrator keeps the password under SAML, as at sign-in.
	adm, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true})
	res, body = adm.send(t, http.MethodPost, reauthPath, map[string]any{"password": "password"})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
}

func TestReauth_Password_MachineCredentialIsSessionRequired(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	res := h.doAsAdmin(t, http.MethodPost, reauthPath, map[string]any{"password": "password"})
	defer res.Body.Close()
	require.Equal(t, http.StatusForbidden, res.StatusCode)
	var env struct{ Error struct{ Code string } }
	require.NoError(t, json.NewDecoder(res.Body).Decode(&env))
	require.Equal(t, "session_required", env.Error.Code)
}

func TestReauth_Password_HalfSignedInIsMFARequired(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h) // enforced for administrators
	s := &session{h: h}
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email": "admin@test.local", "password": "password",
	})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	res, body = s.send(t, http.MethodPost, reauthPath, map[string]any{"password": "password"})
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
	require.Equal(t, "mfa_required", errCodeOf(t, body))
}

// Anonymous callers are 401 and a machine credential is 403 session_required.
// The second half fails if the route is missing (an administrator's key would
// then reach a 404/405 instead), which the anonymous half alone cannot tell:
// the /me group answers an anonymous caller before it looks for the route.
func TestReauth_RequiresASession(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	res := h.doUnauth(t, http.MethodPost, reauthPath, map[string]any{"password": "password"})
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	require.Equal(t, http.StatusUnauthorized, res.StatusCode)
	require.Equal(t, "unauthorized", errCodeOf(t, body))

	res = h.doAsAdmin(t, http.MethodPost, reauthPath, map[string]any{"password": "password"})
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
	require.Equal(t, "session_required", errCodeOf(t, body))
}

// S-1: the change form takes the current password as a proof only where
// sign-in would accept that password (the check POST /me/reauth makes).
func TestChangePassword_ProvesOnlyWhereSignInAcceptsAPassword(t *testing.T) {
	change := map[string]any{"current_password": "password", "new_password": "a-better-password-1"}

	t.Run("refused by SAML-required: the change goes through and proves nothing", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
		s, stale := h.staleSessionFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})
		res, body := s.send(t, http.MethodPatch, "/api/v1/me/password", change)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
		sd := sessionFrom(t, h, s.jar)
		require.True(t, sd.ProvedAt.Equal(stale), "ProvedAt %v: a password sign-in would refuse, so it is no proof; want the earlier %v", sd.ProvedAt, stale)
	})

	t.Run("an administrator keeps the password under SAML, so it proves", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
		s, stale := h.staleSessionFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true})
		res, body := s.send(t, http.MethodPatch, "/api/v1/me/password", change)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
		sd := sessionFrom(t, h, s.jar)
		require.True(t, sd.ProvedAt.After(stale))
		requireJustNow(t, sd.ProvedAt, "")
	})
}

// A failure to count passkeys must not be turned into "holds no factor": that
// would tell an administrator to add a backup they may already have.
func TestGetMe_NeedsBackupFactor_IsFalseWhenThePasskeysCannotBeCounted(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.makeSSOOnly(t, h.adminID, "sub-admin")
	require.NoError(t, h.passkeyStore.Create(context.Background(), passkeyFor(h.adminID, "k")))
	h.srv.SetPasskeyStoreForTest(countFails{h.passkeyStore})

	m := meBody(t, h.sessionFor(t, h.adminID, user.RoleAdmin))
	require.Equal(t, false, m["needs_backup_factor"], "do not guess true: %v", m)
}

type countFails struct{ webauthn.Store }

func (countFails) CountForUser(context.Context, uuid.UUID) (int64, error) {
	return 0, errors.New("the database went away")
}

// ── GET /me ──────────────────────────────────────────────────────────────────

func meBody(t *testing.T, s *session) map[string]any {
	t.Helper()
	res, body := s.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var m map[string]any
	require.NoError(t, json.Unmarshal(body, &m))
	return m
}

func reauthMethods(t *testing.T, m map[string]any) []string {
	t.Helper()
	raw, ok := m["reauth_methods"]
	require.True(t, ok, "reauth_methods is always present for a session, possibly empty: %v", m)
	list, ok := raw.([]any)
	require.True(t, ok, "reauth_methods is a list, not null: %#v", raw)
	out := []string{}
	for _, v := range list {
		out = append(out, v.(string))
	}
	return out
}

func (h *harness) makeSSOOnly(t *testing.T, id uuid.UUID, sub string) {
	t.Helper()
	_, err := h.tx.Exec(`UPDATE users SET password_hash = '', oidc_provider = $3, oidc_subject = $2 WHERE id = $1`, id, sub, orTestIDP(h.srv.SSOProvidersForTest().OIDC))
	require.NoError(t, err)
}

func (h *harness) giveTOTP(t *testing.T, id uuid.UUID) {
	t.Helper()
	_, err := h.tx.Exec(`UPDATE users SET mfa_enabled = true, mfa_secret = 'JBSWY3DPEHPK3PXP', mfa_fp = left(encode(sha256(convert_to('JBSWY3DPEHPK3PXP','UTF8')),'hex'),16) WHERE id = $1`, id)
	require.NoError(t, err)
}

func TestGetMe_ReauthMethods(t *testing.T) {
	t.Run("password only", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		require.Equal(t, []string{"password"}, reauthMethods(t, meBody(t, h.sessionFor(t, h.staffID, user.RoleStaff))))
	})

	t.Run("password and an authenticator, in that order", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		h.giveTOTP(t, h.staffID)
		require.Equal(t, []string{"password", "totp"}, reauthMethods(t, meBody(t, h.sessionFor(t, h.staffID, user.RoleStaff))))
	})

	t.Run("a passkey, when passkeys are available", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		require.NoError(t, h.passkeyStore.Create(context.Background(), passkeyFor(h.staffID, "k1")))
		require.Equal(t, []string{"password", "passkey"}, reauthMethods(t, meBody(t, h.sessionFor(t, h.staffID, user.RoleStaff))))
	})

	t.Run("a passkey the server cannot use is not offered", func(t *testing.T) {
		h, cleanup := newHarnessPasskeysOff(t)
		defer cleanup()
		require.NoError(t, h.passkeyStore.Create(context.Background(), passkeyFor(h.staffID, "k1")))
		require.Equal(t, []string{"password"}, reauthMethods(t, meBody(t, h.sessionFor(t, h.staffID, user.RoleStaff))))
	})

	t.Run("SSO only, with an authenticator", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		oh.makeSSOOnly(t, oh.staffID, "sub-staff")
		oh.giveTOTP(t, oh.staffID)
		require.Equal(t, []string{"totp", "sso"}, reauthMethods(t, meBody(t, oh.sessionFor(t, oh.staffID, user.RoleStaff))))
	})

	t.Run("SSO only and nothing else is the provider", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		oh.makeSSOOnly(t, oh.staffID, "sub-staff")
		require.Equal(t, []string{"sso"}, reauthMethods(t, meBody(t, oh.sessionFor(t, oh.staffID, user.RoleStaff))))
	})

	t.Run("SSO only, the provider disabled and no factor, is nothing at all", func(t *testing.T) {
		h, cleanup := newHarness(t) // no provider loaded
		defer cleanup()
		h.makeSSOOnly(t, h.staffID, "sub-staff")
		got := reauthMethods(t, meBody(t, h.sessionFor(t, h.staffID, user.RoleStaff)))
		require.Equal(t, []string{}, got, "an empty list, present: the dialog says there is no way")
	})

	t.Run("a password the sign-in would refuse is not offered", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
		require.Equal(t, []string{}, reauthMethods(t, meBody(t, h.sessionFor(t, h.staffID, user.RoleStaff))))
		require.Equal(t, []string{"password"}, reauthMethods(t, meBody(t, h.sessionFor(t, h.adminID, user.RoleAdmin))),
			"an administrator keeps the password under SAML")
	})

	t.Run("a machine credential is not asked to prove anything, so is not told how", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		res := h.doAsAdmin(t, http.MethodGet, "/api/v1/me", nil)
		defer res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
		var m map[string]any
		require.NoError(t, json.NewDecoder(res.Body).Decode(&m))
		require.NotContains(t, m, "reauth_methods")
	})
}

func reauthSSO(m map[string]any) string {
	v, _ := m["reauth_sso"].(string)
	return v
}

func (h *harness) setSubjects(t *testing.T, id uuid.UUID, saml, oidc string) {
	t.Helper()
	_, err := h.tx.Exec(`UPDATE users SET password_hash = '', saml_subject = $2, oidc_subject = $3, saml_provider = $4, oidc_provider = $5 WHERE id = $1`, id, saml, oidc, orTestIDP(h.srv.SSOProvidersForTest().SAML), orTestIDP(h.srv.SSOProvidersForTest().OIDC))
	require.NoError(t, err)
}

// "sso" is listed only where an SSO sign-in would be accepted, and reauth_sso
// says which provider the dialog sends the person to. Both subjects set and both
// providers up: SAML (the provider an administrator can require, and the one
// whose time of authentication is mandatory).
func TestGetMe_ReauthSSO(t *testing.T) {
	staff := func(h *harness) map[string]any { return meBody(t, h.sessionFor(t, h.staffID, user.RoleStaff)) }

	t.Run("OIDC only", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		oh.setSubjects(t, oh.staffID, "", "sub-staff")
		m := staff(oh.harness)
		require.Equal(t, []string{"sso"}, reauthMethods(t, m))
		require.Equal(t, "oidc", reauthSSO(m))
	})

	t.Run("SAML only", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		confirmedSAMLIdPFor(t, h)
		h.setSubjects(t, h.staffID, "sso-staff", "")
		m := staff(h)
		require.Equal(t, []string{"sso"}, reauthMethods(t, m))
		require.Equal(t, "saml", reauthSSO(m))
	})

	t.Run("both subjects and both providers: SAML", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		confirmedSAMLIdPFor(t, oh.harness)
		oh.setSubjects(t, oh.staffID, "sso-staff", "sub-staff")
		m := staff(oh.harness)
		require.Equal(t, "saml", reauthSSO(m))
	})

	t.Run("SAML required: staff with an OIDC subject cannot sign in by OIDC, so it is not offered", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		require.NoError(t, oh.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
		oh.setSubjects(t, oh.staffID, "", "sub-staff")
		m := staff(oh.harness)
		require.Equal(t, []string{}, reauthMethods(t, m))
		require.Equal(t, "", reauthSSO(m))
		_, present := m["reauth_sso"]
		require.False(t, present, "absent, not empty, when sso is not listed")
	})

	t.Run("SAML required: staff with both subjects is sent to SAML", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		confirmedSAMLIdPFor(t, oh.harness)
		require.NoError(t, oh.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
		oh.setSubjects(t, oh.staffID, "sso-staff", "sub-staff")
		m := staff(oh.harness)
		require.Equal(t, []string{"sso"}, reauthMethods(t, m))
		require.Equal(t, "saml", reauthSSO(m))
	})

	t.Run("SAML required: an administrator may still use OIDC", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		require.NoError(t, oh.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
		oh.setSubjects(t, oh.adminID, "", "sub-admin")
		m := meBody(t, oh.sessionFor(t, oh.adminID, user.RoleAdmin))
		require.Equal(t, "oidc", reauthSSO(m))
	})

	t.Run("no password and no provider up: no sso, no reauth_sso", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		h.setSubjects(t, h.staffID, "sso-staff", "sub-staff")
		m := staff(h)
		require.Equal(t, []string{}, reauthMethods(t, m))
		_, present := m["reauth_sso"]
		require.False(t, present)
	})

	t.Run("a password account has none", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		_, present := staff(h)["reauth_sso"]
		require.False(t, present)
	})
}

func TestGetMe_NeedsBackupFactor(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, h *harness)
		want  bool
	}{
		{"an administrator with a password", func(*testing.T, *harness) {}, false},
		{"an SSO-only administrator with nothing else", func(t *testing.T, h *harness) { h.makeSSOOnly(t, h.adminID, "sub-admin") }, true},
		{"and an authenticator", func(t *testing.T, h *harness) { h.makeSSOOnly(t, h.adminID, "sub-admin"); h.giveTOTP(t, h.adminID) }, false},
		{"and a passkey", func(t *testing.T, h *harness) {
			h.makeSSOOnly(t, h.adminID, "sub-admin")
			require.NoError(t, h.passkeyStore.Create(context.Background(), passkeyFor(h.adminID, "k")))
		}, false},
		{"an SSO-only member of staff is not an administrator", func(t *testing.T, h *harness) { h.makeSSOOnly(t, h.staffID, "sub-staff") }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			tc.setup(t, h)
			who, role := h.adminID, user.RoleAdmin
			if tc.name == "an SSO-only member of staff is not an administrator" {
				who, role = h.staffID, user.RoleStaff
			}
			m := meBody(t, h.sessionFor(t, who, role))
			require.Equal(t, tc.want, m["needs_backup_factor"], "%v", m)
		})
	}
}

// F13: a requester cannot create keys, so is not told about them.
func TestGetMe_RequesterHasNoKeyFields(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	req := meBody(t, h.sessionFor(t, h.userID, user.RoleUser))
	require.NotContains(t, req, "can_create_api_keys")
	require.NotContains(t, req, "api_key_max_lifetime_years")
	require.Equal(t, []string{"password"}, reauthMethods(t, req))

	for who, role := range map[string]user.Role{"staff": user.RoleStaff, "admin": user.RoleAdmin} {
		id := h.staffID
		if role == user.RoleAdmin {
			id = h.adminID
		}
		m := meBody(t, h.sessionFor(t, id, role))
		require.Contains(t, m, "can_create_api_keys", who)
		require.Contains(t, m, "api_key_max_lifetime_years", who)
	}
}

// sessionFor is a fresh signed-in session for an account.
func (h *harness) sessionFor(t *testing.T, id uuid.UUID, role user.Role) *session {
	t.Helper()
	sd := auth.SessionData{UserID: id, Role: role, MFAPassed: true}
	return &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, sd))}
}
