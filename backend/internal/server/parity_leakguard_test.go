package server_test

import (
	"fmt"
	"sort"
	"strings"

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
// is what the table says it may be.
//
// code is the code of the answer's error envelope ("" for none): the golden's
// class has none for a 401 (H5.2), and a 401 is two things, the router's "you are
// not signed in" (unauthorized), which a Yes cell never gives, and a sign-in
// route's own answer to a wrong password, a wrong code or a wrong client secret,
// which it does.
func parityGuard(c parityCaller, key, profile, class, code string) []string {
	var bad []string
	say := func(format string, args ...any) { bad = append(bad, fmt.Sprintf(format, args...)) }

	if strings.HasSuffix(class, "?") {
		return []string{"the class " + class + " is not one the contract has"}
	}
	if class == "5xx" {
		return []string{"the answer is a 5xx"}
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
		if class != "404:not_found" && class != "401" {
			say("a %s on the guest route %s answered %s, not GuestAuth's 404", c.ID, route, class)
		}
		return bad
	}
	// A caller with no credential, or a guest link, on a route that asks for a
	// session or a key is answered 401 by the router, whatever the cell says: but
	// for the three catalogue routes, which the router opens to a caller with no
	// session while guest submission is on (requireSignedInOrGuestsEnabled), where
	// the cell is read.
	if (c.Persona == capability.Anonymous || c.Persona == capability.Guest) && (routeClass == "machine" || routeClass == "session") &&
		!(parityCatalogue(route) && capability.GateOpen(profile, "guest_submission_enabled", c.Persona)) {
		if class != "401" {
			say("%s has no credential for %s (%s class) and was answered %s, not 401", c.ID, route, routeClass, class)
		}
		return bad
	}

	// A credential that was deleted (a disabled or demoted owner's key) is no
	// credential: 401 on every route that reads one.
	if (c.Kind == "disabled_key" || c.Kind == "demoted_key") && routeClass != "public" {
		if class != "401" {
			say("%s is a dead key and was answered %s, not 401", c.ID, class)
		}
		return bad
	}
	// A key that does not hold the scope the route asks for is refused for it
	// before any cell is read (routePolicy owns the scope).
	if (c.Kind == "key" || c.Kind == "demoted_admin_key") && !parityKeyHolds(c.Scopes, parityKeyScopes[route]) {
		if class != "403:insufficient_scope" && class != "403:forbidden" && class != "401" {
			say("%s does not hold %v for %s and was answered %s, not 403:insufficient_scope", c.ID, parityKeyScopes[route], route, class)
		}
		return bad
	}

	// A machine credential on a session route is answered by the router in its
	// own order, before any cell: the role (403 forbidden), the scope (403
	// insufficient_scope), then the session (403 session_required). A dead
	// credential is 401. A gated cell that is closed does not turn it into forbidden.
	if routeClass == "session" && c.Machine {
		switch class {
		case "403:session_required", "403:forbidden", "403:insufficient_scope", "401":
		default:
			say("a machine credential on the session route %s answered %s", route, class)
		}
		return bad
	}

	// The ticket a caller cannot open is not found, whatever the cell.
	if c.Out && profile == "scope_on" && capability.ObjectChecked(key) {
		if want, _ := capability.OutOfReach(key); class != want {
			say("out of scope, %s answered %s, not %s", c.ID, class, want)
		}
		return bad
	}

	rules, ok := parityCells(key, route, variant, persona)
	if !ok {
		return []string{"the table has no door for " + key}
	}
	allowed := func(class string) bool {
		for _, e := range capability.Exceptions {
			if e.Route != key || !e.Holds(profile, persona) || (e.Machine && !c.Machine) {
				continue
			}
			if e.Answer == class {
				return true
			}
		}
		return false
	}
	refusal := func(prefix ...string) bool {
		for _, p := range prefix {
			if class == p || strings.HasPrefix(class, p+":") {
				return true
			}
		}
		return false
	}

	switch state := parityState(rules, profile, persona, c.Machine); state {
	case "refused":
		if !refusal("401", "403", "404") && !allowed(class) {
			say("a Refused cell for %s answered %s", persona, class)
		}
	case "closed":
		if class != "403:forbidden" && !allowed(class) {
			say("a gated cell for %s is closed in %s and answered %s, not 403:forbidden", persona, profile, class)
		}
	case "session_required":
		if class != "403:session_required" && !refusal("403") && !allowed(class) {
			say("a session-only cell, to a machine caller, answered %s", class)
		}
	case "open":
		if ((class == "401" && code == "unauthorized") || class == "403:forbidden") && !allowed(class) {
			say("an open cell for %s answered %s to a caller of the route's class", persona, class)
		}
	}
	return bad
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
