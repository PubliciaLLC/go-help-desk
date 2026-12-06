package ticket_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

func TestActorOf_AnonymousAndGuestHaveNone(t *testing.T) {
	id := uuid.New()
	cases := []struct {
		name string
		v    viewer.Viewer
	}{
		{"zero value", viewer.Viewer{}},
		{"anonymous", viewer.Viewer{Kind: viewer.Anonymous, UserID: id}},
		{"guest", viewer.Viewer{Kind: viewer.Guest, GuestTicketID: id}},
		{"guest with a user id", viewer.Viewer{Kind: viewer.Guest, UserID: id}},
		{"unknown kind", viewer.Viewer{Kind: viewer.Kind(99), UserID: id}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, ok := ticket.ActorOf(tc.v)
			require.False(t, ok)
			require.Equal(t, ticket.Actor{}, a, "no actor leaks out of a refusal")
		})
	}
}

func TestActorOf_AccountKinds(t *testing.T) {
	id := uuid.New()
	cases := []struct {
		name string
		v    viewer.Viewer
		want user.Role
	}{
		{"requester", viewer.Viewer{Kind: viewer.Requester, UserID: id}, user.RoleUser},
		{"staff", viewer.Viewer{Kind: viewer.Staff, UserID: id}, user.RoleStaff},
		{"admin", viewer.Viewer{Kind: viewer.Admin, UserID: id}, user.RoleAdmin},
		{"admin via a machine credential", viewer.Viewer{Kind: viewer.Admin, UserID: id, Machine: true}, user.RoleAdmin},
		// KindOfRole turns a half-signed-in administrator into a requester; the
		// actor is the requester, not the administrator it was going to be.
		{"half-signed-in admin", viewer.Viewer{Kind: viewer.KindOfRole(user.RoleAdmin, false), UserID: id}, user.RoleUser},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, ok := ticket.ActorOf(tc.v)
			require.True(t, ok)
			require.Equal(t, tc.want, a.Role)
			require.NotNil(t, a.UserID)
			require.Equal(t, id, *a.UserID)
		})
	}
}

// An account kind with no user id would be indistinguishable from
// ticket.SystemActor (nil id, admin) once turned into an Actor. It is refused.
func TestActorOf_AccountWithoutIDHasNone(t *testing.T) {
	for _, k := range []viewer.Kind{viewer.Requester, viewer.Staff, viewer.Admin} {
		a, ok := ticket.ActorOf(viewer.Viewer{Kind: k})
		require.False(t, ok, "kind %d", k)
		require.Equal(t, ticket.Actor{}, a)
	}
}

func TestActorOf_DoesNotAliasTheViewer(t *testing.T) {
	v := viewer.Viewer{Kind: viewer.Staff, UserID: uuid.New()}
	a, ok := ticket.ActorOf(v)
	require.True(t, ok)
	*a.UserID = uuid.New()
	require.NotEqual(t, v.UserID, *a.UserID)
	b, _ := ticket.ActorOf(v)
	require.Equal(t, v.UserID, *b.UserID)
}
