package server

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// auditName is what a diff id resolves to when an audit view is rendered
// (#422). Masked mirrors actor_masked: it tells a client that "Requester" is
// the mask and not an account that happens to carry that display name.
type auditName struct {
	Name   string `json:"name"`
	Masked bool   `json:"masked,omitempty"`
}

type auditNameKind int

const (
	auditNameStatus auditNameKind = iota
	auditNameUser
	auditNameCategory
	auditNameType
	auditNameItem
	auditNameGroup
)

// auditNameFields are the diff keys whose ids are resolved, and what each
// names. Deliberately a short list, not "any key ending in _id": a key is
// resolved only once it is also on audit.Redact's allow-list, because a name
// says more than its id does. assignee_group_id is named only for a viewer who
// may read groups (mayReadGroups: a session, or a credential holding
// groups:read), by the group's current name, archived or not. A group deleted
// since (only possible once no ticket holds it, S-4) has no name left, and
// keeps its id. category_id, type_id and item_id are written by a
// reclassification (`classified`) and are allow-listed with it; a category,
// type or item that has since been deleted has no name left, and keeps its id.
// Their names are admin-written catalogue labels, never ticket content.
var auditNameFields = map[string]auditNameKind{
	"status_id":         auditNameStatus,
	"assignee_user_id":  auditNameUser,
	"follower_user_id":  auditNameUser,
	"reporter_user_id":  auditNameUser,
	"category_id":       auditNameCategory,
	"type_id":           auditNameType,
	"item_id":           auditNameItem,
	"assignee_group_id": auditNameGroup,
}

// mayReadGroups is whether the viewer may see group names: a person at their
// browser always (GET /groups lists every group to staff and admins), an API
// key or OAuth client only with groups:read, as on the groups routes. A name
// says more than an id (#598).
func mayReadGroups(a *authmw.Actor) bool {
	return a != nil && (!a.Machine || auth.Allows(a.Scopes, auth.Scope{Resource: auth.ResourceGroups, Action: auth.ActionRead}))
}

// auditNames holds the resolved names for one page of audit entries.
//
// It is built from the diffs as they are about to be sent, after audit.Redact,
// which keeps the existing rules in force without restating them: a viewer who
// gets no diff (the staff setting off, a reporting user) hands in none and
// gets no names; an entry outside a staff member's scope is not on the page,
// so its ids are never looked at; a field that is not allow-listed is not in
// the diff to be read.
//
// The lookups are batched for the whole page: one read of the statuses table
// if any status id is present, one query for all the user ids, and one query
// per catalogue table (category, type, item) for all of that table's ids, and
// one for the groups table. Never one per entry and never one per id;
// TestAuditNames_CatalogueLookupIsOneQueryPerTable and
// TestAuditNames_GroupLookupIsOneQuery pin the count.
type auditNames struct {
	statuses  map[string]string // id -> name
	users     map[string]auditUser
	catalogue map[string]string // category, type and item id -> name
	mask      bool              // requester names are masked (the view's setting)
}

// auditUser is a person a diff names, as the page's one lookup found them.
type auditUser struct {
	name    string
	deleted bool // no live account
}

// nameGroups is whether the viewer may read group names (mayReadGroups); when it
// is false a group id is left bare.
func (s *Server) resolveAuditNames(ctx context.Context, maskRequesters, nameGroups bool, diffs ...map[string]any) auditNames {
	statusIDs := map[string]bool{}
	userIDs := map[uuid.UUID]bool{}
	categoryIDs := map[uuid.UUID]bool{}
	typeIDs := map[uuid.UUID]bool{}
	itemIDs := map[uuid.UUID]bool{}
	groupIDs := map[uuid.UUID]bool{}
	for _, d := range diffs {
		for key, kind := range auditNameFields {
			id, ok := diffID(d[key])
			if !ok {
				continue
			}
			switch kind {
			case auditNameStatus:
				statusIDs[id.String()] = true
			case auditNameUser:
				userIDs[id] = true
			case auditNameCategory:
				categoryIDs[id] = true
			case auditNameType:
				typeIDs[id] = true
			case auditNameItem:
				itemIDs[id] = true
			case auditNameGroup:
				if nameGroups {
					groupIDs[id] = true
				}
			}
		}
	}

	res := auditNames{statuses: map[string]string{}, users: map[string]auditUser{}, catalogue: map[string]string{}, mask: maskRequesters}
	// One statement per table, whatever the number of ids. This used to be a
	// point query per distinct id, which a page of reclassifications turns into
	// about 1,200. A failed lookup costs those names, not the page.
	for _, l := range []struct {
		what  string
		ids   map[uuid.UUID]bool
		names func(context.Context, []uuid.UUID) (map[uuid.UUID]string, error)
	}{
		{"category", categoryIDs, s.categories.CategoryNames},
		{"type", typeIDs, s.categories.TypeNames},
		{"item", itemIDs, s.categories.ItemNames},
		{"group", groupIDs, s.groups.GroupNames},
	} {
		if len(l.ids) == 0 {
			continue
		}
		ids := make([]uuid.UUID, 0, len(l.ids))
		for id := range l.ids {
			ids = append(ids, id)
		}
		names, err := l.names(ctx, ids)
		if err != nil {
			slog.ErrorContext(ctx, "resolving audit catalogue names failed", "kind", l.what, "error", err)
			continue
		}
		// An id with no row was deleted: the id is all there is to show.
		for id, name := range names {
			res.catalogue[id.String()] = name
		}
	}
	// A failed lookup costs the names, not the page: the ids are still there to
	// show, as for an actor whose lookup fails.
	if len(statusIDs) > 0 {
		sts, err := s.tickets.ListStatuses(ctx)
		if err != nil {
			slog.ErrorContext(ctx, "resolving audit status names failed", "error", err)
		}
		for _, st := range sts {
			if statusIDs[st.ID.String()] {
				res.statuses[st.ID.String()] = st.Name
			}
		}
	}
	if len(userIDs) > 0 {
		ids := make([]uuid.UUID, 0, len(userIDs))
		for id := range userIDs {
			ids = append(ids, id)
		}
		us, err := s.users.GetByIDs(ctx, ids)
		if err != nil {
			slog.ErrorContext(ctx, "resolving audit user names failed", "error", err)
		}
		for _, u := range us {
			res.users[u.ID.String()] = auditUser{name: u.DisplayName}
		}
		// An id the lookup did not return is an account that is gone, of any
		// role: say so, as the actor column does, rather than leave the bare id.
		// Not when the lookup failed: then nothing is known, and no entry is made.
		if err == nil {
			for _, id := range ids {
				if _, found := res.users[id.String()]; !found {
					res.users[id.String()] = auditUser{deleted: true}
				}
			}
		}
	}
	return res
}

// forEntry returns the names for one entry's diff, keyed by the id as it
// appears there, or nil when nothing resolved (so the field is omitted). roles
// is the entry's NamedRoles: each named person is masked by the role they held
// when the entry was written, not by their role now (#888).
func (n auditNames) forEntry(before, after map[string]any, roles map[string]string) map[string]auditName {
	var out map[string]auditName
	for _, d := range []map[string]any{before, after} {
		for key, kind := range auditNameFields {
			id, ok := diffID(d[key])
			if !ok {
				continue
			}
			var name auditName
			var found bool
			switch kind {
			case auditNameStatus:
				var st string
				st, found = n.statuses[id.String()]
				name = auditName{Name: st}
			case auditNameUser:
				var u auditUser
				u, found = n.users[id.String()]
				name = n.userName(u, roles[id.String()])
			default:
				var label string
				label, found = n.catalogue[id.String()]
				name = auditName{Name: label}
			}
			if !found {
				continue
			}
			if out == nil {
				out = map[string]auditName{}
			}
			out[id.String()] = name
		}
	}
	return out
}

// diffID reads a diff value as an id. Values come back from the database as
// strings; a UUID is accepted too for an entry built in-process. Anything else
// (nil for "nobody", a number, a nested value) is not an id.
func diffID(v any) (uuid.UUID, bool) {
	switch x := v.(type) {
	case string:
		id, err := uuid.Parse(x)
		return id, err == nil
	case uuid.UUID:
		return x, true
	}
	return uuid.UUID{}, false
}

// userName is how a named person shows in an entry: a person with no live
// account is "Deleted account", and a requester at the write is "Requester"
// where the view masks (#888).
func (n auditNames) userName(u auditUser, roleAtWrite string) auditName {
	switch {
	case u.deleted:
		return auditName{Name: deletedAccountName}
	case n.mask && requesterAtWrite(roleAtWrite):
		return auditName{Name: "Requester", Masked: true}
	default:
		return auditName{Name: u.name}
	}
}
