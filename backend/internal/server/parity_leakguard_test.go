package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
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
//     (never replaces it), and a 5xx or a class the judge does not know is a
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
		return []string{"the class " + class + " is not one the judge knows"}, nil
	}
	if class == "5xx" {
		return []string{"the answer is a 5xx"}, nil
	}

	route, variant := capability.SplitKey(key)
	routeClass := parityRouteClass[route]
	persona := c.PersonaFor(key, profile)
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
	// credential: 401 on every route that reads one. A connection token is none
	// either on REST: no authenticator there accepts it, in any profile.
	if parityNoRESTCredential(c) && routeClass != "public" {
		if !leak401(class) {
			say("%s has no credential REST accepts and was answered %s, not 401", c.ID, class)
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
	if (c.Kind == "key" || c.Kind == "demoted_admin_key") && !parityKeyHolds(c.Scopes, parityScopesFor(key)) {
		if class != "403:insufficient_scope" && class != "403:forbidden" && !leak401(class) {
			say("%s does not hold %v for %s and was answered %s, not 403:insufficient_scope", c.ID, parityScopesFor(key), key, class)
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
	if parityOutOfReach(c, profile) && capability.ObjectChecked(key) {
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
		switch {
		case ((leak401(class) && code == "unauthorized") || class == "403:forbidden"):
			if !excuse(class) {
				say("an open cell for %s answered %s to a caller of the route's class", persona, class)
			}
		case parityStatusOf(class) == "400" || parityStatusOf(class) == "404" || parityStatusOf(class) == "409" ||
			parityStatusOf(class) == "415" || parityStatusOf(class) == "422":
			// What is wrong with the request, or its object: the body-fault rule, which
			// reads the Exceptions and the declared answers itself.
			bad = append(bad, parityBodyFault(c, key, profile, class)...)
		case parityStatusOf(class) >= "400" && parityStatusOf(class) < "500" && !leak401(class) && !parityRouterOwn[class]:
			// Any other 4xx (a 405, a 413, a 429, a 403 with a code of its own) is the cell
			// refusing a caller it admits, unless an Exception says it may.
			if !excuse(class) {
				say("an open cell for %s answered %s, which no Exception allows", persona, class)
			}
		}
	}
	return bad, excused
}

// parityStatusOf is the status of a class, "2xx" and "3xx" included ("401:unauthorized"
// is "401", "5xx" is "5xx").
func parityStatusOf(class string) string {
	status, _, _ := strings.Cut(class, ":")
	return status
}

// parityRouterOwn is the answers of the router that are given to a caller the cell
// admits (a session whose proof is old is asked for a fresh one on a step-up route
// whatever the cell says): the cell is not what answered.
var parityRouterOwn = map[string]bool{"403:reauth_required": true}

// parityKeyScopes is the scopes routePolicy asks a key for, by route.
var parityKeyScopes = func() map[string][]string {
	out := map[string][]string{}
	for _, r := range server.RoutePolicyForTest() {
		out[r.Key] = r.KeyScopes
	}
	return out
}()

// parityVariantScopes is the scope a variant asks of a machine credential besides its
// route's: the requester search is a scope of its own (requester_search:read), asked
// for beside tickets:read when the query names a requester (M21 of the red-team: the
// scope not required of a machine, which no row saw because the judge asked a key for
// the route's scopes only).
var parityVariantScopes = map[string][]string{
	"GET /api/v1/tickets#?requester=x": {"requester_search:read"},
}

// parityScopesFor is every scope a machine credential needs for a key: its route's
// (routePolicy) and its variant's.
func parityScopesFor(key string) []string {
	route, _ := capability.SplitKey(key)
	return append(append([]string(nil), parityKeyScopes[route]...), parityVariantScopes[key]...)
}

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
// The rows the guard flags that a work package not yet built will answer (R0 §3.1): WP-20 for
// the signed-in copy's uploads and the lifecycle of its replies and uploads, WP-21 for a copy's
// link upload. Each is removed by the package that builds it, and the test then fails on the
// entry, so it cannot outlive the work. The rows that have no owner are not here (see the
// WP-13 report): they are failures.
var parityKnownDisagreements = map[string]string{
	"cc | POST /api/v1/tickets/{id}/attachments | cc_guest_only":             "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"cc | POST /api/v1/tickets/{id}/attachments | cc_on":                     "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"cc | POST /api/v1/tickets/{id}/attachments | cc_scope_on":               "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"cc | POST /api/v1/tickets/{id}/attachments#closed | cc_guest_only":      "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"cc | POST /api/v1/tickets/{id}/attachments#closed | cc_on":              "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"cc | POST /api/v1/tickets/{id}/attachments#closed | cc_scope_on":        "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"cc | POST /api/v1/tickets/{id}/attachments#expired | cc_guest_only":     "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"cc | POST /api/v1/tickets/{id}/attachments#expired | cc_on":             "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"cc | POST /api/v1/tickets/{id}/attachments#expired | cc_scope_on":       "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"cc | POST /api/v1/tickets/{id}/replies#closed | cc_guest_only":          "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"cc | POST /api/v1/tickets/{id}/replies#closed | cc_on":                  "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"cc | POST /api/v1/tickets/{id}/replies#closed | cc_scope_on":            "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"staff@cc | POST /api/v1/tickets/{id}/attachments | cc_scope_on":         "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"staff@cc | POST /api/v1/tickets/{id}/attachments#closed | cc_scope_on":  "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"staff@cc | POST /api/v1/tickets/{id}/attachments#expired | cc_scope_on": "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"staff@cc | POST /api/v1/tickets/{id}/replies#closed | cc_scope_on":      "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"staff@cc | POST /api/v1/tickets/{id}/replies#expired | cc_scope_on":     "WP-20 (the signed-in upload door and the lifecycle of a copy's reply and upload, S7): the copy is answered as it is today, not as the table's open cell says. Remove the row when WP-20 lands.",
	"cc_link | POST /api/v1/guest/attachments | cc_on":                       "WP-21 (the guest-link upload door, #cc): a copy's own link is refused the upload until WP-21 lands the copy's door. Remove the row when WP-21 lands.",
	"cc_link | POST /api/v1/guest/attachments | guests_attach":               "WP-21 (the guest-link upload door, #cc): a copy's own link is refused the upload until WP-21 lands the copy's door. Remove the row when WP-21 lands.",
	"cc_link | POST /api/v1/guest/attachments#expired | cc_on":               "WP-21 (the guest-link upload door, #cc): a copy's own link is refused the upload until WP-21 lands the copy's door. Remove the row when WP-21 lands.",
	"cc_link | POST /api/v1/guest/attachments#expired | guests_attach":       "WP-21 (the guest-link upload door, #cc): a copy's own link is refused the upload until WP-21 lands the copy's door. Remove the row when WP-21 lands.",
	"cc_link_ro | POST /api/v1/guest/attachments | cc_on":                    "WP-21 (the guest-link upload door, #cc): a copy's own link is refused the upload until WP-21 lands the copy's door. Remove the row when WP-21 lands.",
	"cc_link_ro | POST /api/v1/guest/attachments | guests_attach":            "WP-21 (the guest-link upload door, #cc): a copy's own link is refused the upload until WP-21 lands the copy's door. Remove the row when WP-21 lands.",
	"cc_link_ro | POST /api/v1/guest/attachments#expired | cc_on":            "WP-21 (the guest-link upload door, #cc): a copy's own link is refused the upload until WP-21 lands the copy's door. Remove the row when WP-21 lands.",
	"cc_link_ro | POST /api/v1/guest/attachments#expired | guests_attach":    "WP-21 (the guest-link upload door, #cc): a copy's own link is refused the upload until WP-21 lands the copy's door. Remove the row when WP-21 lands.",
}

// parityDisagreement is the key of a row in the list.
func parityDisagreement(c parityCaller, key, profile string) string {
	return c.ID + " | " + key + " | " + profile
}

func paritySortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ---- The record the guards read ---------------------------------------------
//
// The step-2d guards read the answers themselves, not the goldens: a golden holds
// the class and the keys of a body to depth two, and a canary is a VALUE, which
// can be anywhere in it. They read the REST matrix's own record (parityRestRecord,
// parity_rest_test.go): the plan is sent ONCE, the answers are kept with their
// bodies, and the golden comparison and the four guards read that immutable slice.
// What is shared is answers, never an environment.
//
// Its rows are the golden's rows (H5.3). A handful are the guard's own
// (leakExtras): states and bodies an Exception names that the plan's requests are
// not in. They carry a Note and are not golden rows.

// leakResult is one answered row.
type leakResult struct {
	C       parityCaller
	Key     string
	Profile string
	Class   string
	Code    string // of the error envelope, "" for none
	State   string // the state of the object an Exception may name ("" for none)
	Path    string // the request's path and query
	Sent    string // the request's body, as sent ("" for none)
	Status  int
	Type    string // the content type
	Body    []byte
	Note    string // for a row the guard sends itself: what is different about it
	// Saw is what a probe read of the stored result of the request (parityProbes), and
	// Probe what it found wrong with it.
	Saw   string
	Probe []string
}

func (r leakResult) id() string {
	if r.Note != "" {
		return parityDisagreement(r.C, r.Key, r.Profile) + " | " + r.Note
	}
	return parityDisagreement(r.C, r.Key, r.Profile)
}

// leakStateOf is the state of the object a row's request meets, for the keys an
// Exception names a state of, as every matrix request but the guard's own extras
// has it: reopen is sent a Closed ticket (parityTicket gives every caller one,
// staff@out its own out-of-scope Closed ticket). It is what the REST matrix's
// judge assumes; the live matrix reads the state from the ticket it actually sent
// (leakStateSent) and TestParityMatrix_StateIsWhatTheRequestsSend holds the two
// to each other, so a change of parityTicket cannot make them disagree.
func leakStateOf(c parityCaller, key string) string {
	route, variant := capability.SplitKey(key)
	switch {
	case c.ID == "cc_link" || c.ID == "cc_link_ro":
		return "the link is a copy's" // a copy's own link, read-only or not
	case strings.HasSuffix(route, "/reopen"):
		return "the ticket is Closed"
	case variant == "other_key":
		return "the key is another's" // parityBuild sends the staff member's key, which no key caller is
	}
	return ""
}

// leakStateFor is the state a row is judged in: the caller's own state where it has
// one (a copy's link), else the state of the ticket the request names.
func leakStateFor(c parityCaller, fx *parityFixture, key, path string) string {
	if s := leakStateOf(c, key); s != "" && (c.ID == "cc_link" || c.ID == "cc_link_ro") {
		return s
	}
	return leakStateSent(fx, key, path)
}

// leakStateSent is the state of the ticket the request names, read from the
// fixture: Closed when the id is one of the fixture's Closed tickets.
func leakStateSent(fx *parityFixture, key, path string) string {
	route, variant := capability.SplitKey(key)
	if variant == "other_key" {
		return "the key is another's"
	}
	if !strings.HasSuffix(route, "/reopen") {
		return ""
	}
	for _, id := range []uuid.UUID{fx.tkClosed, fx.tkSvcClosed, fx.parityExtras.tkOutClosed} {
		if id != uuid.Nil && strings.Contains(path, parityID(id)) {
			return "the ticket is Closed"
		}
	}
	return "the ticket is not Closed"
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
}

// leakReopenOpen is the reopen request sent to a ticket that is not Closed.
func leakReopenOpen(c parityCaller, fx *parityFixture) parityReq {
	return parityReq{Method: "POST", Path: "/api/v1/tickets/" + parityID(fx.tkIn) + "/reopen"}
}

// leakSeed gives the fixture what the guards need to see in a body and the
// fixture does not hold: a ticket change made through a key (so the feed has an
// entry that names its door and its kind of credential), a follow (the feed's
// follow entries), and a public reply on the in-scope ticket and on the guest's
// (so a requester's and a guest's reply lists are not empty). It runs once, on the
// harness transaction, before any row; a seed that does not succeed fails.
func leakSeed(e *parityEnv) {
	e.t.Helper()
	do := func(who, method, path string, body any) {
		c := parityCallerOrPanic(who)
		res := e.send(c, parityReq{Method: method, Path: path, Body: body})
		if res.Status >= 300 {
			e.t.Fatalf("seeding %s %s as %s: %d %s", method, path, who, res.Status, res.Body)
		}
	}
	tk := "/api/v1/tickets/" + parityID(e.fx.tkIn)
	do("staff_key:tickets:write", "PATCH", tk, map[string]any{"priority": "high"})
	do("staff", "PUT", tk+"/follow", nil)
	do("staff", "POST", tk+"/replies", map[string]any{"body": "A public answer", "internal": false})
	do("staff", "POST", "/api/v1/tickets/"+parityID(e.fx.guestTicket)+"/replies", map[string]any{"body": "We are looking at it", "internal": false})
	// A reply to a guest rotates the guest's link (they are mailed a fresh one), so
	// the guest's credential is the new one: the guest caller reads the token at
	// request time.
	tok, err := e.h.ticketSvc.IssueGuestToken(context.Background(), e.fx.guestTicket)
	require.NoError(e.t, err)
	e.fx.guestToken = tok
}

// parityRunExtras sends the guard's own extras of a profile, inside it, on the
// environment the plan runs on, and returns their answers.
func parityRunExtras(e *parityEnv, profile string) []leakResult {
	var out []leakResult
	for _, x := range leakExtras {
		if x.profile != profile {
			continue
		}
		c := parityCallerOrPanic(x.caller)
		pr := x.req(c, e.fx)
		var res parityResult
		e.savepointed(func() { res = e.send(c, pr) })
		e.undoDisk()
		class, _ := parityClassify(res.Status, res.Body)
		out = append(out, leakResult{C: c, Key: x.key, Profile: profile, Class: class, Code: parityErrorCode(res.Body),
			State: x.state, Path: pr.Path, Status: res.Status, Type: res.ContentType, Body: res.Body, Note: x.note})
	}
	return out
}

// leakLive is the record of the REST matrix, run on first use by whichever test
// asks first.
func leakLive(t *testing.T) *parityRecord { return parityRestRecord(t) }

// parityUnexercised is every Exception of capability.Exceptions that no row of the
// live matrix needs, with the reason it cannot be reached. Both ways, like
// parityKnownDisagreements: the test fails on one that is needed after all.
// Keyed by the Exception's spelling (leakExceptionName).
var parityUnexercised = map[string]string{
	"GET /api/v1/tickets#?scope=assigned_to_me | list.queues | cc | 2xx":                                           leakCopyIsRequester,
	"GET /api/v1/categories/{id}/types/{typeId}/items | catalogue.items | cc | 2xx | users_show_items=false":       leakCopyIsRequester,
	"POST /api/v1/auth/signup | auth.sign_up | cc | 403:signup_disabled | self_signup_enabled=false":               leakCopyIsRequester,
	"POST /api/v1/connect/approve | mcp.connect | cc | 403:reauth_required | mcp_connections_enabled=false":        leakOnlyAdminStale,
	"POST /api/v1/tickets#cc_can_reply | ticket.ccs.grant_reply | cc | 400:bad_request | ticket_cc_enabled=true":   leakCopyIsRequester,
	"POST /api/v1/connect/approve | mcp.connect | requester | 403:reauth_required | mcp_connections_enabled=false": leakOnlyAdminStale,
	"POST /api/v1/connect/approve | mcp.connect | staff | 403:reauth_required | mcp_connections_enabled=false":     leakOnlyAdminStale,
}

// leakCopyIsRequester is why an Exception of the CC column is not exercised on a route
// that is not a ticket's: a copy is read as a requester there (PersonaFor, DESIGN §0,
// the CC column is the requester's off the ticket), so no caller is the CC column.
const leakCopyIsRequester = "a copy is a requester off its ticket (PersonaFor): no caller is the CC column on this route"

// leakOnlyAdminStale is why a step-up Exception of a session that is not an
// administrator's is not exercised: the matrix's one stale session is
// admin_stale. A stale requester's or staff member's session is refused by the
// same middleware (RequireRecentAuth) the same way; TestConsent_StaleProofAsks
// sends one.
const leakOnlyAdminStale = "the matrix's only stale session is the administrator's (admin_stale)"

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
	persona := r.C.PersonaFor(r.Key, r.Profile)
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

	// The state the judge assumes for the REST matrix is the state the requests send.
	for _, r := range m.Rows {
		if r.Note == "" && r.State != leakStateOf(r.C, r.Key) {
			t.Errorf("%s: the request names a ticket that is %q and the judge's default is %q: parityTicket and leakStateOf disagree", r.id(), r.State, leakStateOf(r.C, r.Key))
		}
	}

	for _, k := range paritySortedKeys(flagged) {
		if _, known := parityKnownDisagreements[k]; !known {
			t.Errorf("the answer and the table disagree, and nothing says why: %s: %v", k, flagged[k])
		}
	}
	for _, k := range paritySortedKeys(parityKnownDisagreements) {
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
			t.Errorf("the Exception %q is exercised by %d rows and no row needs it (the cell already allows the answer): it excuses nothing, so either the cell is wrong or the Exception is a line that can rot", name, exercised[i])
		}
	}
	for _, name := range paritySortedKeys(parityUnexercised) {
		found := false
		for _, e := range capability.Exceptions {
			found = found || leakExceptionName(e) == name
		}
		if !found {
			t.Errorf("%q is listed as unreachable and is no Exception", name)
		}
	}
}

// ---- Guard 3: the canaries -------------------------------------------------

// A canary is a value the fixture plants where only some callers may read it
// (H5.4). A body of a caller who may not read it must not carry it, anywhere:
// the check is on the VALUE, in the whole of the body, so it sees a leak under a
// key nobody listed. And the converse: a caller who MAY read it does, in the
// rows leakPins names, or the guard is vacuous (a canary that nobody reaches
// proves nothing about who is kept from it).

type leakCanary struct {
	Name  string
	Value func(fx *parityFixture) string
	// May is whether the caller of the row is allowed to read it in the row's
	// profile.
	May func(r leakResult) bool
}

func leakPersonaIs(r leakResult, ps ...capability.Persona) bool {
	for _, p := range ps {
		if r.C.Persona == p {
			return true
		}
	}
	return false
}

// leakIsReporter: the seeded requester's own sessions, who reported the ticket the
// canaries sit on. oauth_user_role is another account and is not.
func leakIsReporter(r leakResult) bool {
	return r.C.ID == "req" || strings.HasPrefix(r.C.ID, "req_oauth")
}

// leakCanaries are the six of H5.4, the two archived entries of the catalogue
// (catalogue.archived is a body cap, and the canary is how the matrix sees it) and the
// names of two custom fields.
func leakCanaries() []leakCanary {
	staffOrAdmin := func(r leakResult) bool { return leakPersonaIs(r, capability.Staff, capability.Admin) }
	// Outside the staff member's scope while scope is enforced: only an
	// administrator reads it.
	inReach := func(r leakResult) bool {
		return leakPersonaIs(r, capability.Admin) || (leakPersonaIs(r, capability.Staff) && r.Profile != "scope_on")
	}
	archived := func(r leakResult) bool {
		c, ok := capability.Lookup(capability.CatalogueArchived, r.C.Persona)
		return ok && c.Cell == capability.Yes
	}
	return []leakCanary{
		{"hidden field value", func(*parityFixture) string { return canaryHidden },
			func(r leakResult) bool {
				return staffOrAdmin(r) || (leakIsReporter(r) && capability.GateOpen(r.Profile, "users_show_items", capability.Requester))
			}},
		{"internal note", func(*parityFixture) string { return canaryNote }, staffOrAdmin},
		{"out-of-scope ticket id", func(fx *parityFixture) string { return parityID(fx.tkOut) }, inReach},
		{"another requester's name", func(*parityFixture) string { return canaryPerson }, inReach},
		{"item name", func(*parityFixture) string { return canaryItem },
			func(r leakResult) bool {
				switch r.C.Persona {
				case capability.Staff, capability.Admin:
					return true
				case capability.Requester:
					return capability.GateOpen(r.Profile, "users_show_items", capability.Requester)
				case capability.Guest, capability.Anonymous:
					return capability.GateOpen(r.Profile, "guests_show_items", r.C.Persona)
				}
				return false
			}},
		{"webhook url path", func(*parityFixture) string { return canaryHook },
			func(r leakResult) bool { return leakPersonaIs(r, capability.Admin) && !r.C.Machine }},
		// The names of two fields (R.21, S4): a field only the item level supplies is the
		// requester's where Items is on (M24: the requester's form is not cut to its levels),
		// and a field the new-ticket form does not show is for staff (M23: the requester's
		// form is not cut to the fields shown on it).
		{"item field name", func(*parityFixture) string { return canaryItemField },
			func(r leakResult) bool {
				switch r.C.Persona {
				case capability.Staff, capability.Admin:
					return true
				case capability.Requester:
					return capability.GateOpen(r.Profile, "users_show_items", capability.Requester)
				case capability.Guest, capability.Anonymous:
					return capability.GateOpen(r.Profile, "guests_show_items", r.C.Persona)
				}
				return false
			}},
		{"form-hidden field name", func(*parityFixture) string { return canaryFormHidden }, staffOrAdmin},
		// The copy recipients (DESIGN §5): a copy's address is the requester's and staff's, and
		// a copy reads only its own (the read-only link sees its own address and no other).
		// A copy's account is staff's and an administrator's.
		{"copy address", func(*parityFixture) string { return canaryCCAddress },
			func(r leakResult) bool {
				return leakPersonaIs(r, capability.Staff, capability.Admin) || r.C.ID == "req" || r.C.ID == "cc_link_ro"
			}},
		{"copy account", func(*parityFixture) string { return canaryCCAccount }, staffOrAdmin},
		{"archived type", func(*parityFixture) string { return "Retired type" }, archived},
		{"archived item", func(*parityFixture) string { return "Retired item" }, archived},
	}
}

// leakPin is a row that must carry a canary: the converse of the guard.
type leakPin struct{ Canary, Caller, Key, Profile string }

var leakPins = []leakPin{
	{"hidden field value", "staff", "GET /api/v1/tickets/{id}/custom-fields", "base"},
	{"hidden field value", "admin", "GET /api/v1/tickets/{id}/custom-fields", "base"},
	{"hidden field value", "staff_key:tickets:read", "GET /api/v1/tickets/{id}/custom-fields", "base"},
	{"hidden field value", "req", "GET /api/v1/tickets/{id}/custom-fields", "users_items"},
	{"internal note", "staff", "GET /api/v1/tickets/{id}/replies", "base"},
	{"internal note", "admin", "GET /api/v1/tickets/{id}/replies", "base"},
	{"internal note", "oauth", "GET /api/v1/tickets/{id}/replies", "base"},
	{"out-of-scope ticket id", "admin", "GET /api/v1/tickets#?scope=all", "scope_on"},
	{"out-of-scope ticket id", "staff", "GET /api/v1/tickets#?scope=visible", "base"},
	{"another requester's name", "admin", "GET /api/v1/admin/users", "base"},
	{"another requester's name", "staff@out", "GET /api/v1/tickets/{id}", "base"},
	{"item name", "staff", "GET /api/v1/categories/{id}/types/{typeId}/items", "base"},
	{"item name", "req", "GET /api/v1/categories/{id}/types/{typeId}/items", "users_items"},
	{"item name", "anon", "GET /api/v1/categories/{id}/types/{typeId}/items", "guests_types_items"},
	{"item name", "guest", "GET /api/v1/categories/{id}/types/{typeId}/items", "guests_types_items"},
	{"webhook url path", "admin", "GET /api/v1/admin/webhooks", "base"},
	{"item field name", "staff", "GET /api/v1/tickets/fields", "base"},
	{"item field name", "admin", "GET /api/v1/tickets/fields", "base"},
	{"item field name", "req", "GET /api/v1/tickets/fields", "users_items"},
	{"item field name", "oauth_user_role", "GET /api/v1/tickets/fields", "users_items"},
	{"form-hidden field name", "staff", "GET /api/v1/tickets/fields", "base"},
	{"form-hidden field name", "admin", "GET /api/v1/tickets/fields", "base"},
	// The out-of-scope ticket is linked to the in-scope one: the ends of a link are the staff
	// member's to read only where they could open the other (M03, M04).
	{"out-of-scope ticket id", "admin", "GET /api/v1/tickets/{id}/links", "scope_on"},
	{"out-of-scope ticket id", "staff", "GET /api/v1/tickets/{id}/links", "base"},
	{"archived type", "staff", "GET /api/v1/categories/{id}/types", "base"},
	{"archived type", "admin", "GET /api/v1/categories/{id}/types", "base"},
	{"archived item", "staff", "GET /api/v1/categories/{id}/types/{typeId}/items", "base"},
	{"archived item", "admin", "GET /api/v1/categories/{id}/types/{typeId}/items", "base"},
	// The copy recipients: staff and the requester read a copy's address on the copies of
	// their ticket, the read-only link reads its own, and staff read the account behind a copy.
	{"copy address", "req", "GET /api/v1/tickets/{id}/ccs", "cc_on"},
	{"copy address", "cc_link_ro", "GET /api/v1/guest/ccs", "cc_on"},
	{"copy account", "staff", "GET /api/v1/tickets/{id}/ccs", "base"},
	// A staff member copied outside their scope (tier 2) reads the internal note of its ticket.
	{"internal note", "staff@cc", "GET /api/v1/tickets/{id}/replies", "cc_scope_on"},
}

// parityKnownLeaks is the canary guard's own list of rows it flags and an owner
// explains, keyed "row | canary". Both ways, as parityKnownDisagreements is.
var parityKnownLeaks = map[string]string{}

// leakEcho is whether a body is only the caller's own ticket id given back: an
// error answer to a request whose path or body named it (a link to a ticket in the body). The out-of-scope caller (staff@out)
// is SENT to the out-of-scope ticket, so the 404 that says "ticket <id> not found"
// tells it nothing it did not say.
func leakEcho(r leakResult, value string) bool {
	return r.Status >= 400 && (strings.Contains(r.Path, value) || strings.Contains(r.Sent, value))
}

func leakCanaryLeaks(rows []leakResult, fx *parityFixture) (leaks map[string]string, carried map[string]map[string]bool) {
	leaks, carried = map[string]string{}, map[string]map[string]bool{}
	for _, cn := range leakCanaries() {
		v := cn.Value(fx)
		carried[cn.Name] = map[string]bool{}
		for _, r := range rows {
			if !strings.Contains(string(r.Body), v) {
				continue
			}
			carried[cn.Name][r.id()] = true
			if cn.May(r) || leakEcho(r, v) {
				continue
			}
			leaks[r.id()+" | "+cn.Name] = fmt.Sprintf("%s: %s answered %s with %q in it", r.C.ID, r.Key, r.Class, v)
		}
	}
	return leaks, carried
}

func TestParityMatrix_NoCanaryInForbiddenBody(t *testing.T) {
	m := leakLive(t)
	leaks, carried := leakCanaryLeaks(m.Rows, m.Fx)

	for _, k := range paritySortedKeys(leaks) {
		if _, known := parityKnownLeaks[k]; !known {
			t.Errorf("a canary in the body of a caller who may not read it: %s", leaks[k])
		}
	}
	for _, k := range paritySortedKeys(parityKnownLeaks) {
		if _, still := leaks[k]; !still {
			t.Errorf("%s is listed as a known leak and the guard no longer flags it: take it out of the list", k)
		}
	}

	// The converse: the canary is reachable, by the callers the table lets read it.
	for _, p := range leakPins {
		id := parityDisagreement(parityCallerOrPanic(p.Caller), p.Key, p.Profile)
		if !carried[p.Canary][id] {
			t.Errorf("%s should carry the %s and does not: the canary is not reached, so what the guard says of the others means nothing", id, p.Canary)
		}
	}
	for _, cn := range leakCanaries() {
		if len(carried[cn.Name]) == 0 {
			t.Errorf("no row of the matrix carries the %s", cn.Name)
		}
	}
}

// ---- Guard 2: the key allow-lists ------------------------------------------

// leakListClass is which rules a caller's bodies are held to: the guest's (a
// guest and a caller with no credential, who meet the guest form and the guest's
// ticket) or the requester's (a session of a requester, an OAuth client whose
// service user has the user role, and the requester connection tokens, req_oauth/read and req_oauth/write). The staff and
// administrators' bodies have no allow-list: they are held by the cells and the
// canaries.
func leakListClass(c parityCaller) string {
	switch {
	case c.Kind == "half_session" || c.Kind == "disabled_key" || c.Kind == "demoted_key":
		return "" // every answer is the router's refusal
	case c.Persona == capability.Anonymous || c.Persona == capability.Guest:
		return "guest"
	case c.Persona == capability.Requester:
		return "requester"
	}
	return ""
}

// leakFieldValueKeys is what a requester's custom-field value carries (GET
// /tickets/{id}/custom-fields): the field's name and type and the value, and not
// the ticket it is on, when it was written or the length the field allows. A
// guest is shown none.
var leakFieldValueKeys = map[string]bool{"field_def_id": true, "field_name": true, "field_type": true, "value": true}

// leakMeRequesterKeys is what GET /me tells a requester (spelt out, not read from
// the code): the account's own fields, the three that every SESSION is sent
// (reauth_methods, reauth_sso, needs_backup_factor: handler_me.go:134-137, and
// stripped for a machine credential at :56-58), and the two settings every
// signed-in caller reads. Not the staff's: what their email switches amount to,
// whether they may make a key, SLA tracking. And the two a session is told of MCP
// connections: whether they are on and the address to give an assistant.
var leakMeRequesterKeys = map[string]bool{
	"attachment_max_bytes": true, "can_choose_item": true, "connections_enabled": true, "mcp_url": true, "can_use_available_queue": true, "created_at": true,
	"disabled": true, "display_name": true, "email": true, "email_notify_activity": true, "email_notify_assigned": true,
	"email_notify_group": true, "email_notify_sla": true, "id": true, "mfa_enabled": true, "must_change_password": true,
	"needs_backup_factor": true, "reauth_methods": true, "reauth_sso": true, "role": true, "service_account": true,
	"theme": true, "updated_at": true,
}

// leakMeMachineKeys is what GET /me says to a machine credential of a requester
// (an OAuth client): what the credential is, and nothing of the account.
var leakMeMachineKeys = map[string]bool{"machine": true, "role": true, "scopes": true}

// leakShapes counts the shaped objects of a body: tickets (a tracking number),
// replies (a body format), files (a name and a size) and field values (a field
// definition id and a name).
type leakShapes struct{ Tickets, Replies, Files, Values int }

func (s *leakShapes) add(v any) (values []map[string]any) {
	switch x := v.(type) {
	case map[string]any:
		_, tk := x["tracking_number"]
		_, rp := x["body_format"]
		_, fn := x["filename"]
		if tk {
			s.Tickets++
		}
		if rp {
			s.Replies++
		}
		if fn && x["size_bytes"] != nil {
			s.Files++
		}
		_, fd := x["field_def_id"]
		_, nm := x["field_name"]
		if fd && nm {
			s.Values++
			values = append(values, x)
		}
		for _, c := range x {
			values = append(values, s.add(c)...)
		}
	case []any:
		for _, c := range x {
			values = append(values, s.add(c)...)
		}
	}
	return values
}

// leakAllowListCheck is every complaint about one body that the allow-lists have,
// apart from what scanBody says (it fails the test it is given, so it is run in a
// subtest): a field value with a key outside its list, a /me with a key outside
// its list. It returns what it counted, so that a test can say it looked.
func leakAllowListCheck(r leakResult) (shapes leakShapes, bad []string) {
	var v any
	if json.Unmarshal(r.Body, &v) != nil {
		return shapes, nil
	}
	values := shapes.add(v)
	class := leakListClass(r.C)
	for _, fv := range values {
		if class == "guest" {
			bad = append(bad, "a guest is shown a custom-field value")
			continue
		}
		for k := range fv {
			if !leakFieldValueKeys[k] {
				bad = append(bad, fmt.Sprintf("a field value carries %q, which is not on the requester's list", k))
			}
		}
	}
	if r.Key == "GET /api/v1/me" && r.Status == 200 && class == "requester" {
		if obj, ok := v.(map[string]any); ok {
			allowed := leakMeRequesterKeys
			if r.C.Machine {
				allowed = leakMeMachineKeys
			}
			for k := range obj {
				if !allowed[k] {
					bad = append(bad, fmt.Sprintf("/me tells a requester %q, which is not on its list", k))
				}
			}
		}
	}
	return shapes, bad
}

// leakReplyWrapperKeys is what a reply-shaped ANSWER may carry beside the reply's
// own list, by key: the declared Exception of a requester's silent reply (the
// reply is stored with notify_customer true and the answer carries warnings: field
// notify_customer, reason not_offered). requesterRules()'s list for a reply is the
// reply's own keys and does not name the wrapper, which the ticket's list does
// (RequesterWrapperKeys); the ticket.RequesterReplyKeys list is not the place for
// a key that only the write answer has, so the guard allows it on that answer and
// nowhere else. A DISAGREEMENT between the list and the Exception (R.18).
var leakReplyWrapperKeys = map[string][]string{
	"POST /api/v1/tickets/{id}/replies#silent": {"warnings"},
}

// leakRules is the rules a row's body is held to.
func leakRules(class string, r leakResult) fieldRules {
	rules := requesterRules()
	if class == "guest" {
		rules = guestRules()
	}
	for _, k := range leakReplyWrapperKeys[r.Key] {
		rules.reply[k] = true
	}
	return rules
}

func leakIsJSON(r leakResult) bool {
	return strings.HasPrefix(r.Type, "application/json") && r.Status >= 200 && r.Status < 300
}

// TestParityMatrix_KeyAllowLists holds every 2xx body of a guest, a caller with no
// credential and a requester (a session, an OAuth client of the user role, and
// the requester connection tokens) to the lists of what they may be
// shown: scanBody's (a ticket, a reply, an attachment: requesterRules and
// guestRules, requester_fields_enforced_test.go) and the field-value and /me
// lists above.
func TestParityMatrix_KeyAllowLists(t *testing.T) {
	m := leakLive(t)
	seen := map[string]leakShapes{} // by class, to say that the guard looked at something
	pinned := map[string]leakShapes{}
	rows := 0
	for _, r := range m.Rows {
		class := leakListClass(r.C)
		if class == "" || !leakIsJSON(r) {
			continue
		}
		rows++
		shapes, bad := leakAllowListCheck(r)
		for _, b := range bad {
			t.Errorf("%s: %s", r.id(), b)
		}
		s := seen[class]
		s.Tickets, s.Replies, s.Files, s.Values = s.Tickets+shapes.Tickets, s.Replies+shapes.Replies, s.Files+shapes.Files, s.Values+shapes.Values
		seen[class] = s
		if r.C.ID == "req" || r.C.ID == "guest" {
			p := pinned[r.C.ID+" "+r.Key+" "+r.Profile]
			p.Tickets, p.Replies, p.Files, p.Values = shapes.Tickets, shapes.Replies, shapes.Files, shapes.Values
			pinned[r.C.ID+" "+r.Key+" "+r.Profile] = p
		}
		t.Run(r.id(), func(t *testing.T) { leakRules(class, r).scanBody(t, r.id(), r.Body) })
	}
	require.Greater(t, rows, 300, "the allow-lists looked at almost no body")

	// The guard looked at each shape it holds a list for.
	for _, w := range []struct {
		who, key, profile, what string
		got                     func(leakShapes) int
	}{
		{"req", "GET /api/v1/tickets/{id}", "base", "a ticket", func(s leakShapes) int { return s.Tickets }},
		{"req", "GET /api/v1/tickets/{id}/replies", "base", "a reply", func(s leakShapes) int { return s.Replies }},
		{"req", "GET /api/v1/tickets/{id}/attachments", "base", "an attachment", func(s leakShapes) int { return s.Files }},
		{"req", "GET /api/v1/tickets/{id}/custom-fields", "base", "a field value", func(s leakShapes) int { return s.Values }},
		{"guest", "GET /api/v1/guest/ticket", "guests_on", "a guest's ticket", func(s leakShapes) int { return s.Tickets }},
		{"guest", "GET /api/v1/guest/ticket", "guests_on", "a guest's reply", func(s leakShapes) int { return s.Replies }},
	} {
		if w.got(pinned[w.who+" "+w.key+" "+w.profile]) == 0 {
			t.Errorf("%s %s (%s) carried no %s: the list for it was held to nothing", w.who, w.key, w.profile, w.what)
		}
	}
}

// ---- Guard 4: the body caps ------------------------------------------------
//
// A body cap (capability.BodyCaps) is what an answer CARRIES, which no status
// shows: the feed's door (ticket.audit) lets staff in and the setting decides
// whether the entry has its diff (ticket.audit.diff) and whether the follow
// entries are in it at all (ticket.audit.follow); the catalogue's door lets
// everyone in and the archived entries are for staff (catalogue.archived, held by
// the canaries); a ticket's feed names the door and the kind of credential an
// entry came through to staff and never the credential itself.

// leakKeysIn is every key at any depth of a decoded body.
func leakKeysIn(v any, into map[string]bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, c := range x {
			into[k] = true
			leakKeysIn(c, into)
		}
	case []any:
		for _, c := range x {
			leakKeysIn(c, into)
		}
	}
}

// leakAuditEntryKeys is what an entry of a ticket's audit feed may carry
// (ticketAuditEntryView): no credential id, which key it was is the admin audit
// view's to say.
var leakAuditEntryKeys = map[string]bool{
	"id": true, "action": true, "actor_id": true, "actor_name": true, "actor_masked": true, "created_at": true,
	"before": true, "after": true, "names": true, "via": true, "credential_kind": true,
}

// leakHistoryEntryKeys is what an entry of a ticket's status timeline may carry.
var leakHistoryEntryKeys = map[string]bool{
	"id": true, "ticket_id": true, "from_status_id": true, "from_status_name": true, "from_status_color": true,
	"to_status_id": true, "to_status_name": true, "to_status_color": true, "changed_by_user_id": true,
	"changed_by_name": true, "changed_by_masked": true, "created_at": true,
}

const (
	leakAuditKey   = "GET /api/v1/tickets/{id}/audit"
	leakHistoryKey = "GET /api/v1/tickets/{id}/history"
)

// leakBodyCapProblems is every complaint the body-cap rules have about one row.
func leakBodyCapProblems(r leakResult) []string {
	var v any
	if json.Unmarshal(r.Body, &v) != nil {
		return nil
	}
	var bad []string
	say := func(format string, args ...any) { bad = append(bad, fmt.Sprintf(format, args...)) }
	keys := map[string]bool{}
	leakKeysIn(v, keys)

	// The credential's id is the admin audit view's, to an administrator, and
	// nobody else's, on any route. Which door an entry came through and what kind
	// of credential opened it is for staff and administrators, never a requester.
	route, _ := capability.SplitKey(r.Key)
	if keys["credential_id"] && !(route == "GET /api/v1/admin/audit" && r.C.Persona == capability.Admin) {
		say("%s answered a body with a credential_id", r.C.ID)
	}
	if (keys["via"] || keys["credential_kind"]) && !leakPersonaIs(r, capability.Staff, capability.Admin) {
		say("a body for a %s carries via or credential_kind", r.C.Persona)
	}

	switch r.Key {
	case leakAuditKey, leakHistoryKey:
		if !leakIsJSON(r) {
			break // a refusal: the envelope is held by the test, below
		}
		entries, _ := v.([]any)
		allowed := leakAuditEntryKeys
		if r.Key == leakHistoryKey {
			allowed = leakHistoryEntryKeys
		}
		if !leakPersonaIs(r, capability.Staff, capability.Admin) {
			say("a %s was answered the ticket's feed", r.C.Persona)
		}
		for _, e := range entries {
			obj, _ := e.(map[string]any)
			for k := range obj {
				if !allowed[k] {
					say("a feed entry carries %q, which is not on its list", k)
				}
			}
		}
		if r.Key == leakAuditKey {
			diff := capability.GateOpen(r.Profile, "staff_can_view_ticket_change_history", capability.Staff)
			follow := capability.GateOpen(r.Profile, "staff_can_view_follow_audit", capability.Staff)
			if r.C.Persona == capability.Admin {
				diff, follow = true, true
			}
			for _, e := range entries {
				obj, _ := e.(map[string]any)
				action, _ := obj["action"].(string)
				_, hasBefore := obj["before"]
				_, hasAfter := obj["after"]
				switch {
				case ticket.IsFollowAuditAction(action):
					if !follow {
						say("a %s entry is in the feed of %s, and the follow entries are off for it", action, r.C.ID)
					}
				case hasBefore || hasAfter:
					if !diff {
						say("an %q entry carries its diff to %s, and the diff is off for it", action, r.C.ID)
					}
				}
			}
		}
	}
	return bad
}

// leakEnvelopeOnly is whether a body is the error envelope and nothing else.
func leakEnvelopeOnly(r leakResult) bool {
	return parityKeys(r.Type, r.Body) == "error,error.code,error.message"
}

func TestParityMatrix_BodyCaps(t *testing.T) {
	m := leakLive(t)
	carries := map[string]bool{}
	for _, r := range m.Rows {
		for _, b := range leakBodyCapProblems(r) {
			t.Errorf("%s: %s", r.id(), b)
		}
		// What is refused the feed is told nothing of it: its key golden is the
		// error envelope's, for every persona that is not staff or an administrator.
		if (r.Key == leakAuditKey || r.Key == leakHistoryKey) && !leakPersonaIs(r, capability.Staff, capability.Admin) &&
			r.C.Kind != "half_session" && !leakEnvelopeOnly(r) {
			t.Errorf("%s: a %s was answered the ticket's feed with %s", r.id(), r.C.Persona, parityKeys(r.Type, r.Body))
		}
		if !leakIsJSON(r) {
			continue
		}
		var v any
		if json.Unmarshal(r.Body, &v) != nil {
			continue
		}
		keys := map[string]bool{}
		leakKeysIn(v, keys)
		for _, k := range []string{"via", "credential_kind", "credential_id", "before", "after"} {
			if keys[k] {
				carries[r.C.ID+" | "+r.Key+" | "+r.Profile+" | "+k] = true
			}
		}
		if r.Key == leakAuditKey {
			if entries, ok := v.([]any); ok {
				for _, e := range entries {
					obj, _ := e.(map[string]any)
					if a, _ := obj["action"].(string); ticket.IsFollowAuditAction(a) {
						carries[r.C.ID+" | "+r.Key+" | "+r.Profile+" | follow"] = true
					}
				}
			}
		}
	}

	// The converse: where the table lets a body carry the cap, it does, or the
	// rules above held nothing.
	for _, want := range []string{
		"staff | " + leakAuditKey + " | base | via",
		"staff | " + leakAuditKey + " | base | credential_kind",
		"admin | " + leakAuditKey + " | base | after",
		"admin | " + leakAuditKey + " | base | follow",
		"staff | " + leakAuditKey + " | history_on | after",
		"staff | " + leakAuditKey + " | follow_audit_on | follow",
		"admin | GET /api/v1/admin/audit | base | credential_id",
		"admin | GET /api/v1/admin/audit | base | via",
	} {
		if !carries[want] {
			t.Errorf("%q: the body does not carry what the table lets it: the body-cap rule holds nothing here", want)
		}
	}
	// And where the setting is off, it does not (the same rows, other profile).
	for _, not := range []string{
		"staff | " + leakAuditKey + " | base | after",
		"staff | " + leakAuditKey + " | base | follow",
		"staff | " + leakAuditKey + " | history_on | follow",
	} {
		if carries[not] {
			t.Errorf("%q: the body carries what the setting is off for", not)
		}
	}
}
