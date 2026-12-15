package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// #538. A SAML sign-in counts as having proved a factor when the administrator
// chose a provider profile that recognises the AuthnContextClassRef of every
// AuthnStatement in the signed assertion. These tests run real signed
// assertions through the ACS and read the session the browser is left holding.

const (
	acNS          = "urn:oasis:names:tc:SAML:2.0:ac:classes:"
	acTwoFactor   = acNS + "MobileTwoFactorContract"
	acPasswordPT  = acNS + "PasswordProtectedTransport"
	acPassword    = acNS + "Password"
	acUnspecified = acNS + "unspecified"
	acTimeSync    = acNS + "TimeSyncToken"
	acSmartcard   = acNS + "SmartcardPKI"
)

// classRefMaker is the library's assertion maker with the AuthnContextClassRef
// of each AuthnStatement replaced: one statement per entry, and an empty entry
// is a statement that carries no class at all.
type classRefMaker struct{ refs []string }

func (m classRefMaker) MakeAssertion(req *saml.IdpAuthnRequest, s *saml.Session) error {
	if err := (saml.DefaultAssertionMaker{}).MakeAssertion(req, s); err != nil {
		return err
	}
	base := req.Assertion.AuthnStatements[0]
	req.Assertion.AuthnStatements = nil
	for _, ref := range m.refs {
		st := base
		st.AuthnContext = saml.AuthnContext{}
		if ref != "" {
			st.AuthnContext.AuthnContextClassRef = &saml.AuthnContextClassRef{Value: ref}
		}
		req.Assertion.AuthnStatements = append(req.Assertion.AuthnStatements, st)
	}
	return nil
}

// sendsClassRefs makes every assertion the provider signs from now on carry
// these classes, one AuthnStatement each.
func (f *fakeIdP) sendsClassRefs(refs ...string) { f.idp.AssertionMaker = classRefMaker{refs} }

// assertionMaker is what every signing helper builds its assertion with: the
// library's own, unless the test said which classes the provider sends.
func (f *fakeIdP) assertionMaker() saml.AssertionMaker {
	if f.idp.AssertionMaker != nil {
		return f.idp.AssertionMaker
	}
	return saml.DefaultAssertionMaker{}
}

func enrollTOTPFor(t *testing.T, h *harness, id uuid.UUID) {
	t.Helper()
	enrollMFA(t, context.Background(), h.userStore, id)
}

func addKeyFor(t *testing.T, h *harness, id uuid.UUID) { addKey(t, h, id) }

func setSAMLProfile(t *testing.T, h *harness, p string) {
	t.Helper()
	require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeySAMLMFAProfile, []byte(`"`+p+`"`)))
}

func TestSAMLSignIn_FactorVerifiedFollowsTheProfileAndTheClassReference(t *testing.T) {
	cases := []struct {
		name    string
		profile string
		refs    []string
		attrs   []saml.Attribute
		want    bool
	}{
		{"none: an MFA class is not read", "none", []string{acTwoFactor}, nil, false},
		{"none is what an instance that never chose has", "", []string{acTwoFactor}, nil, false},
		{"standard: MobileTwoFactorContract", "standard", []string{acTwoFactor}, nil, true},
		{"standard: REFEDS MFA", "standard", []string{"https://refeds.org/profile/mfa"}, nil, true},
		{"standard: padded with whitespace", "standard", []string{"\n  " + acTwoFactor + "  \n"}, nil, true},
		{"standard: the library's default class", "standard", []string{acPasswordPT}, nil, false},
		{"standard: unspecified (Keycloak after a real OTP)", "standard", []string{acUnspecified}, nil, false},
		{"standard: Password", "standard", []string{acPassword}, nil, false},
		{"standard: TimeSyncToken is Entra's", "standard", []string{acTimeSync}, nil, false},
		{"standard: SmartcardPKI is Entra's", "standard", []string{acSmartcard}, nil, false},
		{"standard: one strong statement and one weak", "standard", []string{acTwoFactor, acPassword}, nil, false},
		{"standard: one strong statement and one with no class", "standard", []string{acTwoFactor, ""}, nil, false},
		{"entra: TimeSyncToken", "entra", []string{acTimeSync}, nil, true},
		{"entra: SmartcardPKI", "entra", []string{acSmartcard}, nil, true},
		{"entra: MobileTwoFactorContract", "entra", []string{acTwoFactor}, nil, true},
		{"entra: Password", "entra", []string{acPassword}, nil, false},
		{"entra-pki-only: SmartcardPKI", "entra-pki-only", []string{acSmartcard}, nil, true},
		{"entra-pki-only: TimeSyncToken", "entra-pki-only", []string{acTimeSync}, nil, false},
		// The Entra attribute path is as it was, whatever the profile and the class.
		{"the Entra attribute alone, profile none", "none", []string{acPasswordPT}, samlAttrs(ssoMultiple), true},
		{"the Entra attribute beside a Password class", "standard", []string{acPassword}, samlAttrs(ssoMultiple), true},
		// A provider's own attribute under the carrier's name is not believed.
		{"a forged carrier attribute", "entra", []string{acPassword},
			[]saml.Attribute{{Name: auth.SAMLAuthnContextAttr, Values: []saml.AttributeValue{{Type: "xs:string", Value: acTwoFactor}}}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			idp := samlIdPFor(t, h)
			idp.sendsClassRefs(tc.refs...)
			if tc.profile != "" {
				setSAMLProfile(t, h, tc.profile)
			}

			res := samlComplete(t, h, idp, "sso@test.local", tc.attrs)
			require.Equal(t, http.StatusSeeOther, res.StatusCode)
			sd := sessionFrom(t, h, appCookies(res))
			require.True(t, sd.MFAPassed, "a SAML sign-in counts as MFA for access, whatever the assertion says")
			require.Equal(t, tc.want, sd.FactorVerified)
		})
	}
}

// A class reference proves a factor, never a passkey: a passkey-required role
// still owes a key, and only a TOTP-only account is spared the code before it
// registers one.
func TestSAMLComplete_PasskeyRequired_AClassReferenceNeverMakesAPasskey(t *testing.T) {
	cases := []struct {
		name         string
		profile      string
		class        string
		prepare      func(t *testing.T, h *harness, id uuid.UUID)
		wantLocation string
	}{
		{"no factor, MFA class: register a key", "standard", acTwoFactor, nil, "/login?sso_step=passkey_enroll"},
		{"SmartcardPKI under entra is a factor, not a passkey", "entra", acSmartcard, nil, "/login?sso_step=passkey_enroll"},
		{"an authenticator account, MFA class: no code first", "standard", acTwoFactor, enrollTOTPFor, "/login?sso_step=passkey_enroll"},
		{"an authenticator account, profile none: the code first", "none", acTwoFactor, enrollTOTPFor, "/login?sso_step=verify_then_passkey_enroll"},
		{"a registered key is still used", "standard", acTwoFactor, addKeyFor, "/login?sso_step=passkey"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			idp := samlIdPFor(t, h)

			// The first sign-in provisions the account.
			first := samlComplete(t, h, idp, "sso@test.local", nil)
			require.Equal(t, "/", first.Header.Get("Location"))
			u, ok := findUser(t, h, "sso@test.local")
			require.True(t, ok)
			if tc.prepare != nil {
				tc.prepare(t, h, u.ID)
			}
			requirePasskeysFor(t, h, "user")
			setSAMLProfile(t, h, tc.profile)
			idp.sendsClassRefs(tc.class)

			res := samlComplete(t, h, idp, "sso@test.local", nil)
			require.Equal(t, http.StatusSeeOther, res.StatusCode)
			require.Equal(t, tc.wantLocation, res.Header.Get("Location"))
			sd := sessionFrom(t, h, appCookies(res))
			require.True(t, sd.PasskeyOwed)
			require.False(t, sd.MFAPassed)
		})
	}
}

// Re-authentication recomputes the answer from the fresh assertion: an earlier
// sign-in that proved a factor does not carry over to one that did not.
func TestSAMLReauth_FactorVerifiedIsRecomputed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	idp := samlIdPFor(t, h)
	setSAMLProfile(t, h, "standard")

	idp.sendsClassRefs(acTwoFactor)
	_, res := samlRoundTrip(t, h, idp, "", time.Now().Add(-time.Hour), nil)
	first := appCookies(res)
	require.True(t, sessionFrom(t, h, first).FactorVerified)

	idp.sendsClassRefs(acPasswordPT)
	_, res = samlRoundTrip(t, h, idp, "?reauth=1", time.Now().Add(-30*time.Second), first)
	require.Equal(t, "/", res.Header.Get("Location"))
	require.False(t, sessionFrom(t, h, appCookies(res)).FactorVerified)
}

// The setting: a choice setting, written by a session that proved itself
// lately, shown by the dump as the value in force, never read by a machine
// credential.
func TestSettings_SAMLMFAProfile(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	requireWriter(t, admin.WriterStepUp, admin.KeySAMLMFAProfile)
	p, _ := admin.Policy(admin.KeySAMLMFAProfile)
	require.True(t, p.SessionRead, "an identity-provider setting is read in a session only")

	sess := adminSession(t, h)
	for _, bad := range []any{nil, 42, true, "", "bogus", "Standard", "entra-pki", "both"} {
		res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{admin.KeySAMLMFAProfile: bad})
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "%v: %s", bad, body)
		require.Equal(t, "invalid_saml_mfa_profile", settingsErrorCode(t, body))
	}

	require.NotContains(t, settingsDump(t, sess), admin.KeySAMLMFAProfile, "an unset profile is not in the dump; the page reads it as none")

	for _, v := range []string{"standard", "entra", "entra-pki-only", "none"} {
		res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{admin.KeySAMLMFAProfile: v})
		require.Equal(t, http.StatusNoContent, res.StatusCode, "%s: %s", v, body)
		require.Equal(t, auth.SAMLMFAProfile(v), h.adminSvc.SAMLMFAProfile(context.Background()))
		var got string
		require.NoError(t, json.Unmarshal(settingsDump(t, sess)[admin.KeySAMLMFAProfile], &got))
		require.Equal(t, v, got)
	}

	// A stored value the PATCH refuses is reported as what the reader enforces.
	require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeySAMLMFAProfile, []byte(`"bogus"`)))
	var got string
	require.NoError(t, json.Unmarshal(settingsDump(t, sess)[admin.KeySAMLMFAProfile], &got))
	require.Equal(t, "none", got)
}
