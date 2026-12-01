package auth

import (
	"fmt"
	"slices"
	"strings"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Scopes narrow what a credential may do. They never widen it.
//
// A scope is checked AFTER the role, so a credential cannot reach anything its
// owner could not reach anyway: an API key acts at its owner's role, and an
// OAuth client acts at its service user's role (staff or user, never admin). Granting `users:write` to a key owned by a
// reporting user grants nothing.
//
// An empty scope list denies everything. That is deliberate and it is a
// breaking change: credentials issued before enforcement existed carry no
// scopes, and they stop working until they are re-issued. The alternative —
// treating "no scopes" as "all scopes" — would mean the only credentials the
// enforcement protects are the ones that opted in, which is the state this
// replaces.
type Action string

const (
	ActionRead  Action = "read"
	ActionWrite Action = "write"
)

// Resources are the route groups a credential can reach. They are deliberately
// coarser than the routes themselves: `categories` covers types, items and
// field assignments, because those are all one administrative concern and an
// integration that may edit a category has no reason to be refused its types.
const (
	ResourceTickets         = "tickets"
	ResourceUsers           = "users"
	ResourceGroups          = "groups"
	ResourceCategories      = "categories"
	ResourceTags            = "tags"
	ResourceCannedResponses = "canned_responses"
	ResourceSLA             = "sla"
	ResourceSettings        = "settings"
	ResourcePlugins         = "plugins"
	ResourceWebhooks        = "webhooks"

	// ResourceCredentials covers API keys and OAuth clients. A credential
	// holding credentials:write can mint another credential, so it is an
	// escalation path by design — treat it as equivalent to the owner's full
	// access, and prefer not to grant it to an integration.
	ResourceCredentials = "credentials"

	// ResourceAudit covers the admin-wide audit view (#362). A signed-in
	// session needs no scope; a machine credential needs audit:read, which
	// an administrator grants on purpose. tickets:read used to reach it, so
	// an integration key could read every entity's audit entries without
	// anything about the key saying so. There is no audit:write: only the
	// running server writes audit entries, so ParseScope refuses it when a
	// credential is created, and one already stored grants nothing — not
	// even audit:read through write-implies-read (#371).
	ResourceAudit = "audit"

	// ResourceRequesterSearch gates the free-text `requester` filter on
	// GET /tickets and the same argument of the MCP list_tickets tool. It is
	// the first scope that gates a parameter instead of a route: the route is
	// the same GET /tickets that tickets:read opens, so no router middleware
	// can express it and the handler checks it.
	//
	// It is implied by nothing. Free text over every ticket a key can see maps
	// names and addresses to tickets in bulk, and #290 removed directory search
	// from machine credentials, so an owner has to give it back on purpose. A
	// key that exists when this ships does not gain it. Like audit it has no
	// write action (there is nothing to write), so ParseScope refuses
	// requester_search:write and a stored one grants nothing.
	//
	// It does not open GET /users/lookup, which stays session-only.
	ResourceRequesterSearch = "requester_search"
)

// Scope is one resource and one action.
type Scope struct {
	Resource string
	Action   Action
}

func (s Scope) String() string { return s.Resource + ":" + string(s.Action) }

var resources = []string{
	ResourceTickets, ResourceUsers, ResourceGroups, ResourceCategories,
	ResourceTags, ResourceCannedResponses, ResourceSLA, ResourceSettings,
	ResourcePlugins, ResourceWebhooks, ResourceCredentials, ResourceAudit,
	ResourceRequesterSearch,
}

// writable reports whether a resource has a write scope. The audit log has
// none: no credential may write it (#371). requester_search has none either:
// it is a read-only permission on one query parameter.
func writable(resource string) bool {
	return resource != ResourceAudit && resource != ResourceRequesterSearch
}

// offeredWritable reports whether the catalogue and the pickers offer a write
// scope for a resource. Two are not offered, and ParseScope still accepts
// both, so a stored key or a script that names one keeps working:
//
//   - users:write: keys can't write users (2026-10-16), so it opens nothing to
//     a key.
//   - settings:write: since 1.3.0 no setting, logo, icon or status is
//     machine-writable (C-04, R-4), so no route a key can reach asks for it.
//     It was a second label for settings:read that looked like more. A key
//     that holds it reads settings, as write has always implied read.
func offeredWritable(resource string) bool {
	return writable(resource) && resource != ResourceUsers && resource != ResourceSettings
}

// All returns every scope the catalogue offers, for the admin UI's picker.
// Every one of them is also valid to ParseScope; the reverse is not quite true
// (users:write and settings:write are accepted but no longer offered).
func All() []Scope {
	out := make([]Scope, 0, len(resources)*2)
	for _, r := range resources {
		out = append(out, Scope{r, ActionRead})
		if offeredWritable(r) {
			out = append(out, Scope{r, ActionWrite})
		}
	}
	return out
}

// ParseScope reads "resource:action" and rejects anything else. Unknown scopes
// are an error rather than a silent no-op: a typo in an integration's config
// should fail loudly at credential creation, not quietly grant nothing and be
// discovered in production.
func ParseScope(s string) (Scope, error) {
	resource, action, ok := strings.Cut(s, ":")
	if !ok {
		return Scope{}, fmt.Errorf("scope %q: want resource:action", s)
	}
	if action != string(ActionRead) && action != string(ActionWrite) {
		return Scope{}, fmt.Errorf("scope %q: action must be read or write", s)
	}
	for _, r := range resources {
		if r == resource {
			if Action(action) == ActionWrite && !writable(resource) {
				return Scope{}, fmt.Errorf("scope %q: %s is read-only; only the server writes it", s, resource)
			}
			return Scope{resource, Action(action)}, nil
		}
	}
	return Scope{}, fmt.Errorf("scope %q: unknown resource %q", s, resource)
}

// ValidateScopes returns an error naming the first invalid entry.
func ValidateScopes(scopes []string) error {
	for _, s := range scopes {
		if _, err := ParseScope(s); err != nil {
			return err
		}
	}
	return nil
}

// Allows reports whether the granted scopes permit the required one.
//
// Write implies read on the same resource. An integration that may create
// tickets but may not read them back is not a shape anyone wants, and making
// callers grant both invites granting write-only by mistake.
//
// Malformed granted scopes are ignored rather than trusted. They cannot be
// created through the API — ValidateScopes rejects them — but a row edited by
// hand must not become a wildcard. audit:write stored before #371 refused it
// is ignored the same way, so it does not imply audit:read.
// There is no wildcard. A credential that should reach everything lists every
// scope it needs, so what it can do is legible from the credential itself, and
// a resource added later does not silently widen credentials that already
// exist. "*", "tickets:*" and the like are not scopes and grant nothing.
func Allows(granted []string, required Scope) bool {
	for _, g := range granted {
		s, err := ParseScope(g)
		if err != nil {
			continue
		}
		if s.Resource != required.Resource {
			continue
		}
		if s.Action == required.Action || s.Action == ActionWrite {
			return true
		}
	}
	return false
}

// Subset reports whether every scope in want is covered by have.
//
// A credential that can create credentials could otherwise mint one carrying
// scopes it does not hold itself, which makes credentials:write equivalent to
// every scope: hold only that, mint a key with users:write and settings:write,
// and use it. Escalation by one extra request is not a boundary.
//
// Callers apply this only to machine credentials. A signed-in administrator
// issuing a credential is not escalating — they already hold everything the
// credential could be granted.
func Subset(have, want []string) (string, bool) {
	for _, w := range want {
		s, err := ParseScope(w)
		if err != nil {
			return w, false
		}
		if !Allows(have, s) {
			return w, false
		}
	}
	return "", true
}

// ScopesForRole is the most a key owned by role may carry: a key acts at its
// owner's role, so a scope no route that role can reach uses is a scope that
// can only mislead. role is user.Role's string value; this package cannot
// import user.
//
// Written out, not computed, because the router is the source of truth and the
// router lives in a package this one cannot import.
// TestScopesForRole_MatchTheRouter (internal/server) derives the same table
// from the router's own middleware and fails when the two differ in either
// direction, so a route that is opened to staff, or a scope added for an admin
// route, cannot leave this stale.
//
// Requesters and unknown roles get nothing.
func ScopesForRole(role string) []Scope {
	switch role {
	case "admin":
		return All()
	case "staff":
		return []Scope{
			{ResourceTickets, ActionRead}, {ResourceTickets, ActionWrite},
			// The assignee picker's group list, read only (groupsRouter).
			{ResourceGroups, ActionRead},
			// Free-text requester search on GET /tickets. Not a route, so the
			// router test cannot derive it: it reads parameterScopes instead.
			{ResourceRequesterSearch, ActionRead},
			// No audit:read: the admin-wide audit view is administrators only.
			// Staff read a ticket's history through tickets:read.
			// No users:read. GET /users/lookup, the one staff-reachable route
			// that needed it (#514), is session-only since #290: keys have no
			// user lookup. A key files for someone with reporter_email.
		}
	}
	// A requester gets nothing: requesters never own a key (#450). That is a
	// rule about who may hold a key, so it is stated here rather than derived
	// from the router, which would say tickets:read|write.
	return nil
}

// KeyCeiling is ScopesForRole as the strings an api_keys row stores. It is what
// user.NewService is given (user.KeyCeiling): internal/domain/user cannot import
// this package, so the table is passed in, and the three statements that change
// what an account may be (role, disable, delete) use it to delete the keys the
// account's new role could not have been issued (1.3.0 hardening, C-03).
func KeyCeiling(role user.Role) []string {
	scopes := ScopesForRole(string(role))
	out := make([]string, len(scopes))
	for i, s := range scopes {
		out[i] = s.String()
	}
	return out
}

// WithinRole returns an error naming the first scope in want that a key owned
// by role may not carry. want must already have passed ValidateScopes.
func WithinRole(role string, want []string) error {
	offered := ScopesForRole(role)
	for _, w := range want {
		sc, err := ParseScope(w)
		if err != nil {
			return err
		}
		if !slices.Contains(offered, sc) {
			return fmt.Errorf("scope %q is not available to a key owned by a %s account", w, role)
		}
	}
	return nil
}
