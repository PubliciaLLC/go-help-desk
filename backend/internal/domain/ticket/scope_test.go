package ticket

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

func TestParseScope(t *testing.T) {
	cases := []struct {
		in      string
		want    Scope
		wantErr bool
	}{
		{"mine", ScopeMine, false},
		{"assigned_to_me", ScopeAssignedToMe, false},
		{"my_groups", ScopeMyGroups, false},
		{"unassigned", ScopeUnassigned, false},
		{"all", ScopeAll, false},
		{"visible", ScopeVisible, false},
		{" my_groups ", ScopeMyGroups, false},
		{"\tall\n", ScopeAll, false},
		// Absent, empty and blank are the surface's default.
		{"", ScopeVisible, false},
		{"   ", ScopeVisible, false},
		{"bogus", "", true},
		{"Mine", "", true},
		{"my groups", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := ParseScope(tc.in, ScopeVisible)
			if tc.wantErr {
				var fe *FilterError
				require.ErrorAs(t, err, &fe)
				require.Equal(t, FilterInvalid, fe.Kind, "400, not 403")
				require.Equal(t, "unknown scope", fe.Msg)
				require.ErrorIs(t, err, ErrValidation)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
	t.Run("the default is the surface's", func(t *testing.T) {
		got, err := ParseScope("", ScopeMine)
		require.NoError(t, err)
		require.Equal(t, ScopeMine, got)
	})
}

// viewerOfRole is a viewer of the kind a role builds, holding no group.
func viewerOfRole(role user.Role) viewer.Viewer {
	return viewer.Viewer{Kind: viewer.KindOfRole(role, true), UserID: uuid.New()}
}

func TestResolveQueue(t *testing.T) {
	const forbidden = "only admins can use this scope"
	id := uuid.New()

	named := map[string]Filter{
		"none":      {},
		"reporter":  {ReporterID: &id},
		"requester": {Requester: "ann"},
		"group":     {AssigneeGroupID: &id},
	}
	roles := []user.Role{user.RoleUser, user.RoleStaff, user.RoleAdmin}
	visibilities := []Visibility{VisibilityReporter, VisibilityScoped, VisibilityAll}

	// want is the answer for one combination, written out independently of
	// the implementation's table.
	want := func(s Scope, role user.Role, vis Visibility, availOK, isNamed bool) (Queue, string) {
		switch s {
		case ScopeAssignedToMe, ScopeMyGroups:
			// Always applied: never yields to a named set.
			if vis == VisibilityReporter {
				return QueueAny, ""
			}
			if s == ScopeAssignedToMe {
				return QueueAssignedToMe, ""
			}
			return QueueMyGroups, ""
		}
		if isNamed {
			return QueueAny, ""
		}
		switch s {
		case ScopeAll:
			if role != user.RoleAdmin {
				return 0, forbidden
			}
		case ScopeUnassigned:
			if role != user.RoleAdmin && !availOK {
				return 0, forbidden
			}
		}
		if vis == VisibilityReporter {
			return QueueAny, ""
		}
		switch s {
		case ScopeMine:
			if vis == VisibilityScoped {
				return QueueAny, ""
			}
			return QueueMine, ""
		case ScopeUnassigned:
			return QueueUnassigned, ""
		}
		return QueueAny, "" // all, visible
	}

	scopes := []Scope{ScopeMine, ScopeAssignedToMe, ScopeMyGroups, ScopeUnassigned, ScopeAll, ScopeVisible}
	for _, s := range scopes {
		for _, role := range roles {
			for _, vis := range visibilities {
				for _, availOK := range []bool{false, true} {
					for name, f := range named {
						isNamed := name != "none"
						f.Visibility = vis
						wantQ, wantMsg := want(s, role, vis, availOK, isNamed)
						label := string(s) + "/" + string(role) + "/vis" + string(rune('0'+int(vis))) + "/avail=" + map[bool]string{true: "y", false: "n"}[availOK] + "/" + name
						t.Run(label, func(t *testing.T) {
							q, err := ResolveQueue(s, f, viewerOfRole(role), availOK)
							if wantMsg != "" {
								var fe *FilterError
								require.ErrorAs(t, err, &fe)
								require.Equal(t, FilterForbidden, fe.Kind)
								require.Equal(t, wantMsg, fe.Msg)
								return
							}
							require.NoError(t, err)
							require.Equal(t, wantQ, q)
						})
					}
				}
			}
		}
	}
}

// Rows pinned by hand so the generated table above cannot drift with the
// implementation.
func TestResolveQueue_Pinned(t *testing.T) {
	id := uuid.New()
	cases := []struct {
		name    string
		scope   Scope
		f       Filter
		role    user.Role
		availOK bool
		want    Queue
		wantErr bool
	}{
		{"staff assigned_to_me", ScopeAssignedToMe, Filter{Visibility: VisibilityAll}, user.RoleStaff, false, QueueAssignedToMe, false},
		{"scoped staff assigned_to_me", ScopeAssignedToMe, Filter{Visibility: VisibilityScoped}, user.RoleStaff, false, QueueAssignedToMe, false},
		{"scoped staff my_groups", ScopeMyGroups, Filter{Visibility: VisibilityScoped}, user.RoleStaff, false, QueueMyGroups, false},
		{"my_groups is not replaced by a named group", ScopeMyGroups, Filter{Visibility: VisibilityAll, AssigneeGroupID: &id}, user.RoleStaff, false, QueueMyGroups, false},
		{"assigned_to_me is not replaced by a reporter", ScopeAssignedToMe, Filter{Visibility: VisibilityAll, ReporterID: &id}, user.RoleAdmin, false, QueueAssignedToMe, false},
		{"requester assigned_to_me gets their own", ScopeAssignedToMe, Filter{Visibility: VisibilityReporter}, user.RoleUser, false, QueueAny, false},
		{"mine yields to a named group", ScopeMine, Filter{Visibility: VisibilityAll, AssigneeGroupID: &id}, user.RoleStaff, false, QueueAny, false},
		{"unassigned yields, no refusal", ScopeUnassigned, Filter{Visibility: VisibilityAll, Requester: "ann"}, user.RoleStaff, false, QueueAny, false},
		{"all yields, no refusal", ScopeAll, Filter{Visibility: VisibilityReporter, ReporterID: &id}, user.RoleUser, false, QueueAny, false},
		{"staff unassigned refused", ScopeUnassigned, Filter{Visibility: VisibilityAll}, user.RoleStaff, false, 0, true},
		{"staff unassigned allowed when listed", ScopeUnassigned, Filter{Visibility: VisibilityAll}, user.RoleStaff, true, QueueUnassigned, false},
		{"scoped staff unassigned stays a queue", ScopeUnassigned, Filter{Visibility: VisibilityScoped}, user.RoleStaff, true, QueueUnassigned, false},
		{"admin unassigned without the setting", ScopeUnassigned, Filter{Visibility: VisibilityAll}, user.RoleAdmin, false, QueueUnassigned, false},
		{"requester unassigned refused", ScopeUnassigned, Filter{Visibility: VisibilityReporter}, user.RoleUser, false, 0, true},
		{"staff all refused even when available is ticked", ScopeAll, Filter{Visibility: VisibilityAll}, user.RoleStaff, true, 0, true},
		{"admin all", ScopeAll, Filter{Visibility: VisibilityAll}, user.RoleAdmin, false, QueueAny, false},
		{"scoped staff mine is everything their scope admits", ScopeMine, Filter{Visibility: VisibilityScoped}, user.RoleStaff, false, QueueAny, false},
		{"mine", ScopeMine, Filter{Visibility: VisibilityAll}, user.RoleStaff, false, QueueMine, false},
		{"unknown scope is mine", Scope("bogus"), Filter{Visibility: VisibilityAll}, user.RoleStaff, false, QueueMine, false},
		{"empty scope is mine", Scope(""), Filter{Visibility: VisibilityAll}, user.RoleStaff, false, QueueMine, false},
		{"visible", ScopeVisible, Filter{Visibility: VisibilityScoped}, user.RoleStaff, false, QueueAny, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q, err := ResolveQueue(tc.scope, tc.f, viewerOfRole(tc.role), tc.availOK)
			if tc.wantErr {
				var fe *FilterError
				require.True(t, errors.As(err, &fe))
				require.Equal(t, FilterForbidden, fe.Kind)
				require.Equal(t, "only admins can use this scope", fe.Msg)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, q)
		})
	}
}

// A staff member held to their groups may not list a group they are not in, by
// any scope: naming a group is a filter, and without this it handed over what
// the default listing refuses. Everyone else is as they were: enforcement off,
// an administrator, a group they are in. It is part of ResolveQueue so every
// surface that resolves a queue asks it.
func TestResolveQueue_GroupNotMemberRefused(t *testing.T) {
	mine, other := uuid.New(), uuid.New()
	staff := func(enforced bool) viewer.Viewer {
		return viewer.Viewer{Kind: viewer.Staff, UserID: uuid.New(),
			Scope: viewer.Scope{Enforced: enforced, GroupIDs: []uuid.UUID{mine}}}
	}
	admin := viewer.Viewer{Kind: viewer.Admin, UserID: uuid.New(), Scope: viewer.Scope{Enforced: true}}
	requester := viewer.Viewer{Kind: viewer.Requester, UserID: uuid.New()}

	cases := []struct {
		name    string
		v       viewer.Viewer
		group   uuid.UUID
		scope   Scope
		refused bool
	}{
		{"enforced staff, a group they are in", staff(true), mine, ScopeMine, false},
		{"enforced staff, another group", staff(true), other, ScopeMine, true},
		{"enforced staff, another group, scope=visible", staff(true), other, ScopeVisible, true},
		{"enforced staff, another group, scope=my_groups (never yields)", staff(true), other, ScopeMyGroups, true},
		{"enforced staff, another group, scope=all: the group is read before the scope", staff(true), other, ScopeAll, true},
		{"enforcement off, another group", staff(false), other, ScopeMine, false},
		{"an administrator is not scoped", admin, other, ScopeMine, false},
		// A requester's refusal is AllowedForViewer's; this is not theirs.
		{"a requester is not a member of anything, and this is not their refusal", requester, other, ScopeMine, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := Filter{AssigneeGroupID: &tc.group, Visibility: TicketVisibility(tc.v)}
			_, err := ResolveQueue(tc.scope, f, tc.v, true)
			if !tc.refused {
				require.NoError(t, err)
				return
			}
			var fe *FilterError
			require.ErrorAs(t, err, &fe)
			require.Equal(t, FilterForbidden, fe.Kind)
			require.Equal(t, "you are not a member of that group", fe.Msg)
		})
	}

	t.Run("no group named, nothing to refuse", func(t *testing.T) {
		f := Filter{Visibility: VisibilityScoped}
		_, err := ResolveQueue(ScopeMine, f, staff(true), true)
		require.NoError(t, err)
	})
}
