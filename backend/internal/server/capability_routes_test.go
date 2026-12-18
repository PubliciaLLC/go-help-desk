package server

import (
	"fmt"
	"sort"
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
)

// The static half of the capability maps against the real router: every route
// the router serves names a capability, no key names a route that is not there,
// and what the table says a route lets in is what the router measures. No
// database and no request is made; the probe is the one the route policy test
// runs.

// Every route has an entry and every entry (variant or not) has its route.
func TestCapability_EveryRouteHasACap(t *testing.T) {
	routes := walkRouter(t, routeOnlyServer(map[string]probeKey{}))

	var problems []string
	for key := range routes {
		if caps, ok := capability.RouteCaps[key]; !ok || len(caps) == 0 {
			problems = append(problems, key+" is served and names no capability in capability.RouteCaps: add a line to capability/routes.go, "+
				`"`+key+`": {capability.<Cap>}, with the capability of the table that says what the route lets a caller do (a new row of the table is a design change: DESIGN first)`)
		}
	}
	for key := range capability.RouteCaps {
		route, _ := capability.SplitKey(key)
		if _, ok := routes[route]; !ok {
			problems = append(problems, key+" is in capability.RouteCaps and the router does not serve "+route)
		}
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}

// DESIGN's first table has no row for 29 of the router's routes. They are named
// here by capability, with the counts the contract gives, so a route that moves
// from one row to another is a decision and not a slip.
func TestCapability_RoutesWithNoRowGetTheirs(t *testing.T) {
	want := map[capability.Cap]int{
		capability.PublicSite:       5,
		capability.SetupStatus:      1,
		capability.SetupRun:         1,
		capability.AuthSignIn:       14,
		capability.AuthSignUp:       1, // POST /auth/signup: gated on self_signup_enabled, with its own refusal code
		capability.AuthSignOut:      1,
		capability.AuthSecondFactor: 3,
		capability.AuthSAMLRelink:   1, // POST /auth/saml/relink: confirms a parked SAML identity after a local sign-in
		capability.AuthOAuthToken:   1,
		capability.GroupsList:       1,
		capability.GuestResend:      1,
	}
	got := map[capability.Cap]int{}
	total := 0
	for key, caps := range capability.RouteCaps {
		if _, variant := capability.SplitKey(key); variant != "" {
			continue
		}
		if _, ok := want[caps[0]]; ok {
			got[caps[0]]++
			total++
		}
	}
	for c, n := range want {
		if got[c] != n {
			t.Errorf("%s: %d routes, want %d", c, got[c], n)
		}
	}
	// 29, and POST /auth/saml/relink (SAML, step 2).
	if total != 30 {
		t.Errorf("%d routes with no row in DESIGN's first table, want 30", total)
	}
}

// The reach the table gives a route's door is the class the router measures
// (routePolicy), and no route is open to a role its capability refuses at the
// router. Both directions of the contract's rule:
//
//   - a route whose door the table lets a machine credential through is not
//     session-only, and one it does not is not machine;
//   - a public route is one the table lets a caller with no credential through
//     (AnonymousAs says who that caller is read as), and a guest route one it
//     lets a guest through;
//   - the persona a cell lets through is a role the route's own role check admits
//     (the converse is allowed: a role may pass the router and be refused by the
//     capability, as a requester is at /close).
func TestCapability_RouteCapsAgreeWithRoutePolicy(t *testing.T) {
	keys := map[string]probeKey{}
	routes := walkRouter(t, routeOnlyServer(keys))

	var problems []string
	for key := range capability.RouteCaps {
		route, _ := capability.SplitKey(key)
		rule, ok := routePolicy[route]
		if !ok {
			problems = append(problems, key+" is in capability.RouteCaps and routePolicy has no row for "+route)
			continue
		}
		reach, ok := capability.ReachOf(key)
		if !ok {
			problems = append(problems, key+" has no door capability in the table")
			continue
		}
		bad := func(format string, args ...any) { problems = append(problems, key+": "+fmt.Sprintf(format, args...)) }
		// A key is the route (its door is the class: who the router lets in) or a
		// variant, the route called a particular way. A variant is held to being no
		// wider than its route (ReachOf takes both doors, so it is, by construction
		// and by TestReachOf) and to nothing narrower: a variant may be a session
		// action on a route a key may call (a CC's, later).
		_, variant := capability.SplitKey(key)
		isBase := variant == ""
		switch rule.class {
		case classPublic:
			if isBase && !reach.Anonymous {
				bad("the router asks no credential and the table gives a caller with none no door (%s)", capability.RouteCaps[key][0])
			}
		case classGuest:
			if isBase && !reach.Guest {
				bad("a guest-link route and the table gives a guest no door (%s)", capability.RouteCaps[key][0])
			}
		case classSession:
			if reach.Machine {
				bad("routePolicy says session-only (every machine credential refused) and %s lets a machine credential through", capability.RouteCaps[key][0])
			}
			if isBase && !reach.Session {
				bad("session-only, and %s lets no signed-in session through", capability.RouteCaps[key][0])
			}
		case classMachine:
			if isBase && !reach.Machine {
				bad("routePolicy says a key or client may call it and %s lets no machine credential through", capability.RouteCaps[key][0])
			}
		}
		// The router answers a caller with no credential 401 (or, on a guest route,
		// 404) on every route that is not public: the Anonymous cell must refuse,
		// so a "Yes" cell never has a 401 to explain. (The other half of the rule,
		// that a caller the cell lets through is never answered 401 or 403 forbidden,
		// needs a request: it is the matrix's.)
		// The exception is the three catalogue routes, which the router opens to a
		// caller with no credential while guest submission is on
		// (requireSignedInOrGuestsEnabled): measured, not listed, and the cell must
		// then be the gated one.
		opensToGuests := probeRoute(t, routes[route], keys).anonymousWhenGuests
		door := capability.RouteCaps[key][0]
		switch {
		case rule.class != classPublic && !opensToGuests && reach.Anonymous:
			bad("routePolicy asks a credential (%v) and %s lets a caller with none through", rule.class, door)
		case opensToGuests && isBase:
			if a, _ := capability.Lookup(door, capability.Anonymous); a.Cell != capability.Gated || a.Gate != "guest_submission_enabled" && a.Gate != "guests_show_types" && a.Gate != "guests_show_items" {
				bad("the router opens it to a caller with no credential while guests are enabled, and the Anonymous cell of %s is %s (gate %q), not one gated on guest submission", door, a.Cell, a.Gate)
			}
		}

		// The role check at the router, against the personas the cell lets in.
		ra := probeRoute(t, routes[route], keys)
		if len(ra.roles) == 0 {
			continue
		}
		rules := capability.Rows()[capability.RouteCaps[key][0]]
		for _, rr := range []struct {
			persona capability.Persona
			role    string
		}{{capability.Requester, "user"}, {capability.Staff, "staff"}, {capability.Admin, "admin"}} {
			c := rules[rr.persona].Cell
			letsIn := c == capability.Yes || c == capability.Own || c == capability.InScope || c == capability.Gated || c == capability.SessionOnly
			if letsIn && !containsString(ra.roles, rr.role) {
				bad("%s lets a %s in and the router's role check (%v) does not", capability.RouteCaps[key][0], rr.persona, ra.roles)
			}
		}
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}

func containsString(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// Every route of routePolicy is a key of RouteCaps, so a route policy row cannot
// outlive its capability, and the same two maps name the same routes.
func TestCapability_RoutePolicyAndRouteCapsNameTheSameRoutes(t *testing.T) {
	base := map[string]bool{}
	for key := range capability.RouteCaps {
		route, _ := capability.SplitKey(key)
		base[route] = true
	}
	for key := range routePolicy {
		if !base[key] {
			t.Errorf("%s has a row in routePolicy and none in capability.RouteCaps", key)
		}
	}
	for key := range base {
		if _, ok := routePolicy[key]; !ok {
			t.Errorf("%s has an entry in capability.RouteCaps and none in routePolicy", key)
		}
	}
}

// capability.ObjectChecked is derived from the key's path; the router decides it
// by mounting requireTicketAccess on the /tickets/{id} subtree. The two agree for
// every route, both ways: a route under a ticket meets the check and a route that
// meets the check is under a ticket, so the matrix's "out of reach is 404" rule
// is read from the key and cannot drift from the router.
func TestCapability_ObjectCheckedIsWhatTheRouterDoes(t *testing.T) {
	keys := map[string]probeKey{}
	routes := walkRouter(t, routeOnlyServer(keys))
	seen := 0
	for key := range capability.RouteCaps {
		route, _ := capability.SplitKey(key)
		ra := probeRoute(t, routes[route], keys)
		if ra.ticketAccess {
			seen++
		}
		if got := capability.ObjectChecked(key); got != ra.ticketAccess {
			t.Errorf("%s: capability.ObjectChecked says %v and the router mounts requireTicketAccess: %v", key, got, ra.ticketAccess)
		}
	}
	if seen < 40 {
		t.Errorf("only %d keys meet requireTicketAccess; the probe has stopped seeing it", seen)
	}
}

// narrowerThanRouter is the BASE keys whose door lets in fewer of the three
// roles than the router's own role check does, each with the reason. For every
// other base key the two sets are equal: a cell that lets in a role the router
// refuses is a lie (the router answers first), and a cell that refuses a role
// the router admits, with no reason written here, is the remap this test exists
// to catch (R.12 left /close mapped to ticket.read standing: no test saw it).
//
// Each entry is held to being a strict subset, so the list cannot go stale: an
// entry whose key now admits what the router admits fails.
var narrowerThanRouter = map[string]string{
	"POST /api/v1/tickets/{id}/close":        "only administrators close tickets (ticket.close; the handler asks Require): a requester and staff pass the router and are refused 403 'only admins can close tickets'",
	"POST /api/v1/tickets/{id}/reopen":       "a requester passes the router and is refused 403 'users cannot directly reopen tickets' (the handler asks Require)",
	"POST /api/v1/tickets/{id}/resolve":      "a requester passes the router and is refused 403 forbidden by Service.Resolve (CanTransitionStatus: a requester cannot set a status); the handler asks the service, not Require",
	"PUT /api/v1/tickets/{id}/requester":     "a requester passes the router and is refused 403 forbidden by the handler's Require(ticket.requester): staff and administrators only (#857)",
	"PUT /api/v1/tickets/{id}/custom-fields": "a requester passes the router and is refused 403 'only staff can edit custom fields' (fields.values.write; the handler asks the viewer rules)",
}

// The persona a cell lets through is the roles the router's own check admits,
// and the other way: for a base key, the set of roles whose door cell admits
// equals the set the router's role check admits, except for the keys
// narrowerThanRouter names. A session or machine reach is the router's too:
// a door that lets a machine credential through is a route the router lets a
// key or a client call, measured and not read from routePolicy.
func TestCapability_BaseDoorsAdmitWhatTheRouterAdmits(t *testing.T) {
	keys := map[string]probeKey{}
	routes := walkRouter(t, routeOnlyServer(keys))
	roleOf := map[capability.Persona]string{capability.Requester: "user", capability.Staff: "staff", capability.Admin: "admin"}
	admits := func(c capability.Cell) bool {
		switch c {
		case capability.Yes, capability.Own, capability.InScope, capability.Gated, capability.SessionOnly:
			return true
		}
		return false
	}

	var problems []string
	listed := map[string]bool{}
	for key := range capability.RouteCaps {
		if _, variant := capability.SplitKey(key); variant != "" {
			continue
		}
		ra := probeRoute(t, routes[key], keys)
		if len(ra.roles) == 0 {
			continue // public or guest: the router asks for no role
		}
		door, _ := capability.Door(key)
		rules := capability.Rows()[door]
		cell := map[string]bool{}
		for p, role := range roleOf {
			if admits(rules[p].Cell) {
				cell[role] = true
			}
		}
		router := map[string]bool{}
		for _, role := range ra.roles {
			router[role] = true
		}
		var extra, missing []string
		for role := range cell {
			if !router[role] {
				extra = append(extra, role)
			}
		}
		for role := range router {
			if !cell[role] {
				missing = append(missing, role)
			}
		}
		sort.Strings(extra)
		sort.Strings(missing)
		why, isListed := narrowerThanRouter[key]
		listed[key] = true
		switch {
		case len(extra) > 0:
			problems = append(problems, fmt.Sprintf("%s: %s lets %v in and the router's role check (%v) does not", key, door, extra, ra.roles))
		case len(missing) > 0 && !isListed:
			problems = append(problems, fmt.Sprintf("%s: %s refuses %v, which the router admits (%v); if the capability is meant to refuse them name the key in narrowerThanRouter with the reason, otherwise the key is mapped to the wrong capability", key, door, missing, ra.roles))
		case len(missing) == 0 && isListed:
			problems = append(problems, fmt.Sprintf("%s is in narrowerThanRouter (%s) and %s admits every role the router does", key, why, door))
		}

		reach, _ := capability.ReachOf(key)
		if machine := ra.apiKey || ra.oauth; reach.Machine != machine {
			problems = append(problems, fmt.Sprintf("%s: the router lets a key or a client in: %v, and %s reaches a machine credential: %v", key, machine, door, reach.Machine))
		}
	}
	for key := range narrowerThanRouter {
		if !listed[key] {
			problems = append(problems, key+" is in narrowerThanRouter and is not a base key with a role check")
		}
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}
