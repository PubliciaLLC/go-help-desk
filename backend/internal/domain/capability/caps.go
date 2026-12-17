package capability

// The capabilities, one per row of the table (table.go). Names are the rows'
// names in DESIGN.md's capability table. This file holds string constants and
// nothing else: a test reads it to hold the constants and the rows together.
const (
	CatalogueCategories Cap = "catalogue.categories"
	CatalogueTypes      Cap = "catalogue.types"
	CatalogueItems      Cap = "catalogue.items"
	CatalogueArchived   Cap = "catalogue.archived"

	FieldsForm           Cap = "fields.form"
	FieldsValuesRead     Cap = "fields.values.read"
	FieldsValuesWrite    Cap = "fields.values.write"
	FieldsValuesAtCreate Cap = "fields.values.at_create"

	TicketRead              Cap = "ticket.read"
	TicketStaffView         Cap = "ticket.staff_view"
	TicketInternalNotesRead Cap = "ticket.internal_notes.read"
	TicketLinksRead         Cap = "ticket.links.read"
	TicketLinksWrite        Cap = "ticket.links.write"
	TicketCreate            Cap = "ticket.create"
	TicketCreateType        Cap = "ticket.create.type"
	TicketCreateItem        Cap = "ticket.create.item"
	TicketCreatePriority    Cap = "ticket.create.priority"
	TicketCreateOnBehalf    Cap = "ticket.create.on_behalf"
	TicketCreatePhone       Cap = "ticket.create.phone"
	TicketReplyPublic       Cap = "ticket.reply.public"
	TicketReplyInternal     Cap = "ticket.reply.internal"
	TicketReplySilent       Cap = "ticket.reply.silent"
	TicketAttach            Cap = "ticket.attach"
	TicketAttachmentsRead   Cap = "ticket.attachments.read"
	TicketReputationRecheck Cap = "ticket.reputation_recheck"
	TicketFollowUp          Cap = "ticket.follow_up"
	TicketAssign            Cap = "ticket.assign"
	TicketStatus            Cap = "ticket.status"
	TicketResolve           Cap = "ticket.resolve"
	TicketClose             Cap = "ticket.close"
	TicketReopenClosed      Cap = "ticket.reopen_closed"
	TicketPriority          Cap = "ticket.priority"
	TicketReclassify        Cap = "ticket.reclassify"
	TicketRequester         Cap = "ticket.requester"
	TicketTags              Cap = "ticket.tags"
	TicketHistory           Cap = "ticket.history"
	TicketAudit             Cap = "ticket.audit"
	// TicketAuditDiff and TicketAuditFollow are what the audit feed carries, not
	// who may open it: the field-level diff of an entry (staff, while
	// staff_can_view_ticket_change_history is on) and the followed and unfollowed
	// entries (staff, while staff_can_view_follow_audit is on). The feed's own door
	// is TicketAudit, which reads no setting.
	TicketAuditDiff   Cap = "ticket.audit.diff"
	TicketAuditFollow Cap = "ticket.audit.follow"
	// AuditRequesterNames is what the audit feeds (the ticket's audit and status
	// history, the admin log) carry of a requester: their name, or the label "Requester"
	// where audit_mask_requester_names masks it (R.21, G2). A body difference, like the
	// diff and the follow entries: the feeds answer 200 either way.
	AuditRequesterNames   Cap = "audit.requester_names"
	TicketFollowersRead   Cap = "ticket.followers.read"
	TicketFollow          Cap = "ticket.follow"
	TicketFollowersWrite  Cap = "ticket.followers.write"
	TicketCannedResponses Cap = "ticket.canned_responses"
	TicketCCsAccountState Cap = "ticket.ccs.account_state"
	// The copy routes (WP-11): the list, adding, removing, the staff-only "Can
	// reply" box, and creating a ticket with copies. The list of a ticket and
	// the picker's relation are different doors: relation is the list's filter.
	TicketCCsRead       Cap = "ticket.ccs.read"
	TicketCCsAdd        Cap = "ticket.ccs.add"
	TicketCCsRemove     Cap = "ticket.ccs.remove"
	TicketCCsGrantReply Cap = "ticket.ccs.grant_reply"
	TicketCreateCC      Cap = "ticket.create.cc"
	ListRelation        Cap = "list.relation"
	AccountCCLink       Cap = "account.cc_link"

	ListOwn             Cap = "list.own"
	ListQueues          Cap = "list.queues"
	ListAvailable       Cap = "list.available"
	ListAll             Cap = "list.all"
	ListGroupNotMember  Cap = "list.group_not_member"
	ListRequesterSearch Cap = "list.requester_search"
	ListReporterID      Cap = "list.reporter_id"
	ListDefaultScope    Cap = "list.default_scope"
	ListPaging          Cap = "list.paging"

	TextDefaultFormat Cap = "text.default_format"
	StatusesCounts    Cap = "statuses.counts"
	Dashboard         Cap = "dashboard"
	ReportsKPI        Cap = "reports.kpi"
	PeopleStaffList   Cap = "people.staff_list"
	PeopleLookup      Cap = "people.lookup"

	MeRead                   Cap = "me.read"
	AccountAPIKeysListRevoke Cap = "account.api_keys.list_revoke"
	AccountAPIKeysScopes     Cap = "account.api_keys.scopes"
	AccountAPIKeysCreate     Cap = "account.api_keys.create"
	AccountSecurity          Cap = "account.security"
	AccountReauth            Cap = "account.reauth"
	AccountSessionsRevoke    Cap = "account.sessions.revoke"
	AccountAppearance        Cap = "account.appearance"
	AccountEmailPreferences  Cap = "account.email_preferences"

	AdminSettingsRead       Cap = "admin.settings.read"
	AdminSettingsWrite      Cap = "admin.settings.write"
	AdminSSORead            Cap = "admin.sso.read"
	AdminSSOWrite           Cap = "admin.sso.write"
	AdminWebhooksRead       Cap = "admin.webhooks.read"
	AdminWebhooksCreate     Cap = "admin.webhooks.create"
	AdminWebhooksUpdate     Cap = "admin.webhooks.update"
	AdminWebhooksReapprove  Cap = "admin.webhooks.reapprove"
	AdminWebhooksDelete     Cap = "admin.webhooks.delete"
	AdminWebhooksRedeliver  Cap = "admin.webhooks.redeliver"
	AdminCredentials        Cap = "admin.credentials"
	AdminCredentialsSession Cap = "admin.credentials.session"
	AdminUsers              Cap = "admin.users"
	AdminUsersWrite         Cap = "admin.users.write"
	AdminOther              Cap = "admin.other"

	MCPUse       Cap = "mcp.use"
	MCPToolsList Cap = "mcp.tools.list"

	// MCP connections: the consent page's own routes, a person's connected apps
	// and the administrator's view of every one. MCPConnectRequest is the page's
	// first and last questions (read a request, cancel it), which an error request
	// answers without a sign-in; MCPConnect is approving, which needs a session.
	// Both are gated on mcp_connections_enabled, which sits beside mcp_enabled so
	// that every Rule keeps one Gate.
	MCPConnectRequest  Cap = "mcp.connect.request"
	MCPConnect         Cap = "mcp.connect"
	AccountConnections Cap = "account.connections"
	AdminConnections   Cap = "admin.connections"

	// Routes the first table of DESIGN's capability section has no row for (H-a).
	PublicSite       Cap = "public.site"
	SetupStatus      Cap = "setup.status"
	SetupRun         Cap = "setup.run"
	AuthSignIn       Cap = "auth.sign_in"
	AuthSignUp       Cap = "auth.sign_up"
	AuthSignOut      Cap = "auth.sign_out"
	AuthSecondFactor Cap = "auth.second_factor"
	// AuthSAMLRelink is POST /auth/saml/relink: the administrator who has just
	// signed in locally confirms the new single sign-on identity their provider
	// sent (DESIGN: SAML, step 2).
	AuthSAMLRelink Cap = "auth.saml_relink"
	AuthOAuthToken Cap = "auth.oauth_token"
	GroupsList     Cap = "groups.list"
	GuestResend    Cap = "guest.resend"
	// TagsList is GET /tags: the list a staff member picks a tag from. It is not
	// ticket.tags, whose staff cell is the object check (a ticket in reach); this
	// route has no ticket.
	TagsList Cap = "tags.list"
	// AdminAudit is GET /admin/audit, and AdminOtherSession the administration
	// routes that have no machine door and no row of their own: admin.other says
	// yes to an administrator, which a session-only route must not.
	AdminAudit        Cap = "admin.audit"
	AdminOtherSession Cap = "admin.other.session"
)
