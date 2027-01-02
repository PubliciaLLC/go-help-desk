package ticket_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// DESIGN.md describes staff visibility twice and not identically — "tickets
// within their scope" (roles table) and "assigned to them and their groups"
// (search). CanView implements the union, so both readings hold.
//
// The cases that matter are the boundaries: a ticket in your category that
// nobody has picked up (visible, or the queue stalls), and one outside every
// scope you hold (not visible, or the rule means nothing).

func ptr(u uuid.UUID) *uuid.UUID { return &u }

// viewerOf is the Viewer the request builder would make for a signed-in
// account with this role and (for staff) this scope, enforcement on.
func viewerOf(id uuid.UUID, role user.Role, scope ticket.StaffScope) viewer.Viewer {
	scope.Enforced = true
	return viewer.Viewer{Kind: viewer.KindOfRole(role, true), UserID: id, Scope: scope}
}

func TestCanView_Admin(t *testing.T) {
	admin := uuid.New()
	other := uuid.New()
	tkt := ticket.Ticket{ID: uuid.New(), CategoryID: uuid.New(), ReporterUserID: &other}

	require.True(t, ticket.CanView(tkt, viewerOf(admin, user.RoleAdmin, ticket.StaffScope{})),
		"an admin sees everything, with no groups and no scopes")
}

func TestCanView_ReportingUser(t *testing.T) {
	me, someoneElse := uuid.New(), uuid.New()
	actor := viewerOf(me, user.RoleUser, ticket.StaffScope{})

	mine := ticket.Ticket{ID: uuid.New(), CategoryID: uuid.New(), ReporterUserID: &me}
	theirs := ticket.Ticket{ID: uuid.New(), CategoryID: uuid.New(), ReporterUserID: &someoneElse}

	require.True(t, ticket.CanView(mine, actor))
	require.False(t, ticket.CanView(theirs, actor),
		"a reporting user never sees someone else's ticket, scope or no scope")

	// Group membership must not widen a reporting user's view.
	wide := ticket.StaffScope{
		GroupIDs: []uuid.UUID{uuid.New()},
		Scopes:   []ticket.ScopeRule{{CategoryID: theirs.CategoryID}},
	}
	require.False(t, ticket.CanView(theirs, viewerOf(me, user.RoleUser, wide)),
		"scope applies to staff; it must not promote a reporting user")
}

func TestCanView_Staff(t *testing.T) {
	me := uuid.New()
	myGroup, otherGroup := uuid.New(), uuid.New()
	myCategory, otherCategory := uuid.New(), uuid.New()
	myType, otherType := uuid.New(), uuid.New()

	actor := viewerOf(me, user.RoleStaff, ticket.StaffScope{
		GroupIDs: []uuid.UUID{myGroup},
		Scopes:   []ticket.ScopeRule{{CategoryID: myCategory, TypeID: &myType}},
	})

	cases := []struct {
		name string
		tkt  ticket.Ticket
		want bool
	}{
		{
			name: "in my category and type, unassigned",
			tkt:  ticket.Ticket{CategoryID: myCategory, TypeID: &myType},
			want: true, // the queue case — nobody has picked it up yet
		},
		{
			name: "in my category but a type I do not hold",
			tkt:  ticket.Ticket{CategoryID: myCategory, TypeID: &otherType},
			want: false,
		},
		{
			name: "outside every scope I hold",
			tkt:  ticket.Ticket{CategoryID: otherCategory, TypeID: &otherType},
			want: false,
		},
		{
			name: "outside my scope but assigned to me",
			tkt:  ticket.Ticket{CategoryID: otherCategory, TypeID: &otherType, AssigneeUserID: &me},
			want: true, // the other half of the union
		},
		{
			name: "outside my scope but assigned to my group",
			tkt:  ticket.Ticket{CategoryID: otherCategory, AssigneeGroupID: &myGroup},
			want: true,
		},
		{
			name: "assigned to a group I am not in",
			tkt:  ticket.Ticket{CategoryID: otherCategory, AssigneeGroupID: &otherGroup},
			want: false,
		},
		{
			name: "outside my scope but I reported it",
			tkt:  ticket.Ticket{CategoryID: otherCategory, ReporterUserID: &me},
			want: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, ticket.CanView(tc.tkt, actor))
		})
	}
}

// TestCanView_CategoryLevelScope pins the rule from DESIGN.md that a
// category-level scope (nil type) covers every type beneath it, and that items
// never factor in.
func TestCanView_CategoryLevelScope(t *testing.T) {
	me := uuid.New()
	cat, typeA, itemA := uuid.New(), uuid.New(), uuid.New()

	actor := viewerOf(me, user.RoleStaff, ticket.StaffScope{Scopes: []ticket.ScopeRule{{CategoryID: cat, TypeID: nil}}})

	require.True(t, ticket.CanView(ticket.Ticket{CategoryID: cat, TypeID: &typeA}, actor),
		"a category-level scope covers every type beneath it")
	require.True(t, ticket.CanView(ticket.Ticket{CategoryID: cat}, actor),
		"including a ticket with no type set")
	require.True(t, ticket.CanView(ticket.Ticket{CategoryID: cat, TypeID: &typeA, ItemID: &itemA}, actor),
		"items do not factor into scope")
}

// TestCanView_StaffWithNoScope is the state an instance is in the moment
// enforcement is switched on before any group is configured. It must be closed,
// not open — an empty scope list meaning "everything" is the kind of default
// that turns a setting into a no-op.
func TestCanView_StaffWithNoScope(t *testing.T) {
	me := uuid.New()
	actor := viewerOf(me, user.RoleStaff, ticket.StaffScope{})

	require.False(t, ticket.CanView(ticket.Ticket{CategoryID: uuid.New()}, actor),
		"no groups and no scopes must mean no access, not full access")

	// Their own work stays reachable, so they are not locked out entirely.
	require.True(t, ticket.CanView(ticket.Ticket{CategoryID: uuid.New(), AssigneeUserID: &me}, actor))
}

func TestCanView_NilActor(t *testing.T) {
	require.False(t, ticket.CanView(ticket.Ticket{}, viewerOf(uuid.Nil, user.RoleStaff, ticket.StaffScope{})),
		"a staff actor with no user ID cannot be matched against anything")
}

// Enforcement is opt-in per instance. Off, staff see every ticket and the
// loaded scope (there is none) is not consulted; this is how every release
// before enforcement behaved, and it is the branch Server.CanViewTicket used to
// carry on its own.
func TestCanView_EnforcementOffStaffSeesAll(t *testing.T) {
	me, other := uuid.New(), uuid.New()
	tkt := ticket.Ticket{CategoryID: uuid.New(), ReporterUserID: &other}

	staff := viewer.Viewer{Kind: viewer.Staff, UserID: me} // Scope.Enforced is false
	require.True(t, ticket.CanView(tkt, staff), "enforcement off: staff see everything")

	staff.Scope.Enforced = true
	require.False(t, ticket.CanView(tkt, staff), "enforcement on with no scope: closed")

	// Enforcement is about staff. It never opens a requester's view.
	requester := viewer.Viewer{Kind: viewer.Requester, UserID: me}
	require.False(t, ticket.CanView(tkt, requester), "a requester sees only their own, enforcement or no")
}

func TestCanView_AnonymousAndGuestSeeNothing(t *testing.T) {
	id := uuid.New()
	tkt := ticket.Ticket{ID: id, CategoryID: uuid.New(), ReporterUserID: &id}

	cases := []struct {
		name string
		v    viewer.Viewer
	}{
		{"zero value", viewer.Viewer{}},
		{"anonymous with a user id", viewer.Viewer{Kind: viewer.Anonymous, UserID: id}},
		// The guest token routes check GuestTicketID themselves; CanView does not
		// open a ticket to a guest even for the token's own ticket.
		{"guest on its own ticket", viewer.Viewer{Kind: viewer.Guest, GuestTicketID: id}},
		{"guest with the reporter's id", viewer.Viewer{Kind: viewer.Guest, UserID: id}},
		{"unknown kind", viewer.Viewer{Kind: viewer.Kind(99), UserID: id}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.False(t, ticket.CanView(tkt, tc.v))
		})
	}
}

func TestCanView_RequesterWithNoIdentityIsNotMatched(t *testing.T) {
	// A requester viewer with the nil id must not match a ticket whose reporter
	// is the nil id either.
	nilID := uuid.Nil
	require.False(t, ticket.CanView(ticket.Ticket{ReporterUserID: &nilID}, viewer.Viewer{Kind: viewer.Requester}))
}

func TestTicketVisibility(t *testing.T) {
	cases := []struct {
		name string
		v    viewer.Viewer
		want ticket.Visibility
	}{
		{"admin", viewer.Viewer{Kind: viewer.Admin}, ticket.VisibilityAll},
		{"admin, enforcement on", viewer.Viewer{Kind: viewer.Admin, Scope: viewer.Scope{Enforced: true}}, ticket.VisibilityAll},
		{"staff, enforcement off", viewer.Viewer{Kind: viewer.Staff}, ticket.VisibilityAll},
		{"staff, enforcement on", viewer.Viewer{Kind: viewer.Staff, Scope: viewer.Scope{Enforced: true}}, ticket.VisibilityScoped},
		{"requester", viewer.Viewer{Kind: viewer.Requester}, ticket.VisibilityReporter},
		{"guest", viewer.Viewer{Kind: viewer.Guest}, ticket.VisibilityReporter},
		{"anonymous", viewer.Viewer{}, ticket.VisibilityReporter},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, ticket.TicketVisibility(tc.v))
		})
	}
}

// Server.TicketVisibility gave "all" to a role nobody recognised while
// enforcement was off. A role the code does not know is a requester.
func TestTicketVisibility_UnknownRoleIsReporter(t *testing.T) {
	for _, enforced := range []bool{false, true} {
		v := viewer.Viewer{Kind: viewer.KindOfRole(user.Role("auditor"), true), Scope: viewer.Scope{Enforced: enforced}}
		require.Equal(t, ticket.VisibilityReporter, ticket.TicketVisibility(v), "enforced=%v", enforced)
	}
}

// CanView and TicketVisibility are two statements of one rule: the second says
// which mode a listing applies, the first decides one ticket. For a ticket the
// caller reported they must never disagree in the wrong direction.
func TestTicketVisibility_AgreesWithCanView(t *testing.T) {
	me, other := uuid.New(), uuid.New()
	mine := ticket.Ticket{CategoryID: uuid.New(), ReporterUserID: &me}
	theirs := ticket.Ticket{CategoryID: uuid.New(), ReporterUserID: &other}

	for _, kind := range []viewer.Kind{viewer.Anonymous, viewer.Guest, viewer.Requester, viewer.Staff, viewer.Admin} {
		for _, enforced := range []bool{false, true} {
			v := viewer.Viewer{Kind: kind, UserID: me, Scope: viewer.Scope{Enforced: enforced}}
			if ticket.TicketVisibility(v) == ticket.VisibilityReporter && kind != viewer.Anonymous && kind != viewer.Guest {
				require.True(t, ticket.CanView(mine, v), "kind %d enforced %v: reporter mode shows what they reported", kind, enforced)
				require.False(t, ticket.CanView(theirs, v), "kind %d enforced %v", kind, enforced)
			}
			if ticket.TicketVisibility(v) == ticket.VisibilityAll {
				require.True(t, ticket.CanView(theirs, v), "kind %d enforced %v: all mode shows everything", kind, enforced)
			}
		}
	}
}
