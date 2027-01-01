// Package viewer holds the one answer to "who is asking": the Viewer, built
// once per request, and the kinds of caller it can be. Every rule about what a
// caller may see or do reads it and none re-derives it from a role string, so a
// surface that forgets cannot be told apart from a surface that is wrong.
//
// The zero Viewer is Anonymous and sees the least. A caller that forgot to build
// one fails closed.
package viewer

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Kind is what sort of caller this is.
type Kind int

const (
	Anonymous Kind = iota // zero value; sees least
	Guest                 // a guest link token, or the public guest form's caller on the catalogue
	Requester             // user role, unrecognised roles, sessions not fully signed in
	Staff
	Admin
)

func (k Kind) String() string {
	switch k {
	case Anonymous:
		return "anonymous"
	case Guest:
		return "guest"
	case Requester:
		return "requester"
	case Staff:
		return "staff"
	case Admin:
		return "admin"
	}
	return "kind(?)"
}

// There is no CC kind: whether a requester is a CC is a per-ticket party, not a
// property of the caller (see capability.Party).

// Via is the door a request came through.
type Via string

const (
	ViaWeb    Via = "web"
	ViaAPI    Via = "api"
	ViaMCP    Via = "mcp"
	ViaGuest  Via = "guest"
	ViaSystem Via = "system"
	ViaCLI    Via = "cli"
)

// CredentialKind is what the caller proved who they are with.
type CredentialKind string

const (
	CredentialNone        CredentialKind = ""
	CredentialSession     CredentialKind = "session"
	CredentialAPIKey      CredentialKind = "api_key"
	CredentialOAuthClient CredentialKind = "oauth_client"
	CredentialOAuthToken  CredentialKind = "oauth_token"
)

// ScopeRule is one Category/Type pair a group handles. A nil TypeID is a
// category-level scope covering every type beneath it.
type ScopeRule struct {
	CategoryID uuid.UUID
	TypeID     *uuid.UUID
}

// Scope is what a staff member's group membership grants them (DESIGN.md,
// "Groups & Scope": scope comes only from group membership).
//
// Enforced says whether the instance limits staff to it at all
// (ticket_scope_enforced). Off, which is how every release before enforcement
// behaved, staff see every ticket and GroupIDs and Scopes are not loaded.
type Scope struct {
	Enforced bool
	GroupIDs []uuid.UUID
	Scopes   []ScopeRule // field name kept from ticket.StaffScope
}

// CCAccess is what a copy recipient may do on one ticket. The tiers are ordered:
// a higher tier does everything a lower one does. It lives here, not in the
// ticket package, because the viewer carries it.
type CCAccess int

const (
	// CCRead reads the public replies and the files. It may not reply or upload.
	CCRead CCAccess = iota
	// CCReply reads the public replies, and replies and attaches as the
	// requester's side does.
	CCReply
	// CCReplyNotes is CCReply, and also reads the internal notes.
	CCReplyNotes
)

func (a CCAccess) String() string {
	switch a {
	case CCRead:
		return "read"
	case CCReply:
		return "reply"
	case CCReplyNotes:
		return "reply_notes"
	}
	return fmt.Sprintf("CCTier(%d)", int(a))
}

// CCParty is set on the viewer of a request that reaches a ticket as a copy
// recipient: RowID is the ticket_ccs row it reaches the ticket by, and Access is
// the tier that row gives on that ticket. Access sets both, and requireTicketAccess
// and MCP's resolve install the viewer with them, so the viewer is a requester
// whatever role the account holds (P1).
type CCParty struct {
	RowID  uuid.UUID
	Access CCAccess
}

// Viewer is the caller of one request.
type Viewer struct {
	Kind          Kind
	UserID        uuid.UUID // uuid.Nil for Anonymous and Guest
	GuestTicketID uuid.UUID // the one ticket a guest token opens
	// GuestCCID is the copy row a CC's own link belongs to, and uuid.Nil for the
	// guest's own link. It is set only with GuestTicketID (WP-10).
	GuestCCID    uuid.UUID
	Levels       catalogue.Levels
	Scope        Scope
	Via          Via
	Credential   CredentialKind
	CredentialID uuid.UUID
	Machine      bool // acting through a key, an OAuth client or a token, not a web session
	Scopes       []string
	// CC is set when the request reaches its ticket as a copy recipient.
	CC *CCParty
	// CopyReach is how far a copy row reaches, as the viewer was built
	// (ticket_cc_enabled and the guest position).
	CopyReach CopyReach
	// TicketCCAttachmentsEnabled is the ticket_cc_attachments_enabled switch as
	// the viewer was built: a copy's upload, through its link or signed in, is
	// refused while it is off.
	TicketCCAttachmentsEnabled bool
}

// CopyReach is how far a copy row reaches its ticket: ticket_cc_enabled with the
// guest position (DESIGN "Ticket CC recipients": Off suspends every copy; a copy
// on a guest's ticket needs guest submission). The zero value reaches nothing.
type CopyReach int

const (
	CopyReachNone           CopyReach = iota // ticket_cc_enabled off, or position Off
	CopyReachAccountTickets                  // Copy recipients only
	CopyReachAll                             // Guest submission
)

// Reaches says whether a copy reaches a ticket of this kind.
func (r CopyReach) Reaches(guestTicket bool) bool {
	return r == CopyReachAll || (r == CopyReachAccountTickets && !guestTicket)
}

// IsStaff reports whether the caller is staff or an administrator.
func (v Viewer) IsStaff() bool { return v.Kind == Staff || v.Kind == Admin }

// Who is the caller as the catalogue rule knows it. A kind nobody defined is
// Unknown, which sees nothing below the category.
func (v Viewer) Who() catalogue.Who {
	switch v.Kind {
	case Staff, Admin:
		return catalogue.Staff
	case Requester:
		return catalogue.Requester
	case Guest:
		return catalogue.Guest
	}
	return catalogue.Unknown
}

// KindOfRole maps an account's role to a Kind. A role nobody recognises is a
// Requester, and so is any session that is not fully signed in (MFA owed, or a
// password change owed): a half-signed-in administrator holds no authority yet.
func KindOfRole(role user.Role, fullySignedIn bool) Kind {
	if !fullySignedIn {
		return Requester
	}
	switch role {
	case user.RoleAdmin:
		return Admin
	case user.RoleStaff:
		return Staff
	}
	return Requester
}
