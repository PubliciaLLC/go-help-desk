package server_test

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability/captest"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// TestParity_RoutePolicyAgreesWithMatrix is the matrix's first check (DESIGN
// H5.4): routePolicy, the router's own record of who may call each route, held
// to the capability table and to what the running router answers.
//
// The static half needs neither the router nor the database. It holds:
//
//   - every routePolicy row has a RouteCaps entry for its route;
//   - a session row is one whose door the table lets no machine credential through,
//     and a machine row one it does (captest.ReachOf);
//   - a public row is called by the persona AnonymousAs says, a guest row by a guest;
//   - the shape of the scopes a row asks for follows its class: a machine row asks
//     for at least one (GET /me, which says who the caller is, the one exception),
//     and a session, guest or public row asks for none.
//
// It does NOT hold that a door is the right one: the cells of a base key are
// held to the router's role check by TestCapability_BaseDoorsAdmitWhatTheRouterAdmits
// (package server). It sees a remap only when the remap changes the class.
//
// The dynamic half (parityRoutePolicyDynamic, below) sends the rows to the
// machine callers of the harness and holds the answers to the order of
// refusals of DESIGN's "Parity ordering" (role, then the group's scope for the
// method, then session_required), to every row's KeyScopes and OAuthScopes, and
// to the step-up marks.
func TestParity_RoutePolicyAgreesWithMatrix(t *testing.T) {
	t.Run("static", parityRoutePolicyStatic)
	t.Run("dynamic", parityRoutePolicyDynamic)
}

func parityRoutePolicyStatic(t *testing.T) {
	rows := server.RoutePolicyForTest()
	if len(rows) == 0 {
		t.Fatal("routePolicy is empty")
	}
	for _, row := range rows {
		if _, ok := captest.RouteCaps[row.Key]; !ok {
			t.Errorf("%s has a row in routePolicy and no entry in captest.RouteCaps", row.Key)
			continue
		}
		reach, ok := captest.ReachOf(row.Key)
		if !ok {
			t.Errorf("%s: its door capability is not in the table", row.Key)
			continue
		}
		switch row.Class {
		case "session":
			if reach.Machine {
				t.Errorf("%s is session-only and the table lets a machine credential through", row.Key)
			}
			if !reach.Session {
				t.Errorf("%s is session-only and the table lets no session through", row.Key)
			}
		case "machine":
			if !reach.Machine {
				t.Errorf("%s is a machine route and the table lets no machine credential through", row.Key)
			}
			if len(row.KeyScopes) == 0 && row.Key != "GET /api/v1/me" {
				t.Errorf("%s is a machine route that asks a key for no scope", row.Key)
			}
		case "public":
			if !reach.Anonymous {
				t.Errorf("%s is public and the table gives a caller with no credential no door", row.Key)
			}
		case "guest":
			if !reach.Guest {
				t.Errorf("%s is a guest route and the table gives a guest no door", row.Key)
			}
		default:
			t.Errorf("%s: class %q is not one the matrix knows", row.Key, row.Class)
		}
		if row.Class != "machine" && (len(row.KeyScopes) != 0 || row.OAuthScopes != nil) {
			t.Errorf("%s: a %s row asks for scopes (%v, %v)", row.Key, row.Class, row.KeyScopes, row.OAuthScopes)
		}
	}
}

// ---- The dynamic half -------------------------------------------------------

// rpAnswer is what a request answered: the status and the code of the error
// envelope ("" for none). It is read here and not through the golden's class
// spelling, which step 2b changes (a 401 carries its code): a refusal's status
// and code are what this check is about.
type rpAnswer struct {
	Status int
	Code   string
}

func (a rpAnswer) String() string {
	if a.Code == "" {
		return strconv.Itoa(a.Status)
	}
	return strconv.Itoa(a.Status) + ":" + a.Code
}

var (
	rpForbidden         = rpAnswer{403, "forbidden"}
	rpInsufficientScope = rpAnswer{403, "insufficient_scope"}
	rpSessionRequired   = rpAnswer{403, "session_required"}
	rpReauthRequired    = rpAnswer{403, "reauth_required"}
)

// rpWant is what a caller may be answered. Exactly one of the fields is set:
// Is is one answer; Any401 is any 401 (a dead key is no credential, and the
// code of the 401 is the router's or a sign-in route's, which is not this
// check's); Reaches is "none of the router's refusals": the credential gets past
// the role, the scope and the session check, and what the handler then says is
// the matrix's other checks'.
type rpWant struct {
	Is      *rpAnswer
	Any401  bool
	Reaches bool
	Why     string
}

func rpIs(a rpAnswer, why string) rpWant { return rpWant{Is: &a, Why: why} }

func (w rpWant) String() string {
	switch {
	case w.Is != nil:
		return w.Is.String()
	case w.Any401:
		return "401"
	}
	return "an answer that is none of the router's refusals (401, 403 insufficient_scope, 403 session_required, a 5xx)"
}

// holds reports whether the answer is one the want allows.
func (w rpWant) holds(a rpAnswer) bool {
	switch {
	case w.Is != nil:
		return a == *w.Is
	case w.Any401:
		return a.Status == http.StatusUnauthorized
	}
	return a.Status != http.StatusUnauthorized && a != rpInsufficientScope && a != rpSessionRequired && a.Status < 500
}

// rpPath is the route without the verb and the API prefix.
func rpPath(key string) string {
	_, p, _ := strings.Cut(key, " ")
	return strings.TrimPrefix(p, "/api/v1")
}

func rpMethod(key string) string { m, _, _ := strings.Cut(key, " "); return m }

// rpGroupScope is the scope the router's group for the route asks of a machine
// credential (authmw.RequireResource: the resource of the group, read for GET
// and HEAD and write for every other method), and false for a route with no
// resource group. The groups are routes.go and server.go's: /tickets and
// /groups have their own, /admin has one a sub-router. A route that asks for more
// than its group (the two scopes of a redelivery) is a machine row, which asks
// routePolicy.KeyScopes, not this.
func rpGroupScope(key string) (auth.Scope, bool) {
	p := rpPath(key)
	resource := ""
	switch {
	case p == "/tickets" || strings.HasPrefix(p, "/tickets/"):
		resource = auth.ResourceTickets
	case p == "/groups":
		resource = auth.ResourceGroups
	case strings.HasPrefix(p, "/admin/"):
		seg, _, _ := strings.Cut(strings.TrimPrefix(p, "/admin/"), "/")
		resource = map[string]string{
			"users": auth.ResourceUsers, "groups": auth.ResourceGroups,
			"categories": auth.ResourceCategories, "custom-fields": auth.ResourceCategories,
			"sla": auth.ResourceSLA, "tags": auth.ResourceTags, "canned-responses": auth.ResourceCannedResponses,
			"statuses": auth.ResourceSettings, "settings": auth.ResourceSettings, "saml": auth.ResourceSettings,
			"oidc": auth.ResourceSettings, "email-templates": auth.ResourceSettings, "email": auth.ResourceSettings,
			"plugins": auth.ResourcePlugins, "webhooks": auth.ResourceWebhooks,
			"api-keys": auth.ResourceCredentials, "oauth-clients": auth.ResourceCredentials,
			"audit": auth.ResourceAudit,
		}[seg]
	}
	if resource == "" {
		return auth.Scope{}, false
	}
	action := auth.ActionWrite
	if m := rpMethod(key); m == http.MethodGet || m == http.MethodHead {
		action = auth.ActionRead
	}
	return auth.Scope{Resource: resource, Action: action}, true
}

func rpScopeWords(s auth.Scope, has bool) string {
	if !has {
		return "none"
	}
	return s.String()
}

// rpMintable reports whether a scope can be put on a credential through the
// product (auth.All is what the picker offers: users:write and settings:write are
// accepted by the parser and not offered).
func rpMintable(s auth.Scope) bool {
	for _, o := range auth.All() {
		if o == s {
			return true
		}
	}
	return false
}

// rpAdmits is whether the table lets the persona through the door of a route at
// all. For a route the router's own role check decides (the table's doors are held
// to it by TestCapability_BaseDoorsAdmitWhatTheRouterAdmits) a persona the table
// refuses is the role's 403 forbidden.
func rpAdmits(p capability.Persona, key string) bool {
	door, ok := captest.Door(key)
	if !ok {
		return false
	}
	r, ok := capability.Lookup(door, p)
	return ok && r.Cell != capability.Refused && r.Cell != capability.NoSuchDoor
}

// rpHandlerRefuses is the machine rows whose door is narrower than the router's
// role check (capability_routes_test.go narrowerThanRouter, which holds each to
// being narrower): the router admits the role, the scope is asked, and the
// refusal is the handler's own, after both. For these rows the table's Refused
// cell is not the router's role refusal.
var rpHandlerRefuses = map[string]bool{
	"POST /api/v1/tickets/{id}/close":        true,
	"POST /api/v1/tickets/{id}/reopen":       true,
	"POST /api/v1/tickets/{id}/resolve":      true,
	"PUT /api/v1/tickets/{id}/custom-fields": true,
}

// rpNestedRole is the machine rows of the ticket subtree whose role refusal sits
// in a group INSIDE the ticket router (routes.go: links, history and audit, tags,
// followers, canned responses): after RequireResource(tickets). A user-role
// caller (a requester's integration) is let through the router's own role check,
// and the group's scope for the method is asked before the group refuses its role.
// This is the declared order, R.4: a user-role machine caller without the method's
// scope reads 403 insufficient_scope, with it 403 forbidden.
var rpNestedRole = map[string]bool{
	"GET /api/v1/tickets/{id}/links": true, "POST /api/v1/tickets/{id}/links": true,
	"DELETE /api/v1/tickets/{id}/links/{targetId}/{linkType}": true,
	"GET /api/v1/tickets/{id}/history":                        true, "GET /api/v1/tickets/{id}/audit": true,
	"GET /api/v1/tickets/{id}/tags": true, "POST /api/v1/tickets/{id}/tags": true,
	"DELETE /api/v1/tickets/{id}/tags/{tagId}":  true,
	"GET /api/v1/tickets/{id}/followers":        true,
	"GET /api/v1/tickets/{id}/canned-responses": true,
}

// rpMeDenyFirst is the session rows of /me whose own role check (staff and
// administrators only) sits after the group's DenyMachineCredentials (routes.go,
// meRouter): the contract's order says a user-role machine caller reads
// 403 forbidden there, and the router says 403 session_required, because the
// machine credential is refused as a machine credential before it is asked who
// it is. Both are refusals, nobody is let through, and the words differ. Declared
// here (R.19) so that it is one place, held both ways: each row must be one the
// table refuses a requester, and each must answer session_required.
var rpMeDenyFirst = map[string]string{
	"GET /api/v1/me/api-keys/scopes":     "the role check is written after the group's DenyMachineCredentials",
	"PATCH /api/v1/me/email-preferences": "the role check is written after the group's DenyMachineCredentials",
	"POST /api/v1/me/api-keys":           "the role check is written after the group's DenyMachineCredentials",
}

// rpSessionWant is the first refusal a machine caller meets on a session row, by
// the order of DESIGN's "Parity ordering".
func rpSessionWant(c parityCaller, row server.RoutePolicyRow) rpWant {
	if parityNoRESTCredential(c) {
		return rpWant{Any401: true, Why: "a dead key, or a connection token, is no credential on REST"}
	}
	admitted := rpAdmits(c.Persona, row.Key)
	scope, hasScope := rpGroupScope(row.Key)
	scopeOK := !hasScope || auth.Allows(c.Scopes, scope)
	p := rpPath(row.Key)
	switch {
	case strings.HasPrefix(p, "/tickets/"):
		// The outer role check admits every role, then the group's scope, then
		// (inside the subtree) the group's own role check, then the session check.
		switch {
		case !scopeOK:
			return rpIs(rpInsufficientScope, "the tickets scope for the method")
		case !admitted:
			return rpIs(rpForbidden, "the ticket subtree's staff group")
		}
	case strings.HasPrefix(p, "/me/"):
		// DenyMachineCredentials is the first check that can refuse a machine caller.
		return rpIs(rpSessionRequired, "/me refuses a machine credential first")
	case strings.HasPrefix(p, "/auth/"):
		return rpIs(rpSessionRequired, "no role or scope check before the session check")
	default: // /admin and /users/lookup: the role first, then the group's scope
		switch {
		case !admitted:
			return rpIs(rpForbidden, "the role check")
		case !scopeOK:
			return rpIs(rpInsufficientScope, "the group's scope for the method")
		}
	}
	return rpIs(rpSessionRequired, "")
}

// rpHolds is whether a credential's scopes cover every scope the route asks.
func rpHolds(granted, need []string) bool {
	for _, n := range need {
		sc, err := auth.ParseScope(n)
		if err != nil || !auth.Allows(granted, sc) {
			return false
		}
	}
	return true
}

// rpMachineWant is what a machine caller meets on a machine row, and false for a
// (caller, row) pair this check does not hold a want for: the handler's own
// answers are the matrix's other checks'.
func rpMachineWant(c parityCaller, row server.RoutePolicyRow) (rpWant, bool) {
	if parityNoRESTCredential(c) {
		return rpWant{Any401: true, Why: "a dead key, or a connection token, is no credential on REST"}, true
	}
	oauth := c.Kind == "oauth"
	need := row.KeyScopes
	if oauth {
		need = row.OAuthScopes
	}
	if row.Key == "GET /api/v1/me" {
		// The exemption: it says who the caller is, and asks for no scope.
		return rpWant{Reaches: true, Why: "GET /me admits any live credential"}, true
	}
	if oauth && row.OAuthScopes == nil {
		// An OAuth client's service user is staff or a requester: the role that
		// the row refuses (routePolicy: nil).
		return rpIs(rpForbidden, "the row refuses the client's role"), true
	}
	if c.Persona == capability.Requester {
		// Only the rows where the order is declared (R.4).
		if !rpNestedRole[row.Key] {
			return rpWant{}, false
		}
		if !rpHolds(c.Scopes, need) {
			return rpIs(rpInsufficientScope, "the scope is asked before the staff group's role check (declared)"), true
		}
		return rpIs(rpForbidden, "the staff group's role check"), true
	}
	switch {
	case !rpAdmits(c.Persona, row.Key) && !rpHandlerRefuses[row.Key]:
		return rpIs(rpForbidden, "the role check"), true
	case !rpHolds(c.Scopes, need):
		return rpIs(rpInsufficientScope, "the row's scopes"), true
	}
	return rpWant{Reaches: true}, true
}

// rpRun is one environment and what it has asked.
type rpRun struct {
	e       *parityEnv
	callers []parityCaller    // the machine callers of the harness
	extras  []parityCaller    // the callers this check adds (rpExtras)
	own     map[string]string // an extra's own ticket, by caller id
	rows    []server.RoutePolicyRow
}

// rpAsk sends the key to the caller, between a savepoint and its rollback, and
// says what it answered. A request that reaches a handler is the matrix's
// ordinary request (harnessSkips: a route the harness cannot send is not sent),
// so a want that says Reaches is asked only of a key the harness sends; a want
// that is a refusal is asked of every key, because the router refuses before
// the handler (that is what is being held).
func (r *rpRun) ask(c parityCaller, key string, edit func(*parityReq)) rpAnswer {
	r.e.t.Helper()
	// A key revokes itself whatever scopes it holds (S-14), and parityBuild sends
	// a key caller's own id. The route's scope is asked of a key that names
	// another's, so that is the request the scope rows send.
	if key == paritySelfRevoke {
		key += "#other_key"
	}
	pr := parityBuild(key, c, r.e.fx)
	if own, ok := r.own[c.ID]; ok {
		// The caller is its own account and reported its own ticket: the in-scope
		// ticket is not one it may open, and the ticket check would answer first.
		pr.Path = strings.Replace(pr.Path, parityID(r.e.fx.tkIn), own, 1)
	}
	if edit != nil {
		edit(&pr)
	}
	var res parityResult
	r.e.savepointed(func() { res = r.e.send(c, pr) })
	r.e.undoDisk()
	return rpAnswer{res.Status, parityErrorCode(res.Body)}
}

func (r *rpRun) sent(key string) bool { _, skipped := harnessSkips[key]; return !skipped }

func parityRoutePolicyDynamic(t *testing.T) {
	e, cleanup := newParityEnv(t)
	defer cleanup()
	r := &rpRun{e: e, rows: server.RoutePolicyForTest()}
	for _, c := range parityCallers() {
		if c.Machine {
			r.callers = append(r.callers, c)
		}
	}
	require.Equal(t, 40, len(r.callers), "the machine callers of the harness (the connection tokens are five of them)")
	r.addExtras(t)
	before := e.rowCounts()

	t.Run("session_rows_first_refusal", func(t *testing.T) { r.sessionRows(t) })
	t.Run("machine_rows_scopes", func(t *testing.T) { r.machineRows(t) })
	t.Run("key_scopes_none", func(t *testing.T) { r.keysWithNoScope(t) })
	t.Run("me_is_machine_readable", func(t *testing.T) { r.meReadable(t) })
	t.Run("declared_orders", func(t *testing.T) { r.declaredOrders(t) })
	t.Run("step_up", func(t *testing.T) { r.stepUp(t) })

	// No request left a row behind or a file on disk: every one ran in a savepoint.
	require.Equal(t, before, e.rowCounts(), "a request of the route-policy check left rows behind")
	require.Equal(t, e.disk.state, e.disk.read(t), "a request of the route-policy check left the attachments directory changed")
}

// The callers this check adds to the harness's, each for one question the
// harness's own callers cannot ask:
//
//   - rp:user_read is a requester's integration (an OAuth client whose service
//     user has the user role) that holds tickets:read and not tickets:write, on a
//     ticket it reported: it is let through the router's role check and the scope
//     is asked before the staff group's role refusal (declared, R.4): the link
//     routes read 403 insufficient_scope for a write and 403 forbidden for a read.
//     oauth_user_role holds both scopes, so it only ever reads the role refusal.
//   - rp:users_write and rp:settings_write hold the two write scopes the
//     catalogue does not offer (the parser accepts them and a stored key keeps
//     them): the session rows whose group asks for one are reachable by nobody
//     the product can mint, and these show the route is not otherwise unreachable.
//   - rp:oauth_groups is a staff OAuth client holding groups:read alone: the rows
//     whose OAuthScopes it does not hold read 403 insufficient_scope, which
//     `oauth` (every scope a staff client may be given) never does.
//   - rp:redeliver holds the two scopes of the one route that asks for two.
func (r *rpRun) addExtras(t *testing.T) {
	e, h := r.e, r.e.h
	ctx := context.Background()
	r.own = map[string]string{}

	sc := h.newServiceClient(t, "parity rp user_read", "tickets:read")
	require.NoError(t, h.userSvc.SetRole(ctx, sc.UserID, user.RoleUser, nil))
	c := parityCaller{ID: "rp:user_read", Persona: capability.Requester, Machine: true, Kind: "oauth", Role: user.RoleUser, Scopes: []string{"tickets:read"}}
	e.cred[c.ID] = func(req *http.Request) { req.Header.Set("Authorization", "Bearer "+sc.Token) }
	r.own[c.ID] = parityID(e.fx.file(t, h, "Reported by rp:user_read", sc.UserID, e.fx.tree.cat, idp(e.fx.tree.typ), nil))
	r.extras = append(r.extras, c)

	// A staff OAuth client holding groups:read alone: the rows whose OAuthScopes
	// it does not cover are the ones it reads insufficient_scope on, and `oauth`
	// (which holds every scope an OAuth client of staff may be given) never does.
	gc := h.newServiceClient(t, "parity rp oauth_groups", "groups:read")
	g := parityCaller{ID: "rp:oauth_groups", Persona: capability.Staff, Machine: true, Kind: "oauth", Role: user.RoleStaff, Scopes: []string{"groups:read"}}
	e.cred[g.ID] = func(req *http.Request) { req.Header.Set("Authorization", "Bearer "+gc.Token) }
	r.extras = append(r.extras, g)

	// An account of their own: the seeded administrator holds 24 keys already
	// and an account holds at most 25.
	owner := e.account("rp-admin@test.local", user.RoleAdmin)
	for _, k := range []struct {
		id     string
		scopes []string
	}{
		{"rp:users_write", []string{"users:write"}},
		{"rp:settings_write", []string{"settings:write"}},
		{"rp:redeliver", []string{"tickets:read", "webhooks:write"}},
	} {
		raw := e.keyFor(owner.ID, user.RoleAdmin, k.scopes)
		kc := parityCaller{ID: k.id, Persona: capability.Admin, Machine: true, Kind: "key", Role: user.RoleAdmin, Scopes: k.scopes}
		e.cred[kc.ID] = func(req *http.Request) { req.Header.Set("Authorization", "ApiKey "+raw) }
		r.extras = append(r.extras, kc)
	}
}

// all is the harness's machine callers and this check's.
func (r *rpRun) all() []parityCaller {
	return append(append([]parityCaller{}, r.callers...), r.extras...)
}

// sampleCallers is who a row is sent to. Plain run: every machine caller. Race
// build (rpRace; the race detector makes a request about three times dearer and
// the matrix as a whole has 45 s): the admin_key:<scope> callers, which are 22 of
// the 40 and the whole of the cross product's weight, are sampled
// deterministically, and everything else is kept. A row keeps the admin keys that
// hold a resource the row asks for (read and write: the ones that decide whether
// the row's scope is the right one, and the ones that reach the handler or the
// session check) and one in five of the rest, rotating with the row's position n
// (so the sample depends on neither map order nor the shuffle, and every scope is
// met by some row). The 17 other machine callers, admin_key:none and the extras
// are always sent. resources are the resources of the scopes the row asks.
func (r *rpRun) sampleCallers(n int, resources []string) []parityCaller {
	all := r.all()
	if !rpRace {
		return all
	}
	var out []parityCaller
	i := 0
	for _, c := range all {
		sc, isKey := strings.CutPrefix(c.ID, "admin_key:")
		if !isKey || sc == "none" {
			out = append(out, c)
			continue
		}
		i++
		keep := (i+n)%5 == 0
		for _, res := range resources {
			keep = keep || strings.HasPrefix(sc, res+":")
		}
		if keep {
			out = append(out, c)
		}
	}
	return out
}

// rpResources are the resources of the scopes a list names.
func rpResources(scopes []string) []string {
	var out []string
	for _, sc := range scopes {
		res, _, _ := strings.Cut(sc, ":")
		out = append(out, res)
	}
	return out
}

// sessionRows: every machine caller on every session row answers the first
// refusal of the order, and some caller reaches session_required wherever the
// group's scope can be minted.
func (r *rpRun) sessionRows(t *testing.T) {
	var bad []string
	reached := map[string]int{}      // session rows by the number of the harness's callers that got session_required
	reachedExtra := map[string]int{} // the same for this check's extras
	var sessionRows, asked int
	for _, row := range r.rows {
		if row.Class != "session" {
			continue
		}
		sessionRows++
		reached[row.Key] += 0
		var res []string
		if sc, has := rpGroupScope(row.Key); has {
			res = []string{sc.Resource}
		}
		for _, c := range r.sampleCallers(sessionRows, res) {
			asked++
			got := r.ask(c, row.Key, nil)
			want := rpSessionWant(c, row)
			if got == rpSessionRequired {
				if strings.HasPrefix(c.ID, "rp:") {
					reachedExtra[row.Key]++
				} else {
					reached[row.Key]++
				}
			}
			if !want.holds(got) {
				bad = append(bad, fmt.Sprintf("%s on %s answered %s, the order says %s (%s)", c.ID, row.Key, got, want, want.Why))
			}
		}
	}
	require.NotZero(t, sessionRows)
	for _, row := range r.rows {
		if row.Class != "session" {
			continue
		}
		scope, has := rpGroupScope(row.Key)
		reachable := !has || rpMintable(scope)
		switch n := reached[row.Key]; {
		case reachable && n == 0:
			bad = append(bad, fmt.Sprintf("%s: no machine caller reaches 403 session_required (its group scope, %s, can be minted)", row.Key, rpScopeWords(scope, has)))
		case !reachable && n > 0:
			bad = append(bad, fmt.Sprintf("%s: %d callers reach 403 session_required and its group scope, %s, cannot be minted", row.Key, n, rpScopeWords(scope, has)))
		case !reachable && reachedExtra[row.Key] == 0:
			bad = append(bad, fmt.Sprintf("%s: not even a stored key holding %s reaches 403 session_required", row.Key, rpScopeWords(scope, has)))
		}
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Error(b)
	}
	var unreachable []string
	for _, row := range r.rows {
		if scope, has := rpGroupScope(row.Key); row.Class == "session" && has && !rpMintable(scope) {
			unreachable = append(unreachable, row.Key)
		}
	}
	// Thirty-three today (11 under users:write, 22 under settings:write): covered by the
	// check's own rp:users_write and rp:settings_write callers. The number is pinned,
	// because one more row is a route somebody put behind a scope no key can
	// hold, and a Logf on a passing test is read by nobody. The two administrator deletes of
	// connections (a person's, and one of them), the clearing of an account's SSO
	// binding and an account's exemption from the allowed-domain list are the same case as the delete of a person's passkey: under
	// /admin/users, whose write scope no key is offered, and so are the two CSV
	// import routes. The two clears of an earlier identity provider's links are
	// settings writes.
	require.Len(t, unreachable, 33, "session rows whose group scope cannot be minted (no caller the product can make reaches session_required): %s", strings.Join(unreachable, ", "))
	t.Logf("%d session rows, %d requests (sampled: %v)", sessionRows, asked, rpRace)
}

// machineRows: every machine row's KeyScopes and OAuthScopes against the keys and
// the OAuth clients.
func (r *rpRun) machineRows(t *testing.T) {
	var bad []string
	var n, rowN int
	for _, row := range r.rows {
		if row.Class != "machine" {
			continue
		}
		rowN++
		for _, c := range r.sampleCallers(rowN, rpResources(append(append([]string{}, row.KeyScopes...), row.OAuthScopes...))) {
			want, ok := rpMachineWant(c, row)
			if !ok {
				continue
			}
			if want.Reaches && !r.sent(row.Key) {
				continue
			}
			got := r.ask(c, row.Key, nil)
			n++
			if !want.holds(got) {
				bad = append(bad, fmt.Sprintf("%s on %s answered %s, want %s (%s)", c.ID, row.Key, got, want, want.Why))
			}
		}
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Error(b)
	}
	t.Logf("%d machine-row requests (sampled: %v)", n, rpRace)
}

// keysWithNoScope: every machine row's KeyScopes is 403 insufficient_scope to a
// key that holds none (no scope, "*", and scopes that are not scopes), whoever owns
// it: first the router's role check, which an administrator's key passes on every
// row and a staff member's key passes where the router admits staff. GET /me is
// the exemption: it asks nothing, and meReadable says what it answers.
func (r *rpRun) keysWithNoScope(t *testing.T) {
	var bad []string
	var n int
	for _, row := range r.rows {
		if row.Class != "machine" || row.Key == "GET /api/v1/me" {
			continue
		}
		if len(row.KeyScopes) == 0 {
			bad = append(bad, row.Key+" is a machine row that asks a key for no scope")
			continue
		}
		for _, id := range []string{"admin_key:none", "staff_key:none", "staff_key:wildcard", "staff_key:malformed"} {
			c := parityCallerOrPanic(id)
			want := rpInsufficientScope
			if c.Persona == capability.Staff && !rpAdmits(capability.Staff, row.Key) && !rpHandlerRefuses[row.Key] {
				want = rpForbidden // the role is asked first: the router does not admit staff here
			}
			got := r.ask(c, row.Key, nil)
			n++
			if got != want {
				bad = append(bad, fmt.Sprintf("%s on %s (KeyScopes %v) answered %s, want %s", id, row.Key, row.KeyScopes, got, want))
			}
		}
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Error(b)
	}
	require.NotZero(t, n)
}

// meReadable: GET /api/v1/me says who a credential is acting as, so every live
// machine credential reads it, whatever scopes it holds (none, "*", scopes that
// are not scopes) and whatever role its owner has; and a dead key reads 401.
func (r *rpRun) meReadable(t *testing.T) {
	var me server.RoutePolicyRow
	for _, row := range r.rows {
		if row.Key == "GET /api/v1/me" {
			me = row
		}
	}
	require.Equal(t, "machine", me.Class)
	require.Empty(t, me.KeyScopes, "GET /me asks a key for no scope")
	require.NotNil(t, me.OAuthScopes, "GET /me asks an OAuth client for no scope, and says so with the empty non-nil list")
	require.Empty(t, me.OAuthScopes)
	var bad []string
	for _, c := range r.all() {
		got := r.ask(c, me.Key, nil)
		switch {
		case parityNoRESTCredential(c):
			if got.Status != http.StatusUnauthorized {
				bad = append(bad, fmt.Sprintf("%s on GET /me answered %s, want 401 (a dead key, or a connection token)", c.ID, got))
			}
		case got.Status != http.StatusOK:
			bad = append(bad, fmt.Sprintf("%s on GET /me answered %s, want 200: a live machine credential reads it", c.ID, got))
		}
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Error(b)
	}
}

// declaredOrders pins the two places the router's order is not the plain
// "role, scope, session" and each is declared (R.19): the answers are asserted
// by name, so a router that changes either fails here and not only through the
// oracle that reads them.
func (r *rpRun) declaredOrders(t *testing.T) {
	ask := func(id, key string) rpAnswer {
		c, ok := r.caller(id)
		require.True(t, ok, id)
		a := r.ask(c, key, nil)
		return a
	}
	// A requester's integration reads the scope before the staff group's role
	// refusal (R.4): a write without tickets:write is insufficient_scope, a read
	// with tickets:read is the role's forbidden.
	for key, want := range map[string]rpAnswer{
		"GET /api/v1/tickets/{id}/links":                          rpForbidden,
		"POST /api/v1/tickets/{id}/links":                         rpInsufficientScope,
		"DELETE /api/v1/tickets/{id}/links/{targetId}/{linkType}": rpInsufficientScope,
		"GET /api/v1/tickets/{id}/history":                        rpForbidden,
		"POST /api/v1/tickets/{id}/tags":                          rpInsufficientScope,
	} {
		if got := ask("rp:user_read", key); got != want {
			t.Errorf("rp:user_read (a user-role OAuth client holding tickets:read) on %s answered %s, want %s", key, got, want)
		}
	}
	// With both scopes it is the role: forbidden, on every nested row.
	for key := range rpNestedRole {
		if got := ask("oauth_user_role", key); got != rpForbidden {
			t.Errorf("oauth_user_role on %s answered %s, want %s", key, got, rpForbidden)
		}
	}
	// /me: the three rows whose role check is written after DenyMachineCredentials.
	// The set is exactly the /me session rows the table refuses a requester, and a
	// user-role machine caller reads session_required on each.
	refused := map[string]bool{}
	for _, row := range r.rows {
		if row.Class != "session" || !strings.HasPrefix(rpPath(row.Key), "/me/") {
			continue
		}
		for _, p := range []capability.Persona{capability.Staff, capability.Admin} {
			if !rpAdmits(p, row.Key) {
				t.Errorf("%s: the table refuses %s, and nothing declares a staff or admin refusal on /me", row.Key, p)
			}
		}
		if !rpAdmits(capability.Requester, row.Key) {
			refused[row.Key] = true
		}
	}
	for key, why := range rpMeDenyFirst {
		if !refused[key] {
			t.Errorf("%s is declared to refuse a requester after the session check (%s) and the table lets a requester in: take it out of rpMeDenyFirst", key, why)
		}
		if got := ask("oauth_user_role", key); got != rpSessionRequired {
			t.Errorf("oauth_user_role on %s answered %s, want %s (declared: %s)", key, got, rpSessionRequired, why)
		}
	}
	for key := range refused {
		if _, ok := rpMeDenyFirst[key]; !ok {
			t.Errorf("%s refuses a requester in the table and is not declared in rpMeDenyFirst: the order of refusals is not the contract's there", key)
		}
	}
}

// caller finds a caller of the harness or of this check by id.
func (r *rpRun) caller(id string) (parityCaller, bool) {
	for _, c := range r.all() {
		if c.ID == id {
			return c, true
		}
	}
	return parityCaller{}, false
}

// The step-up classes, spelt out. They are written here from DESIGN ("Fresh proof for
// actions that make credentials" and "Settings": twenty-eight routes always ask (the seventeen of
// request policy and seven more: approving a connection, the clearing of an SSO binding and an
// account's domain exemption, the two clears of an earlier provider's links and the two CSV
// import routes), three
// ask for some bodies, thirty-two settings need a fresh proof) and not read from
// routePolicy or admin.StepUpKeys(): a list read from the table it holds the table
// to agrees with it whatever the table says (R.21, M31: a setting demoted to a
// session write was asked about by a check that iterated the very policy demoted).
var (
	parityStepUpAlways = []string{
		"POST /api/v1/admin/api-keys",
		"PUT /api/v1/admin/email-templates/{name}",
		"PUT /api/v1/admin/email/smtp",
		"DELETE /api/v1/admin/email/smtp",
		"PUT /api/v1/admin/email/sending",
		"POST /api/v1/admin/email/smtp/test",
		"DELETE /api/v1/admin/oidc/links",
		"DELETE /api/v1/admin/saml/links",
		"POST /api/v1/admin/oauth-clients",
		"POST /api/v1/admin/oauth-clients/{id}/rotate-secret",
		"PUT /api/v1/admin/oidc",
		"PUT /api/v1/admin/saml",
		"POST /api/v1/admin/users",
		"POST /api/v1/admin/users/import",
		"POST /api/v1/admin/users/import/preview",
		"DELETE /api/v1/admin/users/{id}/passkeys/{credId}",
		"DELETE /api/v1/admin/users/{id}/sso-binding",
		"PUT /api/v1/admin/users/{id}/domain-exemption",
		"POST /api/v1/admin/users/{id}/password",
		"POST /api/v1/admin/webhooks",
		"POST /api/v1/admin/webhooks/{id}/reapprove",
		"POST /api/v1/connect/approve",
		"POST /api/v1/me/api-keys",
		"POST /api/v1/me/mfa/enroll",
		"POST /api/v1/me/mfa/enroll/confirm",
		"POST /api/v1/me/passkeys/register/finish",
		"POST /api/v1/me/passkeys/register/start",
		"DELETE /api/v1/me/passkeys/{id}",
	}
	parityStepUpConditional = []string{
		"PATCH /api/v1/admin/settings",
		"PATCH /api/v1/admin/users/{id}",
		"PATCH /api/v1/admin/webhooks/{id}",
	}
	// parityStepUpSettings is the thirty-two settings DESIGN lists as step-up writes:
	// the twenty-five of the request policy and five more (mcp_connections_enabled, which lets
	// people hand a credential for their account to a program,
	// mcp_connection_redirect_hosts, which decides where an app is sent back to, and
	// saml_mfa_profile and oidc_mfa_profile, which decide which of an identity provider's claims count as a proved factor,
	// and saml_sign_requests and saml_auth_time_attribute, which decide whether a SAML confirmation can be trusted).
	parityStepUpSettings = []string{
		"saml_enabled", "saml_metadata_url", "saml_metadata_xml", "saml_cert_pem", "saml_key_pem",
		"oidc_enabled", "oidc_issuer_url", "oidc_client_id", "oidc_client_secret", "oidc_redirect_url",
		"mfa_enabled", "mfa_enforced_roles", "passkey_required_roles", "allowed_email_domains",
		"self_signup_enabled", "open_registration_enabled", "staff_can_create_api_keys",
		"api_key_max_lifetime_years", "password_rehash_grace_days", "attachment_scan_address",
		"audit_retention_days", "attachment_scan_policy", "attachment_infected_handling",
		"attachment_mismatch_handling", "attachment_allowed_types",
		"mcp_connections_enabled", "mcp_connection_redirect_hosts", "saml_mfa_profile", "oidc_mfa_profile",
		"trusted_networks",
		"saml_sign_requests", "saml_auth_time_attribute",
	}
)

// stepUp: routePolicy's step-up marks held to a session whose proof is twenty
// minutes old (admin_stale): it is told 403 reauth_required on the routes that
// always ask and on the bodies of the 3 that ask for some, and by no other row; a
// fresh session (admin) is never told it. Those lists, the 3 and the 32 settings are the
// literal lists above, and the rows of routePolicy and the settings policy are held
// to them as well as the behaviour.
func (r *rpRun) stepUp(t *testing.T) {
	var always, conditional []string
	for _, row := range r.rows {
		switch row.StepUp {
		case "always":
			always = append(always, row.Key)
		case "conditional":
			conditional = append(conditional, row.Key)
		}
	}
	sort.Strings(always)
	sort.Strings(conditional)
	wantAlways, wantConditional := append([]string(nil), parityStepUpAlways...), append([]string(nil), parityStepUpConditional...)
	sort.Strings(wantAlways)
	sort.Strings(wantConditional)
	require.Equal(t, wantAlways, always, "the routes routePolicy says always ask for a fresh proof are not DESIGN's twenty-eight")
	require.Equal(t, wantConditional, conditional, "the routes routePolicy says ask for a fresh proof for some bodies are not DESIGN's three")
	wantSettings := append([]string(nil), parityStepUpSettings...)
	sort.Strings(wantSettings)
	require.Equal(t, wantSettings, admin.StepUpKeys(), "the settings the policy says need a fresh proof are not DESIGN's thirty-two")
	stale, fresh := parityCallerOrPanic("admin_stale"), parityCallerOrPanic("admin")
	var bad []string
	for _, row := range r.rows {
		if (row.Class != "session" && row.Class != "machine") || !r.sent(row.Key) {
			continue
		}
		got := r.ask(stale, row.Key, nil)
		if want := row.StepUp == "always"; (got == rpReauthRequired) != want {
			bad = append(bad, fmt.Sprintf("admin_stale on %s (step-up %s) answered %s, want reauth_required: %v", row.Key, row.StepUp, got, want))
		}
		if got := r.ask(fresh, row.Key, nil); got == rpReauthRequired {
			bad = append(bad, fmt.Sprintf("a fresh administrator session on %s (step-up %s) was told reauth_required", row.Key, row.StepUp))
		}
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Error(b)
	}

	// The three that ask for some bodies: the bodies that need it, and one that
	// does not, each sent to the stale session; and the same to a fresh one, which
	// must not be told to confirm.
	type body struct {
		name  string
		key   string
		body  map[string]any
		needs bool
		fresh bool // also sent to the fresh session (the settings bodies are not: a step-up setting writes a provider)
	}
	var bodies []body
	for _, k := range parityStepUpSettings {
		bodies = append(bodies, body{"names " + k, "PATCH /api/v1/admin/settings", map[string]any{k: "x"}, true, false})
	}
	bodies = append(bodies,
		body{"a setting that is not step-up", "PATCH /api/v1/admin/settings", map[string]any{"attachment_max_mb": 5}, false, true},
		body{"a role change", "PATCH /api/v1/admin/users/{id}", map[string]any{"role": "staff"}, true, true},
		body{"a new address", "PATCH /api/v1/admin/users/{id}", map[string]any{"email": "changed@test.local"}, true, true},
		body{"an MFA reset", "PATCH /api/v1/admin/users/{id}", map[string]any{"reset_mfa": true}, true, true},
		body{"a rename", "PATCH /api/v1/admin/users/{id}", map[string]any{"display_name": "Renamed person"}, false, true},
		body{"a new destination", "PATCH /api/v1/admin/webhooks/{id}", map[string]any{"url": "https://8.8.8.8/elsewhere"}, true, true},
		body{"turning it off", "PATCH /api/v1/admin/webhooks/{id}", map[string]any{"enabled": false}, false, true},
	)
	seen := map[string]bool{}
	for _, b := range bodies {
		seen[b.key] = true
		edit := func(pr *parityReq) { pr.Body, pr.Raw, pr.ContentType = b.body, nil, "" }
		got := r.ask(stale, b.key, edit)
		if (got == rpReauthRequired) != b.needs {
			t.Errorf("admin_stale on %s with a body %s answered %s, want reauth_required: %v", b.key, b.name, got, b.needs)
		}
		if b.fresh {
			if got := r.ask(fresh, b.key, edit); got == rpReauthRequired {
				t.Errorf("a fresh administrator on %s with a body %s was told reauth_required", b.key, b.name)
			}
		}
	}
	for _, k := range conditional {
		if !seen[k] {
			t.Errorf("%s asks for a fresh proof for some bodies and this check sends it none: add its bodies", k)
		}
	}
}
