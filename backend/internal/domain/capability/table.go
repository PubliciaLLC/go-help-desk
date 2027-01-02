package capability

// table is what each persona gets for each capability: DESIGN.md's capability
// table, row for row, one rule per persona in the order Anonymous, Guest,
// Requester, CC, Staff, Admin.
//
// Where a row says "no tool" the persona's reach is by REST only, a declared
// narrowing whose reason is in Why. A tool is recorded only for the personas that
// can hold an MCP session (requester and above) and only where the cell is
// reachable.
//
// The step-up a row needs (the "reauth" column of routePolicy) and the machine
// scope a REST route needs are not here: routePolicy owns the first and the
// route's group the second.
//
// It is unexported so that no importer can write to it; Lookup, Caps and Rows
// read it.
var table = buildTable()

// cell is one persona's cell as a row is written, before the row's tool and
// reasons are spread over it.
type cell struct {
	c    Cell
	gate string
	msg  string
}

var (
	y     = cell{c: Yes}
	no    = cell{c: Refused}
	own   = cell{c: Own}
	scope = cell{c: InScope}
	sess  = cell{c: SessionOnly}
	na    = cell{c: NoSuchDoor}
)

// set is a cell open while the setting is on.
func set(key string) cell { return cell{c: Gated, gate: key} }

// ownSet is the caller's-own cell, on offer only while the setting is on.
func ownSet(key string) cell { return cell{c: Own, gate: key} }

// sessSet is a session-only cell, on offer only while the setting is on.
func sessSet(key string) cell { return cell{c: SessionOnly, gate: key} }

// refuse is a refusal with the words the caller is told.
func refuse(msg string) cell { return cell{c: Refused, msg: msg} }

func reachable(c Cell) bool {
	switch c {
	case Yes, Own, InScope, SessionOnly, Gated:
		return true
	}
	return false
}

// row spreads a row's tool and reason over its six cells. The tool goes only on
// the personas that can hold an MCP session; the reason goes on every cell that
// has to give one, which the table's test checks.
func row(tool, why string, anon, guest, req, cc, staff, admin cell) [6]Rule {
	var out [6]Rule
	for i, c := range [6]cell{anon, guest, req, cc, staff, admin} {
		r := Rule{Cell: c.c, Gate: c.gate, Msg: c.msg}
		if Persona(i) >= Requester && reachable(c.c) {
			r.MCP = tool
		}
		sensitive := Persona(i) == Staff || Persona(i) == Admin
		if c.c == Gated || c.gate != "" || ((c.c == Refused || c.c == SessionOnly) && sensitive) || (r.MCP == "" && Persona(i) >= Requester && reachable(c.c)) {
			r.Why = why
		}
		out[i] = r
	}
	return out
}

func buildTable() map[Cap][6]Rule {
	const (
		// The settings gates, so a typo is one place.
		guestSubmission = "guest_submission_enabled"
		guestsTypes     = "guests_show_types"
		guestsItems     = "guests_show_items"
		usersItems      = "users_show_items"
		guestAttach     = "guest_attachments_enabled"
		reopenPolicy    = "closed_reopen_policy"
		availableRoles  = "available_queue_roles"
		mcpEnabled      = "mcp_enabled"
		staffHistory    = "staff_can_view_ticket_change_history"
		staffFollowLog  = "staff_can_view_follow_audit"
		auditMask       = "audit_mask_requester_names"
		staffAPIKeys    = "staff_can_create_api_keys"
		selfSignup      = "self_signup_enabled"
		connectionsOn   = "mcp_connections_enabled"
		ticketCC        = "ticket_cc_enabled"

		closeWords      = "only admins can close tickets"
		fieldEditWords  = "only staff can edit custom fields"
		internalWords   = "only staff can post internal notes"
		onBehalfWords   = "only staff can file a ticket for someone else"
		reclassifyWords = "only staff can reclassify tickets"
		// The sentence every refusal without words of its own is said in
		// (respond.go, ticket.ErrForbidden). It is written on the cells whose
		// doors are asked by name, so the table says what the door says.
		genericWords    = "you do not have permission to perform this action"
		staffOnlyScreen = "a staff web screen; no MCP tool is declared for it"
		adminConsole    = "the administration console is administrators only (RequireRole); no MCP tool"
		sessionAction   = "a person's own action: a machine credential is refused (DenyMachineCredentials), so there is no tool"
	)

	return map[Cap][6]Rule{
		// ---- catalogue
		CatalogueCategories: row("list_categories", "the tree is open to a caller with no session, a guest included (it has no actor on this route), only while guest submission is on (requireSignedInOrGuestsEnabled answers 401 otherwise); a machine credential needs tickets:read (catalogueScope)",
			set(guestSubmission), set(guestSubmission), y, y, y, y),
		CatalogueTypes: row("list_categories", "Viewer.Levels: a guest sees types while guest submission and guests_show_types are on",
			set(guestsTypes), set(guestsTypes), y, y, y, y),
		CatalogueItems: row("list_categories", "Viewer.Levels: a guest sees items under guests_show_items, a registered requester under users_show_items",
			set(guestsItems), set(guestsItems), set(usersItems), set(usersItems), y, y),
		CatalogueArchived: row("list_categories", "",
			no, no, no, no, y, y),

		// ---- custom fields
		FieldsForm: row("list_ticket_fields", "the guest form's field list answers 404 while guest submission is off (GET /guest/fields); the signed-in list has no gate",
			no, set(guestSubmission), y, y, y, y),
		FieldsValuesRead: row("get_ticket", "",
			no, no, own, own, scope, y),
		FieldsValuesWrite: row("", "field values are edited on the staff ticket screen; no MCP tool is declared for it",
			no, no, refuse(fieldEditWords), refuse(fieldEditWords), scope, y),
		FieldsValuesAtCreate: row("create_ticket", "",
			na, y, y, y, y, y),

		// ---- reading a ticket
		TicketRead:              row("get_ticket", "a guest reads their own ticket by link only while guest submission is on (GET /guest/ticket answers 404 otherwise, whatever the token)", no, ownSet(guestSubmission), own, own, scope, y),
		TicketStaffView:         row("get_ticket", "", no, no, no, no, y, y),
		TicketInternalNotesRead: row("get_ticket", "", no, no, no, no, y, y),
		TicketLinksRead:         row("get_ticket", "", no, no, no, no, scope, y),
		TicketLinksWrite:        row("", "linking tickets is a staff screen; no MCP tool is declared for it", no, no, no, no, scope, y),

		// ---- creating
		TicketCreate:         row("create_ticket", "the guest form files a ticket only while guest submission is on (POST /guest/tickets answers 404 otherwise)", na, set(guestSubmission), y, y, y, y),
		TicketCreateType:     row("create_ticket", "a guest picks a type only where guests_show_types is on, else the choice is ignored", na, set(guestsTypes), y, y, y, y),
		TicketCreateItem:     row("create_ticket", "an item is taken from a guest under guests_show_items and from a requester under users_show_items, else ignored or warned", na, set(guestsItems), set(usersItems), set(usersItems), y, y),
		TicketCreatePriority: row("create_ticket", "", na, no, no, no, y, y),
		TicketCreateOnBehalf: row("create_ticket", "", na, refuse(onBehalfWords), refuse(onBehalfWords), refuse(onBehalfWords), y, y),
		TicketCreatePhone: row("", "a phone filing is a human channel on behalf of a caller: a machine credential gets 400 bad_request (an input refusal), so no tool",
			na, no, no, no, sess, sess),

		// ---- replying
		TicketReplyPublic:   row("add_reply", "a guest replies by link only while guest submission is on (POST /guest/replies answers 404 otherwise)", no, set(guestSubmission), own, y, scope, y),
		TicketReplyInternal: row("add_reply", "", no, refuse(internalWords), refuse(internalWords), refuse(internalWords), y, y),
		TicketReplySilent:   row("", "silent is a web option; add_reply has no argument for it", no, no, no, no, y, y),
		TicketAttach: row("", "uploads go through the web form and REST; MCP only reads attachments (download-only)",
			no, set(guestAttach), own, y, scope, y),
		TicketAttachmentsRead: row("list_attachments", "", no, no, own, own, scope, y),
		TicketReputationRecheck: row("", "re-running an attachment's reputation check is a session action (C-18)",
			no, no, no, no, sess, sess),
		TicketFollowUp: row("create_follow_up", "a guest follows up a Closed ticket by link only while guest submission is on (POST /guest/follow-up answers 404 otherwise)", no, set(guestSubmission), own, no, scope, y),

		// ---- changing a ticket
		TicketAssign:  row("assign_ticket", "", no, refuse(genericWords), refuse(genericWords), refuse(genericWords), scope, y),
		TicketStatus:  row("update_ticket_status", "", no, refuse(genericWords), refuse(genericWords), refuse(genericWords), scope, y),
		TicketResolve: row("update_ticket_status", "", no, no, no, no, scope, y),
		TicketClose:   row("update_ticket_status", "recorded decision: only administrators close tickets; Service.Close itself is unauthorised because the auto-close scheduler has no actor", no, no, refuse(closeWords), refuse(closeWords), refuse(closeWords), y),
		TicketReopenClosed: row("update_ticket_status", "closed_reopen_policy decides whether staff may reopen a closed ticket; CanForceReopen enforces it",
			no, no, refuse("users cannot directly reopen tickets"), refuse("users cannot directly reopen tickets"), set(reopenPolicy), set(reopenPolicy)),
		TicketPriority:   row("", "priority is changed on the staff ticket screen (ValidatePatch); no MCP tool is declared for it", no, no, no, no, scope, y),
		TicketReclassify: row("", "reclassifying is done on the staff ticket screen (ValidatePatch); no MCP tool is declared for it", no, refuse(reclassifyWords), refuse(reclassifyWords), refuse(reclassifyWords), scope, y),
		TicketRequester: row("", "changing who a ticket is for is done on the staff ticket screen and by REST (PUT /tickets/{id}/requester); no MCP tool is declared for it",
			no, refuse(genericWords), refuse(genericWords), refuse(genericWords), scope, y),
		TicketTags: row("", staffOnlyScreen, no, no, no, no, scope, y),
		TicketHistory: row("", "the status timeline of a ticket in reach: it reads no setting; no MCP tool is declared for it",
			no, no, no, no, scope, y),
		TicketAudit: row("", "the ticket's audit feed: staff with the ticket in reach, no setting at the door; what it carries is ticket.audit.diff and ticket.audit.follow; no MCP tool is declared for it",
			no, no, no, no, scope, y),
		TicketAuditDiff: row("", "the field-level diff of an audit entry follows staff_can_view_ticket_change_history; a body difference, the feed answers 200 either way; no MCP tool is declared for it",
			no, no, no, no, set(staffHistory), y),
		TicketAuditFollow: row("", "the followed and unfollowed entries follow staff_can_view_follow_audit; a body difference, the feed answers 200 either way; no MCP tool is declared for it",
			no, no, no, no, set(staffFollowLog), y),
		AuditRequesterNames: row("", "a requester's name in an audit view follows audit_mask_requester_names, judged by the role the person held when the entry was written (everywhere by default: the label Requester; admin_log and ticket_log unmask the other view); the gate reads open where the mask lets a name through in some view, and which view is SettingValue's to say; a body difference, the feeds answer 200 either way; no MCP tool is declared for it",
			no, no, no, no, set(auditMask), set(auditMask)),
		TicketFollowersRead: row("", staffOnlyScreen, no, no, no, no, scope, y),
		TicketFollow:        row("", sessionAction, no, no, no, no, sess, sess),
		TicketFollowersWrite: row("", sessionAction,
			no, no, no, no, sess, sess),
		TicketCannedResponses: row("", staffOnlyScreen, no, no, no, no, y, y),
		TicketCCsAccountState: row("", "the account state of a CC is shown to a person on the staff screen only (planned, #696)",
			no, no, no, no, sess, sess),
		TicketCCsRead: row("", "the copy list: a requester sees every row and a copy sees its own row only, while copy recipients are on; staff see the tier of each row, and the account state only in a session (body cap ticket.ccs.account_state); no MCP tool",
			no, ownSet(guestSubmission), ownSet(ticketCC), ownSet(ticketCC), scope, y),
		TicketCCsAdd: row("", "adding copies is a requester's or staff's act, in a session; a copy never adds; a guest adds by its own link, as the requester side, while copy recipients are on",
			no, ownSet(guestSubmission), sessSet(ticketCC), refuse("copy recipients cannot add others"), sessSet(ticketCC), sessSet(ticketCC)),
		TicketCCsRemove: row("", "removing a copy is a session action (a guest's own link is the one exception): the requester removes the rows it added, a copy removes itself, staff remove any in reach",
			no, ownSet(guestSubmission), sessSet(ticketCC), sessSet(ticketCC), sess, sess),
		TicketCCsGrantReply: row("", "the \"Can reply\" box is staff's: a requester or a copy who sends it is refused with 400, whatever its value",
			no, na, refuse("can_reply is set by staff only"), refuse("can_reply is set by staff only"), sessSet(ticketCC), sessSet(ticketCC)),
		TicketCreateCC: row("", "copies at creation are a session act while copy recipients are on; a guest files without them",
			na, no, sessSet(ticketCC), sessSet(ticketCC), sessSet(ticketCC), sessSet(ticketCC)),
		ListRelation: row("", "the picker's relation filter is a requester's; staff are refused it; ungated, since while copy recipients are off it answers with the caller's own tickets",
			no, no, sess, sess, refuse("relation applies to requesters only"), refuse("relation applies to requesters only")),
		AccountCCLink: row("", "a signed-in person holding an old copy link converts it to the account; a session act while copy recipients are on",
			no, no, sessSet(ticketCC), sessSet(ticketCC), sessSet(ticketCC), sessSet(ticketCC)),

		// ---- lists
		ListOwn:             row("list_tickets", "", no, na, y, y, y, y),
		ListQueues:          row("list_tickets", "", no, no, no, no, y, y),
		ListAvailable:       row("list_tickets", "available_queue_roles names the roles that may open the Available queue; administrators always may", no, no, no, no, set(availableRoles), y),
		ListAll:             row("list_tickets", "the all-tickets queue is administrators only: a scoped staff member sees their scope, an unscoped one their queues", no, no, no, no, no, y),
		ListGroupNotMember:  row("list_tickets", "with ticket_scope_enforced on, a group a staff member does not belong to is not theirs to list (403 forbidden, an Exception that says when); with it off nobody is refused, and an administrator never is; a requester is refused any assignee_group_id", no, no, no, no, y, y),
		ListRequesterSearch: row("list_tickets", "", no, no, no, no, y, y),
		ListReporterID:      row("list_tickets", "", no, no, no, no, y, y),
		ListDefaultScope:    row("list_tickets", "", na, na, own, own, y, y),
		ListPaging:          row("list_tickets", "", na, na, y, y, y, y),

		TextDefaultFormat: row("all", "", na, na, y, y, y, y),

		// ---- counts, dashboards, people
		StatusesCounts:  row("list_statuses", "", no, no, own, own, y, y),
		Dashboard:       row("", "the landing page is a web screen; no MCP tool is declared for it", no, no, own, own, y, y),
		ReportsKPI:      row("", staffOnlyScreen, no, no, no, no, y, y),
		PeopleStaffList: row("", staffOnlyScreen, no, no, no, no, y, y),
		PeopleLookup:    row("", sessionAction, no, no, no, no, sess, sess),

		// ---- me and the account
		MeRead: row("", "GET /me is the identity a client reads for itself, shaped by who it is; not an MCP tool",
			no, no, y, y, y, y),
		AccountAPIKeysListRevoke: row("", sessionAction, no, no, sess, sess, sess, sess),
		AccountAPIKeysScopes:     row("", sessionAction, no, no, no, no, sess, sess),
		AccountAPIKeysCreate: row("", "creating a key is a session action behind step-up, and for staff behind staff_can_create_api_keys; a requester owns no key (C-03)",
			no, no, no, no, sessSet(staffAPIKeys), sess),
		AccountSecurity:         row("", sessionAction, no, no, sess, sess, sess, sess),
		AccountReauth:           row("", sessionAction, no, no, sess, sess, sess, sess),
		AccountSessionsRevoke:   row("", sessionAction, no, no, sess, sess, sess, sess),
		AccountAppearance:       row("", sessionAction, no, no, sess, sess, sess, sess),
		AccountEmailPreferences: row("", sessionAction, no, no, no, no, sess, sess),

		// ---- administration
		AdminSettingsRead: row("", adminConsole, no, no, no, no, no, y),
		AdminSettingsWrite: row("", "no key writes settings (C-04): a session, with step-up for the settings that need it",
			no, no, no, no, no, sess),
		AdminSSORead:           row("", "the SAML and OIDC configuration is read in a session only, like its writes: a key holding settings:read is refused", no, no, no, no, no, sess),
		AdminSSOWrite:          row("", "SAML and OIDC are configured by a session behind step-up", no, no, no, no, no, sess),
		AdminWebhooksRead:      row("", adminConsole, no, no, no, no, no, y),
		AdminWebhooksCreate:    row("", "a new webhook URL is approved by a person behind step-up", no, no, no, no, no, sess),
		AdminWebhooksUpdate:    row("", "changing a webhook URL or re-enabling it is a person behind step-up", no, no, no, no, no, sess),
		AdminWebhooksReapprove: row("", "re-approving a webhook is a person behind step-up", no, no, no, no, no, sess),
		AdminWebhooksDelete:    row("", adminConsole, no, no, no, no, no, y),
		AdminWebhooksRedeliver: row("", adminConsole, no, no, no, no, no, y),
		AdminCredentials:       row("", adminConsole, no, no, no, no, no, y),
		AdminCredentialsSession: row("", "creating or rotating a key and deleting an OAuth client are session actions behind step-up",
			no, no, no, no, no, sess),
		AdminUsers: row("", adminConsole, no, no, no, no, no, y),
		AdminUsersWrite: row("", "every write to a user is a session action (users:write is not offered to keys)",
			no, no, no, no, no, sess),
		AdminOther: row("", adminConsole, no, no, no, no, no, y),

		// ---- routes with no row of their own in DESIGN's first table. A public
		// route does not look at who is calling, so its cells say the same to every
		// persona; the second-factor routes are for the half-signed-in session,
		// whose viewer is a requester.
		PublicSite: row("", "the instance's name, logo and icons are public and read by a page before anybody signs in; no MCP tool",
			y, y, y, y, y, y),
		SetupStatus: row("", "whether the first administrator exists is public, so the setup screen can choose itself; no MCP tool",
			y, y, y, y, y, y),
		SetupRun: row("", "creating the first administrator answers 409 once any user exists: an object-state check, not a setting, and the same for every caller, so in a matrix whose database always has users this Yes is a permanent 409 (a Yes cell may answer 409); no MCP tool",
			y, y, y, y, y, y),
		AuthSignIn: row("", "signing in, resetting a password, signing up and the single sign-on exchanges are for a person with no session yet; no MCP tool",
			y, y, y, y, y, y),
		AuthSignUp: row("", "a person with no session asks for an account only while self_signup_enabled is on; POST /auth/signup answers 403 signup_disabled otherwise, with its own code and not forbidden; no MCP tool",
			set(selfSignup), set(selfSignup), set(selfSignup), set(selfSignup), set(selfSignup), set(selfSignup)),
		AuthSignOut: row("", "ending a session asks for no credential: with none, there is nothing to end; no MCP tool",
			y, y, y, y, y, y),
		AuthSecondFactor: row("", "the second-factor step belongs to the half-signed-in session (its viewer is a requester) and is a person's act, so a machine credential is refused; no MCP tool",
			no, no, sess, sess, sess, sess),
		AuthSAMLRelink: row("", "confirming a new single sign-on identity is a person's act on the session that has just signed in locally with a password, so a machine credential is refused; a caller with nothing parked is answered 409 saml_relink_not_pending; no MCP tool",
			no, no, sess, sess, sess, sess),
		AuthOAuthToken: row("", "the OAuth client authenticates in the body of the token request; the route reads no other credential; no MCP tool",
			y, y, y, y, y, y),
		GroupsList: row("", "the assignee picker's list of groups (groups:read for a machine credential); a staff web screen, no MCP tool",
			no, no, no, no, y, y),
		GuestResend: row("", "answers 404 while guest submission is off, and the same for every caller; no MCP tool",
			set(guestSubmission), set(guestSubmission), set(guestSubmission), set(guestSubmission), set(guestSubmission), set(guestSubmission)),
		TagsList: row("", "the list a staff member picks a tag from; it has no ticket, so no object check applies; no MCP tool",
			no, no, no, no, y, y),
		AdminAudit: row("", adminConsole, no, no, no, no, no, y),
		AdminOtherSession: row("", "an administration action or read with no machine door (the route denies machine credentials): email templates, field-definition usage, group membership and scope writes, plugin installs, a user's passkey list; no MCP tool",
			no, no, no, no, no, sess),

		// ---- MCP itself
		MCPUse:       row("all", "the MCP endpoint answers 404 when mcp_enabled is off", no, no, set(mcpEnabled), set(mcpEnabled), set(mcpEnabled), set(mcpEnabled)),
		MCPToolsList: row("tools/list", "", no, no, y, y, y, y),

		// ---- MCP connections
		MCPConnectRequest: row("", "the consent page reads a request and cancels one: an error request (the link back to an app) is shown to anybody holding the browser's binding cookie, with no sign-in, so every cell is open while the switch is on; a pending request needs a signed-in person (401 otherwise: an object state the cell cannot say), and a key or an OAuth client is refused 403 session_required by the handler (a public route has no cell that says so: Exceptions); all of it answers 404 unavailable, with its own code, while mcp_connections_enabled is off or the allow-list cannot be read; no MCP tool",
			set(connectionsOn), set(connectionsOn), set(connectionsOn), set(connectionsOn), set(connectionsOn), set(connectionsOn)),
		MCPConnect: row("", "approving makes a credential that outlives the session: a person's act behind step-up, never a key's, and 404 unavailable, with its own code, while mcp_connections_enabled is off; no MCP tool",
			no, no, sessSet(connectionsOn), sessSet(connectionsOn), sessSet(connectionsOn), sessSet(connectionsOn)),
		AccountConnections: row("", "a person lists and ends their own connections; a key that could would end the connection it is running as, so it is a session action, and it works while connections are off (ending access); no MCP tool",
			no, no, sess, sess, sess, sess),
		AdminConnections: row("", "the administrator's view of every connection and the deletes of them (no fresh proof: they only take access away): a key that could list them would map who has connected what, so it is a session action; no MCP tool",
			no, no, no, no, no, sess),
	}
}
