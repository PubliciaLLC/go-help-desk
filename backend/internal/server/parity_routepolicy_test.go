package server_test

import (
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
//     and a machine row one it does (capability.ReachOf);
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
		if _, ok := capability.RouteCaps[row.Key]; !ok {
			t.Errorf("%s has a row in routePolicy and no entry in capability.RouteCaps", row.Key)
			continue
		}
		reach, ok := capability.ReachOf(row.Key)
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
	return "none of 401, 403:forbidden-by-role, 403:insufficient_scope, 403:session_required"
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
			"oidc": auth.ResourceSettings, "email-templates": auth.ResourceSettings,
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
	door, ok := capability.Door(key)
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
	if c.Kind == "disabled_key" || c.Kind == "demoted_key" {
		return rpWant{Any401: true, Why: "a dead key is no credential"}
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
	if c.Kind == "disabled_key" || c.Kind == "demoted_key" {
		return rpWant{Any401: true, Why: "a dead key is no credential"}, true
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
	callers []parityCaller // the machine callers of the harness, and the extras
	rows    []server.RoutePolicyRow
	asked   int
}

// rpAsk sends the key to the caller, between a savepoint and its rollback, and
// says what it answered. A request that reaches a handler is the matrix's
// ordinary request (harnessSkips: a route the harness cannot send is not sent),
// so a want that says Reaches is asked only of a key the harness sends; a want
// that is a refusal is asked of every key, because the router refuses before
// the handler (that is what is being held).
func (r *rpRun) ask(c parityCaller, key string, edit func(*parityReq)) (rpAnswer, bool) {
	r.e.t.Helper()
	pr := parityBuild(key, c, r.e.fx)
	if edit != nil {
		edit(&pr)
	}
	var res parityResult
	r.e.savepointed(func() { res = r.e.send(c, pr) })
	r.e.undoDisk()
	r.asked++
	return rpAnswer{res.Status, parityErrorCode(res.Body)}, true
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
	require.Equal(t, 35, len(r.callers), "the machine callers of the harness")

	t.Run("session_rows_first_refusal", func(t *testing.T) { r.sessionRows(t) })
	t.Run("machine_rows_scopes", func(t *testing.T) { r.machineRows(t) })
	t.Run("step_up", func(t *testing.T) { r.stepUp(t) })
}

// sessionRows: every machine caller on every session row answers the first
// refusal of the order, and some caller reaches session_required wherever the
// group's scope can be minted.
func (r *rpRun) sessionRows(t *testing.T) {
	var bad []string
	reached := map[string]int{} // session rows by the number of callers that got session_required
	var sessionRows int
	for _, row := range r.rows {
		if row.Class != "session" {
			continue
		}
		sessionRows++
		reached[row.Key] += 0
		for _, c := range r.callers {
			got, _ := r.ask(c, row.Key, nil)
			want := rpSessionWant(c, row)
			if got == rpSessionRequired {
				reached[row.Key]++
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
			bad = append(bad, fmt.Sprintf("%s: no machine caller reaches 403 session_required (its group scope %s can be minted)", row.Key, scope))
		case !reachable && n > 0:
			bad = append(bad, fmt.Sprintf("%s: %d callers reach 403 session_required and its group scope %s cannot be minted", row.Key, n, scope))
		}
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Error(b)
	}
	t.Logf("%d session rows x %d machine callers = %d requests", sessionRows, len(r.callers), sessionRows*len(r.callers))
}

// machineRows: every machine row's KeyScopes and OAuthScopes against the keys and
// the OAuth clients.
func (r *rpRun) machineRows(t *testing.T) {
	var bad []string
	var n int
	for _, row := range r.rows {
		if row.Class != "machine" {
			continue
		}
		for _, c := range r.callers {
			want, ok := rpMachineWant(c, row)
			if !ok {
				continue
			}
			if want.Reaches && !r.sent(row.Key) {
				continue
			}
			got, _ := r.ask(c, row.Key, nil)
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
	t.Logf("%d machine-row requests", n)
}

func (r *rpRun) stepUp(t *testing.T) {
	var always, conditional int
	for _, row := range r.rows {
		switch row.StepUp {
		case "always":
			always++
		case "conditional":
			conditional++
		}
	}
	if always != 17 || conditional != 3 {
		t.Errorf("step-up rows: %d always, %d conditional; DESIGN says 17 and 3", always, conditional)
	}
	_ = user.RoleAdmin
	_ = admin.StepUpKeys
}
