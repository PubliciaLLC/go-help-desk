package server_test

import (
	"context"
	"database/sql"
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
	query       string // the URL's query string, when set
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
	target := tokenPath
	if in.query != "" {
		target += "?" + in.query
	}
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(in.body))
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

// basicRaw is a Basic header over halves that are already in the form the
// client put on the wire (percent-escaped, or not valid escaping at all).
func basicRaw(id, secret string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(id+":"+secret))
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

	t.Run("a Basic header whose halves are not both there is a 401 with the challenge", func(t *testing.T) {
		good := form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret)
		for name, hdr := range map[string]string{
			"not base64":                         "Basic !!!not-base64!!!",
			"no colon":                           "Basic " + base64.StdEncoding.EncodeToString([]byte("justanid")),
			"empty":                              "Basic ",
			"a bad percent-escape in the id":     basicRaw("%zz", c.Secret),
			"a bad percent-escape in the secret": basicRaw(url.QueryEscape(c.ClientID), "x%"),
		} {
			t.Run(name, func(t *testing.T) {
				// Even with valid credentials in the body: the client chose to
				// authenticate with Basic, and what it sent is not readable.
				for _, body := range []string{form("grant_type", "client_credentials"), good} {
					res := h.postToken(t, tokenReq{contentType: formType, body: body, basic: hdr})
					require.Equal(t, http.StatusUnauthorized, res.status, res.body)
					require.Equal(t, "invalid_client", res.code)
					require.Equal(t, `Basic realm="go-help-desk"`, res.header.Get("WWW-Authenticate"))
					require.NotContains(t, res.body, "access_token")
				}
			})
		}
	})
}

// RFC 6749 section 2.3.1: the id and the secret are form-encoded before they
// are joined, so a client whose id or secret holds a colon, a plus or a percent
// sign must be decoded back, and the decoding has to be what finds the client.
// Ids and secrets the server makes are hex, which QueryEscape leaves alone, so
// the client is given an id and a secret that need the encoding.
func TestOAuthToken_BasicHalvesAreFormDecoded(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "escaped-client", "tickets:read")
	const id, secret = "app:one+two%three four", "s3:cr+et%41 x/y"
	_, err := h.tx.ExecContext(context.Background(),
		`UPDATE oauth_clients SET client_id = $1, hashed_secret = $2 WHERE id = $3`, id, auth.HashToken(secret), c.ID)
	require.NoError(t, err)
	grant := form("grant_type", "client_credentials")

	// What x/oauth2 and every RFC-following client puts in the header.
	require.Equal(t, "app%3Aone%2Btwo%25three+four", url.QueryEscape(id), "the fixture needs every kind of escape")
	res := h.postToken(t, tokenReq{contentType: formType, body: grant, basic: basicHeader(id, secret)})
	require.Equal(t, http.StatusOK, res.status, res.body)
	require.NotEmpty(t, res.json["access_token"])

	t.Run("the raw halves are not the client", func(t *testing.T) {
		// What a server that did not decode would have looked up.
		res := h.postToken(t, tokenReq{contentType: formType, body: grant,
			basic: basicRaw(id, secret)})
		require.Equal(t, http.StatusUnauthorized, res.status, "a literal colon in the id is the separator")
		res = h.postToken(t, tokenReq{contentType: formType, body: grant,
			basic: basicRaw(url.QueryEscape(id), url.QueryEscape(secret)+"x")})
		require.Equal(t, http.StatusUnauthorized, res.status)
	})

	t.Run("the body is not decoded a second time", func(t *testing.T) {
		res := h.postToken(t, tokenReq{contentType: formType,
			body: form("grant_type", "client_credentials", "client_id", id, "client_secret", secret)})
		require.Equal(t, http.StatusOK, res.status, res.body)
	})
}

// On a form, Basic is the client's authentication, and a second copy of it in
// the body is either redundant or in conflict.
func TestOAuthToken_BasicAndFormBody(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "twice-client", "tickets:read")
	other := h.newServiceClient(t, "other-client", "tickets:read")
	basic := basicHeader(c.ClientID, c.Secret)

	for name, body := range map[string]string{
		"a secret in the body":                form("grant_type", "client_credentials", "client_secret", c.Secret),
		"the same secret and id in the body":  form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret),
		"another client's secret in the body": form("grant_type", "client_credentials", "client_secret", other.Secret),
		"a different client_id in the body":   form("grant_type", "client_credentials", "client_id", other.ClientID),
		"a different client_id with a secret": form("grant_type", "client_credentials", "client_id", other.ClientID, "client_secret", other.Secret),
	} {
		t.Run(name+" is 400", func(t *testing.T) {
			res := h.postToken(t, tokenReq{contentType: formType, basic: basic, body: body})
			require.Equal(t, http.StatusBadRequest, res.status, res.body)
			require.Equal(t, "invalid_request", res.code)
			require.NotContains(t, res.body, "access_token")
			require.Empty(t, res.header.Get("WWW-Authenticate"), "a 400 is not a challenge")
		})
	}

	t.Run("a client_id that differs only in case is 400", func(t *testing.T) {
		// The server's client ids are 16 random hex digits, and ToUpper leaves a
		// string of digits alone: with an all-digit id the body would name the
		// real client and be accepted. So this client gets a fixed id with
		// letters in it, and the case variant is always a different string.
		const id = "0123456789abcdef"
		cc := h.newServiceClient(t, "case-client", "tickets:read")
		_, err := h.tx.ExecContext(context.Background(), `UPDATE oauth_clients SET client_id = $1 WHERE id = $2`, id, cc.ID)
		require.NoError(t, err)
		res := h.postToken(t, tokenReq{contentType: formType, basic: basicHeader(id, cc.Secret),
			body: form("grant_type", "client_credentials", "client_id", strings.ToUpper(id))})
		require.Equal(t, http.StatusBadRequest, res.status, res.body)
		require.Equal(t, "invalid_request", res.code)
		require.NotContains(t, res.body, "access_token")
		require.Empty(t, res.header.Get("WWW-Authenticate"), "a 400 is not a challenge")
	})

	t.Run("a client_id in the body that matches Basic's is accepted", func(t *testing.T) {
		// Some clients send it as well as the header; it adds nothing and
		// conflicts with nothing. It is a credential-free field.
		res := h.postToken(t, tokenReq{contentType: formType, basic: basic,
			body: form("grant_type", "client_credentials", "client_id", c.ClientID)})
		require.Equal(t, http.StatusOK, res.status, res.body)
		require.NotEmpty(t, res.json["access_token"])
	})
	t.Run("a matching client_id is not a way to authenticate without the secret", func(t *testing.T) {
		res := h.postToken(t, tokenReq{contentType: formType, basic: basicHeader(c.ClientID, "wrong"),
			body: form("grant_type", "client_credentials", "client_id", c.ClientID)})
		require.Equal(t, http.StatusUnauthorized, res.status, res.body)
		require.Equal(t, `Basic realm="go-help-desk"`, res.header.Get("WWW-Authenticate"))
	})
	t.Run("a matching client_id is compared after decoding", func(t *testing.T) {
		const id, secret = "app:one", "s3cret"
		_, err := h.tx.ExecContext(context.Background(),
			`UPDATE oauth_clients SET client_id = $1, hashed_secret = $2 WHERE id = $3`, id, auth.HashToken(secret), c.ID)
		require.NoError(t, err)
		res := h.postToken(t, tokenReq{contentType: formType, basic: basicHeader(id, secret),
			body: form("grant_type", "client_credentials", "client_id", id)})
		require.Equal(t, http.StatusOK, res.status, res.body)
	})
}

// A reverse proxy that guards the whole site with HTTP Basic (nginx auth_basic)
// adds an Authorization header to every request, this one included. A JSON
// client 1.2 documented puts its credentials in the body and must not be
// broken by what a proxy it does not control adds, so on the JSON branch the
// header is not ours and is not read.
func TestOAuthToken_JSONIgnoresABasicHeader(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "proxied-client", "tickets:read")
	body := `{"grant_type":"client_credentials","client_id":"` + c.ClientID + `","client_secret":"` + c.Secret + `"}`

	for name, hdr := range map[string]string{
		"the proxy's own login":           basicRaw("proxyuser", "proxypass"),
		"a proxy password with a % in it": basicRaw("proxyuser", "100%"),
		"another client's credentials":    basicHeader("someone-else", "x"),
		"not even base64":                 "Basic !!!",
	} {
		t.Run(name, func(t *testing.T) {
			res := h.postToken(t, tokenReq{contentType: "application/json", body: body, basic: hdr})
			require.Equal(t, http.StatusOK, res.status, res.body)
			require.NotEmpty(t, res.json["access_token"])
		})
	}

	t.Run("the header is not the credentials", func(t *testing.T) {
		res := h.postToken(t, tokenReq{contentType: "application/json", body: `{"grant_type":"client_credentials"}`,
			basic: basicHeader(c.ClientID, c.Secret)})
		require.Equal(t, http.StatusUnauthorized, res.status, res.body)
		require.Equal(t, "invalid_client", res.code)
		require.Empty(t, res.header.Get("WWW-Authenticate"), "no Basic attempt was made, so none is challenged")
	})
	t.Run("a refusal does not challenge", func(t *testing.T) {
		res := h.postToken(t, tokenReq{contentType: "application/json", basic: basicRaw("proxyuser", "proxypass"),
			body: `{"grant_type":"client_credentials","client_id":"` + c.ClientID + `","client_secret":"wrong"}`})
		require.Equal(t, http.StatusUnauthorized, res.status)
		require.Empty(t, res.header.Get("WWW-Authenticate"))
	})
}

// A field sent twice is a request that means two things; the server does not
// pick one. Credentials are read from the body only: a secret in the query
// string is logged by every proxy on the way, and is not what the form means.
func TestOAuthToken_FormHygiene(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "hygiene-client", "tickets:read", "tickets:write")

	t.Run("a repeated field is 400", func(t *testing.T) {
		for _, name := range []string{"grant_type", "client_id", "client_secret", "scope"} {
			t.Run(name, func(t *testing.T) {
				v := url.Values{
					"grant_type": {"client_credentials"}, "client_id": {c.ClientID},
					"client_secret": {c.Secret}, "scope": {"tickets:read"},
				}
				v.Add(name, v.Get(name))
				res := h.postToken(t, tokenReq{contentType: formType, body: v.Encode()})
				require.Equal(t, http.StatusBadRequest, res.status, res.body)
				require.Equal(t, "invalid_request", res.code)
				require.Contains(t, res.body, name)
				require.NotContains(t, res.body, "access_token")
			})
		}
	})
	t.Run("a repeated field that differs is 400 too", func(t *testing.T) {
		res := h.postToken(t, tokenReq{contentType: formType,
			body: "grant_type=client_credentials&client_id=" + c.ClientID + "&client_id=other&client_secret=" + c.Secret})
		require.Equal(t, http.StatusBadRequest, res.status, res.body)
		require.Equal(t, "invalid_request", res.code)
	})
	t.Run("credentials in the query string are ignored", func(t *testing.T) {
		res := h.postToken(t, tokenReq{contentType: formType, body: form("grant_type", "client_credentials"),
			query: form("client_id", c.ClientID, "client_secret", c.Secret)})
		require.Equal(t, http.StatusUnauthorized, res.status, res.body)
		require.Equal(t, "invalid_client", res.code)
		require.NotContains(t, res.body, "access_token")
	})
	t.Run("so is the rest of the request", func(t *testing.T) {
		res := h.postToken(t, tokenReq{contentType: formType,
			body:  form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret),
			query: form("grant_type", "password", "scope", "tickets:write")})
		require.Equal(t, http.StatusOK, res.status, res.body)
		require.Equal(t, "tickets:read tickets:write", res.json["scope"], "the query's scope narrowed nothing")
	})
	t.Run("a query-string field does not make a body field a repeat", func(t *testing.T) {
		res := h.postToken(t, tokenReq{contentType: formType,
			body:  form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret),
			query: form("client_id", "other")})
		require.Equal(t, http.StatusOK, res.status, res.body)
	})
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

// BearerAuth refuses a token whose service user is deleted, or is not a service
// account at all (nothing in the schema stops a client row pointing at a
// person), so issuance must not hand one out either.
func TestOAuthToken_DeletedOrNotAServiceUserRefusedAtIssuance(t *testing.T) {
	for name, breakIt := range map[string]string{
		"a deleted service user":               `UPDATE users SET deleted_at = now() WHERE id = $1`,
		"a user that is not a service account": `UPDATE users SET service_account = false WHERE id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			c := h.newServiceClient(t, "broken-client", "tickets:read")
			body := form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", c.Secret)
			require.Equal(t, http.StatusOK, h.postToken(t, tokenReq{contentType: formType, body: body}).status)

			_, err := h.tx.ExecContext(context.Background(), breakIt, c.UserID)
			require.NoError(t, err)

			res := h.postToken(t, tokenReq{contentType: formType, body: body})
			require.Equal(t, http.StatusUnauthorized, res.status, res.body)
			require.Equal(t, "invalid_client", res.code)
			require.Contains(t, res.body, "this client is switched off")
			require.NotContains(t, res.body, "access_token")
			require.Equal(t, http.StatusUnauthorized,
				h.postToken(t, tokenReq{contentType: formType,
					body: form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", "wrong")}).status)
		})
	}
}

// newUnusedServiceClient makes an OAuth client the way an administrator does
// and takes no token for it, so last_used_at is as creation left it.
func (h *harness) newUnusedServiceClient(t *testing.T, name string, scopes ...string) serviceClient {
	t.Helper()
	resp := h.createCredential(t, "/api/v1/admin/oauth-clients", map[string]any{"name": name, "scopes": scopes})
	defer resp.Body.Close()
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var created struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&created))
	return serviceClient{ClientID: created.ClientID, Secret: created.ClientSecret}
}

// last_used_at says when an integration last asked for a token, and the write
// is throttled to once a minute: a client that polls is not a row lock a second.
// The stamp is read and set straight in the table, so the test needs no clock
// of its own: every state is one the test put there.
func TestOAuthToken_RecordsLastUsed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newUnusedServiceClient(t, "used-client", "tickets:read")
	ctx := context.Background()

	stamp := func() sql.NullTime {
		t.Helper()
		var at sql.NullTime
		require.NoError(t, h.tx.QueryRowContext(ctx,
			`SELECT last_used_at FROM oauth_clients WHERE client_id = $1`, c.ClientID).Scan(&at))
		return at
	}
	setStamp := func(at time.Time) time.Time {
		t.Helper()
		at = at.UTC().Truncate(time.Microsecond)
		_, err := h.tx.ExecContext(ctx, `UPDATE oauth_clients SET last_used_at = $1 WHERE client_id = $2`, at, c.ClientID)
		require.NoError(t, err)
		return at
	}
	issue := func(secret string) int {
		t.Helper()
		return h.postToken(t, tokenReq{contentType: formType,
			body: form("grant_type", "client_credentials", "client_id", c.ClientID, "client_secret", secret)}).status
	}

	require.False(t, stamp().Valid, "creating a client is not using it")

	require.Equal(t, http.StatusUnauthorized, issue("wrong"))
	require.False(t, stamp().Valid, "a wrong secret is not a use")

	require.Equal(t, http.StatusOK, issue(c.Secret))
	first := stamp()
	require.True(t, first.Valid, "a token was issued, so the client has been used")
	require.WithinDuration(t, time.Now(), first.Time, time.Minute, "stamped at issuance, by the clock that is running")
	// now() inside a transaction is when the transaction began, and the harness
	// is one transaction, so a stamp written with now() equals this exactly;
	// one written with clock_timestamp() is later. No wall clock is compared.
	var txStart time.Time
	require.NoError(t, h.tx.QueryRowContext(ctx, `SELECT now()`).Scan(&txStart))
	require.True(t, first.Time.After(txStart), "stamped with the transaction's start, not the moment of issuance: %v", first.Time)

	t.Run("a refused request leaves an old stamp alone", func(t *testing.T) {
		old := setStamp(time.Now().Add(-2 * time.Hour))
		require.Equal(t, http.StatusUnauthorized, issue("wrong"))
		require.True(t, stamp().Time.Equal(old), "a wrong secret moved the stamp")
	})
	t.Run("a stamp older than a minute is renewed", func(t *testing.T) {
		old := setStamp(time.Now().Add(-2 * time.Minute))
		require.Equal(t, http.StatusOK, issue(c.Secret))
		got := stamp()
		require.True(t, got.Time.After(old.Add(time.Minute)), "still %v", got.Time)
		require.WithinDuration(t, time.Now(), got.Time, time.Minute)
	})
	t.Run("a stamp from the last minute is left alone", func(t *testing.T) {
		recent := setStamp(time.Now().Add(-10 * time.Second))
		require.Equal(t, http.StatusOK, issue(c.Secret))
		require.True(t, stamp().Time.Equal(recent), "the write was not throttled")
	})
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
