package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// A NUL in any string of a settings PATCH, a list element included, is a 400
// that names the key and writes nothing. The column is jsonb, which cannot hold
// the character: 1.2 and the Beta answered 500, and the keys before the bad one
// were already written. Secret keys are refused the same way.
func TestUpdateSettings_ANULInAnyStringIsRefusedWhole(t *testing.T) {
	cases := []struct {
		name string
		body map[string]any
		key  string
	}{
		{"site name", map[string]any{"site_name": "x\x00y"}, "site_name"},
		{"allowed domain list element", map[string]any{"allowed_email_domains": []string{"a.test", "x\x00y"}}, "allowed_email_domains"},
		{"reopen target status name", map[string]any{"reopen_target_status_name": "x\x00y"}, "reopen_target_status_name"},
		{"OIDC issuer URL", map[string]any{"oidc_issuer_url": "https://x\x00y"}, "oidc_issuer_url"},
		{"SAML certificate PEM", map[string]any{"saml_cert_pem": "x\x00y"}, "saml_cert_pem"},
		{"reputation key (secret)", map[string]any{"attachment_reputation_virustotal_key": "x\x00y"}, "attachment_reputation_virustotal_key"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			sess := signInAsAdmin(t, h)
			logs := captureSignInLog(t)

			res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", c.body)

			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
			var got struct {
				Error struct{ Code, Message string }
			}
			require.NoError(t, json.Unmarshal(body, &got))
			require.Equal(t, "bad_request", got.Error.Code)
			require.Contains(t, got.Error.Message, c.key)
			require.Contains(t, got.Error.Message, "must not contain a NUL character")
			require.NotContains(t, logs.String(), "level=ERROR")
		})
	}
}

// The keys written before a refused one stay unwritten: a request that holds a
// NUL changes nothing, the valid keys beside it included.
func TestUpdateSettings_ANULRefusesTheWholeBodyAndWritesNoKey(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := signInAsAdmin(t, h)
	ctx := context.Background()
	res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"ticket_prefix": "OLD"})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	res, body = sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"ticket_prefix": "ABC",
		"site_name":     "x\x00y",
	})

	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
	after, err := h.adminSvc.GetString(ctx, admin.KeyTicketPrefix)
	require.NoError(t, err)
	require.Equal(t, "OLD", after, "the valid key beside a refused one must not be written")
}

// PUT /admin/oidc refuses a NUL in its issuer, client id or secret before it
// saves anything. Disabled, so no discovery is attempted.
func TestSaveOIDCConfig_ANULIsRefusedAndNothingIsSaved(t *testing.T) {
	for _, field := range []string{"issuer_url", "client_id", "client_secret"} {
		t.Run(field, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			sess := signInAsAdmin(t, h)
			ctx := context.Background()
			before := oidcSettings(t, h.adminSvc, ctx)
			logs := captureSignInLog(t)

			form := map[string]any{"enabled": false, "issuer_url": "https://idp.test", "client_id": "cid", "client_secret": ""}
			form[field] = "x\x00y"
			res, body := sess.send(t, http.MethodPut, "/api/v1/admin/oidc", form)

			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
			require.Contains(t, string(body), "bad_request")
			require.Equal(t, before, oidcSettings(t, h.adminSvc, ctx), "a refused form must save nothing")
			require.NotContains(t, logs.String(), "level=ERROR")
		})
	}
}

// A value jsonb cannot hold, though it has no NUL: a raw byte that is not UTF-8,
// or a lone surrogate escape. The decoder replaces both with U+FFFD before the
// NUL check sees them, and the handler writes the raw bytes, so each one was a
// 500 with an ERROR line, and the keys before it were already written. Each is
// a 400 that names the key, and nothing is written.
func TestUpdateSettings_AnUnstorableTextIsRefusedWhole(t *testing.T) {
	keys := []string{
		"site_name", "site_short_name", "oidc_issuer_url", "oidc_client_id",
		"oidc_redirect_url", "reopen_target_status_name", "saml_cert_pem", "allowed_email_domains",
	}
	probes := map[string]string{
		"raw invalid UTF-8 byte": "a\xffb",
		"lone surrogate escape":  `a\ud800b`,
	}
	for probeName, probe := range probes {
		for _, key := range keys {
			t.Run(probeName+"/"+key, func(t *testing.T) {
				h, cleanup := newHarness(t)
				defer cleanup()
				sess := signInAsAdmin(t, h)
				ctx := context.Background()
				res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"ticket_prefix": "OLD"})
				require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
				logs := captureSignInLog(t)

				raw := `{"ticket_prefix":"ABC","` + key + `":"` + probe + `"}`
				res, body = sendRawPatch(t, sess, "/api/v1/admin/settings", raw)

				require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
				require.Contains(t, string(body), "bad_request")
				require.Contains(t, string(body), key)
				require.NotContains(t, logs.String(), "level=ERROR")
				after, err := h.adminSvc.GetString(ctx, admin.KeyTicketPrefix)
				require.NoError(t, err)
				require.Equal(t, "OLD", after, "a refused body must write no key, the valid one beside it included")
			})
		}
	}
}

// sendRawPatch sends body as the request's bytes, which the JSON encoder in
// session.send cannot do: the probes need bytes that are not valid UTF-8.
func sendRawPatch(t *testing.T, s *session, path, body string) (*http.Response, []byte) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPatch, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for _, c := range s.jar {
		req.AddCookie(c)
	}
	rr := httptest.NewRecorder()
	s.h.srv.ServeHTTP(rr, req)
	res := rr.Result()
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	return res, b
}
