package viewer_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

func TestKindOfRole(t *testing.T) {
	cases := []struct {
		name          string
		role          user.Role
		fullySignedIn bool
		want          viewer.Kind
	}{
		{"admin", user.RoleAdmin, true, viewer.Admin},
		{"staff", user.RoleStaff, true, viewer.Staff},
		{"user", user.RoleUser, true, viewer.Requester},
		{"unrecognised role is a requester", user.Role("auditor"), true, viewer.Requester},
		{"empty role is a requester", user.Role(""), true, viewer.Requester},
		{"half-signed-in admin is a requester", user.RoleAdmin, false, viewer.Requester},
		{"half-signed-in staff is a requester", user.RoleStaff, false, viewer.Requester},
		{"half-signed-in user is a requester", user.RoleUser, false, viewer.Requester},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, viewer.KindOfRole(tc.role, tc.fullySignedIn))
		})
	}
}

func TestViewer_ZeroValueIsAnonymous(t *testing.T) {
	var v viewer.Viewer
	require.Equal(t, viewer.Anonymous, v.Kind)
	require.False(t, v.IsStaff())
	require.Equal(t, catalogue.Unknown, v.Who())
	require.Equal(t, catalogue.Levels{}, v.Levels)
}

func TestViewer_IsStaffAndWho(t *testing.T) {
	cases := []struct {
		kind  viewer.Kind
		staff bool
		who   catalogue.Who
	}{
		{viewer.Anonymous, false, catalogue.Unknown},
		{viewer.Guest, false, catalogue.Guest},
		{viewer.Requester, false, catalogue.Requester},
		{viewer.Staff, true, catalogue.Staff},
		{viewer.Admin, true, catalogue.Staff},
		{viewer.Kind(99), false, catalogue.Unknown}, // a kind nobody defined sees the least
	}
	for _, tc := range cases {
		v := viewer.Viewer{Kind: tc.kind}
		require.Equal(t, tc.staff, v.IsStaff(), "kind %d", tc.kind)
		require.Equal(t, tc.who, v.Who(), "kind %d", tc.kind)
	}
}

func TestKind_String(t *testing.T) {
	cases := map[viewer.Kind]string{
		viewer.Anonymous: "anonymous", viewer.Guest: "guest", viewer.Requester: "requester",
		viewer.Staff: "staff", viewer.Admin: "admin", viewer.Kind(99): "kind(?)",
	}
	for k, want := range cases {
		require.Equal(t, want, k.String())
	}
}

func TestCopyReach_Reaches(t *testing.T) {
	cases := []struct {
		name        string
		reach       viewer.CopyReach
		guestTicket bool
		want        bool
	}{
		{"none, account ticket", viewer.CopyReachNone, false, false},
		{"none, guest ticket", viewer.CopyReachNone, true, false},
		{"account tickets, account ticket", viewer.CopyReachAccountTickets, false, true},
		{"account tickets, guest ticket", viewer.CopyReachAccountTickets, true, false},
		{"all, account ticket", viewer.CopyReachAll, false, true},
		{"all, guest ticket", viewer.CopyReachAll, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.reach.Reaches(tc.guestTicket))
		})
	}
}

func TestCopyReach_ZeroValueReachesNothing(t *testing.T) {
	var v viewer.Viewer
	require.Equal(t, viewer.CopyReachNone, v.CopyReach)
	require.False(t, v.CopyReach.Reaches(false))
	require.False(t, v.CopyReach.Reaches(true))
}
