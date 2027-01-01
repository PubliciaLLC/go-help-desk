package connection

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

const (
	testIssuer    = "https://help.example.com"
	testVerifier  = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	testChallenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	webRedirect   = "https://claude.ai/api/mcp/auth_callback"
	loopRedirect  = "http://127.0.0.1:6274/oauth/callback"
)

var ctx = context.Background()

func sp(s string) *string { return &s }

// env is one Service over a fake store, a clock that only the test moves, and
// one person who may approve.
type env struct {
	t    *testing.T
	f    *fake
	svc  *Service
	user *fakeUser
}

func newEnv(t *testing.T) *env {
	t.Helper()
	f := newFake(time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC))
	e := &env{t: t, f: f, svc: NewService(f, f, Config{Issuer: testIssuer}, func() time.Time { return f.now })}
	e.user = f.addUser(user.RoleUser)
	return e
}

func (e *env) register(name string, uris ...string) Client {
	e.t.Helper()
	c, _, err := e.svc.Register(ctx, RegistrationInput{Name: &name, RedirectURIs: uris})
	if err != nil {
		e.t.Fatalf("register: %v", err)
	}
	return c
}

func authParams(c Client, redirect string) AuthorizeInput {
	return AuthorizeInput{
		ClientID: c.ClientID, RedirectURI: redirect, ResponseType: "code",
		CodeChallenge: testChallenge, CodeChallengeMethod: "S256", State: "st4te",
	}
}

func (e *env) authorize(in AuthorizeInput) AuthorizeResult {
	e.t.Helper()
	r, err := e.svc.Authorize(ctx, in)
	if err != nil {
		e.t.Fatalf("authorize: %v", err)
	}
	return r
}

// connected is a request that was approved: the code to exchange and what it
// belongs to.
type connected struct {
	client  Client
	handle  string
	binding string
	code    string
}

// approved registers an app, authorizes and approves as e.user, and returns the code.
func (e *env) approved(redirect string, scope string) connected {
	e.t.Helper()
	c := e.register("Claude", webRedirect, loopRedirect)
	in := authParams(c, redirect)
	in.Scope = scope
	r := e.authorize(in)
	if r.Kind != ResultPending {
		e.t.Fatalf("authorize kind = %v (%s)", r.Kind, r.PageError)
	}
	scopes := Grantable()
	if scope == "tickets:read" {
		scopes = []string{"tickets:read"}
	}
	to, err := e.svc.Approve(ctx, ApproveInput{
		Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: e.user.role, Scopes: scopes,
	})
	if err != nil {
		e.t.Fatalf("approve: %v", err)
	}
	u, _ := url.Parse(to)
	return connected{client: c, handle: r.Handle, binding: r.Binding, code: u.Query().Get("code")}
}

func (e *env) exchange(c connected) (TokenPair, Outcome) {
	e.t.Helper()
	p, out, err := e.svc.Exchange(ctx, ExchangeInput{Code: c.code, ClientID: c.client.ClientID, CodeVerifier: testVerifier, RedirectURI: webRedirect})
	if err != nil {
		e.t.Fatalf("exchange: %v", err)
	}
	return p, out
}

func (e *env) auditActions() []string {
	var out []string
	for _, a := range e.f.s.audit {
		out = append(out, a.EntityType+"/"+a.Action)
	}
	return out
}

func (e *env) onlyGrant() *fakeGrant {
	e.t.Helper()
	if len(e.f.s.grants) != 1 {
		e.t.Fatalf("%d grants, want 1", len(e.f.s.grants))
	}
	for _, g := range e.f.s.grants {
		return g
	}
	return nil
}

// ---- Register ----

func TestRegister_SameMetadataSameClient(t *testing.T) {
	e := newEnv(t)
	in := RegistrationInput{Name: sp("Claude"), RedirectURIs: []string{webRedirect}, SoftwareID: sp("sw"), SoftwareVersion: sp("1")}
	a, created, err := e.svc.Register(ctx, in)
	if err != nil || !created {
		t.Fatalf("first: %v created=%v", err, created)
	}
	b, created, err := e.svc.Register(ctx, in)
	if err != nil || created {
		t.Fatalf("second: %v created=%v", err, created)
	}
	if a.ClientID != b.ClientID || len(e.f.s.clients) != 1 {
		t.Errorf("same metadata made %d clients", len(e.f.s.clients))
	}
	in.Name = sp("Other")
	c, created, _ := e.svc.Register(ctx, in)
	if !created || c.ClientID == a.ClientID {
		t.Error("different name is a different client")
	}
	if !strings.HasPrefix(a.ClientID, "ghd_pc_") {
		t.Errorf("client id %q", a.ClientID)
	}
}

func TestRegister_LoopbackPortsShareAClient(t *testing.T) {
	e := newEnv(t)
	a, _, _ := e.svc.Register(ctx, RegistrationInput{Name: sp("Claude Code"), RedirectURIs: []string{"http://127.0.0.1:50001/callback"}})
	b, created, err := e.svc.Register(ctx, RegistrationInput{Name: sp("Claude Code"), RedirectURIs: []string{"http://127.0.0.1:61777/callback"}})
	if err != nil || created || a.ClientID != b.ClientID {
		t.Fatalf("err=%v created=%v a=%s b=%s", err, created, a.ClientID, b.ClientID)
	}
}

func TestRegister_ConcurrentIdenticalRegistrationFindsTheWinner(t *testing.T) {
	e := newEnv(t)
	in := RegistrationInput{Name: sp("Claude"), RedirectURIs: []string{webRedirect}}
	winner, _, _ := e.svc.Register(ctx, in)
	// The first read misses (the race), the insert then collides.
	racing := &missFirstHash{fake: e.f}
	svc := NewService(racing, e.f, Config{Issuer: testIssuer}, func() time.Time { return e.f.now })
	c, created, err := svc.Register(ctx, in)
	if err != nil || created || c.ClientID != winner.ClientID {
		t.Fatalf("err=%v created=%v got %s want %s", err, created, c.ClientID, winner.ClientID)
	}
}

type missFirstHash struct {
	*fake
	missed bool
}

func (m *missFirstHash) ClientByMetadataHash(ctx context.Context, h string) (Client, bool, error) {
	if !m.missed {
		m.missed = true
		return Client{}, false, nil
	}
	return m.fake.ClientByMetadataHash(ctx, h)
}

func TestRegister_Refusals(t *testing.T) {
	long := strings.Repeat("a", 201)
	tooMany := make([]string, 11)
	for i := range tooMany {
		tooMany[i] = "https://claude.ai/cb" + string(rune('a'+i))
	}
	cases := []struct {
		name string
		in   RegistrationInput
		want error
	}{
		{"no redirect uris", RegistrationInput{}, ErrInvalidRedirect},
		{"eleven redirect uris", RegistrationInput{RedirectURIs: tooMany}, ErrInvalidRedirect},
		{"private use scheme", RegistrationInput{RedirectURIs: []string{"cursor://anysphere.cursor-retrieval/callback"}}, ErrInvalidRedirect},
		{"plain http", RegistrationInput{RedirectURIs: []string{"http://example.com/cb"}}, ErrInvalidRedirect},
		{"numeric host that is not an address", RegistrationInput{RedirectURIs: []string{"https://1.2.3.4.5/cb"}}, ErrInvalidRedirect},
		{"label starting with a hyphen", RegistrationInput{RedirectURIs: []string{"https://a.-b.example/cb"}}, ErrInvalidRedirect},
		{"own host", RegistrationInput{RedirectURIs: []string{"https://help.example.com/cb"}}, ErrInvalidRedirect},
		{"one bad of two", RegistrationInput{RedirectURIs: []string{webRedirect, "ftp://x/y"}}, ErrInvalidRedirect},
		{"format character in name", RegistrationInput{Name: sp("Cla\u200bude"), RedirectURIs: []string{webRedirect}}, ErrInvalidClientMetadata},
		{"empty name", RegistrationInput{Name: sp("  "), RedirectURIs: []string{webRedirect}}, ErrInvalidClientMetadata},
		{"software id too long", RegistrationInput{SoftwareID: &long, RedirectURIs: []string{webRedirect}}, ErrInvalidClientMetadata},
		{"software version too long", RegistrationInput{SoftwareVersion: &long, RedirectURIs: []string{webRedirect}}, ErrInvalidClientMetadata},
		{"bidi override in software id", RegistrationInput{SoftwareID: sp("a\u202eb"), RedirectURIs: []string{webRedirect}}, ErrInvalidClientMetadata},
		{"control in software version", RegistrationInput{SoftwareVersion: sp("1\n2"), RedirectURIs: []string{webRedirect}}, ErrInvalidClientMetadata},
		{"nbsp in software id", RegistrationInput{SoftwareID: sp("a\u00a0b"), RedirectURIs: []string{webRedirect}}, ErrInvalidClientMetadata},
		{"NUL in software version", RegistrationInput{SoftwareVersion: sp("1\x00"), RedirectURIs: []string{webRedirect}}, ErrInvalidClientMetadata},
		{"nbsp in name", RegistrationInput{Name: sp("Cla\u00a0ude"), RedirectURIs: []string{webRedirect}}, ErrInvalidClientMetadata},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			_, _, err := e.svc.Register(ctx, tc.in)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(e.f.s.clients) != 0 {
				t.Error("a refused registration wrote a row")
			}
		})
	}
}

func TestRegister_AllowListApplies(t *testing.T) {
	e := newEnv(t)
	allow, err := ParseAllowList([]byte(`["claude.ai","localhost"]`), true)
	if err != nil {
		t.Fatal(err)
	}
	for uri, ok := range map[string]bool{
		webRedirect:                      true,
		loopRedirect:                     true,
		"https://evil.example/cb":        false,
		"https://claude.ai.evil.com/cb":  false,
		"https://chatgpt.com/connector/": false,
	} {
		_, _, err := e.svc.Register(ctx, RegistrationInput{Name: sp(uri), RedirectURIs: []string{uri}, Allow: allow})
		if ok && err != nil || !ok && !errors.Is(err, ErrRedirectNotAllowed) {
			t.Errorf("%s: err = %v, want ok=%v", uri, err, ok)
		}
	}
	// One URI outside the list refuses the whole registration.
	if _, _, err := e.svc.Register(ctx, RegistrationInput{RedirectURIs: []string{webRedirect, "https://evil.example/cb"}, Allow: allow}); !errors.Is(err, ErrRedirectNotAllowed) {
		t.Errorf("mixed: err = %v", err)
	}
}

func TestRegister_StoreFaults(t *testing.T) {
	for _, m := range []string{"ClientByMetadataHash", "InsertClient"} {
		e := newEnv(t)
		e.f.fail[m] = errFault
		if _, _, err := e.svc.Register(ctx, RegistrationInput{RedirectURIs: []string{webRedirect}}); !errors.Is(err, errFault) {
			t.Errorf("%s: err = %v", m, err)
		}
	}
}

// ---- Authorize ----

func TestAuthorize_Pending(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	in := authParams(c, webRedirect)
	in.Scope = "tickets:read openid"
	in.Resource = testIssuer + "/mcp/sse"
	r := e.authorize(in)
	if r.Kind != ResultPending || r.Handle == "" || r.Binding == "" || r.Handle == r.Binding {
		t.Fatalf("result = %+v", r)
	}
	if len(e.f.s.requests) != 1 {
		t.Fatal("no request stored")
	}
	for _, row := range e.f.s.requests {
		if row.handleHash != HashSecret(r.Handle) || row.bindingHash != HashSecret(r.Binding) {
			t.Error("the store must hold hashes of the handle and the binding")
		}
		if row.handleHash == r.Handle || row.bindingHash == r.Binding {
			t.Error("a raw value was stored")
		}
		if got := row.expiresAt.Sub(e.f.now); got != RequestTTL {
			t.Errorf("request lives %v", got)
		}
		if !row.redirectSent || row.redirectURI != webRedirect || *row.state != "st4te" ||
			*row.challenge != testChallenge || *row.resource != testIssuer+"/mcp" ||
			strings.Join(row.scopes, " ") != "tickets:read" || row.errorCode != nil {
			t.Errorf("row = %+v", row)
		}
	}
}

func TestAuthorize_NeverMarksClientUsed(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	e.authorize(authParams(c, webRedirect))
	bad := authParams(c, webRedirect)
	bad.ResponseType = "token"
	e.authorize(bad)
	e.authorize(authParams(Client{ClientID: "ghd_pc_unknown"}, webRedirect))
	for _, call := range e.f.calls {
		if call == "MarkClientUsed" {
			t.Errorf("authorize called %s", call)
		}
	}
	if e.f.s.clients[c.ID].LastUsedAt != nil {
		t.Error("authorize set last_used_at")
	}
}

func TestAuthorize_PageErrors(t *testing.T) {
	cases := []struct {
		name string
		mod  func(*AuthorizeInput, Client)
		want string
	}{
		{"no client id", func(in *AuthorizeInput, _ Client) { in.ClientID = "" }, PageUnknownApp},
		{"unknown client", func(in *AuthorizeInput, _ Client) { in.ClientID = "ghd_pc_00000000000000000000000000000000" }, PageUnknownApp},
		{"redirect not registered", func(in *AuthorizeInput, _ Client) { in.RedirectURI = "https://evil.example/cb" }, PageBadRedirect},
		{"redirect differs by a slash", func(in *AuthorizeInput, _ Client) { in.RedirectURI = webRedirect + "/" }, PageBadRedirect},
		{"redirect omitted with two registered", func(in *AuthorizeInput, _ Client) { in.RedirectURI = "" }, PageBadRedirect},
		{"repeated parameter", func(in *AuthorizeInput, _ Client) { in.Repeated = true }, PageInvalidRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			c := e.register("Claude", webRedirect, "https://claude.com/api/mcp/auth_callback")
			in := authParams(c, webRedirect)
			tc.mod(&in, c)
			r := e.authorize(in)
			if r.Kind != ResultPage || r.PageError != tc.want {
				t.Errorf("result = %+v, want page %s", r, tc.want)
			}
			if len(e.f.s.requests) != 0 {
				t.Error("a page error redirected or stored something")
			}
		})
	}
}

func TestAuthorize_UnknownClientOrBadRedirectNeverRedirects(t *testing.T) {
	e := newEnv(t)
	// A redirect URI the client did not register gets nothing, ever.
	c := e.register("Claude", webRedirect)
	in := authParams(c, "https://evil.example/cb")
	in.ResponseType = "token"
	if r := e.authorize(in); r.Kind != ResultPage {
		t.Errorf("result = %+v", r)
	}
	in.ClientID = "nope"
	in.RedirectURI = webRedirect
	if r := e.authorize(in); r.Kind != ResultPage || r.PageError != PageUnknownApp {
		t.Errorf("result = %+v", r)
	}
}

func TestAuthorize_RedirectOmitted(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	in := authParams(c, "")
	r := e.authorize(in)
	if r.Kind != ResultPending {
		t.Fatalf("one registered: %+v", r)
	}
	for _, row := range e.f.s.requests {
		if row.redirectSent || row.redirectURI != webRedirect {
			t.Errorf("redirect_sent=%v uri=%s", row.redirectSent, row.redirectURI)
		}
	}
}

func TestAuthorize_LoopbackAnyPort(t *testing.T) {
	e := newEnv(t)
	c := e.register("MCP Inspector", "http://localhost:6274/oauth/callback")
	r := e.authorize(authParams(c, "http://localhost:51234/oauth/callback"))
	if r.Kind != ResultPending {
		t.Fatalf("result = %+v", r)
	}
	for _, row := range e.f.s.requests {
		if row.redirectURI != "http://localhost:51234/oauth/callback" {
			t.Errorf("the presented URI, with its port, is where the browser goes: %s", row.redirectURI)
		}
	}
	for _, bad := range []string{"http://localhost:51234/other", "http://127.0.0.1:6274/oauth/callback", "https://localhost:6274/oauth/callback"} {
		if r := e.authorize(authParams(c, bad)); r.PageError != PageBadRedirect {
			t.Errorf("%s: %+v", bad, r)
		}
	}
}

func TestAuthorize_OwnHostRedirectRefused(t *testing.T) {
	e := newEnv(t)
	// A client that registered before BASE_URL moved to its host.
	id := uuid.New()
	e.f.s.clients[id] = &fakeClient{Client: Client{ID: id, ClientID: "ghd_pc_" + strings.Repeat("b", 32), RedirectURIs: []string{"https://help.example.com/cb"}}}
	r := e.authorize(authParams(Client{ClientID: "ghd_pc_" + strings.Repeat("b", 32)}, "https://help.example.com/cb"))
	if r.Kind != ResultPage || r.PageError != PageBadRedirect {
		t.Errorf("result = %+v", r)
	}
}

// A dev help desk on http://localhost:8080 is not a place an app can send the
// browser back to, but an app on another loopback port is.
func TestLoopbackIssuerRefusesItsOwnPort(t *testing.T) {
	f := newFake(time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC))
	svc := NewService(f, f, Config{Issuer: "http://localhost:8080"}, func() time.Time { return f.now })
	if _, _, err := svc.Register(ctx, RegistrationInput{RedirectURIs: []string{"http://localhost:8080/cb"}}); !errors.Is(err, ErrInvalidRedirect) {
		t.Errorf("own port: %v", err)
	}
	if _, _, err := svc.Register(ctx, RegistrationInput{RedirectURIs: []string{"http://127.0.0.1:8080/cb"}}); !errors.Is(err, ErrInvalidRedirect) {
		t.Errorf("own port as 127.0.0.1: %v", err)
	}
	if _, created, err := svc.Register(ctx, RegistrationInput{RedirectURIs: []string{"http://127.0.0.1:6274/cb"}}); err != nil || !created {
		t.Errorf("another port: created=%v err=%v", created, err)
	}
}

func TestAuthorize_AllowListChecked(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	allow, _ := ParseAllowList([]byte(`["chatgpt.com"]`), true)
	in := authParams(c, webRedirect)
	in.Allow = allow
	if r := e.authorize(in); r.Kind != ResultPage || r.PageError != PageBadRedirect {
		t.Errorf("result = %+v", r)
	}
	// An allow-list that could not be read admits nothing, even when ignored.
	bad, err := ParseAllowList([]byte(`{`), true)
	if err == nil {
		t.Fatal("want an error")
	}
	in.Allow = bad
	if r := e.authorize(in); r.Kind != ResultPage {
		t.Errorf("an unreadable list admitted a request: %+v", r)
	}
}

func TestAuthorize_AppErrors(t *testing.T) {
	cases := []struct {
		name string
		mod  func(*AuthorizeInput)
		want string
	}{
		{"response_type token", func(in *AuthorizeInput) { in.ResponseType = "token" }, "unsupported_response_type"},
		{"response_type missing", func(in *AuthorizeInput) { in.ResponseType = "" }, "unsupported_response_type"},
		{"request object", func(in *AuthorizeInput) { in.HasRequestObject = true }, "invalid_request"},
		{"plain PKCE", func(in *AuthorizeInput) { in.CodeChallengeMethod = "plain" }, "invalid_request"},
		{"method missing", func(in *AuthorizeInput) { in.CodeChallengeMethod = "" }, "invalid_request"},
		{"challenge missing", func(in *AuthorizeInput) { in.CodeChallenge = "" }, "invalid_request"},
		{"challenge too short", func(in *AuthorizeInput) { in.CodeChallenge = testChallenge[:42] }, "invalid_request"},
		{"challenge not base64url", func(in *AuthorizeInput) { in.CodeChallenge = testChallenge[:42] + "+" }, "invalid_request"},
		{"state too long", func(in *AuthorizeInput) { in.State = strings.Repeat("s", 1025) }, "invalid_request"},
		{"state with NUL", func(in *AuthorizeInput) { in.State = "a\x00b" }, "invalid_request"},
		{"state only NUL", func(in *AuthorizeInput) { in.State = "\x00" }, "invalid_request"},
		{"state not UTF-8", func(in *AuthorizeInput) { in.State = "a\xffb" }, "invalid_request"},
		{"settings scope", func(in *AuthorizeInput) { in.Scope = "settings:write" }, "invalid_scope"},
		{"foreign resource", func(in *AuthorizeInput) { in.Resource = "https://other.example/mcp" }, "invalid_target"},
	}
	for _, tc := range cases {
		t.Run(tc.name+" untrusted", func(t *testing.T) {
			e := newEnv(t)
			c := e.register("Claude", webRedirect)
			in := authParams(c, webRedirect)
			tc.mod(&in)
			r := e.authorize(in)
			if r.Kind != ResultErrorRequest || r.Handle == "" || r.Binding == "" {
				t.Fatalf("an untrusted client must get an error request, got %+v", r)
			}
			for _, row := range e.f.s.requests {
				if row.errorCode == nil || *row.errorCode != tc.want || row.challenge != nil || row.scopes != nil || row.resource != nil {
					t.Errorf("row = %+v", row)
				}
				if strings.HasPrefix(tc.name, "state") && row.state != nil {
					t.Errorf("a state the store cannot take was kept: %q", *row.state)
				}
			}
		})
	}
}

// Authorize never redirects to a client's address by itself. A client that has
// had a code exchanged, by anyone, for any account, earns nothing: whoever can
// register a client and approve it with their own account could otherwise turn
// /oauth/authorize into an open redirector. The error is a row and the person
// clicks the "Return to" link the consent page builds from it.
func TestAuthorize_NeverRedirectsOnItsOwn(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	if _, out := e.exchange(done); out != Issued {
		t.Fatalf("exchange: %v", out)
	}
	in := authParams(done.client, webRedirect)
	in.ResponseType = "x"
	r := e.authorize(in)
	if r.Kind != ResultErrorRequest || r.Handle == "" || r.Binding == "" {
		t.Fatalf("got %+v, want an error request and no redirect", r)
	}
	// The owner's connection is gone, and the client is just as untrusted.
	if _, err := e.svc.RevokeAllForUser(ctx, e.user.id, e.user.id, ReasonOwner); err != nil {
		t.Fatal(err)
	}
	if r := e.authorize(in); r.Kind != ResultErrorRequest {
		t.Fatalf("after the connection went: %+v", r)
	}
}

// The pending caps are per origin (the limiter's address or /64 key), so one
// address cannot lock everybody else out of an app or out of the help desk.
func TestAuthorize_PendingCaps(t *testing.T) {
	as := func(e *env, c Client, redirect, origin string) AuthorizeResult {
		in := authParams(c, redirect)
		in.OriginKey = origin
		return e.authorize(in)
	}
	t.Run("per origin and client", func(t *testing.T) {
		e := newEnv(t)
		c := e.register("Claude", webRedirect)
		for i := 0; i < MaxPendingPerOriginClient; i++ {
			if r := as(e, c, webRedirect, "attacker"); r.Kind != ResultPending {
				t.Fatalf("request %d: %+v", i, r)
			}
		}
		if r := as(e, c, webRedirect, "attacker"); r.Kind != ResultPage || r.PageError != PageRateLimited {
			t.Errorf("over the cap: %+v", r)
		}
		// Error requests are rows and count.
		bad := authParams(c, webRedirect)
		bad.OriginKey, bad.ResponseType = "attacker", "token"
		if r := e.authorize(bad); r.PageError != PageRateLimited {
			t.Errorf("an error request over the cap: %+v", r)
		}
		// Another origin can still connect to the same app.
		if r := as(e, c, webRedirect, "someone-else"); r.Kind != ResultPending {
			t.Errorf("another origin is locked out by the attacker's rows: %+v", r)
		}
		// Expired requests do not count.
		e.f.now = e.f.now.Add(RequestTTL + time.Second)
		if r := as(e, c, webRedirect, "attacker"); r.Kind != ResultPending {
			t.Errorf("after expiry: %+v", r)
		}
	})
	t.Run("an approved request is not pending: a shared address is not used up by success", func(t *testing.T) {
		e := newEnv(t)
		c := e.register("Claude", webRedirect)
		for i := 0; i < MaxPendingPerOriginClient+3; i++ {
			in := authParams(c, webRedirect)
			in.OriginKey = "office"
			r := e.authorize(in)
			if r.Kind != ResultPending {
				t.Fatalf("connection %d: %+v", i, r)
			}
			if _, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id,
				ShownRole: e.user.role, Scopes: Grantable()}); err != nil {
				t.Fatalf("approve %d: %v", i, err)
			}
		}
	})
	t.Run("per origin in all", func(t *testing.T) {
		e := newEnv(t)
		c := e.register("Claude", webRedirect)
		for i := 0; i < MaxPendingPerOrigin; i++ {
			id := uuid.New()
			e.f.s.requests[id] = &fakeRequest{id: id, clientID: uuid.New(), originKey: "attacker", expiresAt: e.f.now.Add(time.Minute)}
		}
		if r := as(e, c, webRedirect, "attacker"); r.Kind != ResultPage || r.PageError != PageRateLimited {
			t.Errorf("over the per-origin cap, across apps: %+v", r)
		}
		if r := as(e, c, webRedirect, "someone-else"); r.Kind != ResultPending {
			t.Errorf("another origin: %+v", r)
		}
	})
	t.Run("the last-resort row bound", func(t *testing.T) {
		e := newEnv(t)
		c := e.register("Claude", webRedirect)
		for i := 0; i < MaxPendingTotal; i++ {
			id := uuid.New()
			e.f.s.requests[id] = &fakeRequest{id: id, clientID: uuid.New(), originKey: id.String(), expiresAt: e.f.now.Add(time.Minute)}
		}
		if r := as(e, c, webRedirect, "anyone"); r.Kind != ResultPage || r.PageError != PageRateLimited {
			t.Errorf("over the total cap: %+v", r)
		}
	})
	t.Run("a handler that sends no origin shares one bucket", func(t *testing.T) {
		e := newEnv(t)
		c := e.register("Claude", webRedirect)
		for i := 0; i < MaxPendingPerOriginClient; i++ {
			as(e, c, webRedirect, "")
		}
		if r := as(e, c, webRedirect, ""); r.PageError != PageRateLimited {
			t.Errorf("an empty origin key is one origin, not no limit: %+v", r)
		}
	})
	t.Run("the cap is stated", func(t *testing.T) {
		if MaxPendingPerOriginClient != 10 || MaxPendingPerOrigin != 100 || MaxPendingTotal != 100000 {
			t.Errorf("caps = %d, %d, %d", MaxPendingPerOriginClient, MaxPendingPerOrigin, MaxPendingTotal)
		}
	})
}

// A client the cap would refuse is not refused: the oldest never-used client
// goes instead, so the cap is a row bound and not a lock-out.
func TestRegister_EvictsTheOldestUnusedClientAtTheCap(t *testing.T) {
	e := newEnv(t)
	var oldest uuid.UUID
	for i := 0; i < MaxUnusedClients; i++ {
		id := uuid.New()
		e.f.s.clients[id] = &fakeClient{metadataHash: id.String(), Client: Client{
			ID: id, ClientID: id.String(), CreatedAt: e.f.now.Add(time.Duration(i) * time.Second),
		}}
		if i == 0 {
			oldest = id
		}
	}
	// Protected: a used client, and one with a live request, however old.
	used := uuid.New()
	now := e.f.now
	e.f.s.clients[used] = &fakeClient{metadataHash: "used", Client: Client{ID: used, CreatedAt: e.f.now.Add(-time.Hour), LastUsedAt: &now}}
	live := uuid.New()
	e.f.s.clients[live] = &fakeClient{metadataHash: "live", Client: Client{ID: live, ClientID: "live", CreatedAt: e.f.now.Add(-time.Hour)}}
	e.f.s.requests[uuid.New()] = &fakeRequest{clientID: live, expiresAt: e.f.now.Add(time.Minute)}

	c, created, err := e.svc.Register(ctx, RegistrationInput{Name: sp("One more"), RedirectURIs: []string{webRedirect}})
	if err != nil || !created {
		t.Fatalf("err=%v created=%v: a registration at the cap must succeed", err, created)
	}
	if e.f.s.clients[oldest] != nil {
		t.Error("the oldest never-used client was not evicted")
	}
	if e.f.s.clients[used] == nil || e.f.s.clients[live] == nil {
		t.Error("a used client or one with a live request was evicted")
	}
	if e.f.s.clients[c.ID] == nil {
		t.Error("the new client is not stored")
	}
	unused := 0
	for _, x := range e.f.s.clients {
		if x.LastUsedAt == nil {
			unused++
		}
	}
	if unused > MaxUnusedClients+1 { // the live-request client may keep the count one over
		t.Errorf("%d never-used clients", unused)
	}
	// A known registration is not a new row.
	if _, created, err := e.svc.Register(ctx, RegistrationInput{Name: sp("One more"), RedirectURIs: []string{webRedirect}}); err != nil || created {
		t.Errorf("known client: err=%v created=%v", err, created)
	}
}

// A client id that is not what this help desk hands out never reaches a query:
// it is an unknown app, whatever bytes it holds.
func TestClientIDShapeIsCheckedBeforeAnyQuery(t *testing.T) {
	for name, id := range map[string]string{
		"empty": "", "NUL": "ghd_pc_\x00" + strings.Repeat("a", 31), "upper case": "ghd_pc_" + strings.Repeat("A", 32),
		"short": "ghd_pc_abc", "long": "ghd_pc_" + strings.Repeat("a", 33), "not UTF-8": "ghd_pc_\xff" + strings.Repeat("a", 31),
		"no prefix": strings.Repeat("a", 39),
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			c := e.register("Claude", webRedirect)
			e.f.calls = nil
			in := authParams(c, webRedirect)
			in.ClientID = id
			if r := e.authorize(in); r.Kind != ResultPage || r.PageError != PageUnknownApp {
				t.Errorf("authorize: %+v", r)
			}
			if _, err := e.svc.Client(ctx, id); !errors.Is(err, ErrUnknownClient) {
				t.Errorf("Client: %v", err)
			}
			if _, out, err := e.svc.Refresh(ctx, RefreshInput{RefreshToken: "x", ClientID: id}); !errors.Is(err, ErrUnknownClient) || out != 0 {
				t.Errorf("Refresh: out=%v err=%v", out, err)
			}
			if _, out, err := e.svc.Exchange(ctx, ExchangeInput{Code: "x", ClientID: id}); !errors.Is(err, ErrUnknownClient) || out != 0 {
				t.Errorf("Exchange: out=%v err=%v", out, err)
			}
			if err := e.svc.Revoke(ctx, id, "x"); err != nil {
				t.Errorf("Revoke always succeeds: %v", err)
			}
			if len(e.f.calls) != 0 {
				t.Errorf("a malformed client id reached the store: %v", e.f.calls)
			}
		})
	}
}

// A client cleaned up, or evicted, between being read and the insert is an
// unknown app, not a fault.
func TestAuthorize_ClientGoneUnderTheInsertIsUnknownApp(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	e.f.fail["InsertRequest"] = ErrClientGone
	r, err := e.svc.Authorize(ctx, authParams(c, webRedirect))
	if err != nil || r.Kind != ResultPage || r.PageError != PageUnknownApp {
		t.Errorf("r=%+v err=%v", r, err)
	}
}

func TestAuthorize_StoreFault(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	e.f.fail["InsertRequest"] = errFault
	if _, err := e.svc.Authorize(ctx, authParams(c, webRedirect)); !errors.Is(err, errFault) {
		t.Errorf("err = %v", err)
	}
}

// ---- Lookup ----

func TestLookup(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	r := e.authorize(authParams(c, webRedirect))

	req, view, err := e.svc.Lookup(ctx, r.Handle, r.Binding, uuid.Nil)
	if err != nil || !view.FirstSeen || view.ExistingConnections != 0 || req.Client.ClientID != c.ClientID ||
		req.RedirectURI != webRedirect || req.Resource != testIssuer+"/mcp" || req.CodeChallenge != testChallenge {
		t.Fatalf("req=%+v view=%+v err=%v", req, view, err)
	}

	if _, _, err := e.svc.Lookup(ctx, r.Handle, "someone else's binding", uuid.Nil); !errors.Is(err, ErrOtherBrowser) {
		t.Errorf("wrong binding: %v", err)
	}
	if _, _, err := e.svc.Lookup(ctx, r.Handle, "", uuid.Nil); !errors.Is(err, ErrOtherBrowser) {
		t.Errorf("no binding: %v", err)
	}
	if _, _, err := e.svc.Lookup(ctx, "no such handle", r.Binding, uuid.Nil); !errors.Is(err, ErrRequestNotFound) {
		t.Errorf("unknown handle: %v", err)
	}
	e.f.now = e.f.now.Add(RequestTTL)
	if _, _, err := e.svc.Lookup(ctx, r.Handle, r.Binding, uuid.Nil); !errors.Is(err, ErrRequestNotFound) {
		t.Errorf("expired: %v", err)
	}
}

func TestLookup_ExistingConnectionsAndFirstSeen(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	r := e.authorize(authParams(done.client, webRedirect))
	_, view, err := e.svc.Lookup(ctx, r.Handle, r.Binding, e.user.id)
	if err != nil || view.FirstSeen || view.ExistingConnections != 1 {
		t.Errorf("view = %+v err=%v", view, err)
	}
	_, view, _ = e.svc.Lookup(ctx, r.Handle, r.Binding, uuid.Nil)
	if view.ExistingConnections != 0 {
		t.Error("without a person there is no count")
	}
	// An approved request is no longer a request.
	if _, _, err := e.svc.Lookup(ctx, done.handle, done.binding, e.user.id); !errors.Is(err, ErrRequestNotFound) {
		t.Errorf("approved request: %v", err)
	}
}

func TestLookup_ErrorRequestNeedsNoPerson(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	in := authParams(c, webRedirect)
	in.ResponseType = "token"
	r := e.authorize(in)
	req, view, err := e.svc.Lookup(ctx, r.Handle, r.Binding, uuid.Nil)
	if err != nil || req.ErrorCode == nil || *req.ErrorCode != "unsupported_response_type" || view != (View{}) {
		t.Errorf("req=%+v view=%+v err=%v", req, view, err)
	}
}

// ---- Approve ----

func TestApprove_IssuesCodeAndConnection(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	r := e.authorize(authParams(c, webRedirect))
	to, err := e.svc.Approve(ctx, ApproveInput{
		Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser,
		Scopes: []string{"tickets:read", "tickets:write"},
	})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(to)
	if err != nil || !strings.HasPrefix(to, webRedirect+"?") {
		t.Fatalf("redirect = %q", to)
	}
	q := u.Query()
	if q.Get("code") == "" || q.Get("state") != "st4te" || q.Get("iss") != testIssuer {
		t.Errorf("query = %v", q)
	}

	g := e.onlyGrant()
	if g.userID != e.user.id || g.clientID != c.ID || strings.Join(g.scopes, " ") != "tickets:read tickets:write" ||
		g.resource != testIssuer+"/mcp" || g.expiresAt.Sub(e.f.now) != GrantTTL {
		t.Errorf("grant = %+v", g)
	}
	for _, row := range e.f.s.requests {
		if row.userID == nil || *row.grantID != g.id || *row.codeHash != HashSecret(q.Get("code")) ||
			*row.codeHash == q.Get("code") || row.codeExpires.Sub(e.f.now) != CodeTTL {
			t.Errorf("request = %+v", row)
		}
	}
	if e.f.s.clients[c.ID].LastUsedAt == nil {
		t.Error("approval marks the client used")
	}

	if len(e.f.s.audit) != 1 {
		t.Fatalf("audit = %v", e.auditActions())
	}
	a := e.f.s.audit[0]
	if a.EntityType != "oauth_grant" || a.Action != "connection_approved" || a.EntityID != g.id ||
		a.ActorID == nil || *a.ActorID != e.user.id || a.Before != nil {
		t.Errorf("entry = %+v", a)
	}
	want := map[string]any{
		"client_name": "Claude", "redirect_host": "claude.ai", "redirect_kind": "web",
		"scopes": "tickets:read,tickets:write", "owner_user_id": e.user.id.String(),
	}
	if len(a.After) != len(want) {
		t.Errorf("after = %v", a.After)
	}
	for k, v := range want {
		if a.After[k] != v {
			t.Errorf("after[%s] = %v, want %v", k, a.After[k], v)
		}
	}
}

func TestApprove_LocksThePersonFirst(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	r := e.authorize(authParams(c, webRedirect))
	e.f.calls = nil
	if _, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read"}}); err != nil {
		t.Fatal(err)
	}
	if len(e.f.calls) == 0 || e.f.calls[0] != "LockUser" {
		t.Errorf("calls = %v: LockUser must be the first statement", e.f.calls)
	}
}

func TestApprove_RedirectKeepsLoopbackPort(t *testing.T) {
	e := newEnv(t)
	c := e.register("Inspector", "http://localhost:6274/oauth/callback")
	r := e.authorize(authParams(c, "http://localhost:51234/oauth/callback"))
	to, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read"}})
	if err != nil || !strings.HasPrefix(to, "http://localhost:51234/oauth/callback?code=") {
		t.Fatalf("to=%q err=%v", to, err)
	}
	if a := e.f.s.audit[0]; a.After["redirect_kind"] != "loopback" || a.After["redirect_host"] != "localhost" {
		t.Errorf("entry = %v", a.After)
	}
}

func TestApprove_NoStateNoStateParam(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	in := authParams(c, webRedirect)
	in.State = ""
	r := e.authorize(in)
	to, _ := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read"}})
	if u, _ := url.Parse(to); u.Query().Has("state") {
		t.Errorf("no state was sent, none comes back: %s", to)
	}
}

func TestApprove_Refusals(t *testing.T) {
	cases := []struct {
		name string
		mod  func(e *env, in *ApproveInput, r AuthorizeResult)
		want error
	}{
		{"other browser", func(e *env, in *ApproveInput, r AuthorizeResult) { in.Binding = "another browser's" }, ErrOtherBrowser},
		{"no binding", func(e *env, in *ApproveInput, r AuthorizeResult) { in.Binding = "" }, ErrOtherBrowser},
		{"unknown handle", func(e *env, in *ApproveInput, r AuthorizeResult) { in.Handle = "nope" }, ErrRequestNotFound},
		{"expired", func(e *env, in *ApproveInput, r AuthorizeResult) { e.f.now = e.f.now.Add(RequestTTL) }, ErrRequestNotFound},
		{"role changed", func(e *env, in *ApproveInput, r AuthorizeResult) { e.user.role = user.RoleStaff }, ErrRoleChanged},
		{"shown role wrong", func(e *env, in *ApproveInput, r AuthorizeResult) { in.ShownRole = user.RoleAdmin }, ErrRoleChanged},
		{"disabled", func(e *env, in *ApproveInput, r AuthorizeResult) { e.user.disabled = true }, ErrUserNotEligible},
		{"deleted", func(e *env, in *ApproveInput, r AuthorizeResult) { now := e.f.now; e.user.deleted = &now }, ErrUserNotEligible},
		{"service account", func(e *env, in *ApproveInput, r AuthorizeResult) { e.user.service = true }, ErrUserNotEligible},
		{"unknown person", func(e *env, in *ApproveInput, r AuthorizeResult) { in.UserID = uuid.New() }, ErrUserNotEligible},
		{"no scopes", func(e *env, in *ApproveInput, r AuthorizeResult) { in.Scopes = nil }, ErrInvalidScope},
		{"unknown scope", func(e *env, in *ApproveInput, r AuthorizeResult) { in.Scopes = []string{"settings:write"} }, ErrInvalidScope},
		{"allow-list no longer admits", func(e *env, in *ApproveInput, r AuthorizeResult) {
			in.Allow, _ = ParseAllowList([]byte(`["chatgpt.com"]`), true)
		}, ErrRedirectNotAllowed},
		{"allow-list unreadable", func(e *env, in *ApproveInput, r AuthorizeResult) {
			in.Allow, _ = ParseAllowList([]byte(`oops`), true)
		}, ErrRedirectNotAllowed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			c := e.register("Claude", webRedirect)
			r := e.authorize(authParams(c, webRedirect))
			in := ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read"}}
			tc.mod(e, &in, r)
			_, err := e.svc.Approve(ctx, in)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(e.f.s.grants) != 0 || len(e.f.s.audit) != 0 || e.f.s.clients[c.ID].LastUsedAt != nil {
				t.Error("a refused approval left a connection, an entry or a used client behind")
			}
			for _, row := range e.f.s.requests {
				if row.userID != nil || row.codeHash != nil {
					t.Error("a refused approval touched the request")
				}
			}
		})
	}
}

func TestConsent_ScopesSubsetOnly(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	in := authParams(c, webRedirect)
	in.Scope = "tickets:read"
	r := e.authorize(in)
	_, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read", "tickets:write"}})
	if !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("asking for more than the app asked: %v", err)
	}
	// Choosing only write grants read with it: write implies read.
	in.Scope = ""
	r = e.authorize(in)
	if _, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:write"}}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(e.onlyGrant().scopes, " "); got != "tickets:read tickets:write" {
		t.Errorf("scopes = %s", got)
	}
}

func TestApprove_ErrorRequestIsNotApprovable(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	in := authParams(c, webRedirect)
	in.ResponseType = "token"
	r := e.authorize(in)
	_, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read"}})
	if !errors.Is(err, ErrRequestNotFound) {
		t.Errorf("err = %v", err)
	}
}

func TestApprove_UsedHandleIsGone(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	_, err := e.svc.Approve(ctx, ApproveInput{Handle: done.handle, Binding: done.binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read"}})
	if !errors.Is(err, ErrRequestNotFound) {
		t.Errorf("approving twice: %v", err)
	}
	if len(e.f.s.grants) != 1 {
		t.Errorf("%d grants", len(e.f.s.grants))
	}
}

func TestConsent_TwentyFirstRefused(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	for i := 0; i < MaxGrantsPerUser; i++ {
		id := uuid.New()
		e.f.s.grants[id] = &fakeGrant{id: id, userID: e.user.id, clientID: c.ID, scopes: []string{"tickets:read"}, expiresAt: e.f.now.Add(time.Hour)}
	}
	r := e.authorize(authParams(c, webRedirect))
	in := ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read"}}
	if _, err := e.svc.Approve(ctx, in); !errors.Is(err, ErrTooManyConnections) {
		t.Fatalf("err = %v", err)
	}
	if len(e.f.s.grants) != MaxGrantsPerUser || len(e.f.s.audit) != 0 {
		t.Error("the 21st attempt changed something")
	}
	// Disconnecting older ones in the same approval makes room.
	in.DisconnectOlder = true
	if _, err := e.svc.Approve(ctx, in); err != nil {
		t.Fatalf("with disconnect_older: %v", err)
	}
	if len(e.f.s.grants) != 1 {
		t.Errorf("%d grants", len(e.f.s.grants))
	}
}

func TestConsent_TwoConnectionsSameApp(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	for i := 0; i < 2; i++ {
		r := e.authorize(authParams(c, webRedirect))
		if _, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read"}}); err != nil {
			t.Fatalf("approval %d: %v", i, err)
		}
	}
	if len(e.f.s.grants) != 2 {
		t.Errorf("%d grants, want 2: one per device", len(e.f.s.grants))
	}
}

func TestConsent_DisconnectOlder(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	other := e.register("Other", "https://chatgpt.com/cb")
	redirects := map[string]string{c.ClientID: webRedirect, other.ClientID: "https://chatgpt.com/cb"}
	mk := func(client Client) uuid.UUID {
		before := map[uuid.UUID]bool{}
		for id := range e.f.s.grants {
			before[id] = true
		}
		r := e.authorize(authParams(client, redirects[client.ClientID]))
		if _, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read"}}); err != nil {
			t.Fatal(err)
		}
		for id := range e.f.s.grants {
			if !before[id] {
				return id
			}
		}
		t.Fatal("no new connection")
		return uuid.Nil
	}
	oldA := mk(c)
	e.f.now = e.f.now.Add(time.Minute)
	oldB := mk(c)
	keep := mk(other)
	e.f.s.audit = nil

	e.f.now = e.f.now.Add(time.Minute)
	r := e.authorize(authParams(c, webRedirect))
	if _, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read"}, DisconnectOlder: true}); err != nil {
		t.Fatal(err)
	}
	if e.f.s.grants[oldA] != nil || e.f.s.grants[oldB] != nil {
		t.Error("the older connections to this app were not deleted")
	}
	if e.f.s.grants[keep] == nil {
		t.Error("another app's connection was deleted")
	}
	if len(e.f.s.grants) != 2 {
		t.Errorf("%d grants, want the other app's and the new one", len(e.f.s.grants))
	}
	replaced := 0
	for _, a := range e.f.s.audit {
		if a.Action == "connection_revoked" {
			replaced++
			if a.Before["connection_reason"] != "replaced" || a.After != nil || a.ActorID == nil || *a.ActorID != e.user.id {
				t.Errorf("entry = %+v", a)
			}
		}
	}
	if replaced != 2 || len(e.f.s.audit) != 3 {
		t.Errorf("audit = %v", e.auditActions())
	}
}

func TestConsent_AuditRolledBackWithTheChange(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	r := e.authorize(authParams(c, webRedirect))
	e.f.fail["audit.Create"] = errFault
	_, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read"}})
	if !errors.Is(err, errFault) {
		t.Fatalf("err = %v", err)
	}
	if len(e.f.s.grants) != 0 || e.f.s.clients[c.ID].LastUsedAt != nil {
		t.Error("the approval survived its failed audit entry")
	}
	for _, row := range e.f.s.requests {
		if row.userID != nil {
			t.Error("the request stayed approved")
		}
	}
	// And the person can try again.
	delete(e.f.fail, "audit.Create")
	if _, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read"}}); err != nil {
		t.Errorf("retry: %v", err)
	}
}

// ---- Deny ----

func TestConsent_DenyRedirectsAccessDenied(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	r := e.authorize(authParams(c, webRedirect))
	to, err := e.svc.Deny(ctx, r.Handle, r.Binding, AllowList{})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(to)
	q := u.Query()
	if !strings.HasPrefix(to, webRedirect+"?") || q.Get("error") != "access_denied" || q.Get("state") != "st4te" || q.Get("iss") != testIssuer {
		t.Errorf("to = %q", to)
	}
	if len(e.f.s.requests) != 0 {
		t.Error("the request survived")
	}
	if _, err := e.svc.Deny(ctx, r.Handle, r.Binding, AllowList{}); !errors.Is(err, ErrRequestNotFound) {
		t.Errorf("denying twice: %v", err)
	}
}

func TestConsent_DenyRefusals(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	r := e.authorize(authParams(c, webRedirect))
	if _, err := e.svc.Deny(ctx, r.Handle, "another browser", AllowList{}); !errors.Is(err, ErrOtherBrowser) {
		t.Errorf("other browser: %v", err)
	}
	if len(e.f.s.requests) != 1 {
		t.Error("another browser's deny deleted the request")
	}
	if _, err := e.svc.Deny(ctx, "nope", r.Binding, AllowList{}); !errors.Is(err, ErrRequestNotFound) {
		t.Errorf("unknown: %v", err)
	}
}

// An error request is dismissed by following its own link, never denied: deny
// would tell the app access_denied, which is not its error. It is not found,
// and stays to be read.
func TestConsent_DenyRefusesAnErrorRequest(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	in := authParams(c, webRedirect)
	in.ResponseType = "token"
	r := e.authorize(in)
	if _, err := e.svc.Deny(ctx, r.Handle, r.Binding, AllowList{}); !errors.Is(err, ErrRequestNotFound) {
		t.Errorf("err = %v, want ErrRequestNotFound", err)
	}
	if len(e.f.s.requests) != 1 {
		t.Error("the error request was deleted")
	}
}

// The allow-list is read again at deny: a request made before an administrator
// narrowed it sends no click to an address it now refuses, and is left to
// expire.
func TestConsent_DenyReadsTheAllowListAgain(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	r := e.authorize(authParams(c, webRedirect))
	narrowed, err := ParseAllowList([]byte(`["other.example"]`), true)
	if err != nil {
		t.Fatal(err)
	}
	to, err := e.svc.Deny(ctx, r.Handle, r.Binding, narrowed)
	if !errors.Is(err, ErrRedirectNotAllowed) || to != "" {
		t.Errorf("to=%q err=%v, want ErrRedirectNotAllowed", to, err)
	}
	if len(e.f.s.requests) != 1 {
		t.Error("the request was deleted")
	}
}

// ---- LookupToken, Touch ----

func TestLookupToken(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	pair, out := e.exchange(done)
	if out != Issued {
		t.Fatalf("outcome = %v", out)
	}
	info, err := e.svc.LookupToken(ctx, pair.Access)
	if err != nil || info.UserID != e.user.id || info.Role != string(user.RoleUser) || strings.Join(info.Scopes, " ") != "tickets:read tickets:write" ||
		info.Resource != testIssuer+"/mcp" || info.GrantID != e.onlyGrant().id {
		t.Fatalf("info = %+v err=%v", info, err)
	}
	for name, tok := range map[string]string{
		"refresh token as access token": pair.Refresh,
		"no prefix":                     strings.TrimPrefix(pair.Access, AccessPrefix),
		"empty":                         "",
		"unknown":                       AccessPrefix + "AAAA",
	} {
		if _, err := e.svc.LookupToken(ctx, tok); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// Expired token, expired connection.
	e.f.now = e.f.now.Add(AccessTTL)
	if _, err := e.svc.LookupToken(ctx, pair.Access); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired token: %v", err)
	}
	if err := e.svc.Touch(ctx, info.GrantID); err != nil || e.onlyGrant().lastUsedAt == nil {
		t.Errorf("touch: %v", err)
	}
	e.f.fail["LookupToken"] = errFault
	if _, err := e.svc.LookupToken(ctx, pair.Access); !errors.Is(err, errFault) {
		t.Errorf("a store fault is not a miss: %v", err)
	}
}

// ---- List ----

func TestListForUserAndAll(t *testing.T) {
	e := newEnv(t)
	a := e.approved(webRedirect, "")
	other := e.f.addUser(user.RoleStaff)
	r := e.authorize(authParams(a.client, loopRedirect))
	if _, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: other.id, ShownRole: user.RoleStaff, Scopes: []string{"tickets:read"}}); err != nil {
		t.Fatal(err)
	}
	mine, err := e.svc.ListForUser(ctx, e.user.id)
	if err != nil || len(mine) != 1 || mine[0].UserID != e.user.id || mine[0].Client.Name == nil || *mine[0].Client.Name != "Claude" {
		t.Fatalf("mine = %+v err=%v", mine, err)
	}
	all, total, err := e.svc.ListAll(ctx, nil, 10, 0)
	if err != nil || total != 2 || len(all) != 2 {
		t.Fatalf("all = %d total=%d err=%v", len(all), total, err)
	}
	for _, g := range all {
		if g.Owner.ID != g.UserID || g.Owner.Email == "" {
			t.Errorf("owner = %+v", g.Owner)
		}
	}
	page, total, _ := e.svc.ListAll(ctx, &a.client.ID, 1, 1)
	if total != 2 || len(page) != 1 {
		t.Errorf("page = %d total=%d", len(page), total)
	}
	none := uuid.New()
	if page, total, _ := e.svc.ListAll(ctx, &none, 10, 0); total != 0 || len(page) != 0 {
		t.Error("an unknown app has no connections")
	}
}

// ---- Cleanup ----

func TestCleanup_RunsEveryStatement(t *testing.T) {
	e := newEnv(t)
	e.f.calls = nil
	if err := e.svc.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	want := []string{"CleanupRequests", "CleanupTokens", "CleanupGrants", "CleanupClients"}
	if strings.Join(e.f.calls, ",") != strings.Join(want, ",") {
		t.Errorf("calls = %v", e.f.calls)
	}
}

func TestCleanup_OneFailureDoesNotStopTheRest(t *testing.T) {
	for _, failing := range []string{"CleanupRequests", "CleanupTokens", "CleanupGrants", "CleanupClients"} {
		t.Run(failing, func(t *testing.T) {
			e := newEnv(t)
			e.f.fail[failing] = errFault
			e.f.calls = nil
			err := e.svc.Cleanup(ctx)
			if !errors.Is(err, errFault) {
				t.Fatalf("err = %v", err)
			}
			if len(e.f.calls) != 4 {
				t.Errorf("calls = %v: a failure stopped the rest", e.f.calls)
			}
			if !strings.Contains(err.Error(), "cleaning up") {
				t.Errorf("err = %v does not say which statement failed", err)
			}
		})
	}
	e := newEnv(t)
	e.f.fail["CleanupTokens"] = errFault
	e.f.fail["CleanupGrants"] = errors.New("second fault")
	err := e.svc.Cleanup(ctx)
	var multi interface{ Unwrap() []error }
	if !errors.As(err, &multi) || len(multi.Unwrap()) != 2 {
		t.Errorf("err = %v: want both failures kept", err)
	}
}

func TestConnectionToken_OwnerStateDecidedByService(t *testing.T) {
	cases := map[string]func(*fakeUser){
		"disabled":        func(u *fakeUser) { u.disabled = true },
		"deleted":         func(u *fakeUser) { n := time.Now(); u.deleted = &n },
		"service account": func(u *fakeUser) { u.service = true },
	}
	for name, mod := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			pair, _ := e.exchange(e.approved(webRedirect, ""))
			mod(e.user)
			if _, err := e.svc.LookupToken(ctx, pair.Access); !errors.Is(err, ErrNotFound) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

// A read that fails after a concurrent registration is a fault, not "not found":
// the two sentinels must not read as the answer to the other one.
func TestRegister_AStoreFaultAfterInsertIsNotNotFound(t *testing.T) {
	e := newEnv(t)
	in := RegistrationInput{Name: sp("Claude"), RedirectURIs: []string{webRedirect}}
	_, _, _ = e.svc.Register(ctx, in)
	// The first read misses (the race), the insert collides, and the re-read faults.
	racing := &faultAfterMiss{fake: e.f}
	svc := NewService(racing, e.f, Config{Issuer: testIssuer}, func() time.Time { return e.f.now })
	_, _, err := svc.Register(ctx, in)
	if err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrClientExists) {
		t.Fatalf("a fault must be the error, and not a sentinel: %v", err)
	}
	if !errors.Is(err, errFault) {
		t.Fatalf("the fault is wrapped: %v", err)
	}
}

// faultAfterMiss misses the first read and then faults every read.
type faultAfterMiss struct {
	*fake
	missed bool
}

func (m *faultAfterMiss) ClientByMetadataHash(context.Context, string) (Client, bool, error) {
	if !m.missed {
		m.missed = true
		return Client{}, false, nil
	}
	return Client{}, false, errFault
}

// TestAuthorize_OddHostNeverRedirects: an authorization request for a host that
// registration refuses is never sent on; it is the consent page's error.
func TestAuthorize_OddHostNeverRedirects(t *testing.T) {
	for _, uri := range []string{"https://1.2.3.4.5/cb", "https://a.-b.example/cb"} {
		e := newEnv(t)
		c := e.register("Claude", webRedirect)
		if r := e.authorize(authParams(c, uri)); r.Kind != ResultPage {
			t.Errorf("authorize(%q) result = %+v, want a page", uri, r)
		}
	}
}
