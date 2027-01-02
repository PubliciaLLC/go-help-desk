package connection

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

func (e *env) exchangeWith(c connected, mod func(*ExchangeInput)) (TokenPair, Outcome, error) {
	in := ExchangeInput{Code: c.code, ClientID: c.client.ClientID, CodeVerifier: testVerifier, RedirectURI: webRedirect}
	if mod != nil {
		mod(&in)
	}
	return e.svc.Exchange(ctx, in)
}

func (e *env) refresh(c Client, token string, mod func(*RefreshInput)) (TokenPair, Outcome, error) {
	in := RefreshInput{RefreshToken: token, ClientID: c.ClientID}
	if mod != nil {
		mod(&in)
	}
	return e.svc.Refresh(ctx, in)
}

func (e *env) spent(code string) bool {
	for _, r := range e.f.s.requests {
		if r.codeHash != nil && *r.codeHash == HashSecret(code) {
			return r.codeUsed != nil
		}
	}
	return false
}

// ---- Exchange ----

func TestExchange_IssuesAPair(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	pair, out := e.exchange(done)
	if out != Issued {
		t.Fatalf("outcome = %v", out)
	}
	if !strings.HasPrefix(pair.Access, AccessPrefix) || !strings.HasPrefix(pair.Refresh, RefreshPrefix) ||
		strings.Join(pair.Scopes, " ") != "tickets:read tickets:write" || pair.ExpiresIn != 3600 {
		t.Errorf("pair = %+v", pair)
	}
	g := e.onlyGrant()
	at, rt := e.f.s.tokens[HashSecret(pair.Access)], e.f.s.tokens[HashSecret(pair.Refresh)]
	if at == nil || rt == nil || len(e.f.s.tokens) != 2 {
		t.Fatalf("tokens stored under their hashes: %d", len(e.f.s.tokens))
	}
	if at.kind != KindAccess || rt.kind != KindRefresh || at.grantID != g.id || rt.grantID != g.id ||
		at.expiresAt.Sub(e.f.now) != AccessTTL || rt.expiresAt.Sub(e.f.now) != RefreshTTL {
		t.Errorf("access=%+v refresh=%+v", at, rt)
	}
	if c := e.f.s.clients[done.client.ID]; c.LastUsedAt == nil {
		t.Error("the exchange marks the client used")
	}
	if g.lastUsedAt == nil {
		t.Error("the exchange touches the connection")
	}
	if !e.spent(done.code) {
		t.Error("the code is spent")
	}
}

func TestCode_ReplayRevokesConnection(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	pair, _ := e.exchange(done)
	grantID := e.onlyGrant().id
	e.f.s.audit = nil

	_, out, err := e.exchangeWith(done, nil)
	if err != nil || out != Replayed {
		t.Fatalf("out=%v err=%v", out, err)
	}
	if len(e.f.s.grants) != 0 || len(e.f.s.tokens) != 0 {
		t.Error("the connection and everything it issued must go")
	}
	if _, err := e.svc.LookupToken(ctx, pair.Access); !errors.Is(err, ErrNotFound) {
		t.Errorf("the access token still works: %v", err)
	}
	if len(e.f.s.audit) != 1 {
		t.Fatalf("audit = %v", e.auditActions())
	}
	a := e.f.s.audit[0]
	if a.EntityType != "oauth_grant" || a.Action != "connection_revoked" || a.EntityID != grantID ||
		a.ActorID != nil || a.Before["connection_reason"] != "code_replayed" || a.Before["client_name"] != "Claude" {
		t.Errorf("entry = %+v", a)
	}
}

func TestCode_MismatchStaysSpent(t *testing.T) {
	cases := []struct {
		name string
		mod  func(*ExchangeInput)
	}{
		{"wrong verifier", func(in *ExchangeInput) { in.CodeVerifier = strings.Repeat("a", 43) }},
		{"no verifier", func(in *ExchangeInput) { in.CodeVerifier = "" }},
		{"other client", func(in *ExchangeInput) { in.ClientID = "ghd_pc_00000000000000000000000000000000" }},
		{"redirect missing", func(in *ExchangeInput) { in.RedirectURI = "" }},
		{"redirect differs", func(in *ExchangeInput) { in.RedirectURI = webRedirect + "/" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			done := e.approved(webRedirect, "")
			_, out, err := e.exchangeWith(done, tc.mod)
			if err != nil || out != Refused {
				t.Fatalf("out=%v err=%v", out, err)
			}
			if !e.spent(done.code) {
				t.Error("a mismatch must leave the code spent")
			}
			if len(e.f.s.tokens) != 0 {
				t.Error("a refusal issued something")
			}
			if len(e.f.s.grants) != 1 {
				t.Error("a mismatch does not delete the connection")
			}
			// The right request now is a second presentation of a spent code.
			_, out, _ = e.exchangeWith(done, nil)
			if out != Replayed || len(e.f.s.grants) != 0 {
				t.Errorf("second presentation: out=%v grants=%d", out, len(e.f.s.grants))
			}
		})
	}
}

func TestCode_UnknownCodeIsRefused(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	done.code = "not the code"
	_, out, err := e.exchangeWith(done, nil)
	if err != nil || out != Refused || len(e.f.s.grants) != 1 {
		t.Errorf("out=%v err=%v grants=%d", out, err, len(e.f.s.grants))
	}
}

func TestCode_ExpiresIn60s(t *testing.T) {
	for _, tc := range []struct {
		after time.Duration
		want  Outcome
	}{
		{CodeTTL - time.Second, Issued},
		{CodeTTL, Refused},
		{CodeTTL + time.Second, Refused},
	} {
		t.Run(tc.after.String(), func(t *testing.T) {
			e := newEnv(t)
			done := e.approved(webRedirect, "")
			e.f.now = e.f.now.Add(tc.after)
			_, out, err := e.exchangeWith(done, nil)
			if err != nil || out != tc.want {
				t.Errorf("out=%v err=%v", out, err)
			}
			if tc.want == Refused && len(e.f.s.grants) != 1 {
				t.Error("an expired code is not a replay: nothing was spent, so the connection stays")
			}
		})
	}
}

func TestCode_WrongVerifier(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	_, out, _ := e.exchangeWith(done, func(in *ExchangeInput) { in.CodeVerifier = testChallenge }) // plain: the challenge as the verifier
	if out != Refused {
		t.Errorf("out = %v", out)
	}
}

func TestToken_RedirectURIRequiredOnlyIfSent(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	in := authParams(c, "")
	r := e.authorize(in)
	to, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read"}})
	if err != nil {
		t.Fatal(err)
	}
	code := to[strings.Index(to, "code=")+5 : strings.Index(to, "&")]
	// Not sent in the authorization request: a token request may leave it out.
	_, out, err := e.svc.Exchange(ctx, ExchangeInput{Code: code, ClientID: c.ClientID, CodeVerifier: testVerifier})
	if err != nil || out != Issued {
		t.Errorf("without redirect_uri: out=%v err=%v", out, err)
	}
}

// A redirect_uri the authorization request left out is optional here, but one
// that is sent must be the one the code went to.
func TestToken_RedirectURIComparedWheneverSent(t *testing.T) {
	for _, tc := range []struct {
		name, sent string
		want       Outcome
	}{
		{"the registered one", webRedirect, Issued},
		{"a different one", webRedirect + "/", Refused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			c := e.register("Claude", webRedirect)
			r := e.authorize(authParams(c, ""))
			to, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read"}})
			if err != nil {
				t.Fatal(err)
			}
			code := to[strings.Index(to, "code=")+5 : strings.Index(to, "&")]
			_, out, err := e.svc.Exchange(ctx, ExchangeInput{Code: code, ClientID: c.ClientID, CodeVerifier: testVerifier, RedirectURI: tc.sent})
			if err != nil || out != tc.want {
				t.Errorf("out=%v err=%v, want %v", out, err, tc.want)
			}
			if !e.spent(code) {
				t.Error("the code is spent either way")
			}
		})
	}
}

func TestToken_ResourceMismatch(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	_, _, err := e.exchangeWith(done, func(in *ExchangeInput) { in.Resource = "https://other.example/mcp" })
	if !errors.Is(err, ErrInvalidTarget) {
		t.Fatalf("err = %v", err)
	}
	if e.spent(done.code) {
		t.Error("a malformed request spends nothing")
	}
	for _, ok := range []string{"", testIssuer, testIssuer + "/mcp", testIssuer + "/mcp/", testIssuer + "/mcp/sse"} {
		e := newEnv(t)
		done := e.approved(webRedirect, "")
		if _, out, err := e.exchangeWith(done, func(in *ExchangeInput) { in.Resource = ok }); err != nil || out != Issued {
			t.Errorf("resource %q: out=%v err=%v", ok, out, err)
		}
	}
}

func TestToken_GrantDeletedConcurrentlyIsInvalidGrant(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	e.f.fail["InsertToken"] = ErrGrantGone
	_, out, err := e.exchangeWith(done, nil)
	if err != nil || out != Refused {
		t.Errorf("out=%v err=%v: a connection deleted under the exchange is invalid_grant, not a fault", out, err)
	}
}

func TestToken_StoreFaultRollsBack(t *testing.T) {
	for _, m := range []string{"SpendCode", "InsertToken", "MarkClientUsed", "TouchGrant"} {
		t.Run(m, func(t *testing.T) {
			e := newEnv(t)
			done := e.approved(webRedirect, "")
			e.f.fail[m] = errFault
			_, out, err := e.exchangeWith(done, nil)
			if !errors.Is(err, errFault) || out != 0 {
				t.Fatalf("out=%v err=%v", out, err)
			}
			if e.spent(done.code) || len(e.f.s.tokens) != 0 {
				t.Error("a store fault must roll the whole exchange back")
			}
			delete(e.f.fail, m)
			if _, out, err := e.exchangeWith(done, nil); err != nil || out != Issued {
				t.Errorf("retry: out=%v err=%v", out, err)
			}
		})
	}
}

func TestToken_ReplayAuditFaultRollsBack(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	e.exchange(done)
	e.f.fail["audit.Create"] = errFault
	if _, _, err := e.exchangeWith(done, nil); !errors.Is(err, errFault) {
		t.Fatalf("err = %v", err)
	}
	if len(e.f.s.grants) != 1 {
		t.Error("the connection went without its audit entry")
	}
}

func TestToken_ExpiriesCappedAndExpiresInRemaining(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	pair, _ := e.exchange(done)
	g := e.onlyGrant()
	g.expiresAt = e.f.now.Add(10 * time.Minute) // a connection with ten minutes left
	p2, out, err := e.refresh(done.client, pair.Refresh, nil)
	if err != nil || out != Issued {
		t.Fatalf("out=%v err=%v", out, err)
	}
	if p2.ExpiresIn != 600 {
		t.Errorf("expires_in = %d, want the 600 seconds the connection has left", p2.ExpiresIn)
	}
	for _, tok := range []string{p2.Access, p2.Refresh} {
		if got := e.f.s.tokens[HashSecret(tok)].expiresAt; !got.Equal(g.expiresAt) {
			t.Errorf("token expires %v, want the connection's %v", got, g.expiresAt)
		}
	}
}

// ---- Refresh ----

func TestRefresh_Rotates(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	first, _ := e.exchange(done)
	e.f.now = e.f.now.Add(AccessTTL)

	second, out, err := e.refresh(done.client, first.Refresh, nil)
	if err != nil || out != Issued {
		t.Fatalf("out=%v err=%v", out, err)
	}
	if second.Access == first.Access || second.Refresh == first.Refresh || second.ExpiresIn != 3600 ||
		strings.Join(second.Scopes, " ") != "tickets:read tickets:write" {
		t.Errorf("second = %+v", second)
	}
	if e.f.s.tokens[HashSecret(first.Refresh)].usedAt == nil {
		t.Error("the old refresh token is spent, and kept for reuse detection")
	}
	if _, err := e.svc.LookupToken(ctx, second.Access); err != nil {
		t.Errorf("the new access token does not work: %v", err)
	}
	// It rotates again.
	if _, out, _ := e.refresh(done.client, second.Refresh, nil); out != Issued {
		t.Errorf("second rotation: %v", out)
	}
	if len(e.f.audit()) != 1 {
		t.Errorf("refreshes are not audited: %v", e.auditActions())
	}
}

func (f *fake) audit() []string {
	var out []string
	for _, a := range f.s.audit {
		out = append(out, a.Action)
	}
	return out
}

func TestRefresh_GraceWindowRefusesWithoutRevoking(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	first, _ := e.exchange(done)
	second, _, _ := e.refresh(done.client, first.Refresh, nil)
	tokens := len(e.f.s.tokens)
	e.f.s.audit = nil

	rotated := e.f.now
	for _, after := range []time.Duration{0, time.Second, RefreshGrace} {
		e.f.now = rotated.Add(after)
		_, out, err := e.refresh(done.client, first.Refresh, nil)
		if err != nil || out != InGrace {
			t.Fatalf("after %v: out=%v err=%v", after, out, err)
		}
	}
	if len(e.f.s.grants) != 1 || len(e.f.s.tokens) != tokens || len(e.f.s.audit) != 0 {
		t.Error("the grace window must change nothing: no second pair, no revocation, no entry")
	}
	if _, err := e.svc.LookupToken(ctx, second.Access); err != nil {
		t.Errorf("the rotated pair stopped working: %v", err)
	}
}

func TestRefresh_ReuseAfterGraceRevokes(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	first, _ := e.exchange(done)
	second, _, _ := e.refresh(done.client, first.Refresh, nil)
	grantID := e.onlyGrant().id
	e.f.s.audit = nil

	e.f.now = e.f.now.Add(RefreshGrace + time.Nanosecond)
	_, out, err := e.refresh(done.client, first.Refresh, nil)
	if err != nil || out != Replayed {
		t.Fatalf("out=%v err=%v", out, err)
	}
	if len(e.f.s.grants) != 0 || len(e.f.s.tokens) != 0 {
		t.Error("reuse deletes the connection and everything it issued")
	}
	if _, err := e.svc.LookupToken(ctx, second.Access); !errors.Is(err, ErrNotFound) {
		t.Errorf("the rotated access token still works: %v", err)
	}
	if len(e.f.s.audit) != 1 {
		t.Fatalf("audit = %v", e.auditActions())
	}
	a := e.f.s.audit[0]
	if a.Action != "connection_revoked" || a.EntityID != grantID || a.ActorID != nil || a.Before["connection_reason"] != "refresh_reused" {
		t.Errorf("entry = %+v", a)
	}
	// After it the token is just unknown.
	if _, out, _ := e.refresh(done.client, first.Refresh, nil); out != Refused {
		t.Errorf("after the revocation: %v", out)
	}
}

func TestRefresh_OtherClientRefused(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	first, _ := e.exchange(done)
	other := e.register("Other", "https://chatgpt.com/cb")
	_, out, err := e.refresh(other, first.Refresh, nil)
	if err != nil || out != Refused {
		t.Fatalf("out=%v err=%v", out, err)
	}
	if e.f.s.tokens[HashSecret(first.Refresh)].usedAt != nil || len(e.f.s.grants) != 1 {
		t.Error("another app's attempt spent the token or revoked the connection")
	}
	if _, out, _ := e.refresh(done.client, first.Refresh, nil); out != Issued {
		t.Errorf("the owner can still refresh: %v", out)
	}
}

func TestRefresh_UnknownAndAccessTokensRefused(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	first, _ := e.exchange(done)
	for name, tok := range map[string]string{"unknown": RefreshPrefix + "AAAA", "empty": "", "an access token": first.Access} {
		if _, out, err := e.refresh(done.client, tok, nil); err != nil || out != Refused {
			t.Errorf("%s: out=%v err=%v", name, out, err)
		}
	}
}

func TestRefresh_ExpiredTokenRefused(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	first, _ := e.exchange(done)
	e.f.now = e.f.now.Add(RefreshTTL)
	if _, out, _ := e.refresh(done.client, first.Refresh, nil); out != Refused {
		t.Errorf("out = %v", out)
	}
}

func TestRefresh_ScopeNarrowing(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	first, _ := e.exchange(done)

	narrow, out, err := e.refresh(done.client, first.Refresh, func(in *RefreshInput) { in.Scope = "tickets:read" })
	if err != nil || out != Issued || strings.Join(narrow.Scopes, " ") != "tickets:read" {
		t.Fatalf("out=%v err=%v pair=%+v", out, err, narrow)
	}
	if got := e.f.s.tokens[HashSecret(narrow.Access)].scopes; strings.Join(got, " ") != "tickets:read" {
		t.Errorf("access token scopes = %v", got)
	}
	if got := e.f.s.tokens[HashSecret(narrow.Refresh)].scopes; strings.Join(got, " ") != "tickets:read tickets:write" {
		t.Errorf("the refresh token keeps the connection's scopes, got %v", got)
	}
	info, _ := e.svc.LookupToken(ctx, narrow.Access)
	if strings.Join(info.Scopes, " ") != "tickets:read" {
		t.Errorf("lookup scopes = %v", info.Scopes)
	}

	// Asking for more than the connection holds fails and keeps the token.
	e2 := newEnv(t)
	done2 := e2.approved(webRedirect, "tickets:read")
	first2, _ := e2.exchange(done2)
	_, _, err = e2.refresh(done2.client, first2.Refresh, func(in *RefreshInput) { in.Scope = "tickets:write" })
	if !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("err = %v", err)
	}
	if e2.f.s.tokens[HashSecret(first2.Refresh)].usedAt != nil {
		t.Error("a refused scope must not cost the app its refresh token")
	}
	_, _, err = e2.refresh(done2.client, first2.Refresh, func(in *RefreshInput) { in.Scope = "settings:write" })
	if !errors.Is(err, ErrInvalidScope) || e2.f.s.tokens[HashSecret(first2.Refresh)].usedAt != nil {
		t.Errorf("a non-grantable scope: err=%v", err)
	}
	// Scope strings that are no help desk scope are ignored: the whole connection's scopes.
	p, out, err := e2.refresh(done2.client, first2.Refresh, func(in *RefreshInput) { in.Scope = "openid offline_access" })
	if err != nil || out != Issued || strings.Join(p.Scopes, " ") != "tickets:read" {
		t.Errorf("out=%v err=%v pair=%+v", out, err, p)
	}
}

func TestRefresh_ResourceChecked(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	first, _ := e.exchange(done)
	_, _, err := e.refresh(done.client, first.Refresh, func(in *RefreshInput) { in.Resource = "https://other.example/mcp" })
	if !errors.Is(err, ErrInvalidTarget) || e.f.s.tokens[HashSecret(first.Refresh)].usedAt != nil {
		t.Errorf("err=%v", err)
	}
	if _, out, err := e.refresh(done.client, first.Refresh, func(in *RefreshInput) { in.Resource = testIssuer + "/mcp/" }); err != nil || out != Issued {
		t.Errorf("an accepted resource: out=%v err=%v", out, err)
	}
}

func TestRefresh_DisabledOwnerRefused(t *testing.T) {
	cases := map[string]func(*fakeUser){
		"disabled":        func(u *fakeUser) { u.disabled = true },
		"deleted":         func(u *fakeUser) { n := time.Now(); u.deleted = &n },
		"service account": func(u *fakeUser) { u.service = true },
	}
	for name, mod := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			done := e.approved(webRedirect, "")
			first, _ := e.exchange(done)
			mod(e.user)
			p, out, err := e.refresh(done.client, first.Refresh, nil)
			if err != nil || out != Refused || p.Access != "" {
				t.Errorf("out=%v err=%v pair=%+v", out, err, p)
			}
			if len(e.f.s.tokens) != 2 {
				t.Error("nothing is issued for an inactive owner")
			}
			if e.f.s.tokens[HashSecret(first.Refresh)].usedAt == nil {
				t.Error("a refusal must leave the refresh token spent")
			}
		})
	}
}

func TestRefresh_GrantDeletedConcurrentlyIsRefused(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	first, _ := e.exchange(done)
	e.f.fail["InsertToken"] = ErrGrantGone
	if _, out, err := e.refresh(done.client, first.Refresh, nil); err != nil || out != Refused {
		t.Errorf("out=%v err=%v", out, err)
	}
}

func TestRefresh_StoreFaultRollsBack(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	first, _ := e.exchange(done)
	e.f.fail["InsertToken"] = errFault
	if _, _, err := e.refresh(done.client, first.Refresh, nil); !errors.Is(err, errFault) {
		t.Fatal(err)
	}
	if e.f.s.tokens[HashSecret(first.Refresh)].usedAt != nil {
		t.Error("a fault must not cost the app its refresh token")
	}
}

// ---- Revoke ----

func TestRevoke_DeletesTheConnection(t *testing.T) {
	for _, which := range []string{"access", "refresh"} {
		t.Run(which, func(t *testing.T) {
			e := newEnv(t)
			done := e.approved(webRedirect, "")
			pair, _ := e.exchange(done)
			grantID := e.onlyGrant().id
			e.f.s.audit = nil
			tok := map[string]string{"access": pair.Access, "refresh": pair.Refresh}[which]
			if err := e.svc.Revoke(ctx, done.client.ClientID, tok); err != nil {
				t.Fatal(err)
			}
			if len(e.f.s.grants) != 0 || len(e.f.s.tokens) != 0 {
				t.Error("revoking either token deletes the whole connection")
			}
			if len(e.f.s.audit) != 1 {
				t.Fatalf("audit = %v", e.auditActions())
			}
			a := e.f.s.audit[0]
			if a.Action != "connection_revoked" || a.EntityID != grantID || a.ActorID != nil || a.Before["connection_reason"] != "client" {
				t.Errorf("entry = %+v", a)
			}
		})
	}
}

func TestRevoke_NoOps(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	pair, _ := e.exchange(done)
	e.f.s.audit = nil
	other := e.register("Other", "https://chatgpt.com/cb")
	for name, call := range map[string][2]string{
		"another app's client id": {other.ClientID, pair.Access},
		"unknown token":           {done.client.ClientID, AccessPrefix + "AAAA"},
		"empty token":             {done.client.ClientID, ""},
		"unknown client":          {"ghd_pc_x", pair.Access},
	} {
		if err := e.svc.Revoke(ctx, call[0], call[1]); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(e.f.s.grants) != 1 || len(e.f.s.audit) != 0 {
		t.Error("a revoke that matched nothing changed something")
	}
}

func TestRevoke_AuditFaultRollsBack(t *testing.T) {
	e := newEnv(t)
	done := e.approved(webRedirect, "")
	pair, _ := e.exchange(done)
	e.f.fail["audit.Create"] = errFault
	if err := e.svc.Revoke(ctx, done.client.ClientID, pair.Access); !errors.Is(err, errFault) {
		t.Errorf("err = %v", err)
	}
	if len(e.f.s.grants) != 1 {
		t.Error("the connection went without its entry")
	}
}

// ---- Revoking by people ----

func (e *env) connect(u *fakeUser, c Client, redirect string) uuid.UUID {
	e.t.Helper()
	before := map[uuid.UUID]bool{}
	for id := range e.f.s.grants {
		before[id] = true
	}
	r := e.authorize(authParams(c, redirect))
	if _, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: u.id, ShownRole: u.role, Scopes: []string{"tickets:read"}}); err != nil {
		e.t.Fatal(err)
	}
	for id := range e.f.s.grants {
		if !before[id] {
			return id
		}
	}
	e.t.Fatal("no new connection")
	return uuid.Nil
}

func TestRevokeOne(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	admin := e.f.addUser(user.RoleAdmin)
	mine := e.connect(e.user, c, webRedirect)
	other := e.f.addUser(user.RoleStaff)
	theirs := e.connect(other, c, webRedirect)
	e.f.s.audit = nil

	// Someone else's connection is not found, exactly as a missing one is.
	if err := e.svc.RevokeOne(ctx, e.user.id, e.user.id, theirs, ReasonOwner); !errors.Is(err, ErrNotFound) {
		t.Errorf("another person's: %v", err)
	}
	if err := e.svc.RevokeOne(ctx, e.user.id, e.user.id, uuid.New(), ReasonOwner); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	if err := e.svc.RevokeOne(ctx, e.user.id, e.user.id, mine, "because"); !errors.Is(err, ErrInvalidReason) {
		t.Errorf("reason: %v", err)
	}
	if len(e.f.s.grants) != 2 || len(e.f.s.audit) != 0 {
		t.Fatal("a refused revocation changed something")
	}

	if err := e.svc.RevokeOne(ctx, e.user.id, e.user.id, mine, ReasonOwner); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RevokeOne(ctx, admin.id, other.id, theirs, ReasonAdmin); err != nil {
		t.Fatal(err)
	}
	if len(e.f.s.grants) != 0 || len(e.f.s.audit) != 2 {
		t.Fatalf("grants=%d audit=%v", len(e.f.s.grants), e.auditActions())
	}
	a := e.f.s.audit[0]
	if a.EntityType != "oauth_grant" || a.Action != "connection_revoked" || a.EntityID != mine || *a.ActorID != e.user.id ||
		a.Before["connection_reason"] != "owner" || a.Before["owner_user_id"] != e.user.id.String() || a.Before["redirect_host"] != "claude.ai" {
		t.Errorf("owner entry = %+v", a)
	}
	if b := e.f.s.audit[1]; *b.ActorID != admin.id || b.Before["connection_reason"] != "admin" || b.Before["owner_user_id"] != other.id.String() {
		t.Errorf("admin entry = %+v", b)
	}
}

func TestRevokeAllForUser(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	other := e.f.addUser(user.RoleStaff)
	e.connect(e.user, c, webRedirect)
	e.connect(e.user, c, webRedirect)
	keep := e.connect(other, c, webRedirect)
	e.f.s.audit = nil

	n, err := e.svc.RevokeAllForUser(ctx, e.user.id, e.user.id, ReasonOwner)
	if err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if len(e.f.s.grants) != 1 || e.f.s.grants[keep] == nil {
		t.Error("only this person's connections go")
	}
	if len(e.f.s.audit) != 1 {
		t.Fatalf("audit = %v", e.auditActions())
	}
	a := e.f.s.audit[0]
	if a.EntityType != "user" || a.Action != "connections_revoked" || a.EntityID != e.user.id ||
		a.After["connections_revoked"] != int64(2) || a.After["connection_reason"] != "owner" {
		t.Errorf("entry = %+v", a)
	}

	e.f.s.audit = nil
	if n, err := e.svc.RevokeAllForUser(ctx, e.user.id, e.user.id, ReasonOwner); err != nil || n != 0 || len(e.f.s.audit) != 0 {
		t.Errorf("none to revoke: n=%d err=%v audit=%v", n, err, e.auditActions())
	}
	if _, err := e.svc.RevokeAllForUser(ctx, e.user.id, e.user.id, "x"); !errors.Is(err, ErrInvalidReason) {
		t.Errorf("reason: %v", err)
	}
}

func TestRevokeAllForClient(t *testing.T) {
	e := newEnv(t)
	bad := e.register("Claude", webRedirect)
	good := e.register("Other", "https://chatgpt.com/cb")
	admin := e.f.addUser(user.RoleAdmin)
	u2 := e.f.addUser(user.RoleStaff)
	g1 := e.connect(e.user, bad, webRedirect)
	g2 := e.connect(u2, bad, webRedirect)
	keep := e.connect(e.user, good, "https://chatgpt.com/cb")
	e.f.s.audit = nil

	n, err := e.svc.RevokeAllForClient(ctx, admin.id, bad.ID)
	if err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if len(e.f.s.grants) != 1 || e.f.s.grants[keep] == nil {
		t.Error("only this app's connections go")
	}
	if len(e.f.s.audit) != 2 {
		t.Fatalf("audit = %v: one entry per connection", e.auditActions())
	}
	seen := map[uuid.UUID]uuid.UUID{}
	for _, a := range e.f.s.audit {
		if a.Action != "connection_revoked" || *a.ActorID != admin.id || a.Before["connection_reason"] != "admin_app" ||
			a.Before["client_name"] != "Claude" || a.Before["redirect_host"] != "claude.ai" {
			t.Errorf("entry = %+v", a)
		}
		seen[a.EntityID], _ = uuid.Parse(a.Before["owner_user_id"].(string))
	}
	if seen[g1] != e.user.id || seen[g2] != u2.id {
		t.Errorf("entries name the wrong owners: %v", seen)
	}

	e.f.s.audit = nil
	if n, err := e.svc.RevokeAllForClient(ctx, admin.id, bad.ID); err != nil || n != 0 || len(e.f.s.audit) != 0 {
		t.Errorf("again: n=%d err=%v", n, err)
	}
	e.f.fail["audit.Create"] = errFault
	if _, err := e.svc.RevokeAllForClient(ctx, admin.id, good.ID); !errors.Is(err, errFault) || len(e.f.s.grants) != 1 {
		t.Errorf("audit fault: err=%v grants=%d", err, len(e.f.s.grants))
	}
}

func TestRevokeAll(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	admin := e.f.addUser(user.RoleAdmin)
	e.connect(e.user, c, webRedirect)
	e.connect(admin, c, webRedirect)
	e.f.s.audit = nil

	n, err := e.svc.RevokeAll(ctx, admin.id)
	if err != nil || n != 2 || len(e.f.s.grants) != 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if len(e.f.s.audit) != 1 {
		t.Fatalf("audit = %v", e.auditActions())
	}
	a := e.f.s.audit[0]
	if a.EntityType != "oauth_connections" || a.Action != "all_connections_revoked" || *a.ActorID != admin.id || a.After["connections_revoked"] != int64(2) {
		t.Errorf("entry = %+v", a)
	}
}

// An org-wide delete takes the accounts' rows before it reads or deletes, the
// lock an approval holds: an approval in flight is waited for, and a lock that
// fails deletes nothing.
func TestOrgWideRevokeLocksTheAccountsFirst(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	admin := e.f.addUser(user.RoleAdmin)
	e.connect(e.user, c, webRedirect)
	e.f.s.audit = nil

	calls := func(name string) int {
		for i, call := range e.f.calls {
			if call == name {
				return i
			}
		}
		return -1
	}
	cases := []struct {
		name   string
		revoke func() (int64, error)
		delete string
	}{
		{"every connection", func() (int64, error) { return e.svc.RevokeAll(ctx, admin.id) }, "DeleteAllGrants"},
		{"one app", func() (int64, error) { return e.svc.RevokeAllForClient(ctx, admin.id, c.ID) }, "DeleteGrantsForClient"},
	}
	for _, tc := range cases {
		e.connect(e.user, c, webRedirect)
		e.f.calls = nil
		if _, err := tc.revoke(); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		lock, del := calls("LockAccountsForConnectionEnd"), calls(tc.delete)
		if lock < 0 || del < 0 || lock > del {
			t.Errorf("%s: calls = %v: the accounts are locked before the delete", tc.name, e.f.calls)
		}
	}

	e.connect(e.user, c, webRedirect)
	e.f.fail["LockAccountsForConnectionEnd"] = errFault
	for _, tc := range cases {
		if _, err := tc.revoke(); !errors.Is(err, errFault) || len(e.f.s.grants) != 1 {
			t.Errorf("%s: a failed lock: err=%v grants=%d, want the fault and nothing deleted", tc.name, err, len(e.f.s.grants))
		}
	}
}

// ---- Hygiene ----

var hex64 = regexp.MustCompile(`[0-9a-f]{64}`)

// No audit entry, whatever wrote it, holds a token, code, verifier, handle,
// binding or hash.
func TestAuditEntriesCarryNoSecrets(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	secrets := []string{testVerifier}
	r := e.authorize(authParams(c, webRedirect))
	secrets = append(secrets, r.Handle, r.Binding)
	to, err := e.svc.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: user.RoleUser, Scopes: []string{"tickets:read"}, DisconnectOlder: true})
	if err != nil {
		t.Fatal(err)
	}
	code := to[strings.Index(to, "code=")+5 : strings.Index(to, "&")]
	secrets = append(secrets, code)
	done := connected{client: c, code: code}
	pair, _ := e.exchange(done)
	secrets = append(secrets, pair.Access, pair.Refresh)
	e.refresh(c, pair.Refresh, nil)
	e.f.now = e.f.now.Add(time.Minute)
	e.refresh(c, pair.Refresh, nil) // reuse: revokes
	e.exchangeWith(done, nil)       // replay
	g := e.connect(e.user, c, webRedirect)
	e.svc.RevokeOne(ctx, e.user.id, e.user.id, g, ReasonOwner)
	e.connect(e.user, c, webRedirect)
	e.svc.RevokeAllForUser(ctx, e.user.id, e.user.id, ReasonOwner)
	e.connect(e.user, c, webRedirect)
	e.svc.RevokeAll(ctx, e.user.id)

	if len(e.f.s.audit) < 6 {
		t.Fatalf("only %d entries: %v", len(e.f.s.audit), e.auditActions())
	}
	for _, a := range e.f.s.audit {
		text := fmt.Sprintf("%v %v", a.Before, a.After)
		for _, s := range secrets {
			if strings.Contains(text, s) || strings.Contains(text, HashSecret(s)) {
				t.Errorf("entry %s/%s holds a secret or its hash: %s", a.EntityType, a.Action, text)
			}
		}
		if hex64.MatchString(text) || strings.Contains(text, AccessPrefix) || strings.Contains(text, RefreshPrefix) {
			t.Errorf("entry %s/%s holds something token-like: %s", a.EntityType, a.Action, text)
		}
	}
}

// The grace window is the database's call: used_at is written and compared by
// one clock. A Service whose own clock is wrong by minutes must neither revoke a
// legitimate parallel refresh nor stretch the window.
func TestRefresh_GraceIgnoresTheAppClock(t *testing.T) {
	for _, tc := range []struct {
		name  string
		skew  time.Duration // the Service's clock minus the database's
		after time.Duration // database time since the rotation
		want  Outcome
	}{
		{"app ahead, a parallel refresh is in grace", 30 * time.Second, time.Second, InGrace},
		{"app behind, a late replay is reuse", -30 * time.Second, 20 * time.Second, Replayed},
		{"app behind, the edge is in grace", -30 * time.Second, RefreshGrace, InGrace},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			done := e.approved(webRedirect, "")
			first, _ := e.exchange(done)
			if _, out, err := e.refresh(done.client, first.Refresh, nil); err != nil || out != Issued {
				t.Fatalf("rotation: out=%v err=%v", out, err)
			}
			rotated := e.f.now
			skewed := NewService(e.f, e.f, Config{Issuer: testIssuer}, func() time.Time { return e.f.now.Add(tc.skew) })
			e.f.now = rotated.Add(tc.after)
			_, out, err := skewed.Refresh(ctx, RefreshInput{RefreshToken: first.Refresh, ClientID: done.client.ClientID})
			if err != nil || out != tc.want {
				t.Fatalf("out=%v err=%v, want %v", out, err, tc.want)
			}
		})
	}
}

// Expiries are the database's to write too: a Service whose clock is behind
// must still issue a code that lives its 60 seconds and tokens that live their
// hour, by the database's clock.
func TestExpiries_IgnoreTheAppClock(t *testing.T) {
	e := newEnv(t)
	skewed := NewService(e.f, e.f, Config{Issuer: testIssuer}, func() time.Time { return e.f.now.Add(-time.Hour) })
	c := e.register("Claude", webRedirect)
	r, err := skewed.Authorize(ctx, authParams(c, webRedirect))
	if err != nil || r.Kind != ResultPending {
		t.Fatalf("authorize: %v %v", r, err)
	}
	to, err := skewed.Approve(ctx, ApproveInput{Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, ShownRole: e.user.role, Scopes: Grantable()})
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	u, _ := url.Parse(to)
	pair, out, err := skewed.Exchange(ctx, ExchangeInput{Code: u.Query().Get("code"), ClientID: c.ClientID, CodeVerifier: testVerifier, RedirectURI: webRedirect})
	if err != nil || out != Issued {
		t.Fatalf("exchange: out=%v err=%v", out, err)
	}
	if pair.ExpiresIn != 3600 {
		t.Errorf("expires_in = %d, want 3600 whatever the app's clock says", pair.ExpiresIn)
	}
	if _, err := skewed.LookupToken(ctx, pair.Access); err != nil {
		t.Errorf("the access token is not live by the database's clock: %v", err)
	}
}

// The owner is judged at the exchange, as it is at a refresh: a person disabled,
// deleted or turned into a service account inside the code's minute gets no
// pair. The code stays spent.
func TestCode_InactiveOwnerRefused(t *testing.T) {
	cases := map[string]func(*fakeUser){
		"disabled":        func(u *fakeUser) { u.disabled = true },
		"deleted":         func(u *fakeUser) { n := time.Now(); u.deleted = &n },
		"service account": func(u *fakeUser) { u.service = true },
	}
	for name, mod := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			done := e.approved(webRedirect, "")
			mod(e.user)
			p, out, err := e.exchangeWith(done, nil)
			if err != nil || out != Refused || p.Access != "" {
				t.Fatalf("out=%v err=%v pair=%+v", out, err, p)
			}
			if len(e.f.s.tokens) != 0 {
				t.Error("nothing is issued for an inactive owner")
			}
			if !e.spent(done.code) {
				t.Error("the refusal leaves the code spent")
			}
		})
	}
}

// Signing out everywhere is its own reason, so the entry says what happened and
// not that the person revoked by hand.
func TestRevokeAllForUser_OwnerSignOut(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	e.connect(e.user, c, webRedirect)
	e.f.s.audit = nil
	n, err := e.svc.RevokeAllForUser(ctx, e.user.id, e.user.id, ReasonOwnerSignOut)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if len(e.f.s.audit) != 1 || e.f.s.audit[0].After["connection_reason"] != "owner_sign_out" {
		t.Errorf("audit = %+v", e.f.s.audit)
	}
	if ReasonOwnerSignOut != "owner_sign_out" {
		t.Errorf("ReasonOwnerSignOut = %q", ReasonOwnerSignOut)
	}
}
