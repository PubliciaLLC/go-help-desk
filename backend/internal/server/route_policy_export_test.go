package server_test

import (
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// package server_test can read the route table (H3-H5's parity matrix needs
// the database harness, which lives here), and cannot edit it.
func TestRoutePolicyForTest_IsReadableFromTheExternalPackage(t *testing.T) {
	rows := server.RoutePolicyForTest()
	if len(rows) < 100 {
		t.Fatalf("only %d rows: the table is not being exported", len(rows))
	}
	byKey := map[string]server.RoutePolicyRow{}
	for i, r := range rows {
		byKey[r.Key] = r
		if i > 0 && rows[i-1].Key >= r.Key {
			t.Errorf("rows are not sorted by key at %q", r.Key)
		}
	}
	pw := byKey["POST /api/v1/admin/webhooks"]
	if pw.Class != "session" || pw.StepUp != "always" {
		t.Errorf("POST /admin/webhooks: %+v, want session, always", pw)
	}
	me := byKey["GET /api/v1/me"]
	if me.Class != "machine" || me.OAuthScopes == nil || len(me.OAuthScopes) != 0 {
		t.Errorf("GET /me: %+v, want machine with an empty non-nil OAuthScopes", me)
	}
	// Editing a returned row does not edit the table.
	rd := byKey["GET /api/v1/admin/webhooks"]
	rd.KeyScopes[0] = "tampered"
	for _, r := range server.RoutePolicyForTest() {
		if r.Key == "GET /api/v1/admin/webhooks" && r.KeyScopes[0] == "tampered" {
			t.Error("a caller edited the table through a returned slice")
		}
	}
}
