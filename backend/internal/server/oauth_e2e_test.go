package server_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/mcp"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// MCP connections from end to end: an assistant discovers the help desk, registers,
// sends a person to the consent page, is allowed, trades the code for tokens,
// calls /mcp, refreshes and is revoked. Everything goes over real HTTP through
// server.NewRootMux, the mux main builds, and the assistant follows only what the
// help desk told it: the first URL is /mcp, and every other path comes out of a
// document it was given (the 401's resource_metadata, the metadata's endpoints).
// The person's side is the browser's: a session cookie, the binding cookie the
// authorize endpoint set, and the consent page's three routes.
//
// The pieces have tests of their own (oauth_*_test.go, handler_connect_test.go,
// mcp_connection_test.go, connection_lifecycle_http_test.go); what is here is
// that they are one thing.

// flowRig is a running help desk and the discovered addresses of its OAuth
// endpoints: paths only, since the test server's host is not BASE_URL's.
type flowRig struct {
	t  *testing.T
	h  *harness
	ts *httptest.Server
	hc *http.Client

	issuer, resource string
	registerPath     string
	authorizePath    string
	tokenPath        string
	revokePath       string
}

// newFlowRig turns connections on, serves the production root mux (the real MCP
// handler behind ProtectMCP) and discovers the endpoints the way a client does.
func newFlowRig(t *testing.T, h *harness) *flowRig {
	t.Helper()
	connectionsOn(t, h)
	mcpSrv := mcp.New(h.ticketSvc, h.srv, h.categorySvc)
	ts := httptest.NewServer(server.NewRootMux(h.srv, h.srv.ProtectMCP(mcpSrv.Handler()), stub("spa")))
	t.Cleanup(ts.Close)
	r := &flowRig{t: t, h: h, ts: ts, hc: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	r.discover()
	return r
}

var resourceMetadataParam = regexp.MustCompile(`resource_metadata="([^"]+)"`)

// discover is what an assistant does with nothing but the address the person
// pasted: call /mcp, read where to learn about it from the 401, read the
// resource, read the authorization server it names.
func (r *flowRig) discover() {
	t := r.t
	res, _ := r.call(http.MethodPost, "/mcp", nil, "", "application/json", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode)
	m := resourceMetadataParam.FindStringSubmatch(res.Header.Get("WWW-Authenticate"))
	require.NotNil(t, m, "the 401 says where the resource is described: %q", res.Header.Get("WWW-Authenticate"))

	res, body := r.call(http.MethodGet, r.pathOf(m[1]), nil, "", "", "")
	require.Equal(t, http.StatusOK, res.StatusCode, string(body))
	var prm struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
		ScopesSupported      []string `json:"scopes_supported"`
	}
	require.NoError(t, json.Unmarshal(body, &prm), string(body))
	require.Len(t, prm.AuthorizationServers, 1)
	r.issuer, r.resource = prm.AuthorizationServers[0], prm.Resource
	require.Equal(t, r.issuer+"/mcp", r.resource, "the resource is the URL the person pasted")
	require.Equal(t, connection.Grantable(), prm.ScopesSupported)

	issuerURL, err := url.Parse(r.issuer)
	require.NoError(t, err)
	res, body = r.call(http.MethodGet, "/.well-known/oauth-authorization-server"+strings.TrimSuffix(issuerURL.Path, "/"), nil, "", "", "")
	require.Equal(t, http.StatusOK, res.StatusCode, string(body))
	var as struct {
		Issuer                string   `json:"issuer"`
		AuthorizationEndpoint string   `json:"authorization_endpoint"`
		TokenEndpoint         string   `json:"token_endpoint"`
		RegistrationEndpoint  string   `json:"registration_endpoint"`
		RevocationEndpoint    string   `json:"revocation_endpoint"`
		CodeChallengeMethods  []string `json:"code_challenge_methods_supported"`
	}
	require.NoError(t, json.Unmarshal(body, &as), string(body))
	require.Equal(t, r.issuer, as.Issuer)
	require.Equal(t, []string{"S256"}, as.CodeChallengeMethods)
	r.registerPath, r.authorizePath = r.pathOf(as.RegistrationEndpoint), r.pathOf(as.AuthorizationEndpoint)
	r.tokenPath, r.revokePath = r.pathOf(as.TokenEndpoint), r.pathOf(as.RevocationEndpoint)
}

// pathOf is the path and query of an address the help desk gave out, after
// checking it is on the issuer: the test server answers for it.
func (r *flowRig) pathOf(raw string) string {
	r.t.Helper()
	u, err := url.Parse(raw)
	require.NoError(r.t, err)
	issuer, err := url.Parse(r.h.cfg.BaseURL)
	require.NoError(r.t, err)
	require.Equal(r.t, issuer.Scheme+"://"+issuer.Host, u.Scheme+"://"+u.Host, "an address on this help desk: %s", raw)
	return u.RequestURI()
}

// call is one request to the help desk. cookie is the browser's Cookie header.
func (r *flowRig) call(method, path string, header map[string]string, cookie, contentType, body string) (*http.Response, []byte) {
	r.t.Helper()
	req, err := http.NewRequest(method, r.ts.URL+path, strings.NewReader(body))
	require.NoError(r.t, err)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := r.hc.Do(req)
	require.NoError(r.t, err)
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	require.NoError(r.t, err)
	return res, b
}

// api is a JSON request to /api/v1 as a browser.
func (r *flowRig) api(method, path string, body any, cookie string) (*http.Response, []byte) {
	r.t.Helper()
	var buf []byte
	if body != nil {
		var err error
		buf, err = json.Marshal(body)
		require.NoError(r.t, err)
	}
	return r.call(method, path, nil, cookie, "application/json", string(buf))
}

// register is POST /oauth/register as an assistant does it, and returns its client id.
func (r *flowRig) register(name string, redirectURIs ...string) string {
	r.t.Helper()
	if len(redirectURIs) == 0 {
		redirectURIs = []string{appCallback}
	}
	res, body := r.call(http.MethodPost, r.registerPath, nil, "", "application/json", mustJSON(r.t, map[string]any{
		"client_name": name, "redirect_uris": redirectURIs, "token_endpoint_auth_method": "none",
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
	}))
	require.Equal(r.t, http.StatusCreated, res.StatusCode, string(body))
	var reg struct {
		ClientID string `json:"client_id"`
	}
	require.NoError(r.t, json.Unmarshal(body, &reg))
	require.Regexp(r.t, `^ghd_pc_[0-9a-f]{32}$`, reg.ClientID)
	return reg.ClientID
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}

// pkcePair is a code verifier and its S256 challenge.
type pkcePair struct{ verifier, challenge string }

func newPKCE(t *testing.T) pkcePair {
	t.Helper()
	raw := make([]byte, 32)
	_, err := rand.Read(raw)
	require.NoError(t, err)
	v := base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(v))
	return pkcePair{verifier: v, challenge: base64.RawURLEncoding.EncodeToString(sum[:])}
}

// flowConn is a finished connection: what the assistant holds, and what the
// person's browser saw on the way.
type flowConn struct {
	ClientID        string
	Access, Refresh string
	Scope           string
	ExpiresIn       int
	Verifier        string
	Code            string
	Handle, Binding string
	RedirectURI     string
}

// browserCookie is the Cookie header of the person's browser: their session, and
// the binding cookie of the request when it holds one.
func (r *flowRig) browserCookie(session, binding string) string {
	if binding == "" {
		return session
	}
	return session + "; " + r.h.bindingName() + "=" + binding
}

// authorize is the assistant sending the person's browser to /oauth/authorize,
// and the browser being told where the consent page is: the handle and the
// binding cookie.
func (r *flowRig) authorize(clientID, redirect string, pk pkcePair, extra ...string) (handle, binding string) {
	r.t.Helper()
	q := url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {redirect},
		"code_challenge": {pk.challenge}, "code_challenge_method": {"S256"}, "state": {"state-" + uuid.NewString()},
		"resource": {r.resource},
	}
	for i := 0; i+1 < len(extra); i += 2 {
		q.Set(extra[i], extra[i+1])
	}
	res, body := r.call(http.MethodGet, r.authorizePath+"?"+q.Encode(), nil, "", "", "")
	require.Equal(r.t, http.StatusFound, res.StatusCode, string(body))
	loc, err := url.Parse(res.Header.Get("Location"))
	require.NoError(r.t, err)
	require.Equal(r.t, "/connect", loc.Path, "the consent page, never the app")
	handle = loc.Query().Get("request")
	require.NotEmpty(r.t, handle, res.Header.Get("Location"))
	for _, c := range res.Cookies() {
		if c.Name == r.h.bindingName() {
			binding = c.Value
		}
	}
	require.NotEmpty(r.t, binding, "the binding cookie")
	return handle, binding
}

// allow is the person's side: the consent page reads the request, then Allow.
// It returns the address the browser is sent on to (the app's, with the code).
func (r *flowRig) allow(session, handle, binding string, role user.Role, scopes []string) *url.URL {
	r.t.Helper()
	cookie := r.browserCookie(session, binding)
	res, body := r.api(http.MethodPost, "/api/v1/connect/request", map[string]any{"handle": handle}, cookie)
	require.Equal(r.t, http.StatusOK, res.StatusCode, string(body))
	var view consentView
	require.NoError(r.t, json.Unmarshal(body, &view), string(body))
	require.Equal(r.t, string(role), view.You.Role, "the page shows the person's own role")

	res, body = r.api(http.MethodPost, "/api/v1/connect/approve", map[string]any{
		"handle": handle, "scopes": scopes, "role": string(role), "disconnect_older": false,
	}, cookie)
	require.Equal(r.t, http.StatusOK, res.StatusCode, string(body))
	var done struct {
		RedirectTo string `json:"redirect_to"`
	}
	require.NoError(r.t, json.Unmarshal(body, &done), string(body))
	to, err := url.Parse(done.RedirectTo)
	require.NoError(r.t, err)
	return to
}

// token is a POST to the discovered token endpoint.
func (r *flowRig) token(form url.Values) (*http.Response, map[string]any) {
	r.t.Helper()
	res, body := r.call(http.MethodPost, r.tokenPath, nil, "", formType, form.Encode())
	var m map[string]any
	require.NoError(r.t, json.Unmarshal(body, &m), string(body))
	return res, m
}

// connect is one whole connection: register-free (the client exists), authorize,
// consent as the person, trade the code. The person is whoever holds session.
func (r *flowRig) connect(clientID, session string, role user.Role, scopes ...string) flowConn {
	r.t.Helper()
	pk := newPKCE(r.t)
	handle, binding := r.authorize(clientID, appCallback, pk)
	to := r.allow(session, handle, binding, role, scopes)
	require.Equal(r.t, appCallback, to.Scheme+"://"+to.Host+to.Path)
	require.Equal(r.t, r.issuer, to.Query().Get("iss"), "RFC 9207: the issuer travels with the code")
	code := to.Query().Get("code")
	require.NotEmpty(r.t, code)

	res, tok := r.token(url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"code_verifier": {pk.verifier}, "redirect_uri": {appCallback}, "resource": {r.resource},
	})
	require.Equal(r.t, http.StatusOK, res.StatusCode, "%v", tok)
	require.Equal(r.t, "Bearer", tok["token_type"])
	c := flowConn{
		ClientID: clientID, Access: tok["access_token"].(string), Refresh: tok["refresh_token"].(string),
		Scope: tok["scope"].(string), ExpiresIn: int(tok["expires_in"].(float64)),
		Verifier: pk.verifier, Code: code, Handle: handle, Binding: binding, RedirectURI: appCallback,
	}
	require.True(r.t, strings.HasPrefix(c.Access, connection.AccessPrefix))
	require.True(r.t, strings.HasPrefix(c.Refresh, connection.RefreshPrefix))
	return c
}

// mcp is a Streamable HTTP client of the running /mcp carrying the Bearer token.
func (r *flowRig) mcp(token string) *streamConn {
	c := &streamConn{base: r.ts.URL, url: r.ts.URL + "/mcp", header: http.Header{}}
	if token != "" {
		c.header.Set("Authorization", "Bearer "+token)
	}
	return c
}

// mcpAnswer is what POST /mcp says to a tools/list carrying the token.
func (r *flowRig) mcpAnswer(token string) *http.Response {
	r.t.Helper()
	resp, _ := r.mcp(token).rpc(r.t, "tools/list", nil)
	return resp
}

// requireRefused is a 401 with the challenge that says where to sign in, and
// says the token was refused when one was sent.
func (r *flowRig) requireRefused(token string) {
	r.t.Helper()
	resp := r.mcpAnswer(token)
	require.Equal(r.t, http.StatusUnauthorized, resp.StatusCode)
	want := `Bearer resource_metadata="` + r.issuer + `/.well-known/oauth-protected-resource/mcp", scope="tickets:read tickets:write"`
	if token != "" {
		want = `Bearer error="invalid_token", resource_metadata="` + r.issuer + `/.well-known/oauth-protected-resource/mcp", scope="tickets:read tickets:write"`
	}
	require.Equal(r.t, want, resp.Header.Get("WWW-Authenticate"))
}

// toolJSON is a tool's answer parsed, for a tool that succeeded.
func toolJSON(t *testing.T, c *streamConn, tool string, args map[string]any) map[string]any {
	t.Helper()
	text, isErr := mcpToolText(t, c.call(t, tool, args))
	require.False(t, isErr, text)
	var m map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &m), text)
	return m
}

// toolRefused is a tool that was called and refused, and what it said.
func toolRefused(t *testing.T, c *streamConn, tool string, args map[string]any) string {
	t.Helper()
	text, isErr := mcpToolText(t, c.call(t, tool, args))
	require.True(t, isErr, "%s was not refused: %s", tool, text)
	return text
}

// ---- DESIGN's flows ---------------------------------------------------------

// A requester connects an assistant: nine tools, their own tickets, and the
// refusals a requester meets. Then the app refreshes and ends it.
func TestOAuthE2E_RequesterFlow(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	r := newFlowRig(t, h)
	clientID := r.register("Claude")
	session := h.session(t, asReporter)

	conn := r.connect(clientID, session, user.RoleUser, connection.Grantable()...)
	require.Equal(t, "tickets:read tickets:write", conn.Scope)
	require.Positive(t, conn.ExpiresIn)
	require.LessOrEqual(t, conn.ExpiresIn, int(connection.AccessTTL.Seconds()))

	c := r.mcp(conn.Access)
	require.Len(t, toolNames(t, c), 9, "a requester's nine")

	// They file a ticket as themselves, and reply to it.
	created := toolJSON(t, c, "create_ticket", map[string]any{"subject": "Printer jams", "description": "Every time", "category_id": h.catID.String()})
	id := created["id"].(string)
	var reporter uuid.UUID
	require.NoError(t, h.tx.QueryRow(`SELECT reporter_user_id FROM tickets WHERE id = $1`, id).Scan(&reporter))
	require.Equal(t, h.userID, reporter, "the ticket is the person's, not the assistant's")
	toolJSON(t, c, "add_reply", map[string]any{"ticket_id": id, "body": "It is the tray"})

	// A closed ticket of theirs: the follow-up is the way forward.
	closed := reporterClosedTicket(t, h)
	followUp := toolJSON(t, c, "create_follow_up", map[string]any{"ticket_id": closed.ID.String()})
	require.NotEmpty(t, followUp["id"])

	// What a requester may not do is refused, and nothing changes.
	refusal := toolRefused(t, c, "assign_ticket", map[string]any{"ticket_id": id, "assignee_user_id": h.staffID.String()})
	require.Contains(t, refusal, "permission")
	var assignee *uuid.UUID
	require.NoError(t, h.tx.QueryRow(`SELECT assignee_user_id FROM tickets WHERE id = $1`, id).Scan(&assignee))
	require.Nil(t, assignee)

	// The person sees the connection in their account, and not a secret in it.
	res, body := r.api(http.MethodGet, "/api/v1/me/connections", nil, session)
	require.Equal(t, http.StatusOK, res.StatusCode, string(body))
	require.Contains(t, string(body), `"client_name":"Claude"`)
	for _, secret := range []string{conn.Access, conn.Refresh, conn.Code, conn.Handle, conn.Binding} {
		require.NotContains(t, string(body), secret)
	}

	// The assistant refreshes: a new pair, the old refresh token is spent but
	// not held against the connection for ten seconds.
	res2, tok := r.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {conn.Refresh}, "client_id": {clientID}, "resource": {r.resource}})
	require.Equal(t, http.StatusOK, res2.StatusCode, "%v", tok)
	newAccess, newRefresh := tok["access_token"].(string), tok["refresh_token"].(string)
	require.NotEqual(t, conn.Access, newAccess)
	require.NotEqual(t, conn.Refresh, newRefresh)
	require.Len(t, toolNames(t, r.mcp(newAccess)), 9, "the same connection")
	res2, tok = r.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {conn.Refresh}, "client_id": {clientID}})
	require.Equal(t, http.StatusBadRequest, res2.StatusCode)
	require.Equal(t, "invalid_grant", tok["error"], "a spent token never refreshes again")
	require.Len(t, toolNames(t, r.mcp(newAccess)), 9, "inside the grace the connection is not ended")

	// The app revokes it (RFC 7009): the token and everything of the connection stop.
	res3, _ := r.call(http.MethodPost, r.revokePath, nil, "", formType, url.Values{"token": {newRefresh}, "client_id": {clientID}}.Encode())
	require.Equal(t, http.StatusOK, res3.StatusCode)
	r.requireRefused(newAccess)
	r.requireRefused(conn.Access)
	res, body = r.api(http.MethodGet, "/api/v1/me/connections", nil, session)
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.JSONEq(t, `[]`, string(body))
}

// A staff member's consent starts on read only: what they allow is what the
// assistant can do, and ticking write makes eleven tools of it.
func TestOAuthE2E_StaffFlow(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	r := newFlowRig(t, h)
	clientID := r.register("Claude")
	session := h.session(t, asStaff)
	tk := ticketFor(t, h, "Needs somebody", h.userID)

	// The consent page's default for staff is read only; the answer says so.
	pk := newPKCE(t)
	handle, binding := r.authorize(clientID, appCallback, pk)
	res, body := r.api(http.MethodPost, "/api/v1/connect/request", map[string]any{"handle": handle}, r.browserCookie(session, binding))
	require.Equal(t, http.StatusOK, res.StatusCode, string(body))
	var view consentView
	require.NoError(t, json.Unmarshal(body, &view), string(body))
	require.Equal(t, []string{"tickets:read"}, view.DefaultScopes)
	require.Equal(t, connection.Grantable(), view.ScopesRequested, "the app asked for both: the person chooses")
	require.Equal(t, "staff", view.You.Role)

	readOnly := r.connect(clientID, session, user.RoleStaff, "tickets:read")
	require.Equal(t, "tickets:read", readOnly.Scope)
	ro := r.mcp(readOnly.Access)
	require.Equal(t, readTools, toolNames(t, ro), "read only: the six reading tools")
	require.Contains(t, toolJSON(t, ro, "get_ticket", map[string]any{"id": tk.ID.String()})["subject"], "Needs somebody")
	toolRefused(t, ro, "create_ticket", map[string]any{"subject": "no", "description": "no", "category_id": h.catID.String()})
	toolRefused(t, ro, "assign_ticket", map[string]any{"ticket_id": tk.ID.String(), "assignee_user_id": h.staffID.String()})

	// Write ticked: eleven, and the staff member's own doors.
	rw := r.connect(clientID, session, user.RoleStaff, connection.Grantable()...)
	wc := r.mcp(rw.Access)
	require.Len(t, toolNames(t, wc), 11)
	toolJSON(t, wc, "assign_ticket", map[string]any{"ticket_id": tk.ID.String(), "assignee_user_id": h.staffID.String()})
	var assignee uuid.UUID
	require.NoError(t, h.tx.QueryRow(`SELECT assignee_user_id FROM tickets WHERE id = $1`, tk.ID).Scan(&assignee))
	require.Equal(t, h.staffID, assignee)
}

// One person, one app, two devices: two connections, each with its own tokens and
// its own five streams, and disconnecting one leaves the other.
func TestOAuthE2E_TwoDevicesAreTwoConnections(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	r := newFlowRig(t, h)
	clientID := r.register("Claude")
	session := h.session(t, asStaff)

	laptop := r.connect(clientID, session, user.RoleStaff, connection.Grantable()...)
	phone := r.connect(clientID, session, user.RoleStaff, connection.Grantable()...)
	require.NotEqual(t, laptop.Access, phone.Access)

	res, body := r.api(http.MethodGet, "/api/v1/me/connections", nil, session)
	require.Equal(t, http.StatusOK, res.StatusCode, string(body))
	var list []struct {
		ID         uuid.UUID `json:"id"`
		ClientName string    `json:"client_name"`
	}
	require.NoError(t, json.Unmarshal(body, &list))
	require.Len(t, list, 2, "one per device")

	rig := &sseRig{t: t, h: h, base: r.ts.URL}
	for i := 0; i < mcp.MaxSSEStreamsPerActor; i++ {
		require.Equal(t, http.StatusOK, rig.open(withBearer(laptop.Access)).status, "laptop stream %d", i+1)
	}
	requireTooManyStreams(t, rig.open(withBearer(laptop.Access)))
	for i := 0; i < mcp.MaxSSEStreamsPerActor; i++ {
		require.Equal(t, http.StatusOK, rig.open(withBearer(phone.Access)).status, "the phone has streams of its own: %d", i+1)
	}
	requireTooManyStreams(t, rig.open(withBearer(phone.Access)))

	// The person ends the laptop's connection from their account: the phone stays.
	// The laptop's grant is found through the laptop's own access token. Both
	// grants were created inside the harness's one transaction, where now() does
	// not move, so their created_at is equal and "the first one" is whichever the
	// query plan happens to return: sometimes the phone's, and then the laptop's
	// token still works.
	var laptopGrant, phoneGrant uuid.UUID
	require.NoError(t, h.tx.QueryRow(`SELECT grant_id FROM oauth_tokens WHERE token_hash = $1`, connection.HashSecret(laptop.Access)).Scan(&laptopGrant))
	require.NoError(t, h.tx.QueryRow(`SELECT grant_id FROM oauth_tokens WHERE token_hash = $1`, connection.HashSecret(phone.Access)).Scan(&phoneGrant))
	require.NotEqual(t, laptopGrant, phoneGrant, "two devices, two grants")
	res, body = r.api(http.MethodDelete, "/api/v1/me/connections/"+laptopGrant.String(), nil, session)
	require.Equal(t, http.StatusNoContent, res.StatusCode, string(body))
	r.requireRefused(laptop.Access)
	require.Len(t, toolNames(t, r.mcp(phone.Access)), 11)
}

// The switches. MCP off is a plain 404 for everyone and ends nothing; connections
// off is the token refused and the OAuth endpoints gone, and the connection is
// still there when it comes back on.
func TestOAuthE2E_SwitchesOff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	r := newFlowRig(t, h)
	clientID := r.register("Claude")
	conn := r.connect(clientID, h.session(t, asReporter), user.RoleUser, connection.Grantable()...)
	ctx := context.Background()

	// connections off.
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMCPConnectionsEnabled, false))
	resp := r.mcpAnswer(conn.Access)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	require.Empty(t, resp.Header.Get("WWW-Authenticate"), "nothing to discover while connections are off")
	for _, p := range []string{"/.well-known/oauth-authorization-server", "/.well-known/oauth-protected-resource/mcp"} {
		res, _ := r.call(http.MethodGet, p, nil, "", "", "")
		require.Equal(t, http.StatusNotFound, res.StatusCode, p)
	}
	res, _ := r.call(http.MethodPost, r.tokenPath, nil, "", formType, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {conn.Refresh}, "client_id": {clientID}}.Encode())
	require.Equal(t, http.StatusNotFound, res.StatusCode)
	res, _ = r.call(http.MethodPost, r.registerPath, nil, "", "application/json", `{"redirect_uris":["https://app.example/cb"]}`)
	require.Equal(t, http.StatusNotFound, res.StatusCode)
	res, _ = r.call(http.MethodGet, r.authorizePath+"?client_id="+clientID, nil, "", "", "")
	require.Equal(t, http.StatusFound, res.StatusCode)
	require.Equal(t, "/connect?error=unavailable", res.Header.Get("Location"))

	// back on: the connection was kept.
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMCPConnectionsEnabled, true))
	require.Len(t, toolNames(t, r.mcp(conn.Access)), 9)

	// MCP off: 404 for a token as for anybody, no challenge, and nothing ended.
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMCPEnabled, false))
	for _, tok := range []string{conn.Access, "", "ghd_at_" + strings.Repeat("A", 43)} {
		resp := r.mcpAnswer(tok)
		require.Equal(t, http.StatusNotFound, resp.StatusCode)
		require.Empty(t, resp.Header.Get("WWW-Authenticate"))
	}
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMCPEnabled, true))
	require.Len(t, toolNames(t, r.mcp(conn.Access)), 9, "switching MCP off revoked nothing")

	// While off, the person can still end an app's connection: revoke works.
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMCPConnectionsEnabled, false))
	res, _ = r.call(http.MethodPost, r.revokePath, nil, "", formType, url.Values{"token": {conn.Refresh}, "client_id": {clientID}}.Encode())
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Zero(t, h.connectionCount(t, h.userID))
}

// ---- Nothing in a log -------------------------------------------------------

// The whole flow, and the ways it goes wrong, with a log at debug level: none of
// the secrets it handled is written to it. The OAuth router has its own request
// logger, /api and /mcp the shared one, the services log faults; this is all of
// them in one run.
func TestOAuthFlow_LogsNoSecrets(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	r := newFlowRig(t, h)
	logs := captureLogs(t)
	clientID := r.register("Claude")
	session := h.session(t, asReporter)

	var secrets []string
	collect := func(c flowConn) {
		secrets = append(secrets, c.Access, c.Refresh, c.Code, c.Verifier, c.Handle, c.Binding)
	}
	conn := r.connect(clientID, session, user.RoleUser, connection.Grantable()...)
	collect(conn)
	secrets = append(secrets, session) // the browser's own credential
	toolJSON(t, r.mcp(conn.Access), "create_ticket", map[string]any{"subject": "Printer jams", "description": "Every time", "category_id": h.catID.String()})
	r.mcpAnswer("ghd_at_" + strings.Repeat("Z", 43)) // a made-up token is a secret to somebody

	// The refresh, the same refresh again in the grace, the same after it.
	_, tok := r.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {conn.Refresh}, "client_id": {clientID}})
	secrets = append(secrets, tok["access_token"].(string), tok["refresh_token"].(string))
	r.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {conn.Refresh}, "client_id": {clientID}})
	execSQL(t, h, `UPDATE oauth_tokens SET used_at = clock_timestamp() - interval '11 seconds' WHERE kind = 'refresh' AND used_at IS NOT NULL`)
	r.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {conn.Refresh}, "client_id": {clientID}})

	// A second connection: a wrong verifier, a client secret nobody asked for, a
	// replayed code (which ends the connection), a revoke with a token and a bad one.
	second := r.connect(clientID, session, user.RoleUser, connection.Grantable()...)
	collect(second)
	r.token(url.Values{"grant_type": {"authorization_code"}, "code": {second.Code}, "client_id": {clientID}, "code_verifier": {"wrong-verifier-value-" + strings.Repeat("v", 22)}, "redirect_uri": {appCallback}, "client_secret": {"client-secret-value"}})
	secrets = append(secrets, "wrong-verifier-value-"+strings.Repeat("v", 22), "client-secret-value")
	r.token(url.Values{"grant_type": {"authorization_code"}, "code": {second.Code}, "client_id": {clientID}, "code_verifier": {second.Verifier}, "redirect_uri": {appCallback}})
	third := r.connect(clientID, session, user.RoleUser, "tickets:read")
	collect(third)
	r.call(http.MethodPost, r.revokePath, nil, "", formType, url.Values{"token": {third.Refresh}, "client_id": {clientID}}.Encode())
	r.call(http.MethodPost, r.revokePath, nil, "", formType, url.Values{"token": {"not-a-token-" + strings.Repeat("r", 30)}, "client_id": {clientID}}.Encode())
	secrets = append(secrets, "not-a-token-"+strings.Repeat("r", 30))

	// A consent that is refused, and one that is denied.
	pk := newPKCE(t)
	handle, binding := r.authorize(clientID, appCallback, pk, "state", "state-secret-value")
	secrets = append(secrets, handle, binding, pk.verifier, pk.challenge, "state-secret-value")
	r.api(http.MethodPost, "/api/v1/connect/approve", map[string]any{"handle": handle, "scopes": []string{"tickets:read"}, "role": "user"}, session) // another browser
	r.api(http.MethodPost, "/api/v1/connect/deny", map[string]any{"handle": handle}, r.browserCookie(session, binding))

	out := logs.String()
	require.Contains(t, out, "/oauth/token", "the requests themselves are logged")
	require.Contains(t, out, "/api/v1/connect/approve")
	for _, s := range secrets {
		require.NotEmpty(t, s)
		require.NotContains(t, out, s)
	}
	require.NotContains(t, out, connection.AccessPrefix+"A", "no token, whatever it says")
}

// ---- Headers ----------------------------------------------------------------

// Nothing the OAuth endpoints say may be cached, and only the ones a script is
// meant to call answer another origin: metadata, registration, token and
// revocation, any origin and never with credentials; authorize is a navigation and
// answers none; /mcp answers none.
func TestOAuthEndpoints_NoStoreAndCORS(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	r := newFlowRig(t, h)
	clientID := r.register("Claude")
	session := h.session(t, asReporter)
	conn := r.connect(clientID, session, user.RoleUser, connection.Grantable()...)
	const foreign = "https://inspector.example"
	both := func(res *http.Response, what string) {
		t.Helper()
		require.Equal(t, "no-store", res.Header.Get("Cache-Control"), what)
	}
	cors := func(res *http.Response, what string) {
		t.Helper()
		require.Equal(t, "*", res.Header.Get("Access-Control-Allow-Origin"), what)
		require.Empty(t, res.Header.Get("Access-Control-Allow-Credentials"), what)
		require.Equal(t, "Retry-After, WWW-Authenticate", res.Header.Get("Access-Control-Expose-Headers"), what)
	}
	origin := map[string]string{"Origin": foreign}

	t.Run("metadata", func(t *testing.T) {
		for _, p := range []string{
			"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp",
			"/.well-known/oauth-protected-resource/mcp/", "/.well-known/oauth-protected-resource/mcp/sse",
			"/.well-known/oauth-authorization-server",
		} {
			res, _ := r.call(http.MethodGet, p, origin, "", "", "")
			require.Equal(t, http.StatusOK, res.StatusCode, p)
			both(res, p)
			cors(res, p)
		}
	})
	t.Run("registration", func(t *testing.T) {
		res, _ := r.call(http.MethodPost, r.registerPath, origin, "", "application/json", `{"client_name":"X","redirect_uris":["https://x.example/cb"]}`)
		require.Equal(t, http.StatusCreated, res.StatusCode)
		both(res, "register")
		cors(res, "register")
		res, _ = r.call(http.MethodPost, r.registerPath, origin, "", "text/plain", `x`)
		require.Equal(t, http.StatusBadRequest, res.StatusCode)
		both(res, "register refused")
		cors(res, "register refused")
	})
	t.Run("authorize is a navigation", func(t *testing.T) {
		pk := newPKCE(t)
		for name, q := range map[string]url.Values{
			"to the consent page": {"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {appCallback}, "code_challenge": {pk.challenge}, "code_challenge_method": {"S256"}},
			"to an error page":    {"response_type": {"code"}, "client_id": {"ghd_pc_" + strings.Repeat("0", 32)}, "redirect_uri": {appCallback}},
		} {
			res, _ := r.call(http.MethodGet, r.authorizePath+"?"+q.Encode(), origin, "", "", "")
			require.Equal(t, http.StatusFound, res.StatusCode, name)
			both(res, name)
			require.Empty(t, res.Header.Get("Access-Control-Allow-Origin"), name)
		}
		res, _ := r.call(http.MethodOptions, r.authorizePath, map[string]string{"Origin": foreign, "Access-Control-Request-Method": "GET"}, "", "", "")
		require.Empty(t, res.Header.Get("Access-Control-Allow-Origin"))
	})
	t.Run("token", func(t *testing.T) {
		res, _ := r.call(http.MethodPost, r.tokenPath, origin, "", formType, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {conn.Refresh}, "client_id": {clientID}}.Encode())
		require.Equal(t, http.StatusOK, res.StatusCode)
		both(res, "token")
		require.Equal(t, "no-cache", res.Header.Get("Pragma"))
		cors(res, "token")
		res, _ = r.call(http.MethodPost, r.tokenPath, origin, "", formType, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"nope"}, "client_id": {clientID}}.Encode())
		require.Equal(t, http.StatusBadRequest, res.StatusCode)
		both(res, "token refused")
		require.Equal(t, "no-cache", res.Header.Get("Pragma"))
		cors(res, "token refused")
	})
	t.Run("revoke", func(t *testing.T) {
		res, _ := r.call(http.MethodPost, r.revokePath, origin, "", formType, url.Values{"token": {"anything"}, "client_id": {clientID}}.Encode())
		require.Equal(t, http.StatusOK, res.StatusCode)
		both(res, "revoke")
		cors(res, "revoke")
	})
	t.Run("a preflight", func(t *testing.T) {
		for _, p := range []string{r.registerPath, r.tokenPath, r.revokePath, "/.well-known/oauth-authorization-server"} {
			res, _ := r.call(http.MethodOptions, p, map[string]string{"Origin": foreign, "Access-Control-Request-Method": "POST"}, "", "", "")
			require.Equal(t, http.StatusNoContent, res.StatusCode, p)
			require.Equal(t, "*", res.Header.Get("Access-Control-Allow-Origin"), p)
			require.Equal(t, "GET, POST", res.Header.Get("Access-Control-Allow-Methods"), p)
			require.Empty(t, res.Header.Get("Access-Control-Allow-Credentials"), p)
		}
	})
	t.Run("the pages that say no", func(t *testing.T) {
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMCPConnectionsEnabled, false))
		defer func() {
			require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMCPConnectionsEnabled, true))
		}()
		for _, p := range []string{"/.well-known/oauth-authorization-server", "/oauth/nothing"} {
			res, _ := r.call(http.MethodGet, p, origin, "", "", "")
			require.Equal(t, http.StatusNotFound, res.StatusCode, p)
			both(res, p)
		}
	})
	t.Run("/mcp answers no foreign origin", func(t *testing.T) {
		res, _ := r.call(http.MethodPost, "/mcp", map[string]string{"Origin": foreign, "Authorization": "Bearer " + conn.Access}, "", "application/json", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		require.Empty(t, res.Header.Get("Access-Control-Allow-Origin"))
		both(res, "/mcp refusal")
		res, _ = r.call(http.MethodPost, "/mcp", map[string]string{"Authorization": "Bearer ghd_at_" + strings.Repeat("A", 43)}, "", "application/json", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		require.Equal(t, http.StatusUnauthorized, res.StatusCode)
		both(res, "/mcp 401")
		require.Empty(t, res.Header.Get("Access-Control-Allow-Origin"))
	})
}

// ---- A change to the person ends their connections ---------------------------

// lifecycleRow is a change to an account that must end its connections: what
// is done to the staff member, the harness it needs, and the reason the audit
// entry gives.
type lifecycleRow struct {
	name    string
	reason  string
	harness func(t *testing.T) (*harness, func())
	act     func(t *testing.T, h *harness)
}

func lifecycleRows() []lifecycleRow {
	admin := func(t *testing.T, h *harness, method, path string, body any) {
		t.Helper()
		res := h.doAsAdminSession(t, method, path, body)
		defer res.Body.Close()
		require.Less(t, res.StatusCode, 300)
	}
	staffPath := func(h *harness) string { return "/api/v1/admin/users/" + h.staffID.String() }
	return []lifecycleRow{
		{name: "promoted to administrator", reason: "role_change", act: func(t *testing.T, h *harness) {
			admin(t, h, http.MethodPatch, staffPath(h), map[string]any{"role": "admin"})
		}},
		{name: "demoted to requester", reason: "role_change", act: func(t *testing.T, h *harness) {
			admin(t, h, http.MethodPatch, staffPath(h), map[string]any{"role": "user"})
		}},
		{name: "disabled", reason: "disabled", act: func(t *testing.T, h *harness) {
			admin(t, h, http.MethodPatch, staffPath(h), map[string]any{"disabled": true})
		}},
		{name: "deleted", reason: "deleted", act: func(t *testing.T, h *harness) {
			admin(t, h, http.MethodDelete, staffPath(h), nil)
		}},
		{name: "password reset by an administrator", reason: "password_reset", act: func(t *testing.T, h *harness) {
			admin(t, h, http.MethodPost, staffPath(h)+"/password", map[string]any{"new_password": "a-brand-new-password"})
		}},
		{name: "MFA reset by an administrator", reason: "mfa_reset", act: func(t *testing.T, h *harness) {
			admin(t, h, http.MethodPatch, staffPath(h), map[string]any{"reset_mfa": true})
		}},
		{name: "unlocked from the console", reason: "unlocked", act: func(t *testing.T, h *harness) {
			hash, err := bcrypt.GenerateFromPassword([]byte("console-set-password"), bcrypt.MinCost)
			require.NoError(t, err)
			require.NoError(t, h.userStore.Unlock(context.Background(), h.staffID, string(hash)))
		}},
		{name: "own password change with the box ticked", reason: "owner_password", act: func(t *testing.T, h *harness) {
			res, body := loggedIn(t, h).send(t, http.MethodPatch, "/api/v1/me/password", map[string]any{
				"current_password": "password", "new_password": "a-brand-new-password", "disconnect_apps": true})
			require.Equal(t, http.StatusNoContent, res.StatusCode, string(body))
		}},
		{name: "password reset by the emailed link", reason: "password_reset", harness: harnessWithEmail, act: func(t *testing.T, h *harness) {
			status, body := forgot(t, h, "staff@test.local")
			require.Equal(t, http.StatusAccepted, status, body)
			res, body := resetPassword(t, h, h.resetMail.latest(t).token, "a-brand-new-password")
			require.Equal(t, http.StatusNoContent, res.StatusCode, body)
		}},
		{name: "a passkey removed by an administrator", reason: "passkey_removed_by_admin", act: func(t *testing.T, h *harness) {
			first, _ := seedPasskeys(t, h, h.staffID)
			res, body := loggedInAdmin(t, h).send(t, http.MethodDelete, adminPasskeysPath(h.staffID)+"/"+first.String(), nil)
			require.Equal(t, http.StatusNoContent, res.StatusCode, string(body))
		}},
		{name: "signed out everywhere with the box ticked", reason: "owner_sign_out", act: func(t *testing.T, h *harness) {
			req := httptest.NewRequest(http.MethodPost, revokePath, strings.NewReader(`{"disconnect_apps": true}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Cookie", h.session(t, asStaff))
			rr := httptest.NewRecorder()
			h.srv.ServeHTTP(rr, req)
			require.Equal(t, http.StatusNoContent, rr.Code, rr.Body.String())
		}},
	}
}

// Whatever is done to a person, the token the assistant holds answers 401 on /mcp
// the next time it is used, with the challenge that sends it to sign in again; the
// person's other connection and somebody else's are untouched. The role-change
// rows are the release gate: a connection token follows the person's CURRENT role,
// so a connection that survived a promotion would be a requester's write grant
// turned into a staff or administrator's.
func TestOAuthE2E_ChangesToThePersonEndTheirConnections(t *testing.T) {
	for _, tc := range lifecycleRows() {
		t.Run(tc.name, func(t *testing.T) {
			open := tc.harness
			if open == nil {
				open = newHarness
			}
			h, cleanup := open(t)
			defer cleanup()
			r := newFlowRig(t, h)
			clientID := r.register("Claude")
			staff := r.connect(clientID, h.session(t, asStaff), user.RoleStaff, connection.Grantable()...)
			staffToo := r.connect(clientID, h.session(t, asStaff), user.RoleStaff, "tickets:read")
			bystander := r.connect(clientID, h.session(t, asAdmin), user.RoleAdmin, connection.Grantable()...)
			require.Len(t, toolNames(t, r.mcp(staff.Access)), 11, "precondition")

			tc.act(t, h)

			r.requireRefused(staff.Access)
			r.requireRefused(staffToo.Access)
			require.Zero(t, h.connectionCount(t, h.staffID))
			require.Len(t, toolNames(t, r.mcp(bystander.Access)), 11, "somebody else's connection is nobody's business here")
			require.Equal(t, []any{tc.reason}, h.connectionsRevokedEntries(t, h.staffID))
			// Not even the refresh token brings it back.
			res, tok := r.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {staff.Refresh}, "client_id": {clientID}})
			require.Equal(t, http.StatusBadRequest, res.StatusCode)
			require.Equal(t, "invalid_grant", tok["error"])
		})
	}
}

// waitForLockWaiters returns once n backends of this database wait on a lock
// another holds: the server's own record of who waits, not a guess at time.
func waitForLockWaiters(t *testing.T, db *sql.DB, n int, what string) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting int
		if err := db.QueryRow(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND pid <> pg_backend_pid()`).Scan(&waiting); err != nil {
			return false
		}
		return waiting >= n
	}, 20*time.Second, 5*time.Millisecond, what)
}

// An approval that is already on its way when the account changes must not make a
// connection afterwards. The person's Allow reaches the server, passes the session
// and the role checks, and queues behind a change to the same account; when the
// change commits, the approval goes on and finds that the session it came from
// ended with the change (every change that ends connections ends sessions in the
// same statement). Two changes stand for the rest, which userstore holds to the
// full list: one that changes the role the page showed, and one that changes
// nothing the approval carries and only ends the sessions.
func TestOAuthE2E_AnApprovalQueuedBehindAChangeMakesNothing(t *testing.T) {
	cases := []struct {
		name       string
		act        func(h *harness) *http.Response
		wantStatus int
		wantCode   string
	}{
		{"a role change", func(h *harness) *http.Response {
			return h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/users/"+h.staffID.String(), map[string]any{"role": "admin"})
		}, http.StatusUnauthorized, "session_ended"},
		{"a password reset", func(h *harness) *http.Response {
			return h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/users/"+h.staffID.String()+"/password", map[string]any{"new_password": "a-brand-new-password"})
		}, http.StatusUnauthorized, "session_ended"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newCommittedHarness(t)
			defer cleanup()
			r := newFlowRig(t, h)
			clientID := r.register("Claude")
			session := h.session(t, asStaff)
			handle, binding := r.authorize(clientID, appCallback, newPKCE(t))
			cookie := r.browserCookie(session, binding)
			res, body := r.api(http.MethodPost, "/api/v1/connect/request", map[string]any{"handle": handle}, cookie)
			require.Equal(t, http.StatusOK, res.StatusCode, string(body))

			// A transaction of the test holds the account's row, as a change in
			// the middle of its work would.
			gate, err := h.sqlDB.Begin()
			require.NoError(t, err)
			defer gate.Rollback() //nolint:errcheck // already committed on the happy path
			_, err = gate.Exec(`SELECT id FROM users WHERE id = $1 FOR UPDATE`, h.staffID)
			require.NoError(t, err)

			var wg sync.WaitGroup
			var changed *http.Response
			var approveRes *http.Response
			var approveBody []byte
			wg.Add(2)
			go func() {
				defer wg.Done()
				changed = tc.act(h)
			}()
			waitForLockWaiters(t, h.sqlDB, 1, "the change queues for the account's row")
			go func() {
				defer wg.Done()
				approveRes, approveBody = r.api(http.MethodPost, "/api/v1/connect/approve", map[string]any{
					"handle": handle, "scopes": connection.Grantable(), "role": "staff", "disconnect_older": false,
				}, cookie)
			}()
			waitForLockWaiters(t, h.sqlDB, 2, "the approval queues behind the change")
			require.NoError(t, gate.Commit())
			wg.Wait()

			require.Less(t, changed.StatusCode, 300, "the change is made")
			changed.Body.Close()
			require.Equal(t, tc.wantStatus, approveRes.StatusCode, string(approveBody))
			require.Equal(t, tc.wantCode, errCode(t, approveBody), string(approveBody))
			var grants, tokens, codes int
			require.NoError(t, h.sqlDB.QueryRow(`SELECT count(*) FROM oauth_grants WHERE user_id = $1`, h.staffID).Scan(&grants))
			require.NoError(t, h.sqlDB.QueryRow(`SELECT count(*) FROM oauth_tokens`).Scan(&tokens))
			require.NoError(t, h.sqlDB.QueryRow(`SELECT count(*) FROM oauth_authorization_requests WHERE code_hash IS NOT NULL`).Scan(&codes))
			require.Zero(t, grants, "no connection after the change")
			require.Zero(t, tokens)
			require.Zero(t, codes, "and no code to trade for one")
		})
	}
}

// A request in flight across a recovery connects nothing. The person's step-up
// (POST /me/reauth) is authenticated before an administrator resets the
// password, and the session it would rewrite has been ended by then: the
// rewrite is refused (401 session_ended) and no new cookie is handed out, so
// the consent page has nothing to open with and no connection is made.
func TestOAuthE2E_ASessionReMintedAcrossARecoveryConnectsNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	r := newFlowRig(t, h)
	clientID := r.register("Claude")
	staff := h.session(t, asStaff)

	h.srv.AfterSessionLoadForTest(recoverStaff(t, h))
	res, body := r.api(http.MethodPost, "/api/v1/me/reauth", map[string]any{"password": "password"}, staff)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the step-up revived an ended session: %s", body)
	require.Equal(t, "session_ended", errCode(t, body))
	for _, c := range res.Cookies() {
		require.True(t, c.Name != auth.SessionName || c.MaxAge < 0, "a new session cookie was handed out after the recovery")
	}

	pk := newPKCE(t)
	handle, binding := r.authorize(clientID, appCallback, pk)
	cookie := r.browserCookie(staff, binding)
	res, body = r.api(http.MethodPost, "/api/v1/connect/request", map[string]any{"handle": handle}, cookie)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the consent page does not open for it: %s", body)
	res, body = r.api(http.MethodPost, "/api/v1/connect/approve", map[string]any{
		"handle": handle, "scopes": []string{"tickets:read"}, "role": "staff", "disconnect_older": false,
	}, cookie)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "nor approves: %s", body)
	require.Zero(t, h.connectionCount(t, h.staffID))
}
