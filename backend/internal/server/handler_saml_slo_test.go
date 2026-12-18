package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

const sloForm = "SAMLRequest=x&RelayState=y"

func sloPost(h *harness, hdr map[string]string, cookie string) *http.Response {
	all := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	for k, v := range hdr {
		all[k] = v
	}
	if cookie != "" {
		all["Cookie"] = cookie
	}
	return h.send(newReq(http.MethodPost, "/api/v1/auth/saml/slo", sloForm, all))
}

// Metadata before 1.3.0 advertised a single logout URL that no route served,
// so an identity provider's POST there met the origin check and an
// origin_not_allowed page that blames BASE_URL. It lands on the login page
// instead, with or without SAML loaded.
func TestSAMLSLO_LandsOnTheLoginPage(t *testing.T) {
	headers := map[string]map[string]string{
		"foreign origin":  {"Origin": "https://idp.example"},
		"origin null":     {"Origin": "null"},
		"cross-site only": {"Sec-Fetch-Site": "cross-site"},
	}
	for _, loaded := range []bool{false, true} {
		state := "not configured"
		if loaded {
			state = "loaded"
		}
		for name, hdr := range headers {
			t.Run(state+"/"+name, func(t *testing.T) {
				h, cleanup := newHarness(t)
				defer cleanup()
				if loaded {
					ctx := context.Background()
					require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, "", validSAMLCert, validSAMLKey))
					require.NoError(t, h.adminSvc.SetSAMLMetadataXML(ctx, samlIDPMetadataXML))
					h.srv.InitSAML(ctx)
				}
				res := sloPost(h, hdr, "")
				body := readBody(t, res)
				require.Equal(t, http.StatusSeeOther, res.StatusCode, body)
				require.Equal(t, "/login?error=saml_logout_unsupported", res.Header.Get("Location"))
				require.Empty(t, res.Header.Values("Set-Cookie"))
			})
		}
	}
}

// Single logout is not built (DESIGN). This pins that the landing is not a
// logout CSRF: an unauthenticated cross-site POST must not end anyone's session.
func TestSAMLSLO_EndsNoSession(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	cookie := h.session(t, asStaff)

	res := sloPost(h, map[string]string{"Origin": "https://idp.example"}, cookie)
	res.Body.Close()
	require.Equal(t, http.StatusSeeOther, res.StatusCode)

	res = h.doSession(t, cookie, http.MethodGet, "/api/v1/me", nil)
	body := readBody(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, body)
}
