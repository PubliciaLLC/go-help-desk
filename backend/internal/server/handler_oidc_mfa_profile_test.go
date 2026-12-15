package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Stage 4. An OIDC sign-in counts as having proved a factor when the provider's
// amr says mfa (always) or, under the profile the administrator chose, its acr
// is REFEDS MFA or its amr names two different RFC 8176 factor classes. These
// tests run signed ID tokens through the callback and read the session left.

func setOIDCProfile(t *testing.T, h *harness, p string) {
	t.Helper()
	require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeyOIDCMFAProfile, []byte(`"`+p+`"`)))
}

const refedsMFA = "https://refeds.org/profile/mfa"

func TestOIDCCallback_FactorVerifiedFollowsTheProfile(t *testing.T) {
	cases := []struct {
		name    string
		profile string
		amr     []string
		acr     string
		want    bool
	}{
		{"none: literal mfa, as before", "none", []string{"pwd", "mfa"}, "", true},
		{"unset: literal mfa, as before", "", []string{"mfa"}, "", true},
		{"none: Keycloak's honest pwd+otp is not read", "none", []string{"pwd", "otp"}, "1", false},
		{"unset: REFEDS acr is not read", "", nil, refedsMFA, false},
		{"standard: REFEDS acr", "standard", nil, refedsMFA, true},
		{"standard: pwd+otp still not read", "standard", []string{"pwd", "otp"}, "1", false},
		{"standard: a numeric acr", "standard", []string{"pwd"}, "2", false},
		{"factors: Keycloak's pwd+otp", "factors", []string{"pwd", "otp"}, "1", true},
		{"factors: REFEDS acr", "factors", nil, refedsMFA, true},
		{"factors: pwd only", "factors", []string{"pwd"}, "1", false},
		{"factors: pwd+pin is one factor", "factors", []string{"pwd", "pin"}, "", false},
		{"factors: nothing sent", "factors", nil, "", false},
		{"a name that is not an OIDC profile reads as none", "entra", []string{"pwd", "otp"}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oh, cleanup := newOIDCHarness(t)
			defer cleanup()
			if tc.profile != "" {
				// Written raw: the PATCH refuses a name that is not a profile, but a
				// row put there by hand must read as none.
				setOIDCProfile(t, oh.harness, tc.profile)
			}
			resp := oh.login(t, fakeOIDCClaims{
				Subject: "prof-sub", Email: "prof@test.local", EmailVerified: true, Name: "Prof",
				AMR: tc.amr, ACR: tc.acr,
			})
			require.Equal(t, http.StatusSeeOther, resp.StatusCode)
			require.Equal(t, "/", resp.Header.Get("Location"))
			sd := sessionFrom(t, oh.harness, resp.Cookies())
			require.True(t, sd.MFAPassed, "an OIDC sign-in counts as MFA for access, whatever the token says")
			require.Equal(t, tc.want, sd.FactorVerified)
		})
	}
}

// A factor class proves a factor, never a passkey: a passkey-required role
// still owes a key, and only an authenticator-only account is spared the code
// before it registers one.
func TestOIDCCallback_PasskeyRequired_AClassNeverMakesAPasskey(t *testing.T) {
	cases := []struct {
		name         string
		profile      string
		amr          []string
		acr          string
		prepare      func(t *testing.T, h *harness, u user.User)
		wantLocation string
	}{
		{"pwd+otp under factors, no factor held", "factors", []string{"pwd", "otp"}, "", nil, "/login?sso_step=passkey_enroll"},
		{"REFEDS under standard, no factor held", "standard", nil, refedsMFA, nil, "/login?sso_step=passkey_enroll"},
		{"pwd+otp under factors, an authenticator account: no code first", "factors", []string{"pwd", "otp"}, "",
			func(t *testing.T, h *harness, u user.User) { enrollTOTPFor(t, h, u.ID) },
			"/login?sso_step=passkey_enroll"},
		{"pwd+otp under none, an authenticator account: the code first", "none", []string{"pwd", "otp"}, "",
			func(t *testing.T, h *harness, u user.User) { enrollTOTPFor(t, h, u.ID) },
			"/login?sso_step=verify_then_passkey_enroll"},
		{"a registered key is still used", "factors", []string{"pwd", "otp"}, "",
			func(t *testing.T, h *harness, u user.User) { addKeyFor(t, h, u.ID) },
			"/login?sso_step=passkey"},
	}
	claims := fakeOIDCClaims{Subject: "pkc-sub", Email: "pkc@test.local", EmailVerified: true, Name: "Pkc"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oh, cleanup := newOIDCHarness(t)
			defer cleanup()
			first := oh.login(t, claims)
			require.Equal(t, "/", first.Header.Get("Location"))
			u, ok := findUser(t, oh.harness, claims.Email)
			require.True(t, ok)
			if tc.prepare != nil {
				tc.prepare(t, oh.harness, u)
			}
			requirePasskeysFor(t, oh.harness, "user")
			setOIDCProfile(t, oh.harness, tc.profile)

			c := claims
			c.AMR, c.ACR = tc.amr, tc.acr
			resp := oh.login(t, c)
			require.Equal(t, http.StatusSeeOther, resp.StatusCode)
			require.Equal(t, tc.wantLocation, resp.Header.Get("Location"))
			sd := sessionFrom(t, oh.harness, resp.Cookies())
			require.True(t, sd.PasskeyOwed)
			require.False(t, sd.MFAPassed)
		})
	}
}

// Each sign-in recomputes the answer from its own token: an earlier one that
// proved a factor does not carry over to one that did not.
func TestOIDCCallback_FactorVerifiedIsRecomputedAtEachSignIn(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	setOIDCProfile(t, oh.harness, "factors")
	claims := fakeOIDCClaims{Subject: "re-sub", Email: "re@test.local", EmailVerified: true, Name: "Re"}

	c := claims
	c.AMR = []string{"pwd", "otp"}
	require.True(t, sessionFrom(t, oh.harness, oh.login(t, c).Cookies()).FactorVerified)

	c.AMR = []string{"pwd"}
	require.False(t, sessionFrom(t, oh.harness, oh.login(t, c).Cookies()).FactorVerified)
}

// The setting: a choice setting, written by a session that proved itself
// lately, shown by the dump as the value in force, never read by a machine
// credential.
func TestSettings_OIDCMFAProfile(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	requireWriter(t, admin.WriterStepUp, admin.KeyOIDCMFAProfile)
	p, _ := admin.Policy(admin.KeyOIDCMFAProfile)
	require.True(t, p.SessionRead, "an identity-provider setting is read in a session only")

	sess := adminSession(t, h)
	for _, bad := range []any{nil, 42, true, "", "bogus", "Standard", "entra", "entra-pki-only", "all"} {
		res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{admin.KeyOIDCMFAProfile: bad})
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "%v: %s", bad, body)
		require.Equal(t, "invalid_oidc_mfa_profile", settingsErrorCode(t, body))
	}

	require.NotContains(t, settingsDump(t, sess), admin.KeyOIDCMFAProfile, "an unset profile is not in the dump; the page reads it as none")

	for _, v := range []string{"standard", "factors", "none"} {
		res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{admin.KeyOIDCMFAProfile: v})
		require.Equal(t, http.StatusNoContent, res.StatusCode, "%s: %s", v, body)
		require.Equal(t, auth.OIDCMFAProfile(v), h.adminSvc.OIDCMFAProfile(context.Background()))
		var got string
		require.NoError(t, json.Unmarshal(settingsDump(t, sess)[admin.KeyOIDCMFAProfile], &got))
		require.Equal(t, v, got)
	}
	// The SAML profile is its own setting.
	require.Equal(t, auth.SAMLMFAProfileNone, h.adminSvc.SAMLMFAProfile(context.Background()))

	// A stored value the PATCH refuses is reported as what the reader enforces.
	require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeyOIDCMFAProfile, []byte(`"bogus"`)))
	var got string
	require.NoError(t, json.Unmarshal(settingsDump(t, sess)[admin.KeyOIDCMFAProfile], &got))
	require.Equal(t, "none", got)
}
