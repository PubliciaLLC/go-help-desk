package server_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// A settings change is one SetMany: all keys or none (the atomicity itself is
// tested against adminstore). These pin that the three routes use it.

var errSettingsFault = errors.New("settings store fault")

// noSingleSet fails every one-key write. The SAML SP pair has its own method.
type noSingleSet struct{ *adminstore.Store }

func (noSingleSet) Set(context.Context, string, []byte) error { return errSettingsFault }

// noSetMany fails the many-key write.
type noSetMany struct{ *adminstore.Store }

func (noSetMany) SetMany(context.Context, map[string][]byte, *audit.Entry) error {
	return errSettingsFault
}

func TestSettingsSaves_UseOneWrite(t *testing.T) {
	idp := newFakeSAMLIdP(t)
	cases := []struct {
		name, method, path string
		body               map[string]any
		want               int
		// keys are what the request writes.
		keys []string
	}{
		{
			name: "PATCH settings", method: http.MethodPatch, path: "/api/v1/admin/settings",
			body: map[string]any{"site_name": "Atomic", "reopen_window_days": 11},
			want: http.StatusNoContent,
			keys: []string{admin.KeySiteName, admin.KeyReopenWindowDays},
		},
		{
			name: "PUT oidc", method: http.MethodPut, path: "/api/v1/admin/oidc",
			body: map[string]any{"enabled": false, "issuer_url": "https://idp.example.com", "client_id": "atomic", "client_secret": "atomic-secret"},
			want: http.StatusOK,
			keys: []string{admin.KeyOIDCEnabled, admin.KeyOIDCIssuerURL, admin.KeyOIDCClientID, admin.KeyOIDCClientSecret, admin.KeyOIDCRedirectURL},
		},
		{
			name: "PUT saml", method: http.MethodPut, path: "/api/v1/admin/saml",
			body: map[string]any{"metadata_url": idp.URL, "cert_pem": validSAMLCert, "key_pem": validSAMLKey},
			want: http.StatusNoContent,
			keys: []string{admin.KeySAMLMetadataURL, admin.KeySAMLMetadataXML, admin.KeySAMLCertPEM, admin.KeySAMLKeyPEM},
		},
	}
	for _, tc := range cases {
		for _, fail := range []bool{false, true} {
			name := tc.name + "/single writes fail"
			if fail {
				name = tc.name + "/the one write fails"
			}
			t.Run(name, func(t *testing.T) {
				h, cleanup := newHarness(t)
				defer cleanup()
				sess := signInAsAdmin(t, h)
				store := adminstore.New(h.q).WithKey(harnessAtRestKey(t))
				read := func() map[string]string {
					out := map[string]string{}
					for _, k := range tc.keys {
						v, err := store.Get(context.Background(), k)
						if errors.Is(err, admin.ErrSettingNotFound) {
							continue
						}
						require.NoError(t, err)
						out[k] = string(v)
					}
					return out
				}
				before := read()
				if fail {
					h.srv.SetAdminServiceForTest(admin.NewService(noSetMany{store}))
				} else {
					h.srv.SetAdminServiceForTest(admin.NewService(noSingleSet{store}))
				}

				res, body := sess.send(t, tc.method, tc.path, tc.body)

				if fail {
					require.Equal(t, http.StatusInternalServerError, res.StatusCode, "body: %s", body)
					require.Equal(t, before, read(), "nothing stored may change")
					return
				}
				require.Equal(t, tc.want, res.StatusCode, "body: %s", body)
				require.NotEqual(t, before, read())
			})
		}
	}
}
