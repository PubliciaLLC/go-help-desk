package server_test

import (
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// TestParity_RoutePolicyAgreesWithMatrix is the STATIC half only of the matrix's
// first check, and does not yet deserve its name: it earns it when WP-H-b adds
// the dynamic half (below) to this file or beside it. It is read through
// server.RoutePolicyForTest so that it needs neither the router nor the
// database and does not edit route_policy_test.go. What it holds:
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
// (package server), and nothing here sends a request. It sees a remap only when the
// remap changes the class.
//
// WP-H-b adds the dynamic half: it sends each session row a machine caller of
// every scope and expects the first refusal of the router's order (role 403
// forbidden, then the group's scope 403 insufficient_scope, then 403
// session_required), with at least one machine caller reaching session_required
// wherever the group's scope can be minted, and every row's KeyScopes answering
// 403 insufficient_scope to a key with none. It needs the database harness and
// so is not here.
func TestParity_RoutePolicyAgreesWithMatrix(t *testing.T) {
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
