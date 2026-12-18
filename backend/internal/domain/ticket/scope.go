package ticket

import (
	"slices"
	"strings"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// Scope is the `scope` a listing request names: which queue of tickets the
// caller wants. It is turned into a Queue by ResolveQueue, which both REST and
// MCP call, so the two answer the same way (#676).
type Scope string

const (
	ScopeMine         Scope = "mine"
	ScopeAssignedToMe Scope = "assigned_to_me"
	ScopeMyGroups     Scope = "my_groups"
	ScopeUnassigned   Scope = "unassigned"
	ScopeAll          Scope = "all"
	ScopeVisible      Scope = "visible"
)

// scopeRule is what one scope means. A table, so a seventh scope is a row and
// not another branch.
type scopeRule struct {
	queue Queue
	// yieldsToNamedSet: a request that names which tickets it wants
	// (reporter_id, requester, assignee_group_id) is not on a queue. This is
	// the 1.2 rule and applies to the four older values only; the two new ones
	// are always applied, so a group picked inside My Group's Tickets narrows
	// it and never widens it to a group the caller is not in.
	yieldsToNamedSet bool
	adminOnly        bool // refused to every role but admin
	needsAvailable   bool // refused unless admin or the Available setting allows the role
	// anyWhenScoped: under VisibilityScoped the queue is "everything the scope
	// admits", because an unassigned ticket in a covered category must not be
	// invisible to the people who should pick it up.
	anyWhenScoped bool
}

var scopeRules = map[Scope]scopeRule{
	ScopeMine:         {queue: QueueMine, yieldsToNamedSet: true, anyWhenScoped: true},
	ScopeAssignedToMe: {queue: QueueAssignedToMe},
	ScopeMyGroups:     {queue: QueueMyGroups},
	ScopeUnassigned:   {queue: QueueUnassigned, yieldsToNamedSet: true, needsAvailable: true},
	ScopeAll:          {queue: QueueAny, yieldsToNamedSet: true, adminOnly: true},
	ScopeVisible:      {queue: QueueAny, yieldsToNamedSet: true},
}

// ParseScope reads the `scope` a request names. It is trimmed; an absent or
// empty one is def, the surface's own default (REST: mine; MCP: visible), and
// one that names no scope is refused in words every surface shares: 400
// "unknown scope". It used to be read as mine, which answered a mistyped scope
// with a list that looked right.
func ParseScope(raw string, def Scope) (Scope, error) {
	sc := Scope(strings.TrimSpace(raw))
	if sc == "" {
		return def, nil
	}
	if _, ok := scopeRules[sc]; !ok {
		return "", &FilterError{Kind: FilterInvalid, Msg: "unknown scope"}
	}
	return sc, nil
}

// notAMemberWords is the refusal of a group the viewer is not in.
const notAMemberWords = "you are not a member of that group"

// ResolveQueue is the queue a scope names for a viewer, and whether they may
// open it. Call it after f.Visibility is set. availableOK is whether the
// Available queue is open to the viewer (admin.Service.AvailableQueueAllowed).
//
// A requester has no queues: their tickets are the ones they reported, which
// visibility already says.
//
// A staff member held to their groups (scope enforcement on) may not list a
// group they are not in, by any scope. Naming a group is a filter, not a
// boundary: group ids are listed to every staff member by GET /groups, and
// without this the named group handed over tickets the default listing and
// GET /tickets/{id} refuse. Asked of the viewer's own Scope, loaded once with
// it, so the answer cannot disagree with the visibility beside it.
func ResolveQueue(scope Scope, f Filter, v viewer.Viewer, availableOK bool) (Queue, error) {
	q, err := queueFor(scope, f, v, availableOK)
	if err != nil {
		return 0, err
	}
	if v.Kind == viewer.Staff && v.Scope.Enforced && f.AssigneeGroupID != nil &&
		!slices.Contains(v.Scope.GroupIDs, *f.AssigneeGroupID) {
		return 0, &FilterError{Kind: FilterForbidden, Msg: notAMemberWords}
	}
	return q, nil
}

// queueFor is the queue a scope names, by the scope table. A scope the table
// does not know is mine (ParseScope refuses one before it gets here).
func queueFor(scope Scope, f Filter, v viewer.Viewer, availableOK bool) (Queue, error) {
	r, ok := scopeRules[scope]
	if !ok {
		r = scopeRules[ScopeMine]
	}

	namesWho := f.ReporterID != nil || f.Requester != "" || f.AssigneeGroupID != nil
	if r.yieldsToNamedSet && namesWho {
		return QueueAny, nil
	}

	admin := v.Kind == viewer.Admin
	if r.adminOnly && !admin || r.needsAvailable && !admin && !availableOK {
		return 0, &FilterError{Kind: FilterForbidden, Msg: "only admins can use this scope"}
	}

	if f.Visibility == VisibilityReporter {
		return QueueAny, nil
	}
	if r.anyWhenScoped && f.Visibility == VisibilityScoped {
		return QueueAny, nil
	}
	return r.queue, nil
}
