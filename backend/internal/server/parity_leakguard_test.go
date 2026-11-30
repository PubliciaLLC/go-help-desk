package server_test

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// The leak guard (DESIGN H5.4): a row of the golden held to the capability
// table. This is step 1's pass, written for the callers the spike runs (staff and
// the administrator, by session); step 2d extends it to every caller and adds the
// canary and key-list guards.
//
// For one row (a caller, a key, a profile, the class the server answered) the
// table says what the answer may be:
//
//   - a key's cells are the cell of the route's own door and, for a variant, the
//     cell of the variant's door: the persona is refused if either refuses, and a
//     gate on either that is closed in the run closes it (a variant is the route
//     called a particular way, so it is no wider than its route);
//   - a machine credential on a session route is answered by the router in its
//     own order (403 forbidden, insufficient_scope, session_required), never by
//     the cell;
//   - a Refused cell allows only 401, 403 or 404;
//   - a cell whose gate is closed in the profile (capability.GateOpen) allows
//     only 403:forbidden;
//   - a Yes cell, and a gated one that is open, never answer 401 or
//     403:forbidden to a caller of the route's class;
//   - a key under /tickets/{id} answers 404:not_found to a caller who cannot open
//     the ticket (staff out of scope, in the run that enforces scope);
//   - an Exception that holds in the run adds its class to what is allowed
//     (never replaces it), and a 5xx or a class the contract does not know is a
//     failure whatever the cell says.
//
// A persona's cells are read where the route reads a credential: a route of class
// public reads none (the two routes AnonymousAs names are read as the Guest
// column), and on a guest route only a guest is a caller of its class.

// parityRouteClass is routePolicy's class of every route, by key.
var parityRouteClass = func() map[string]string {
	out := map[string]string{}
	for _, r := range server.RoutePolicyForTest() {
		out[r.Key] = r.Class
	}
	return out
}()

// parityGuard returns what is wrong with one row, in words; nothing when the row
// is what the table says it may be. It is parityJudge without the bookkeeping.
func parityGuard(c parityCaller, key, profile, class, code string) []string {
	bad, _ := parityJudge(c, key, profile, class, code, leakStateOf(c, key))
	return bad
}

// leak401 is whether a class is a 401, spelt with its code ("401:unauthorized",
// 2b's golden) or without ("401", H5.2's class).
func leak401(class string) bool { return class == "401" || strings.HasPrefix(class, "401:") }

// leakMatches is whether an answer is the class an Exception names: an Exception
// is spelt as the golden spells a class, and "401" is a status (it matches every
// 401), whatever code the golden carries.
func leakMatches(answer, class string) bool {
	if answer == "401" {
		return leak401(class)
	}
	return answer == class
}

// leakHalfAdmitted is the routes a session that still owes its second factor may
// use besides the public ones: signing out, proving the factor, and enrolling
// one (server.go: the routes that sit outside RequireMFA). Every other route that
// reads a credential answers it the router's 403 mfa_required, on every cell of
// the table, closed or open.
var leakHalfAdmitted = map[string]bool{
	"POST /api/v1/auth/local/logout":           true,
	"POST /api/v1/auth/local/mfa/verify":       true,
	"POST /api/v1/auth/local/passkey/start":    true,
	"POST /api/v1/auth/local/passkey/finish":   true,
	"POST /api/v1/me/mfa/enroll":               true,
	"POST /api/v1/me/mfa/enroll/confirm":       true,
	"GET /api/v1/me/passkeys":                  true,
	"DELETE /api/v1/me/passkeys/{id}":          true,
	"POST /api/v1/me/passkeys/register/start":  true,
	"POST /api/v1/me/passkeys/register/finish": true,
}

// parityJudge is parityGuard with the object's state (the part of an Exception's
// condition that is not a setting) and with what it found: excused is the
// indexes of the capability.Exceptions that a row needed (the row departs from
// its cell, and an Exception whose When holds says it may), so that a test can
// ask both ways: no row departs without one, and every Exception is needed by
// some row.
//
// code is the code of the answer's error envelope ("" for none): the golden's
// class has none for a 401 (H5.2), and a 401 is two things, the router's "you are
// not signed in" (unauthorized), which a Yes cell never gives, and a sign-in
// route's own answer to a wrong password, a wrong code or a wrong client secret,
// which it does.
func parityJudge(c parityCaller, key, profile, class, code, state string) (bad []string, excused []int) {
	say := func(format string, args ...any) { bad = append(bad, fmt.Sprintf(format, args...)) }

	if strings.HasSuffix(class, "?") {
		return []string{"the class " + class + " is not one the contract has"}, nil
	}
	if class == "5xx" {
		return []string{"the answer is a 5xx"}, nil
	}

	route, variant := capability.SplitKey(key)
	routeClass := parityRouteClass[route]
	persona := c.Persona
	if p, ok := capability.AnonymousAs[route]; ok {
		persona = p
	}

	// A guest route is answered by its link token: nobody but a guest is a caller
	// of its class, and anyone else is told it is not there (or, with no
	// credential at all, that they are not signed in).
	if routeClass == "guest" && c.Persona != capability.Guest && c.Persona != capability.Anonymous {
		if class != "404:not_found" && !leak401(class) {
			say("a %s on the guest route %s answered %s, not GuestAuth's 404", c.ID, route, class)
		}
		return bad, nil
	}
	// A caller with no credential, or a guest link, on a route that asks for a
	// session or a key is answered 401 by the router, whatever the cell says: but
	// for the three catalogue routes, which the router opens to a caller with no
	// session while guest submission is on (requireSignedInOrGuestsEnabled), where
	// the cell is read in every profile (with submission off the cell is closed
	// and the 401 is the declared Exception, so the Exception is read too).
	if (c.Persona == capability.Anonymous || c.Persona == capability.Guest) && (routeClass == "machine" || routeClass == "session") &&
		!parityCatalogue(route) {
		if !leak401(class) {
			say("%s has no credential for %s (%s class) and was answered %s, not 401", c.ID, route, routeClass, class)
		}
		return bad, nil
	}

	// A credential that was deleted (a disabled or demoted owner's key) is no
	// credential: 401 on every route that reads one.
	if (c.Kind == "disabled_key" || c.Kind == "demoted_key") && routeClass != "public" {
		if !leak401(class) {
			say("%s is a dead key and was answered %s, not 401", c.ID, class)
		}
		return bad, nil
	}
	// A session that owes its second factor is let nowhere that reads a
	// credential but the routes that prove or enrol one: the router answers
	// mfa_required before any cell, on every other route, closed or open.
	if c.Kind == "half_session" && (routeClass == "machine" || routeClass == "session") && !leakHalfAdmitted[route] {
		if class != "403:mfa_required" {
			say("%s owes its second factor and %s answered %s, not 403:mfa_required", c.ID, route, class)
		}
		return bad, nil
	}
	// A key that does not hold the scope the route asks for is refused for it
	// before any cell is read (routePolicy owns the scope).
	if (c.Kind == "key" || c.Kind == "demoted_admin_key") && !parityKeyHolds(c.Scopes, parityKeyScopes[route]) {
		if class != "403:insufficient_scope" && class != "403:forbidden" && !leak401(class) {
			say("%s does not hold %v for %s and was answered %s, not 403:insufficient_scope", c.ID, parityKeyScopes[route], route, class)
		}
		return bad, nil
	}

	// A machine credential on a session route is answered by the router in its
	// own order, before any cell: the role (403 forbidden), the scope (403
	// insufficient_scope), then the session (403 session_required). A dead
	// credential is 401. A gated cell that is closed does not turn it into forbidden.
	if routeClass == "session" && c.Machine {
		switch {
		case class == "403:session_required", class == "403:forbidden", class == "403:insufficient_scope", leak401(class):
		default:
			say("a machine credential on the session route %s answered %s", route, class)
		}
		return bad, nil
	}

	// The ticket a caller cannot open is not found, whatever the cell.
	if c.Out && profile == "scope_on" && capability.ObjectChecked(key) {
		if want, _ := capability.OutOfReach(key); class != want {
			say("out of scope, %s answered %s, not %s", c.ID, class, want)
		}
		return bad, nil
	}

	rules, ok := parityCells(key, route, variant, persona)
	if !ok {
		return []string{"the table has no door for " + key}, nil
	}
	// excuse is whether a declared Exception that holds in this run and state
	// permits the class; the ones that do are what the row needed.
	excuse := func(class string) bool {
		found := false
		for i, e := range capability.Exceptions {
			if e.Route != key || !e.Holds(profile, persona) || (e.Machine && !c.Machine) {
				continue
			}
			if e.When.State != "" && e.When.State != state {
				continue
			}
			if leakMatches(e.Answer, class) {
				excused = append(excused, i)
				found = true
			}
		}
		return found
	}
	refusal := func(prefix ...string) bool {
		for _, p := range prefix {
			if class == p || strings.HasPrefix(class, p+":") {
				return true
			}
		}
		return false
	}

	switch st := parityState(rules, profile, persona, c.Machine); st {
	case "refused":
		if !refusal("401", "403", "404") && !excuse(class) {
			say("a Refused cell for %s answered %s", persona, class)
		}
	case "closed":
		if class != "403:forbidden" && !excuse(class) {
			say("a gated cell for %s is closed in %s and answered %s, not 403:forbidden", persona, profile, class)
		}
	case "session_required":
		switch {
		case class == "403:session_required", class == "403:forbidden", class == "403:insufficient_scope", leak401(class):
		case excuse(class):
		default:
			say("a session-only cell, to a machine caller, answered %s", class)
		}
	case "open":
		if ((leak401(class) && code == "unauthorized") || class == "403:forbidden") && !excuse(class) {
			say("an open cell for %s answered %s to a caller of the route's class", persona, class)
		}
	}
	return bad, excused
}

// parityKeyScopes is the scopes routePolicy asks a key for, by route.
var parityKeyScopes = func() map[string][]string {
	out := map[string][]string{}
	for _, r := range server.RoutePolicyForTest() {
		out[r.Key] = r.KeyScopes
	}
	return out
}()

// parityKeyHolds is whether granted covers every scope in need (a write scope
// covers its read: auth.Allows).
func parityKeyHolds(granted, need []string) bool {
	for _, n := range need {
		sc, err := auth.ParseScope(n)
		if err != nil || !auth.Allows(granted, sc) {
			return false
		}
	}
	return true
}

// parityCatalogue is whether the route is one of the three the router opens to a
// caller with no session while guests may submit.
func parityCatalogue(route string) bool {
	switch route {
	case "GET /api/v1/categories", "GET /api/v1/categories/{id}/types", "GET /api/v1/categories/{id}/types/{typeId}/items":
		return true
	}
	return false
}

// parityCells is the rules the persona meets on a key, door first: the route's
// own door and, for a variant, the variant's.
func parityCells(key, route, variant string, p capability.Persona) ([]capability.Rule, bool) {
	var rules []capability.Rule
	for _, k := range []string{route, key} {
		door, ok := capability.Door(k)
		if !ok {
			return nil, false
		}
		r, ok := capability.Lookup(door, p)
		if !ok {
			return nil, false
		}
		rules = append(rules, r)
		if variant == "" {
			break
		}
	}
	return rules, true
}

// parityState reads the rules together: refused if any refuses, else closed if
// any gate is closed in the run, else session_required if a machine caller meets
// a session-only cell, else open.
func parityState(rules []capability.Rule, profile string, p capability.Persona, machine bool) string {
	state := "open"
	for _, r := range rules {
		switch {
		case r.Cell == capability.Refused || r.Cell == capability.NoSuchDoor:
			return "refused"
		case r.Gate != "" && !capability.GateOpen(profile, r.Gate, p):
			state = "closed"
		case r.Cell == capability.SessionOnly && machine && state == "open":
			state = "session_required"
		}
	}
	return state
}

// parityKnownDisagreements is every row the guard flags and the reason it is not
// a failure: the golden and the table disagree there, and each is owned (a table
// bug for H-a, a code bug, or an Exception to declare). The test that runs the
// guard fails on a row that is flagged and not here, and on a row that is here
// and no longer flagged, so the list is never longer or shorter than the truth.
// Keyed "caller | key | profile".
var parityKnownDisagreements = map[string]string{}

// parityDisagreement is the key of a row in the list.
func parityDisagreement(c parityCaller, key, profile string) string {
	return c.ID + " | " + key + " | " + profile
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ---- The live matrix --------------------------------------------------------
//
// The step-2d guards read the answers themselves, not the goldens: a golden holds
// the class and the keys of a body to depth two, and a canary is a VALUE, which
// can be anywhere in it. The live matrix is one run, built on first use and
// shared by the three guard tests, so that the cost of a run (R.15: about 5 s,
// 20 s under -race) is paid once however many tests read it.
//
// Its rows are the golden's rows (H5.3): the base profile runs every caller x
// every key; a profile runs the keys that have a gate it flips (parityProfileKeys),
// every GET key of the callers a requester or a guest is (the #711 class), and
// staff@out the keys under a ticket in scope_on. Four rows are the guard's own:
// the states an Exception names that the matrix's requests are not in (leakStates).

// leakResult is one answered row.
type leakResult struct {
	C       parityCaller
	Key     string
	Profile string
	Class   string
	Code    string // of the error envelope, "" for none
	State   string // the state of the object an Exception may name ("" for none)
	Path    string // the request's path and query
	Status  int
	Type    string // the content type
	Body    []byte
	Note    string // for a row the guard sends itself: what is different about it
}

func (r leakResult) id() string {
	if r.Note != "" {
		return parityDisagreement(r.C, r.Key, r.Profile) + " | " + r.Note
	}
	return parityDisagreement(r.C, r.Key, r.Profile)
}

// leakMatrix is the live run.
type leakMatrix struct {
	Rows []leakResult
	Fx   *parityFixture
	// Took is how long the run took, for the PR.
	Took time.Duration
}

// leakStateOf is the state of the object a row's request meets, for the keys an
// Exception names a state of: the matrix sends reopen and follow-up the Closed
// ticket (parityTicket).
func leakStateOf(c parityCaller, key string) string {
	route, _ := capability.SplitKey(key)
	if strings.HasSuffix(route, "/reopen") {
		if c.Out {
			return "the ticket is not Closed" // staff@out is sent the open out-of-scope ticket
		}
		return "the ticket is Closed"
	}
	return ""
}

// leakAsksPrefix: the callers whose every GET key runs in every profile (H5.3:
// "every read row of anon, guest, req, req_oauth", the #711 class). req_oauth is
// H6's: it joins by its name.
func leakReadsEverywhere(c parityCaller) bool {
	switch {
	case c.ID == "anon", c.ID == "guest", c.ID == "req", c.ID == "oauth_user_role":
		return true
	}
	return strings.HasPrefix(c.ID, "req_oauth")
}

// leakExtra is a row the matrix's own requests cannot be: a state of the object an
// Exception names that the fixture's requests are not in, or a body member an
// Exception is about that the key's body does not carry. Each is sent by the
// guard, with its note, in the profile it names, and judged like any row.
type leakExtra struct {
	caller, key, profile, note, state string
	req                               func(c parityCaller, fx *parityFixture) parityReq
}

var leakExtras = []leakExtra{
	{"staff", "POST /api/v1/tickets/{id}/reopen", capability.BaseProfile, "an open ticket", "the ticket is not Closed",
		func(c parityCaller, fx *parityFixture) parityReq { return leakReopenOpen(c, fx) }},
	{"admin", "POST /api/v1/tickets/{id}/reopen", capability.BaseProfile, "an open ticket", "the ticket is not Closed",
		func(c parityCaller, fx *parityFixture) parityReq { return leakReopenOpen(c, fx) }},
	// The guest form's priority, type and item are accepted and ignored (D7).
	{"anon", "POST /api/v1/guest/tickets", "guests_on", "priority, type and item in the body", "",
		func(c parityCaller, fx *parityFixture) parityReq {
			return parityReq{Method: "POST", Path: "/api/v1/guest/tickets", Body: map[string]any{
				"category_id": idStr(fx.tree.cat), "guest_email": "walkin@test.local", "guest_name": "Walk In",
				"subject": "Parity guest", "description": "from the form",
				"priority": "high", "type_id": idStr(fx.tree.typ), "item_id": idStr(fx.tree.item)}}
		}},
	// A guest's internal flag is accepted and ignored (D7).
	{"guest", "POST /api/v1/guest/replies", "guests_on", "internal: true in the body", "",
		func(c parityCaller, fx *parityFixture) parityReq {
			return parityReq{Method: "POST", Path: "/api/v1/guest/replies", Body: map[string]any{"body": "Still broken", "internal": true}}
		}},
}

// leakReopenOpen is the reopen request sent to a ticket that is not Closed.
func leakReopenOpen(c parityCaller, fx *parityFixture) parityReq {
	return parityReq{Method: "POST", Path: "/api/v1/tickets/" + idStr(fx.tkIn) + "/reopen"}
}

func leakRunLive(e *parityEnv) []leakResult {
	var out []leakResult
	run := func(c parityCaller, key, profile string) {
		row, res, ok := e.row(c, key, profile)
		if !ok {
			return
		}
		pr, _ := parityRequest(key, c, e.fx)
		out = append(out, leakResult{C: c, Key: key, Profile: profile, Class: row.Class, Code: parityErrorCode(res.Body),
			State: leakStateOf(c, key), Path: pr.Path, Status: res.Status, Type: res.ContentType, Body: res.Body})
	}
	extra := func(x leakExtra, profile string) {
		c := mustCallerE(x.caller)
		pr := x.req(c, e.fx)
		var res parityResult
		e.savepointed(func() { res = e.send(c, pr) })
		e.undoDisk()
		class, _ := parityClassify(res.Status, res.Body)
		out = append(out, leakResult{C: c, Key: x.key, Profile: profile, Class: class, Code: parityErrorCode(res.Body),
			State: x.state, Path: pr.Path, Status: res.Status, Type: res.ContentType, Body: res.Body, Note: x.note})
	}
	keys := parityRouteKeys()
	for _, c := range parityCallers() {
		for _, key := range keys {
			run(c, key, capability.BaseProfile)
		}
	}
	for _, x := range leakExtras {
		if x.profile == capability.BaseProfile {
			extra(x, x.profile)
		}
	}
	for _, p := range capability.Profiles {
		if p.Name == "mcp_off" {
			continue // no REST key: the MCP matrix runs it
		}
		e.withProfile(p.Name, func() {
			for _, x := range leakExtras {
				if x.profile == p.Name {
					extra(x, p.Name)
				}
			}
			for _, c := range parityCallers() {
				seen := map[string]bool{}
				pick := func(key string) {
					if !seen[key] {
						seen[key] = true
						run(c, key, p.Name)
					}
				}
				for _, key := range parityProfileKeys(p.Name, c.Persona) {
					pick(key)
				}
				if leakReadsEverywhere(c) {
					for _, key := range keys {
						if strings.HasPrefix(key, "GET ") {
							pick(key)
						}
					}
				}
				if c.Out && p.Name == "scope_on" {
					for _, key := range keys {
						if capability.ObjectChecked(key) {
							pick(key)
						}
					}
				}
			}
		})
	}
	return out
}

var leakShared struct {
	mu sync.Mutex
	m  *leakMatrix
}

// leakLive is the live matrix, run on first use. A test that finds it already run
// pays nothing.
func leakLive(t *testing.T) *leakMatrix {
	t.Helper()
	leakShared.mu.Lock()
	defer leakShared.mu.Unlock()
	if leakShared.m != nil {
		return leakShared.m
	}
	e, cleanup := newParityEnv(t)
	defer cleanup()
	start := time.Now()
	rows := leakRunLive(e)
	m := &leakMatrix{Rows: rows, Fx: e.fx, Took: time.Since(start)}
	for _, k := range e.diskRows {
		_ = k
	}
	t.Logf("live matrix: %d rows in %v (requests %v, savepoints %v)", len(rows), m.Took, e.spent.Requests, e.spent.Savepoint)
	leakShared.m = m
	return m
}

// ---- Guard 1: the cells ----------------------------------------------------

// parityUnexercised is every Exception of capability.Exceptions that no row of the
// live matrix needs, with the reason it cannot be reached. Both ways, like
// parityKnownDisagreements: the test fails on one that is needed after all.
// Keyed by the Exception's spelling (leakExceptionName).
var parityUnexercised = map[string]string{
	"GET /api/v1/tickets#?scope=assigned_to_me | list.queues | cc | 2xx":                                     leakNoCC,
	"GET /api/v1/categories/{id}/types/{typeId}/items | catalogue.items | cc | 2xx | users_show_items=false": leakNoCC,
}

// leakNoCC is the reason the two Exceptions of the CC column are not exercised: CC
// is a column of the table and no caller (DESIGN H5.3: "CC (planned)", #696). They
// are exercised by the CC build's own rows, which add the caller.
const leakNoCC = "CC is planned (#696): no caller of the matrix is a CC"

// leakExceptionName spells an Exception so that a message and a list can name it.
func leakExceptionName(e capability.Exception) string {
	who := "every persona"
	if e.Persona != capability.EveryPersona {
		who = e.Persona.String()
	}
	if e.Machine {
		who += " (machine)"
	}
	s := fmt.Sprintf("%s | %s | %s | %s", e.Route, e.Cap, who, e.Answer)
	for _, g := range e.When.Gates {
		s += fmt.Sprintf(" | %s=%v", g.Gate, g.Open)
	}
	if e.When.State != "" {
		s += " | " + e.When.State
	}
	return s
}

// leakExercises is the Exceptions a row exercises: those whose When holds for it,
// that are about its persona (and Machine, if they say so), and whose answer it
// gave. An Exception is exercised when some row does.
func leakExercises(r leakResult) []int {
	persona := r.C.Persona
	route, _ := capability.SplitKey(r.Key)
	if p, ok := capability.AnonymousAs[route]; ok {
		persona = p
	}
	var out []int
	for i, e := range capability.Exceptions {
		if e.Route != r.Key || !e.Holds(r.Profile, persona) || (e.Machine && !r.C.Machine) {
			continue
		}
		if e.When.State != "" && e.When.State != r.State {
			continue
		}
		if leakMatches(e.Answer, r.Class) {
			out = append(out, i)
		}
	}
	return out
}

// leakJudgeAll holds every live row to the table: what the guard flags (keyed as
// parityKnownDisagreements is), how often each Exception was needed to excuse a
// row (the row departs from its cell without it), and how often it was exercised
// (a row gave its answer, needed or not).
func leakJudgeAll(rows []leakResult) (flagged map[string][]string, needed, exercised map[int]int) {
	flagged, needed, exercised = map[string][]string{}, map[int]int{}, map[int]int{}
	for _, r := range rows {
		bad, ex := parityJudge(r.C, r.Key, r.Profile, r.Class, r.Code, r.State)
		if len(bad) > 0 {
			flagged[r.id()] = bad
		}
		for _, i := range ex {
			needed[i]++
		}
		for _, i := range leakExercises(r) {
			exercised[i]++
		}
	}
	return flagged, needed, exercised
}

// TestParityMatrix_GoldenAgreesWithCapabilityTable holds every answered row to
// the cell it was sent to (H5.4): the verdicts of parityJudge, over the live
// matrix. And Exceptions both ways: no row departs from its cell without an
// Exception whose When holds, and every Exception is the reason for some row.
func TestParityMatrix_GoldenAgreesWithCapabilityTable(t *testing.T) {
	m := leakLive(t)
	flagged, needed, exercised := leakJudgeAll(m.Rows)

	for _, k := range sortedKeys(flagged) {
		if _, known := parityKnownDisagreements[k]; !known {
			t.Errorf("the answer and the table disagree, and nothing says why: %s: %v", k, flagged[k])
		}
	}
	for _, k := range sortedKeys(parityKnownDisagreements) {
		if _, still := flagged[k]; !still {
			t.Errorf("%s is listed as a disagreement and the guard no longer flags it: take it out of the list", k)
		}
	}

	for i, e := range capability.Exceptions {
		name := leakExceptionName(e)
		_, why := parityUnexercised[name]
		switch {
		case exercised[i] == 0 && !why:
			t.Errorf("the Exception %q is declared and no row of the matrix exercises it (no row answers %s where it holds): reach it with a row, or say why it cannot be reached", name, e.Answer)
		case exercised[i] > 0 && why:
			t.Errorf("the Exception %q is listed as unreachable and %d rows exercise it: take it out of the list", name, exercised[i])
		case exercised[i] > 0 && needed[i] == 0:
			t.Logf("the Exception %q is exercised by %d rows and no row needs it: the cell already allows the answer", name, exercised[i])
		}
	}
	for _, name := range sortedKeys(parityUnexercised) {
		found := false
		for _, e := range capability.Exceptions {
			found = found || leakExceptionName(e) == name
		}
		if !found {
			t.Errorf("%q is listed as unreachable and is no Exception", name)
		}
	}
}
