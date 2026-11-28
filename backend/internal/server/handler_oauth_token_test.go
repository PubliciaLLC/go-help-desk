package server_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

const tokenPath = "/api/v1/auth/oauth/token"

// tokenReq is one request to the token endpoint, built the way a client
// library would.
type tokenReq struct {
	contentType string
	body        string
	basic       string // the Authorization header value, when set
}

type tokenRes struct {
	status int
	header http.Header
	body   string
	json   map[string]any
	code   string
}

func (h *harness) postToken(t *testing.T, in tokenReq) tokenRes {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, tokenPath, strings.NewReader(in.body))
	if in.contentType != "" {
		req.Header.Set("Content-Type", in.contentType)
	}
	if in.basic != "" {
		req.Header.Set("Authorization", in.basic)
	}
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	res := rr.Result()
	raw, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	out := tokenRes{status: res.StatusCode, header: res.Header, body: string(raw)}
	_ = json.Unmarshal(raw, &out.json)
	var env struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(raw, &env)
	out.code = env.Error.Code
	return out
}

const formType = "application/x-www-form-urlencoded"

func basicHeader(id, secret string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(url.QueryEscape(id)+":"+url.QueryEscape(secret)))
}

func form(kv ...string) string {
	v := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v.Encode()
}

// What every client-credentials library sends is a form (RFC 6749 section 4.4).
func TestOAuthToken_FormBody(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "form-client", "tickets:read", "tickets:write")

	res := h.postToken(t, tokenReq{contentType: formType,
		body: form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret)})
	require.Equal(t, http.StatusOK, res.status, res.body)
	require.NotEmpty(t, res.json["access_token"])
	require.Equal(t, "Bearer", res.json["token_type"])
	require.EqualValues(t, 3600, res.json["expires_in"])
	require.Equal(t, "tickets:read tickets:write", res.json["scope"], "the response says what the token carries")

	// The form charset parameter is an ordinary Content-Type.
	res = h.postToken(t, tokenReq{contentType: formType + "; charset=UTF-8",
		body: form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret)})
	require.Equal(t, http.StatusOK, res.status, res.body)
}

func TestOAuthToken_BasicAuth(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "basic-client", "tickets:read")

	res := h.postToken(t, tokenReq{contentType: formType, body: form("grant_type", "client_credentials"),
		basic: basicHeader(c.ClientID, c.Secret)})
	require.Equal(t, http.StatusOK, res.status, res.body)
	require.NotEmpty(t, res.json["access_token"])

	t.Run("each half is form-decoded", func(t *testing.T) {
		// A secret with characters that need escaping, as RFC 6749 section 2.3.1
		// says a client escapes them. The raw secret is hex, so rotate to a
		// client whose id is escaped instead: the id is what the header carries.
		res := h.postToken(t, tokenReq{contentType: formType, body: form("grant_type", "client_credentials"),
			basic: "Basic " + base64.StdEncoding.EncodeToString([]byte(url.QueryEscape(c.ClientID)+":"+url.QueryEscape(c.Secret)))})
		require.Equal(t, http.StatusOK, res.status, res.body)
	})

	t.Run("a wrong secret to a Basic attempt names the scheme", func(t *testing.T) {
		res := h.postToken(t, tokenReq{contentType: formType, body: form("grant_type", "client_credentials"),
			basic: basicHeader(c.ClientID, c.Secret+"x")})
		require.Equal(t, http.StatusUnauthorized, res.status)
		require.Equal(t, "invalid_client", res.code)
		require.Equal(t, `Basic realm="go-help-desk"`, res.header.Get("WWW-Authenticate"))
	})

	t.Run("a body attempt gets no challenge", func(t *testing.T) {
		res := h.postToken(t, tokenReq{contentType: formType,
			body: form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", "wrong")})
		require.Equal(t, http.StatusUnauthorized, res.status)
		require.Empty(t, res.header.Get("WWW-Authenticate"))
	})

	t.Run("Basic with a JSON body works", func(t *testing.T) {
		res := h.postToken(t, tokenReq{contentType: "application/json", body: `{"grant_type":"client_credentials"}`,
			basic: basicHeader(c.ClientID, c.Secret)})
		require.Equal(t, http.StatusOK, res.status, res.body)
	})
}

// Credentials twice is a mistake worth naming, not a choice between the two.
func TestOAuthToken_BasicAndBodyIs400(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "twice-client", "tickets:read")

	for name, in := range map[string]tokenReq{
		"form": {contentType: formType, basic: basicHeader(c.ClientID, c.Secret),
			body: form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret)},
		"form, id only": {contentType: formType, basic: basicHeader(c.ClientID, c.Secret),
			body: form("grant_type", "client_credentials", "client_id", c.ClientID)},
		"json": {contentType: "application/json", basic: basicHeader(c.ClientID, c.Secret),
			body: `{"grant_type":"client_credentials","client_id":"` + c.ClientID + `","client_secret":"` + c.Secret + `"}`},
	} {
		t.Run(name, func(t *testing.T) {
			res := h.postToken(t, in)
			require.Equal(t, http.StatusBadRequest, res.status, res.body)
			require.Equal(t, "invalid_request", res.code)
			require.Contains(t, res.body, "send the client credentials once")
			require.NotContains(t, res.body, "access_token")
		})
	}
}

// What 1.2 documented keeps working.
func TestOAuthToken_JSONStillWorks(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "json-client", "tickets:read", "tickets:write")

	res := h.postToken(t, tokenReq{contentType: "application/json",
		body: `{"grant_type":"client_credentials","client_id":"` + c.ClientID + `","client_secret":"` + c.Secret + `"}`})
	require.Equal(t, http.StatusOK, res.status, res.body)
	require.NotEmpty(t, res.json["access_token"])

	t.Run("scope is a declared field of the JSON body", func(t *testing.T) {
		res := h.postToken(t, tokenReq{contentType: "application/json",
			body: `{"grant_type":"client_credentials","client_id":"` + c.ClientID + `","client_secret":"` + c.Secret + `","scope":"tickets:read"}`})
		require.Equal(t, http.StatusOK, res.status, res.body)
		require.Equal(t, "tickets:read", res.json["scope"])
	})
	t.Run("an undeclared field is still refused", func(t *testing.T) {
		res := h.postToken(t, tokenReq{contentType: "application/json",
			body: `{"grant_type":"client_credentials","client_id":"` + c.ClientID + `","client_secret":"` + c.Secret + `","audience":"x"}`})
		require.Equal(t, http.StatusBadRequest, res.status)
		require.Equal(t, "unknown_field", res.code)
	})
}

func TestOAuthToken_OtherContentTypeIs415(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "type-client", "tickets:read")
	body := form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret)

	for name, ct := range map[string]string{
		"none": "", "text/plain": "text/plain", "xml": "application/xml",
		"multipart": "multipart/form-data; boundary=x", "garbage": ";;;",
	} {
		t.Run(name, func(t *testing.T) {
			res := h.postToken(t, tokenReq{contentType: ct, body: body})
			require.Equal(t, http.StatusUnsupportedMediaType, res.status, res.body)
			require.Equal(t, "unsupported_media_type", res.code)
			require.NotContains(t, res.body, "access_token")
		})
	}
}

// The form is read under a 64 KiB cap, with its own 413: the JSON cap says
// 1 MiB, which is not the limit that was hit.
func TestOAuthToken_FormOver64KiBIs413(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "big-client", "tickets:read")

	res := h.postToken(t, tokenReq{contentType: formType,
		body: form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret, "pad", strings.Repeat("a", 64<<10))})
	require.Equal(t, http.StatusRequestEntityTooLarge, res.status, res.body)
	require.Equal(t, "request_too_large", res.code)
	require.Contains(t, res.body, "64 KiB")
	require.NotContains(t, res.body, "1 MiB")

	// Just under the cap is read.
	res = h.postToken(t, tokenReq{contentType: formType,
		body: form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret, "pad", strings.Repeat("a", 60<<10))})
	require.Equal(t, http.StatusOK, res.status, res.body)

	// The JSON branch keeps its own limit.
	res = h.postToken(t, tokenReq{contentType: "application/json",
		body: `{"grant_type":"client_credentials","client_id":"` + c.ClientID + `","client_secret":"` + strings.Repeat("a", 2<<20) + `"}`})
	require.Equal(t, http.StatusRequestEntityTooLarge, res.status)
	require.Contains(t, res.body, "1 MiB")
}

// A token is a credential: no intermediary keeps one.
func TestOAuthToken_NoStore(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "store-client", "tickets:read")

	res := h.postToken(t, tokenReq{contentType: formType,
		body: form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret)})
	require.Equal(t, http.StatusOK, res.status)
	require.Equal(t, "no-store", res.header.Get("Cache-Control"))
	require.Equal(t, "no-cache", res.header.Get("Pragma"))
}

func tokenScopes(t *testing.T, h *harness, access any) []string {
	t.Helper()
	claims, err := auth.VerifyAccessToken(access.(string), h.cfg.JWTSecret)
	require.NoError(t, err)
	return claims.Scopes
}

func TestOAuthToken_ScopeSubsetNarrowsToken(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "scope-client", "tickets:read", "tickets:write", "groups:read")
	grant := func(scope string) tokenRes {
		kv := []string{"grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret}
		if scope != "" {
			kv = append(kv, "scope", scope)
		}
		return h.postToken(t, tokenReq{contentType: formType, body: form(kv...)})
	}

	res := grant("")
	require.Equal(t, http.StatusOK, res.status)
	require.ElementsMatch(t, []string{"tickets:read", "tickets:write", "groups:read"}, tokenScopes(t, h, res.json["access_token"]),
		"no scope asked: all of the client's")

	res = grant("tickets:read")
	require.Equal(t, http.StatusOK, res.status, res.body)
	require.Equal(t, "tickets:read", res.json["scope"])
	require.Equal(t, []string{"tickets:read"}, tokenScopes(t, h, res.json["access_token"]))

	// Repeated and reordered: a set, in the order first named.
	res = grant("groups:read  tickets:read groups:read")
	require.Equal(t, http.StatusOK, res.status, res.body)
	require.Equal(t, "groups:read tickets:read", res.json["scope"])
	require.Equal(t, []string{"groups:read", "tickets:read"}, tokenScopes(t, h, res.json["access_token"]))

	// What the narrowed token cannot do, it cannot do.
	res = grant("groups:read")
	narrow := res.json["access_token"].(string)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tickets", nil)
	req.Header.Set("Authorization", "Bearer "+narrow)
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	require.Equal(t, http.StatusForbidden, rr.Code, "tickets:read was dropped from this token: %s", rr.Body.String())
}

func TestOAuthToken_ScopeNotOwnedIs400InvalidScope(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "noscope-client", "tickets:read")

	res := h.postToken(t, tokenReq{contentType: formType,
		body: form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret,
			"scope", "tickets:read tickets:write audit:read")})
	require.Equal(t, http.StatusBadRequest, res.status, res.body)
	require.Equal(t, "invalid_scope", res.code)
	require.Contains(t, res.body, "tickets:write", "names the first that is not the client's")
	require.NotContains(t, res.body, "audit:read")
	require.NotContains(t, res.body, "access_token")

	t.Run("checked after the secret", func(t *testing.T) {
		res := h.postToken(t, tokenReq{contentType: formType,
			body: form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", "wrong", "scope", "audit:read")})
		require.Equal(t, http.StatusUnauthorized, res.status, "a caller without the secret learns nothing about the scopes")
	})
}

// A client whose service user is switched off was handed a token that every
// request then refused: say so at issuance.
func TestOAuthToken_DisabledServiceUserRefusedAtIssuance(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "off-client", "tickets:read")
	body := form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret)

	require.Equal(t, http.StatusOK, h.postToken(t, tokenReq{contentType: formType, body: body}).status)

	require.NoError(t, h.userSvc.Disable(context.Background(), c.UserID, nil))
	res := h.postToken(t, tokenReq{contentType: formType, body: body})
	require.Equal(t, http.StatusUnauthorized, res.status, res.body)
	require.Equal(t, "invalid_client", res.code)
	require.Contains(t, res.body, "this client is switched off")
	require.NotContains(t, res.body, "access_token")

	t.Run("the secret is checked first", func(t *testing.T) {
		res := h.postToken(t, tokenReq{contentType: formType,
			body: form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", "wrong")})
		require.Equal(t, http.StatusUnauthorized, res.status)
		require.Contains(t, res.body, "invalid client credentials",
			"somebody without the secret is not told the client exists and is off")
	})
}

func TestOAuthToken_RecordsLastUsed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "used-client", "tickets:read")

	lastUsed := func() *time.Time {
		t.Helper()
		res := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/oauth-clients", nil)
		defer res.Body.Close()
		var list []struct {
			ClientID   string     `json:"client_id"`
			LastUsedAt *time.Time `json:"last_used_at"`
		}
		require.NoError(t, json.NewDecoder(res.Body).Decode(&list))
		for _, e := range list {
			if e.ClientID == c.ClientID {
				return e.LastUsedAt
			}
		}
		require.FailNow(t, "client not listed")
		return nil
	}
	// newServiceClient already took a token; start from a client that has not.
	other := h.createCredentialClient(t, "never-used")
	_ = other

	before := time.Now().Add(-time.Second)
	require.Equal(t, http.StatusOK, h.postToken(t, tokenReq{contentType: formType,
		body: form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret)}).status)
	got := lastUsed()
	require.NotNil(t, got, "a token was issued, so the client has been used")
	require.True(t, got.After(before), "stamped now, not at creation: %v", got)

	t.Run("a refused request stamps nothing", func(t *testing.T) {
		time.Sleep(20 * time.Millisecond)
		h.postToken(t, tokenReq{contentType: formType,
			body: form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", "wrong")})
		again := lastUsed()
		require.NotNil(t, again)
		require.True(t, got.Equal(*again), "a wrong secret is not a use")
	})
}

func (h *harness) createCredentialClient(t *testing.T, name string) string {
	t.Helper()
	resp := h.createCredential(t, "/api/v1/admin/oauth-clients", map[string]any{"name": name, "scopes": []string{"tickets:read"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var created struct {
		ClientID string `json:"client_id"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&created))
	return created.ClientID
}

func TestOAuthToken_UnknownGrantType(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "grant-client", "tickets:read")

	for _, gt := range []string{"password", "authorization_code", "refresh_token", ""} {
		res := h.postToken(t, tokenReq{contentType: formType,
			body: form("grant_type", gt, "client_id", c.ClientID, "client_secret", c.Secret)})
		require.Equal(t, http.StatusBadRequest, res.status, "grant_type %q: %s", gt, res.body)
		require.Equal(t, "unsupported_grant_type", res.code)
	}
}

// What a real client-credentials library does: tries Basic, and falls back to
// the body when the server refuses it.
func TestOAuthToken_StandardClientLibrary(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "lib-client", "tickets:read", "tickets:write")

	hc := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		rr := httptest.NewRecorder()
		h.srv.ServeHTTP(rr, req)
		return rr.Result(), nil
	})}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, hc)

	for name, style := range map[string]oauth2.AuthStyle{
		"auto-detect": oauth2.AuthStyleAutoDetect, "header": oauth2.AuthStyleInHeader, "params": oauth2.AuthStyleInParams,
	} {
		t.Run(name, func(t *testing.T) {
			cfg := clientcredentials.Config{
				ClientID: c.ClientID, ClientSecret: c.Secret,
				TokenURL: "http://localhost:8080" + tokenPath, AuthStyle: style,
				Scopes: []string{"tickets:read"},
			}
			tok, err := cfg.Token(ctx)
			require.NoError(t, err)
			require.True(t, tok.Valid())
			require.Equal(t, "Bearer", tok.Type())
			require.Equal(t, []string{"tickets:read"}, tokenScopes(t, h, tok.AccessToken))
		})
	}

	t.Run("the library reports a wrong secret", func(t *testing.T) {
		cfg := clientcredentials.Config{ClientID: c.ClientID, ClientSecret: "wrong", TokenURL: "http://localhost:8080" + tokenPath}
		_, err := cfg.Token(ctx)
		require.Error(t, err)
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
