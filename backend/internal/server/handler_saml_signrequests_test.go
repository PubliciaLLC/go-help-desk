package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// saml_sign_requests: off without a row, applied by the save itself, refused
// with a key that cannot sign, and never turned off again.
func TestSettings_SAMLSignRequests(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	requireWriter(t, admin.WriterStepUp, admin.KeySAMLSignRequests)
	ctx := context.Background()
	idp := unsignedSAMLIdPFor(t, h)
	sess := adminSession(t, h)
	patch := func(v any) int {
		res, _ := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{admin.KeySAMLSignRequests: v})
		return res.StatusCode
	}
	signed := func(path string) bool {
		res := h.rawGet(t, path, nil)
		res.Body.Close()
		u, err := url.Parse(res.Header.Get("Location"))
		require.NoError(t, err)
		return u.Query().Get("Signature") != ""
	}

	unsignedWarning := func() bool {
		_, body := sess.send(t, http.MethodGet, "/api/v1/admin/security-warnings", nil)
		var w struct {
			Unsigned bool `json:"saml_requests_unsigned"`
		}
		require.NoError(t, json.Unmarshal(body, &w))
		return w.Unsigned
	}

	require.False(t, signed("/api/v1/auth/saml/login"), "off by default")
	require.True(t, unsignedWarning())
	require.Equal(t, http.StatusBadRequest, patch("true"))
	require.Equal(t, http.StatusNoContent, patch(false), "off already: accepted, nothing written")
	require.Equal(t, http.StatusBadRequest, patch(true), "an ECDSA key cannot sign requests")
	on, err := h.adminSvc.ReadSAMLSignRequests(ctx)
	require.NoError(t, err)
	require.False(t, on, "a refused save stores nothing")

	certPEM, keyPEM, err := auth.GenerateSPCertificate("localhost", time.Now())
	require.NoError(t, err)
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, idp.srv.URL, certPEM, keyPEM))
	h.srv.InitSAML(ctx)
	require.Equal(t, http.StatusNoContent, patch(true))
	require.True(t, signed("/api/v1/auth/saml/login"))
	require.True(t, signed("/api/v1/auth/saml/login?reauth=1"))
	require.False(t, unsignedWarning())

	// A whole sign-in still works, and a pair that cannot sign is refused.
	_, res := samlRoundTrip(t, h, idp, "", time.Now(), nil)
	require.Equal(t, "/", res.Header.Get("Location"))
	r2, body := sess.send(t, http.MethodPut, "/api/v1/admin/saml", map[string]any{"cert_pem": validSAMLCert, "key_pem": validSAMLKey})
	require.Equal(t, http.StatusBadRequest, r2.StatusCode, "%s", body)

	require.Equal(t, http.StatusConflict, patch(false), "on is for good")
	require.True(t, signed("/api/v1/auth/saml/login"))
}

// SAML confirms who somebody is only while requests are signed and an
// administrator has said the provider requires it, whatever else the account has. /me and the sign-in itself must agree. The administrator's
// way in is a password (server unlock), and then turning signing on.
func TestSAMLReauth_OnlyWhenSignedAndConfirmed(t *testing.T) {
	for name, tc := range map[string]struct {
		idp  func(*testing.T, *harness) *fakeIdP
		want bool
	}{
		"unsigned":              {unsignedSAMLIdPFor, false},
		"signed, not confirmed": {samlIdPFor, false},
		"signed and confirmed":  {confirmedSAMLIdPFor, true},
	} {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			idp := tc.idp(t, h)
			first := samlSignedIn(t, h, idp)

			me := h.rawGet(t, "/api/v1/me", first)
			var view map[string]any
			require.NoError(t, json.NewDecoder(me.Body).Decode(&view))
			me.Body.Close()
			require.Equal(t, tc.want, reauthSSO(view) == "saml")

			_, res := samlRoundTrip(t, h, idp, "?reauth=1", time.Now(), first)
			require.Equal(t, "/", res.Header.Get("Location"), "it still signs in")
			require.Equal(t, tc.want, !sessionFrom(t, h, appCookies(res)).ProvedAt.IsZero())
		})
	}
}

func TestSetup_SignsSAMLRequests(t *testing.T) {
	h, db, cleanup := newBareHarnessMode(t, true, func(*config.Config) {})
	defer cleanup()
	require.Empty(t, settingRow(t, db, admin.KeySAMLSignRequests), "no row, as after an upgrade, is off")
	runSetup(t, h)
	require.Equal(t, "true", settingRow(t, db, admin.KeySAMLSignRequests))
}

// The administrator's word is about one provider: step-up protected, audited,
// refused while requests are unsigned, and void once the provider changes.
func TestSAML_ProviderRequiresSigned(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)
	put := func(body map[string]any) int {
		res, _ := sess.send(t, http.MethodPut, "/api/v1/admin/saml", body)
		return res.StatusCode
	}
	state := func() (confirmed, warned bool) {
		_, b := sess.send(t, http.MethodGet, "/api/v1/admin/saml", nil)
		var c struct {
			V bool `json:"idp_requires_signed"`
		}
		require.NoError(t, json.Unmarshal(b, &c))
		_, b = sess.send(t, http.MethodGet, "/api/v1/admin/security-warnings", nil)
		var w struct {
			V bool `json:"saml_signed_unconfirmed"`
		}
		require.NoError(t, json.Unmarshal(b, &w))
		return c.V, w.V
	}
	check := func(wantConfirmed, wantWarned bool, msg string) {
		t.Helper()
		confirmed, warned := state()
		require.Equal(t, []bool{wantConfirmed, wantWarned}, []bool{confirmed, warned}, msg)
	}
	yes := map[string]any{"idp_requires_signed": true}

	unsignedSAMLIdPFor(t, h)
	require.Equal(t, http.StatusConflict, put(yes))
	check(false, false, "unsigned has its own warning")

	samlIdPFor(t, h)
	check(false, true, "signed, nothing said")
	stale := h.sessionFor(t, h.adminID, user.RoleAdmin) // no recent proof
	r, body := stale.send(t, http.MethodPut, "/api/v1/admin/saml", yes)
	require.Equal(t, http.StatusForbidden, r.StatusCode, "%s", body)
	require.Equal(t, "reauth_required", bodyErrorCode(string(body)))
	require.Equal(t, http.StatusBadRequest, put(map[string]any{"idp_requires_signed": true, "metadata_url": "https://x.test"}))
	require.Equal(t, http.StatusNoContent, put(yes))
	check(true, false, "confirmed")
	entity := uuid.NewSHA1(uuid.NameSpaceOID, []byte("setting:"+admin.KeySAMLSignedRequired))
	require.Len(t, h.entriesFor(t, "setting", entity), 1)

	h.srv.InitSAML(ctx)
	check(true, false, "a reload of the same provider keeps it")
	samlIdPFor(t, h) // another address, so another provider
	check(false, true, "another provider has to be confirmed again")

	require.Equal(t, http.StatusNoContent, put(yes))
	require.Equal(t, http.StatusNoContent, put(map[string]any{"idp_requires_signed": false}))
	check(false, true, "withdrawn")
}
