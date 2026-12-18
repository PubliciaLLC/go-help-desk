package capability_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
)

func cellOf(t *testing.T, c capability.Cap, p capability.Persona) capability.Rule {
	t.Helper()
	r, ok := capability.Lookup(c, p)
	require.True(t, ok, "%s / %s", c, p)
	return r
}

// A capability that says what an answer carries, or which further rule a request
// meets, is never the door of a key: its cells are not "who may call this".
var neverADoor = []capability.Cap{
	capability.CatalogueArchived, capability.TicketStaffView, capability.TicketInternalNotesRead,
	capability.TicketAuditDiff, capability.TicketAuditFollow, capability.TextDefaultFormat, capability.ListDefaultScope,
}

func TestRouteCaps_NoBodyCapIsADoor(t *testing.T) {
	for key := range capability.RouteCaps {
		door, ok := capability.Door(key)
		require.True(t, ok, key)
		require.NotContains(t, neverADoor, door, "%s: %s says what an answer carries, it is not a door", key, door)
	}
	// Door and BodyCaps are the first cap and the rest.
	door, _ := capability.Door("GET /api/v1/categories")
	require.Equal(t, capability.CatalogueCategories, door)
	require.Equal(t, []capability.Cap{capability.CatalogueArchived}, capability.BodyCaps("GET /api/v1/categories"))
	require.Empty(t, capability.BodyCaps("GET /api/v1/site"))
	_, ok := capability.Door("GET /api/v1/no/such")
	require.False(t, ok)
}

// Review S1 (Opus 1, Fable S1): the doors that answer 2xx where the first cap of
// the key refuses.
func TestRouteCaps_TheDoorsTheReviewsFound(t *testing.T) {
	first := func(key string) capability.Cap {
		c, ok := capability.Door(key)
		require.True(t, ok, key)
		return c
	}

	// PATCH with no body is a 200 read of the ticket: the base key's door is the
	// read, and what a patch changes is asked by the variants.
	require.Equal(t, capability.TicketRead, first("PATCH /api/v1/tickets/{id}"))
	require.Equal(t, capability.TicketStatus, first("PATCH /api/v1/tickets/{id}#status"))
	require.Equal(t, capability.TicketAssign, first("PATCH /api/v1/tickets/{id}#assignee"))
	require.Equal(t, capability.TicketPriority, first("PATCH /api/v1/tickets/{id}#priority"))
	require.Equal(t, capability.TicketReclassify, first("PATCH /api/v1/tickets/{id}#cti"))

	// "Archived" is not a request, it is what a staff answer carries.
	for _, base := range []string{
		"GET /api/v1/categories",
		"GET /api/v1/categories/{id}/types",
		"GET /api/v1/categories/{id}/types/{typeId}/items",
	} {
		_, hasVariant := capability.RouteCaps[base+"#archived"]
		require.False(t, hasVariant, "%s#archived is not a request", base)
		require.Equal(t, []capability.Cap{capability.CatalogueArchived}, capability.BodyCaps(base), base)
	}

	// The status timeline reads no setting: staff get it with the ticket in
	// reach. The audit feed is the same door, and its diff and its follow entries
	// are what the two settings change in the answer.
	require.Equal(t, capability.TicketHistory, first("GET /api/v1/tickets/{id}/history"))
	require.Equal(t, []capability.Cap{capability.AuditRequesterNames}, capability.BodyCaps("GET /api/v1/tickets/{id}/history"))
	require.Equal(t, capability.TicketAudit, first("GET /api/v1/tickets/{id}/audit"))
	require.Equal(t, []capability.Cap{capability.TicketAuditDiff, capability.TicketAuditFollow, capability.AuditRequesterNames}, capability.BodyCaps("GET /api/v1/tickets/{id}/audit"))
	for _, c := range []capability.Cap{capability.TicketHistory, capability.TicketAudit} {
		for _, p := range []capability.Persona{capability.Staff, capability.Admin} {
			require.Empty(t, cellOf(t, c, p).Gate, "%s / %s is a door and reads no setting", c, p)
			require.NotEqual(t, capability.Gated, cellOf(t, c, p).Cell, "%s / %s", c, p)
		}
	}
	require.Equal(t, "staff_can_view_ticket_change_history", cellOf(t, capability.TicketAuditDiff, capability.Staff).Gate)
	require.Equal(t, "staff_can_view_follow_audit", cellOf(t, capability.TicketAuditFollow, capability.Staff).Gate)
	require.Equal(t, capability.Yes, cellOf(t, capability.TicketAuditDiff, capability.Admin).Cell)
	require.Equal(t, capability.Yes, cellOf(t, capability.TicketAuditFollow, capability.Admin).Cell)

	// Staff are not refused a group they are not in unless scope is enforced: the
	// cell is Yes and the refusal is an Exception that says when.
	require.Equal(t, capability.Yes, cellOf(t, capability.ListGroupNotMember, capability.Staff).Cell)
}

// Every /guest route answers 404 while guest submission is off, and the cell of
// the guest it is called by says so: gated on guest submission (or, for the
// upload, on guests attaching, which needs it), with the 404 declared as the
// alternative to the gate's refusal for every caller.
func TestGuestRoutes_AreGatedOnGuestSubmissionAndSay404(t *testing.T) {
	n := 0
	for key := range capability.RouteCaps {
		route, variant := capability.SplitKey(key)
		if !strings.Contains(route, "/api/v1/guest/") || variant != "" {
			continue // a variant is the route called a particular way, and has the cell of its own capability
		}
		n++
		door, _ := capability.Door(key)
		g := cellOf(t, door, capability.Guest)
		require.NotEmpty(t, g.Gate, "%s: the guest cell of %s has no gate, and the route answers 404 while guest submission is off", key, door)
		require.Contains(t, []string{"guest_submission_enabled", "guest_attachments_enabled"}, g.Gate, key)
		require.True(t, capability.GateOpen("guests_attach", g.Gate, capability.Guest), "%s: a run opens %s", key, g.Gate)
		require.False(t, capability.GateOpen(capability.BaseProfile, g.Gate, capability.Guest), "%s: the base is closed", key)

		found := false
		for _, e := range capability.Exceptions {
			if e.Route == key && e.Cap == door && e.Persona == capability.EveryPersona && e.Answer == "404:not_found" &&
				len(e.When.Gates) == 1 && e.When.Gates[0] == (capability.GateState{Gate: g.Gate, Open: false}) {
				found = true
			}
		}
		require.True(t, found, "%s: no exception says the closed gate is 404:not_found for every caller", key)
	}
	require.Equal(t, 10, n, "the ten /guest routes: seven, and the three copy routes (WP-11)")
}

// The object check is a fact of the route, derivable from the key: every key
// under /tickets/{id} meets requireTicketAccess before its handler, so a caller
// who cannot open the ticket (staff out of scope, a requester who is neither the
// reporter nor a CC) is answered 404 not_found whatever the key's cells say.
func TestObjectChecked_IsThePathUnderATicket(t *testing.T) {
	cases := []struct {
		key  string
		want bool
	}{
		{"GET /api/v1/tickets/{id}", true},
		{"PATCH /api/v1/tickets/{id}", true},
		{"PATCH /api/v1/tickets/{id}#status", true},
		{"POST /api/v1/tickets/{id}/replies#internal", true},
		{"GET /api/v1/tickets/{id}/canned-responses", true},
		{"POST /api/v1/tickets/{id}/attachments/{attachId}/reputation", true},
		{"PUT /api/v1/tickets/{id}/follow", true},
		// A list is narrowed by the viewer's visibility, not refused.
		{"GET /api/v1/tickets", false},
		{"GET /api/v1/tickets#?scope=all", false},
		{"POST /api/v1/tickets", false},
		{"POST /api/v1/tickets#phone", false},
		// A route that merely has "tickets" in it.
		{"GET /api/v1/tickets/fields", false},
		// The guest link is resolved by the token, not by an id in the path.
		{"GET /api/v1/guest/ticket", false},
		{"POST /api/v1/guest/replies", false},
		{"GET /api/v1/tags", false},
		{"GET /api/v1/admin/audit", false},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, capability.ObjectChecked(tc.key), tc.key)
		answer, ok := capability.OutOfReach(tc.key)
		require.Equal(t, tc.want, ok, tc.key)
		if ok {
			require.Equal(t, "404:not_found", answer, tc.key)
		}
	}

	// Every ticket route of RouteCaps is classified: no key under /tickets/{id}
	// escapes the rule, and the ten the reviews found with a staff cell that is
	// not InScope are among them.
	for _, key := range []string{
		"GET /api/v1/tickets/{id}/canned-responses", "POST /api/v1/tickets/{id}/replies#internal",
		"POST /api/v1/tickets/{id}/replies#silent", "PUT /api/v1/tickets/{id}/follow", "DELETE /api/v1/tickets/{id}/follow",
		"PUT /api/v1/tickets/{id}/followers/{userId}", "DELETE /api/v1/tickets/{id}/followers/{userId}",
		"POST /api/v1/tickets/{id}/attachments/{attachId}/reputation", "POST /api/v1/tickets/{id}/close", "POST /api/v1/tickets/{id}/reopen",
	} {
		_, known := capability.RouteCaps[key]
		require.True(t, known, key)
		require.True(t, capability.ObjectChecked(key), key)
	}
}

// variantDoors is every variant whose door is not its route's: the variants that
// exercise a capability of their own (a refusal of its own, a cell of its own).
// Every other variant is the route called a particular way and keeps the route's
// door, so remapping one of them to some other capability that happens to have
// the same cells (GET /admin/audit#?via=x to admin.settings.read) is a change of
// door and fails here. Adding a variant with a door of its own is a line here.
var variantDoors = map[string]capability.Cap{
	"GET /api/v1/tickets#?assignee_group_id=other": capability.ListGroupNotMember,
	"GET /api/v1/tickets#?item_id=":                capability.CatalogueItems,
	"GET /api/v1/tickets#?limit=0":                 capability.ListPaging,
	"GET /api/v1/tickets#?limit=1000":              capability.ListPaging,
	"GET /api/v1/tickets#?reporter_id=x":           capability.ListReporterID,
	"GET /api/v1/tickets#?requester=x":             capability.ListRequesterSearch,
	"GET /api/v1/tickets#?scope=all":               capability.ListAll,
	"GET /api/v1/tickets#?scope=assigned_to_me":    capability.ListQueues,
	"GET /api/v1/tickets#?scope=unassigned":        capability.ListAvailable,
	"PATCH /api/v1/tickets/{id}#assignee":          capability.TicketAssign,
	"PATCH /api/v1/tickets/{id}#clear_assignee":    capability.TicketAssign,
	"PATCH /api/v1/tickets/{id}#cti":               capability.TicketReclassify,
	"PATCH /api/v1/tickets/{id}#priority":          capability.TicketPriority,
	"PATCH /api/v1/tickets/{id}#status":            capability.TicketStatus,
	"DELETE /api/v1/admin/api-keys/{id}#other_key": capability.AdminCredentialsSession,
	"POST /api/v1/guest/replies#internal":          capability.TicketReplyInternal,
	"POST /api/v1/guest/tickets#item":              capability.TicketCreateItem,
	"POST /api/v1/guest/tickets#priority":          capability.TicketCreatePriority,
	"POST /api/v1/guest/tickets#type":              capability.TicketCreateType,
	"POST /api/v1/tickets#hidden_field":            capability.FieldsValuesAtCreate,
	"POST /api/v1/tickets#item":                    capability.TicketCreateItem,
	"POST /api/v1/tickets#on_behalf_email":         capability.TicketCreateOnBehalf,
	"POST /api/v1/tickets#on_behalf_id":            capability.TicketCreateOnBehalf,
	"POST /api/v1/tickets#phone":                   capability.TicketCreatePhone,
	"POST /api/v1/tickets#priority":                capability.TicketCreatePriority,
	"POST /api/v1/tickets/{id}/replies#internal":   capability.TicketReplyInternal,
	"POST /api/v1/tickets/{id}/replies#silent":     capability.TicketReplySilent,
	"POST /api/v1/tickets#cc":                      capability.TicketCreateCC,
	"POST /api/v1/tickets#cc_can_reply":            capability.TicketCCsGrantReply,
	"POST /api/v1/tickets/{id}/ccs#can_reply":      capability.TicketCCsGrantReply,
}

func TestRouteCaps_AVariantKeepsItsRoutesDoorUnlessItIsDeclared(t *testing.T) {
	got := map[string]capability.Cap{}
	for key := range capability.RouteCaps {
		route, variant := capability.SplitKey(key)
		if variant == "" {
			continue
		}
		vd, _ := capability.Door(key)
		bd, ok := capability.Door(route)
		require.True(t, ok, key)
		if vd != bd {
			got[key] = vd
		}
	}
	require.Equal(t, variantDoors, got, "the variants whose door is not their route's")
}
