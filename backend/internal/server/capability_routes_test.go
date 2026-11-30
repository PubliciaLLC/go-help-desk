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
			problems = append(problems, key+" is served and names no capability in capability.RouteCaps (add a line to capability/routes.go)")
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

// DESIGN's first table has no row for 28 of the router's routes. They are named
// here by capability, with the counts the contract gives, so a route that moves
// from one row to another is a decision and not a slip.
func TestCapability_RoutesWithNoRowGetTheirs(t *testing.T) {
	want := map[capability.Cap]int{
		capability.PublicSite:       5,
		capability.SetupStatus:      1,
		capability.SetupRun:         1,
		capability.AuthSignIn:       14,
		capability.AuthSignOut:      1,
		capability.AuthSecondFactor: 3,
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
	if total != 28 {
		t.Errorf("%d routes with no row in DESIGN's first table, want 28", total)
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
		switch rule.class {
		case classPublic:
			if !reach.Anonymous {
				bad("the router asks no credential and the table gives a caller with none no door (%s)", capability.RouteCaps[key][0])
			}
		case classGuest:
			if !reach.Guest {
				bad("a guest-link route and the table gives a guest no door (%s)", capability.RouteCaps[key][0])
			}
		case classSession:
			if reach.Machine {
				bad("routePolicy says session-only (every machine credential refused) and %s lets a machine credential through", capability.RouteCaps[key][0])
			}
			if !reach.Session {
				bad("session-only, and %s lets no signed-in session through", capability.RouteCaps[key][0])
			}
		case classMachine:
			if !reach.Machine {
				bad("routePolicy says a key or client may call it and %s lets no machine credential through", capability.RouteCaps[key][0])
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
