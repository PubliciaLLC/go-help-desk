package server

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

func (s *Server) authRouter() *chi.Mux {
	r := chi.NewRouter()

	// Throttling lives in the handlers rather than here: the key differs per
	// endpoint (account for login and MFA, address for signup) and two of the
	// three are only known after the body is parsed.
	r.Post("/local/login", s.handleLocalLogin)
	r.Post("/local/logout", s.handleLogout)
	// An API key reaches this too — APIKeyAuth sets MFAPassed, so the handler's
	// "requires a session that already passed the password" is not what the
	// routing enforces. Each wrong code spends the durable per-user MFA budget,
	// so a leaked key could re-lock the account every fifteen minutes and the
	// owner would never get in.
	r.With(authmw.DenyMachineCredentials).Post("/local/mfa/verify", s.handleMFAVerify)
	// The passkey half of the same gate. Both re-issue the session with
	// MFAPassed true on success, so nothing downstream learns a new idea.
	r.With(authmw.DenyMachineCredentials, s.requirePasskeys).Post("/local/passkey/start", s.handlePasskeyLoginStart)
	r.With(authmw.DenyMachineCredentials, s.requirePasskeys).Post("/local/passkey/finish", s.handlePasskeyLoginFinish)

	r.Post("/oauth/token", s.handleOAuthToken)
	r.Get("/providers", s.handleAuthProviders)

	// SAML routes are always registered; each handler returns 503 when not configured.
	r.Get("/saml/login", s.handleSAMLLogin)

	r.Get("/oidc/login", s.handleOIDCLogin)
	r.Post("/saml/acs", s.handleSAMLACS)
	r.Post("/saml/slo", s.handleSAMLSLO)
	r.Get("/saml/metadata", s.handleSAMLMetadata)
	r.Get("/saml/complete", s.handleSAMLComplete)
	// Confirms a new NameID for an administrator who has a password, once the
	// browser has signed in locally as that administrator (the ordinary form,
	// its second step and its budgets). Session only; takes no body; the one
	// door that completes a relink.
	r.With(authmw.DenyMachineCredentials, authmw.RequireMFA).Post("/saml/relink", s.handleSAMLRelink)

	r.Get("/oidc/callback", s.handleOIDCCallback)

	// Self-service signup (enabled/disabled via admin settings).
	r.Get("/signup/status", s.handleSignupStatus)
	r.Post("/signup", s.handleSignup)
	r.Get("/verify-email", s.handleLookupVerification)
	r.Post("/verify-email", s.handleVerifyEmail)

	// Forgot password (#451). Both public: the person cannot sign in.
	r.Post("/forgot-password", s.handleForgotPassword)
	r.Post("/reset-password", s.handleResetPassword)

	return r
}

func (s *Server) ticketRouter() *chi.Mux {
	r := chi.NewRouter()
	r.Use(authmw.RequireRole(user.RoleAdmin, user.RoleStaff, user.RoleUser))
	r.Use(authmw.RequireMFA)
	r.Use(authmw.RequireResource(auth.ResourceTickets))
	// Who is asking, worked out once: requireTicketAccess and every handler below
	// read it. After the checks that can refuse the request, so a refusal pays
	// nothing for it.
	r.Use(authmw.BuildViewer(s.buildViewer))

	r.Get("/", s.handleListTickets)
	r.Post("/", s.handleCreateTicket)
	// /tickets/fields must be registered before /{id} to avoid ambiguity
	r.Get("/fields", s.handleResolveFieldsForCTI)
	// Everything addressing a specific ticket goes through requireTicketAccess.
	// Applying it per handler is what failed: at 1.1.1 the check was inline in
	// handleGetTicket and handleListStatusHistory and nowhere else, so PATCH,
	// the reply thread, links and tags on a ticket you could not read were all
	// open. As a subtree middleware a new route cannot forget it.
	r.Route("/{id}", func(r chi.Router) {
		r.Use(s.requireTicketAccess)

		r.Get("/", s.handleGetTicket)
		r.Patch("/", s.handleUpdateTicket)
		// Who the ticket is for (#857): staff and administrators; the capability
		// is the handler's, and a machine credential needs tickets:write.
		r.Put("/requester", s.handleChangeRequester)

		r.Post("/replies", s.handleAddReply)
		r.Get("/replies", s.handleListReplies)

		r.Post("/resolve", s.handleResolveTicket)
		r.Post("/close", s.handleCloseTicket)
		// Closed is terminal unless closed_reopen_policy lets the caller's
		// role (#349); the service decides, on the locked row.
		r.Post("/reopen", s.handleReopenTicket)
		// The way forward from a Closed ticket in every mode (#349), for staff
		// and admin and for a ticket's own requester. Who may is the service's
		// rule, not a middleware's here.
		r.Post("/follow-up", s.handleCreateFollowUp)

		// Links are staff data on every surface (1.3.0, DE-2): the page never
		// showed a requester the linked tickets, and the ids of tickets they
		// cannot open said staff had tied theirs to others. Staff and
		// administrators only; the ticket-access check above still answers
		// first, so a ticket out of reach is a 404 for a requester too.
		r.Group(func(r chi.Router) {
			r.Use(authmw.RequireRole(user.RoleAdmin, user.RoleStaff))
			r.Post("/links", s.handleAddLink)
			r.Delete("/links/{targetId}/{linkType}", s.handleRemoveLink)
			r.Get("/links", s.handleListLinks)
		})

		// The status timeline and the audit feed are history, which a requester
		// does not get (Erik, 2026-10-15: requesters see the current state of
		// the ticket and its conversation, not its history). Staff and
		// administrators only, like tags and followers; the ticket-access check
		// above still answers first, so a ticket out of reach is a 404.
		r.Group(func(r chi.Router) {
			r.Use(authmw.RequireRole(user.RoleAdmin, user.RoleStaff))
			r.Get("/history", s.handleListStatusHistory)
			r.Get("/audit", s.handleListTicketAudit)
		})

		// Tags are how staff mark a ticket for other staff — "fraud-suspect",
		// "legal-hold", "difficult-customer". DESIGN.md gives them to Staff and
		// says nothing about them in the User row. Ungated, the reporting user
		// saw the classification written about them, could delete it, and could
		// add tags of their own to the global list.
		r.Group(func(r chi.Router) {
			r.Use(authmw.RequireRole(user.RoleAdmin, user.RoleStaff))
			r.Get("/tags", s.handleListTicketTags)
			r.Post("/tags", s.handleAddTicketTag)
			r.Delete("/tags/{tagId}", s.handleRemoveTicketTag)
		})

		// Followers (#441). Staff and admin only. Following, and choosing who
		// follows, is a person's act, so a machine credential may read the
		// list but not change who follows.
		r.Group(func(r chi.Router) {
			r.Use(authmw.RequireRole(user.RoleAdmin, user.RoleStaff))
			r.Get("/followers", s.handleListFollowers)
			r.With(authmw.DenyMachineCredentials).Put("/follow", s.handleFollowTicket)
			r.With(authmw.DenyMachineCredentials).Delete("/follow", s.handleUnfollowTicket)
			// Adding and removing somebody else (#695): the same people-only rule.
			r.With(authmw.DenyMachineCredentials).Put("/followers/{userId}", s.handleAddFollower)
			r.With(authmw.DenyMachineCredentials).Delete("/followers/{userId}", s.handleRemoveFollower)
		})

		// Canned responses are for staff/admin composing replies, not the
		// reporting user.
		r.With(authmw.RequireRole(user.RoleAdmin, user.RoleStaff)).
			Get("/canned-responses", s.handleListTicketCannedResponses)

		// Copy recipients (WP-11, design §4 routes 1 to 3). The list is open to a
		// machine credential with tickets:read, and the writes are session only.
		r.Get("/ccs", s.handleListCCs)
		r.With(authmw.DenyMachineCredentials).Post("/ccs", s.handleAddCCs)
		r.With(authmw.DenyMachineCredentials).Delete("/ccs/{ccId}", s.handleRemoveCC)

		r.Get("/attachments", s.handleListAttachments)
		r.Post("/attachments", s.handleUploadAttachment)
		r.Get("/attachments/{attachId}", s.handleDownloadAttachment)

		// Asking a third party about a file again costs the operator's API
		// allowance, which is why the lazy lookup on the list above is staff
		// only. A control that spends it is the same decision, so it is gated
		// the same way.
		// Session only (C-18): the lookup is a person's decision to spend that
		// allowance, not something a key at tickets:write should be able to
		// loop.
		r.With(authmw.RequireRole(user.RoleAdmin, user.RoleStaff), authmw.DenyMachineCredentials).
			Post("/attachments/{attachId}/reputation", s.handleRecheckAttachmentReputation)

		r.Get("/custom-fields", s.handleListTicketCustomFields)
		r.Put("/custom-fields", s.handlePutTicketCustomFields)
	})

	return r
}

// connectRouter is the consent page's three routes, mounted at /api/v1/connect
// . The handle is in the body of each, never in a path.
//
// Request and deny are public in the router's terms: an error request is read,
// and a request cancelled, by whoever holds the browser's binding cookie, with
// no sign-in. Their handlers refuse a key or an OAuth client themselves (a
// middleware that refused a machine and let an absent actor through would be the
// only one of its kind), and a pending request is shown to a full session only.
// Approve makes a credential that outlives the session, so it is session-only
// and asks for a fresh proof, like every route that does.
func (s *Server) connectRouter() *chi.Mux {
	r := chi.NewRouter()
	r.Post("/request", s.handleConnectRequest)
	r.Post("/deny", s.handleConnectDeny)
	r.With(
		authmw.RequireRole(user.RoleAdmin, user.RoleStaff, user.RoleUser),
		authmw.DenyMachineCredentials,
		authmw.RequireMFA,
		authmw.RequirePasswordCurrent,
		authmw.RequireRecentAuth(time.Now),
	).Post("/approve", s.handleConnectApprove)
	return r
}

func (s *Server) adminRouter() *chi.Mux {
	r := chi.NewRouter()
	r.Use(authmw.RequireRole(user.RoleAdmin))
	r.Use(authmw.RequireMFA)

	// Who may call each route, and which ones ask for a fresh proof (C-02), is
	// written once, in routePolicy (route_policy_test.go), and a test fails when
	// a route and its row disagree. "always" rows carry RequireRecentAuth here, or
	// RequireLocalProof where they clear single sign-on links; the "conditional"
	// ones ask in their handler, for the bodies that need it.
	//
	// Keys can't write users (Erik, 2026-10-16). An API key or OAuth client may
	// only READ users; every write needs a signed-in administrator. A key that
	// could write a user could make itself a person: set a password and sign in
	// as them, promote a requester it knows the password of, re-address an
	// account so a reset link comes to it, and from that session mint
	// credentials that outlive the key. Closing those one field at a time left
	// a door open each time, so the rule is the route, not the field. Group
	// membership and scope writes are user writes too: they grant ticket
	// visibility to users.
	r.Route("/users", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceUsers))
		r.Get("/", s.handleListUsers)
		r.With(authmw.DenyMachineCredentials, authmw.RequireRecentAuth(time.Now)).Post("/", s.handleCreateUser)
		// CSV import (#876). Preview writes nothing, but says which addresses have
		// accounts, and asking for the proof there means confirm is not refused
		// right after a long look at the preview.
		r.With(authmw.DenyMachineCredentials, authmw.RequireRecentAuth(time.Now)).Post("/import/preview", s.handleImportPreview)
		r.With(authmw.DenyMachineCredentials, authmw.RequireRecentAuth(time.Now)).Post("/import", s.handleImportConfirm)
		r.Get("/{id}", s.handleGetUser)
		// Step-up here is conditional: handleUpdateUser asks for it when the
		// body changes a role, an address, a second factor or re-enables.
		r.With(authmw.DenyMachineCredentials).Patch("/{id}", s.handleUpdateUser)
		r.With(authmw.DenyMachineCredentials).Delete("/{id}", s.handleDeleteUser)
		r.With(authmw.DenyMachineCredentials, authmw.RequireRecentAuth(time.Now)).Post("/{id}/password", s.handleAdminResetPassword)
		// One passkey at a time (#615). Not behind requirePasskeys: neither
		// uses the ceremony service, and cleanup must work while passkeys are off.
		// The list names a person's authenticators, which is not an
		// integration's business, so it is session only like the delete.
		r.With(authmw.DenyMachineCredentials).Get("/{id}/passkeys", s.handleAdminListPasskeys)
		r.With(authmw.DenyMachineCredentials, authmw.RequireRecentAuth(time.Now)).Delete("/{id}/passkeys/{credId}", s.handleAdminDeletePasskey)
		// The way out of an account bound to the wrong identity or provider: clears
		// its SAML and OIDC subjects so the next sign-in links it again. Session
		// only, with a local proof every time; audited.
		r.With(authmw.DenyMachineCredentials, authmw.RequireLocalProof(time.Now)).Delete("/{id}/sso-binding", s.handleAdminClearSSOBinding)
		// Exempts an administrator from the allowed-domain list, or ends it.
		// Session only, with a fresh proof, never on your own account; audited.
		r.With(authmw.DenyMachineCredentials, authmw.RequireRecentAuth(time.Now)).Put("/{id}/domain-exemption", s.handleAdminSetDomainExemption)
		// A person's connected apps. Session only, like the org-wide view
		// below. The deletes only take access away, so they never ask for a
		// fresh proof (owner decision, 2026-12-31); each is audited.
		r.With(authmw.DenyMachineCredentials).Get("/{id}/connections", s.handleListUserConnections)
		r.With(authmw.DenyMachineCredentials).Delete("/{id}/connections", s.handleDeleteUserConnections)
		r.With(authmw.DenyMachineCredentials).Delete("/{id}/connections/{grantId}", s.handleDeleteUserConnection)
	})

	// Every MCP connection there is. Session only: a key that could list them
	// would map who has connected what, and one that could end them could end
	// connections its own operator relies on. The deletes never ask for a fresh
	// proof, like the ones above.
	r.With(authmw.DenyMachineCredentials).Get("/connections", s.handleListAllConnections)
	r.With(authmw.DenyMachineCredentials).Delete("/connections", s.handleDeleteAllConnections)

	// The admin-wide audit view (#129). Administrators only (Erik, 2026-11-03):
	// staff read the history of a ticket they can see, not the whole log. It
	// was open to staff, narrowed to ticket entries in their scope (#331).
	// A signed-in session needs no scope; a machine credential needs audit:read
	// (#362), not tickets:read: for an admin's key the view covers every
	// entity, MFA and password resets included.
	r.With(authmw.RequireResource(auth.ResourceAudit)).Get("/audit", s.handleListAdminAudit)

	r.Route("/groups", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceGroups))
		r.Get("/", s.handleListGroups)
		r.Post("/", s.handleCreateGroup)
		r.Get("/{id}", s.handleGetGroup)
		r.Patch("/{id}", s.handleUpdateGroup)
		r.Delete("/{id}", s.handleDeleteGroup)
		r.Get("/{id}/members", s.handleListGroupMembers)
		r.With(authmw.DenyMachineCredentials).Post("/{id}/members", s.handleAddGroupMember)
		r.With(authmw.DenyMachineCredentials).Delete("/{id}/members/{userId}", s.handleRemoveGroupMember)
		r.With(authmw.DenyMachineCredentials).Post("/{id}/scopes", s.handleAddGroupScope)
		r.With(authmw.DenyMachineCredentials).Delete("/{id}/scopes", s.handleRemoveGroupScope)
		r.Get("/{id}/scopes", s.handleListGroupScopes)
	})

	r.Route("/categories", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceCategories))
		r.Get("/", s.handleListCategories)
		r.Post("/", s.handleCreateCategory)
		r.Get("/{id}", s.handleGetCategory)
		r.Patch("/{id}", s.handleUpdateCategory)
		r.Delete("/{id}", s.handleDeleteCategory)

		// CTI-level group scope (read-only from CTI perspective; mutations use /admin/groups/{id}/scopes)
		r.Get("/{id}/groups", s.handleListGroupsForCategory)

		// Category-level custom field assignments
		r.Get("/{id}/fields", s.handleListAssignments)
		r.Post("/{id}/fields", s.handleCreateAssignment)
		r.Patch("/{id}/fields/{assignmentId}", s.handleUpdateAssignment)
		r.Delete("/{id}/fields/{assignmentId}", s.handleDeleteAssignment)

		r.Get("/{id}/types", s.handleListTypes)
		r.Post("/{id}/types", s.handleCreateType)
		r.Patch("/{id}/types/{typeId}", s.handleUpdateType)
		r.Delete("/{id}/types/{typeId}", s.handleDeleteType)

		// Type-level group scope
		r.Get("/{id}/types/{typeId}/groups", s.handleListGroupsForType)

		// Type-level custom field assignments
		r.Get("/{id}/types/{typeId}/fields", s.handleListAssignments)
		r.Post("/{id}/types/{typeId}/fields", s.handleCreateAssignment)
		r.Patch("/{id}/types/{typeId}/fields/{assignmentId}", s.handleUpdateAssignment)
		r.Delete("/{id}/types/{typeId}/fields/{assignmentId}", s.handleDeleteAssignment)

		r.Get("/{id}/types/{typeId}/items", s.handleListItems)
		r.Post("/{id}/types/{typeId}/items", s.handleCreateItem)
		r.Patch("/{id}/types/{typeId}/items/{itemId}", s.handleUpdateItem)
		r.Delete("/{id}/types/{typeId}/items/{itemId}", s.handleDeleteItem)

		// Item-level custom field assignments
		r.Get("/{id}/types/{typeId}/items/{itemId}/fields", s.handleListAssignments)
		r.Post("/{id}/types/{typeId}/items/{itemId}/fields", s.handleCreateAssignment)
		r.Patch("/{id}/types/{typeId}/items/{itemId}/fields/{assignmentId}", s.handleUpdateAssignment)
		r.Delete("/{id}/types/{typeId}/items/{itemId}/fields/{assignmentId}", s.handleDeleteAssignment)
	})

	r.Route("/custom-fields", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceCategories))
		r.Get("/", s.handleListFieldDefs)
		r.Post("/", s.handleCreateFieldDef)
		r.Patch("/{id}", s.handleUpdateFieldDef)

		// Browser session only (Erik, 2026-11-05): the three calls the Custom
		// Fields page added. /usage is the same rule by default, not a separate
		// ruling. The routes above are machine-callable by decision, and
		// routePolicy says which is which.
		r.With(authmw.DenyMachineCredentials).Put("/order", s.handleReorderFieldDefs)
		r.With(authmw.DenyMachineCredentials).Get("/{id}/assignments", s.handleListFieldPlacements)
		r.With(authmw.DenyMachineCredentials).Get("/{id}/usage", s.handleFieldDefUsage)
	})

	r.Route("/sla/policies", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceSLA))
		r.Get("/", s.handleListSLAPolicies)
		r.Post("/", s.handleCreateSLAPolicy)
		r.Patch("/{id}", s.handleUpdateSLAPolicy)
		r.Delete("/{id}", s.handleDeleteSLAPolicy)
	})

	r.Route("/statuses", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceSettings))
		// handleListStatuses and statusWithCount serve this mount and /statuses,
		// and count by who is asking.
		r.Use(authmw.BuildViewer(s.buildViewer))
		r.Get("/", s.handleListStatuses)
		// The ticket workflow is instance configuration, and no key writes
		// configuration (C-04, R-4): reading stays at settings:read.
		r.With(authmw.DenyMachineCredentials).Post("/", s.handleCreateStatus)
		r.With(authmw.DenyMachineCredentials).Patch("/{id}", s.handleUpdateStatus)
		r.With(authmw.DenyMachineCredentials).Delete("/{id}", s.handleDeleteStatus)
	})

	// Admin-only, and deliberately not on the public /api/v1/site payload:
	// telling anonymous visitors that this instance signs sessions with a
	// publicly known key is an invitation, not a warning.
	// Discloses which secrets are still at their insecure defaults, which is
	// exactly the reconnaissance an unscoped credential should not get.
	r.Group(func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceSettings))
		r.Get("/security-warnings", s.handleGetSecurityWarnings)
	})

	// What the post-upgrade wizard shows beside its settings. Admin-only like
	// the rest of this router; the count is not secret but nobody else needs it.
	r.Group(func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceSettings))
		r.Get("/post-upgrade", s.handlePostUpgrade)
	})

	r.Route("/settings", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceSettings))
		r.Get("/", s.handleGetSettings)
		// Which keys ask for a fresh proof and which the server keeps: what the
		// settings page reads to draw its locks (C-04). Reading, like the dump.
		r.Get("/policy", s.handleGetSettingsPolicy)
		// No setting is machine-writable (C-04): the logo and the icon are
		// instance appearance, and the logo upload writes site_logo_url, which
		// the server keeps. The handler refuses a machine itself as well.
		r.With(authmw.DenyMachineCredentials).Patch("/", s.handleUpdateSettings)
		r.With(authmw.DenyMachineCredentials).Post("/logo", s.handleUploadLogo)
		r.With(authmw.DenyMachineCredentials).Delete("/logo", s.handleDeleteLogo)
		// The site icon (#708): beside the logo, under the same resource.
		r.Get("/icon", s.handleGetSiteIcon)
		r.With(authmw.DenyMachineCredentials).Post("/icon", s.handleUploadSiteIcon)
		r.With(authmw.DenyMachineCredentials).Patch("/icon", s.handleUpdateSiteIcon)
		r.With(authmw.DenyMachineCredentials).Delete("/icon", s.handleDeleteSiteIcon)
	})

	// Repointing the identity provider is a route to an administrator session:
	// aim SAML or OIDC at an IdP you control, assert a federated
	// administrator's subject, and the login succeeds at their role. The
	// subject is the trust anchor, so it has to stay out of reach of a
	// credential.
	r.Route("/saml", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceSettings))
		// Reads and writes are both session only. The read is refused to a key
		// too: the handler blanks the secrets, but the identity provider's
		// address and metadata are a map of the sign-in an attacker would want.
		// Changing it is the takeover.
		r.With(authmw.DenyMachineCredentials).Get("/", s.handleGetSAMLConfig)
		r.With(authmw.DenyMachineCredentials, authmw.RequireRecentAuth(time.Now)).Put("/", s.handleSaveSAMLConfig)
		// Unlinks everybody at a provider that is no longer used. Asks for a proof
		// every time, given here (RequireLocalProof); audited.
		r.With(authmw.DenyMachineCredentials, authmw.RequireLocalProof(time.Now)).Delete("/links", s.handleClearSAMLLinks)
	})

	r.Route("/oidc", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceSettings))
		r.With(authmw.DenyMachineCredentials).Get("/", s.handleGetOIDCConfig)
		r.With(authmw.DenyMachineCredentials, authmw.RequireRecentAuth(time.Now)).Put("/", s.handleSaveOIDCConfig)
		r.With(authmw.DenyMachineCredentials, authmw.RequireLocalProof(time.Now)).Delete("/links", s.handleClearOIDCLinks)
	})

	r.Route("/plugins", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourcePlugins))
		r.Get("/", s.handleListPlugins)
		// Installing is a standing change to what the server runs. Enabling and
		// removing stay machine-writable for now (R-16, the owner's call).
		r.With(authmw.DenyMachineCredentials).Post("/", s.handleInstallPlugin)
		r.Patch("/{id}", s.handleUpdatePlugin)
		r.Delete("/{id}", s.handleUninstallPlugin)
	})

	// The scope catalogue, for the admin UI's picker. Behind credentials:read
	// because it is only useful to something issuing credentials.
	r.Group(func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceCredentials))
		r.Get("/scopes", s.handleListScopes)
	})

	r.Route("/api-keys", func(r chi.Router) {
		credentials := authmw.RequireResource(auth.ResourceCredentials)
		r.With(credentials).Get("/", s.handleListAPIKeys)
		// Keys can't make keys (Erik, 2026-10-16): only a signed-in person
		// creates an API key. A key that could would mint a successor before
		// it expired, and that one another, so the lifetime limit would mean
		// nothing and revoking the first would remove none of the rest. Listing
		// and revoking stay open to a key. An OAuth client never gets this far:
		// it is staff, and the role check above has already refused it.
		r.With(credentials, authmw.DenyMachineCredentials, authmw.RequireRecentAuth(time.Now)).Post("/", s.handleCreateAPIKey)
		// An administrator's key can always revoke itself, whatever scopes it
		// holds (S-14): a leaked key must not need the very scope an
		// administrator may have withheld in order to be switched off. Any
		// other id still needs credentials:write. A staff key never gets here:
		// the admin router has already refused its role.
		r.With(authmw.RequireResourceUnlessOwnKey(auth.ResourceCredentials, "id")).Delete("/{id}", s.handleDeleteAPIKey)
	})

	r.Route("/oauth-clients", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceCredentials))
		r.Get("/", s.handleListOAuthClients)
		// An OAuth client is a credential like an API key: keys can't make
		// keys (Erik, 2026-10-16). A client made by a leaked key would outlive
		// it. Listing stays open. Rotating a secret mints a new one,
		// so it is closed to a key for the same reason; these two are the only
		// paths that make a secret.
		r.With(authmw.DenyMachineCredentials, authmw.RequireRecentAuth(time.Now)).Post("/", s.handleCreateOAuthClient)
		r.With(authmw.DenyMachineCredentials, authmw.RequireRecentAuth(time.Now)).Post("/{id}/rotate-secret", s.handleRotateOAuthClientSecret)
		// Deleting a client is a person's act (C-07): the client is the thing
		// a machine authenticates with, and the one that deletes it should not
		// be it.
		r.With(authmw.DenyMachineCredentials).Delete("/{id}", s.handleDeleteOAuthClient)
	})

	r.Route("/webhooks", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceWebhooks))
		r.Get("/", s.handleListWebhooks)
		// What a message layout may hold, and each format's defaults (#697).
		r.Get("/message-fields", s.handleListMessageFields)
		// A webhook is a standing channel out of the instance, so making and
		// repointing one is a person's act (B2): a key lists, reads the
		// deliveries, redelivers and deletes. The handlers refuse a machine as
		// well. Editing asks for a fresh proof in the handler, only when the
		// address changes or a switched-off hook is turned back on.
		r.With(authmw.DenyMachineCredentials, authmw.RequireRecentAuth(time.Now)).Post("/", s.handleCreateWebhook)
		r.With(authmw.DenyMachineCredentials).Patch("/{id}", s.handleUpdateWebhook)
		r.Delete("/{id}", s.handleDeleteWebhook)
		// A hook whose key died is paused; only a person lifts that (#450), and
		// lifting it re-aims nothing but does re-open the channel, so it asks
		// for a fresh proof. Turning a switched-off hook on through PATCH
		// re-opens a channel the same way and asks the same (in the handler).
		r.With(authmw.DenyMachineCredentials, authmw.RequireRecentAuth(time.Now)).Post("/{id}/reapprove", s.handleReapproveWebhook)
		r.Get("/{id}/deliveries", s.handleListWebhookDeliveries)
		// A redelivery sends a ticket's content to the hook again, so the
		// credential must be able to read tickets as well as write webhooks.
		r.With(authmw.RequireScope(auth.Scope{Resource: auth.ResourceTickets, Action: auth.ActionRead})).
			Post("/{id}/deliveries/{delivery}/redeliver", s.handleRedeliverWebhook)
	})

	// The mail the server sends from the operator's domain (#158). Session-only:
	// a key that could edit the reset mail could point it at a link of its own.
	r.Route("/email-templates", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceSettings))
		r.Use(authmw.DenyMachineCredentials)
		r.Get("/", s.handleListEmailTemplates)
		r.Get("/{name}", s.handleGetEmailTemplate)
		r.With(authmw.RequireRecentAuth(time.Now)).Put("/{name}", s.handlePutEmailTemplate)
		r.Delete("/{name}", s.handleRevertEmailTemplate)
		r.Post("/{name}/preview", s.handlePreviewEmailTemplate)
		r.Post("/{name}/test", s.handleTestEmailTemplate)
	})

	// Sends the ticket mail that was given up on again, and the outgoing-mail
	// server and its switch (#872). A person's act, like the rest of the mail
	// settings: the saves and the test ask for a fresh proof, and the read does not.
	r.Route("/email", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceSettings))
		r.Use(authmw.DenyMachineCredentials)
		r.Post("/resend-failed", s.handleResendFailedEmail)
		r.Get("/smtp", s.handleGetSMTP)
		fresh := r.With(authmw.RequireRecentAuth(time.Now))
		fresh.Put("/smtp", s.handlePutSMTP)
		fresh.Delete("/smtp", s.handleDeleteSMTP)
		fresh.Put("/sending", s.handlePutSending)
		fresh.Post("/smtp/test", s.handleTestSMTP)
	})

	r.Route("/tags", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceTags))
		r.Get("/", s.handleAdminListTags)
		r.Post("/", s.handleAdminCreateTag)
		r.Delete("/{id}", s.handleAdminDeleteTag)
		r.Post("/{id}/restore", s.handleAdminRestoreTag)
	})

	r.Route("/canned-responses", func(r chi.Router) {
		r.Use(authmw.RequireResource(auth.ResourceCannedResponses))
		r.Get("/", s.handleAdminListCannedResponses)
		r.Post("/", s.handleAdminCreateCannedResponse)
		r.Patch("/{id}", s.handleAdminUpdateCannedResponse)
		r.Delete("/{id}", s.handleAdminDeleteCannedResponse)
	})

	return r
}

// groupsRouter exposes a read-only view of groups to all authenticated staff
// and admins — needed when assigning tickets in the UI.
func (s *Server) groupsRouter() *chi.Mux {
	r := chi.NewRouter()
	r.Use(authmw.RequireRole(user.RoleAdmin, user.RoleStaff))
	r.Use(authmw.RequireMFA)
	r.Use(authmw.RequireResource(auth.ResourceGroups))

	r.Get("/", s.handleListGroups)

	return r
}

func (s *Server) meRouter() *chi.Mux {
	r := chi.NewRouter()
	r.Use(authmw.RequireRole(user.RoleAdmin, user.RoleStaff, user.RoleUser))

	// Everything that changes how this account authenticates is refused to API
	// keys and OAuth clients. A credential acts at its owner's identity, so
	// without this a leaked key was account takeover rather than the access it
	// was issued for: change the password, re-enroll MFA against the attacker's
	// authenticator, and the owner is locked out by a credential they created
	// for a cron job. Scopes cannot help — the narrowest key still belongs to
	// its owner.
	r.Group(func(r chi.Router) {
		r.Use(authmw.DenyMachineCredentials)

		// MFA enrollment stays outside RequireMFA — otherwise a user compelled
		// to enroll cannot complete enrollment.
		// POST, not GET: it mints and stages a secret. As a GET it was
		// reachable by top-level navigation from any site — the session cookie
		// is SameSite=Lax — so a single link could start enrolment for a
		// logged-in victim.
		//
		// RequirePasswordCurrent on all of them: a session that owes the
		// password change the console's unlock command imposed (#497) may do
		// that and nothing else, enrolment included. The change itself is
		// reachable without MFA (below), so this cannot strand anyone.
		r.Group(func(r chi.Router) {
			r.Use(authmw.RequirePasswordCurrent)
			r.With(authmw.RequireRecentAuth(time.Now)).Post("/mfa/enroll", s.handleMFAEnrollStart)
			r.With(authmw.RequireRecentAuth(time.Now)).Post("/mfa/enroll/confirm", s.handleMFAEnrollConfirm)

			// Passkeys sit beside TOTP enrolment and inherit both placements
			// deliberately: refused to machine credentials, because a key must
			// not be able to add a way of becoming its owner; and outside
			// RequireMFA, because somebody compelled to enrol has to be able to
			// finish. The second is what lets a sole administrator with no
			// working factor recover alone, pinned by
			// TestSoleAdministrator_CanSelfRecoverWithNoSecondFactor.
			//
			// All but delete answer 503 while passkeys are unavailable (#494).
			// Delete never touches the ceremony service, and a person should be
			// able to remove a key from an account whatever BASE_URL is.
			//
			// Adding, replacing or removing a factor asks for a fresh proof
			// (C-02): RequireRecentAuth sits here, outside RequireMFA, so that
			// somebody who has just proved their password (which sets the
			// proof) can still finish enrolling. Enrolling never refreshes the
			// proof it was admitted on, or a stale session could enrol a
			// factor, verify with it, and come out looking fresh.
			r.With(s.requirePasskeys).Get("/passkeys", s.handleListPasskeys)
			r.With(s.requirePasskeys, authmw.RequireRecentAuth(time.Now)).Post("/passkeys/register/start", s.handlePasskeyRegisterStart)
			r.With(s.requirePasskeys, authmw.RequireRecentAuth(time.Now)).Post("/passkeys/register/finish", s.handlePasskeyRegisterFinish)
			r.With(authmw.RequireRecentAuth(time.Now)).Delete("/passkeys/{id}", s.handleDeletePasskey)
		})

		r.With(authmw.RequireMFAOrPasswordChange).Patch("/password", s.handleChangePassword)

		r.Group(func(r chi.Router) {
			r.Use(authmw.RequireMFA)
			// Staff only: a requester account is never sent staff mail. Refused
			// to machine credentials with the rest of this group; a key has no
			// inbox of its own to choose for.
			r.With(authmw.RequireRole(user.RoleAdmin, user.RoleStaff)).
				Patch("/email-preferences", s.handleUpdateEmailPreferences)
			// Every role, requesters included (#709): how the page looks is
			// nobody's business but the person's. Refused to machine
			// credentials with the rest of this group; a key has no screen.
			r.Patch("/appearance", s.handleUpdateAppearance)
			// Prove who you are again (C-02). Session only and behind
			// RequireMFA: a half-signed-in session finishes signing in first.
			r.Post("/reauth", s.handleReauth)
			// Sign out everywhere: ends every session of this account,
			// this one included, and leaves API keys alone. No step-up: a
			// session that cannot prove itself must still be able to leave.
			r.Post("/sessions/revoke", s.handleRevokeMySessions)
			// The cleanup screen's end (S1). RequireMFA admits a restricted
			// session (it has MFAPassed; it lacks a factor proof, which is what
			// the gate is for), and refuses a half-signed-in one. No RecentAuth:
			// a session that cannot prove itself must still be able to clean up.
			r.Post("/sessions/end-unverified", s.handleEndUnverifiedSessions)
		})
	})

	// Self-service API keys (#450). Refused to machine credentials, as the
	// routes above are and for a stronger reason: a key that could mint keys
	// outlives its own revocation. RequireMFA because a half-signed-in session
	// must not be able to mint a long-lived credential. A requester cannot
	// create a key, but may list and revoke any that is left to them (a key
	// made before the owner's role became requester, or by an administrator
	// for them): listing and revoking only ever remove access. Whether staff
	// may create is decided by the setting inside the handler.
	r.Group(func(r chi.Router) {
		r.Use(authmw.DenyMachineCredentials)
		r.Use(authmw.RequireMFA)
		r.Get("/api-keys", s.handleListMyAPIKeys)
		r.Delete("/api-keys/{id}", s.handleDeleteMyAPIKey)
		// A copy's old link, traded for its ticket (WP-19, design §2.3). Session
		// only, behind RequireMFA, and not on the cleanup allow-list: a restricted
		// session is refused before the handler reads the token.
		r.Post("/cc-link", s.handleMeCCLink)
		// Connected apps: the person's own MCP connections. Session only for
		// the reason the keys above are: an integration that could end connections
		// could end the one it is running as. Not behind the switch: disconnecting
		// works while connections are off.
		r.Get("/connections", s.handleListMyConnections)
		r.Delete("/connections", s.handleDeleteMyConnections)
		r.Delete("/connections/{id}", s.handleDeleteMyConnection)
		r.With(authmw.RequireRole(user.RoleAdmin, user.RoleStaff)).Get("/api-keys/scopes", s.handleListMyAPIKeyScopes)
		r.With(authmw.RequireRole(user.RoleAdmin, user.RoleStaff), authmw.RequireRecentAuth(time.Now)).
			Post("/api-keys", s.handleCreateMyAPIKey)
	})

	// Reading your own identity is left to machine credentials: an integration
	// legitimately needs to know who it is acting as, and this discloses
	// nothing it could not already infer.
	r.Group(func(r chi.Router) {
		r.Use(authmw.RequireMFA)
		// No BuildViewer: nothing here reads a viewer (meView keeps levelsOf), and
		// the SPA calls this on every load, so an install would cost a settings
		// read for nothing.
		r.Get("/", s.handleGetMe)
	})

	return r
}

// guestRouter is the whole surface a per-ticket token reaches.
//
// Mounted at /api/v1/guest, outside ticketRouter. Submission and re-request are
// public and throttled; the token routes require a token, which the middleware
// resolves to exactly one ticket. There is no id parameter anywhere below, so
// there is nothing for a guest to change in order to reach a different ticket.
// The guest position gates all of it (#424). Off answers 404 everywhere rather
// than advertising routes it will not serve, suspending links already issued. In
// "Copy recipients only" submission is still closed, and a copy's link to an
// account holder's ticket works.
func (s *Server) guestRouter() *chi.Mux {
	r := chi.NewRouter()

	// The door is fixed for the whole group, first: whatever credential header a
	// request carries, nothing here acts as that credential.
	r.Use(authmw.WithProvenanceVia(audit.ViaGuest))

	// Public, gated on the instance setting inside the handler so that an
	// instance with guest submission off answers 404 rather than advertising a
	// route it will not serve.
	r.Post("/tickets", s.handleGuestCreateTicket)
	// The one public route that builds a viewer: the guest form's. Whatever
	// credential the request carries, it is answered as the guest form. The
	// handler builds it itself, after the 404 and the throttle.
	r.Get("/fields", s.handleGuestFields)
	r.Post("/resend", s.handleGuestResend)

	// Reading accepts a closed ticket: closing stops rotating the link, it
	// does not revoke it, so the last link sent reads the archive until it
	// expires (#349).
	r.Group(func(r chi.Router) {
		r.Use(authmw.GuestAuth(s.resolveGuestToken, s.guestLevels))
		r.Get("/ticket", s.handleGuestGetTicket)
		// Route 4 (WP-11): the copies the link may see.
		r.Get("/ccs", s.handleGuestListCCs)
	})
	// The one write that accepts a closed ticket (#349): a guest's follow-up. It
	// resolves for a READ and requires Closed itself (handleGuestFollowUp), so
	// it sits apart from the group below, whose rule is the opposite.
	r.Group(func(r chi.Router) {
		r.Use(authmw.GuestAuth(s.resolveGuestToken, s.guestLevels))
		r.Post("/follow-up", s.handleGuestFollowUp)
	})
	// A copy's "Remove me" (S10): a copy is still mailed about a reopen, so its
	// link must stop that on a Closed ticket. It resolves for a READ, as the
	// follow-up does, and RemoveCC allows a Closed ticket. A guest's remove of
	// its own rows is here too; the guest's add stays in the write group.
	r.Group(func(r chi.Router) {
		r.Use(authmw.GuestAuth(s.resolveGuestToken, s.guestLevels))
		r.Delete("/ccs/{ccId}", s.handleGuestRemoveCC)
	})
	// Every route that changes something resolves through the WRITE lookup,
	// which refuses a closed ticket with the same 404 as a link that never
	// existed. Grouped by middleware, like the tickets subtree, so a write
	// route added here cannot forget it: the rule is "a route in this group
	// writes", not a check each handler remembers (#349).
	r.Group(func(r chi.Router) {
		r.Use(authmw.GuestAuth(s.resolveGuestTokenForWrite, s.guestLevels))
		r.Post("/replies", s.handleGuestAddReply)
		r.Post("/attachments", s.handleGuestUploadAttachment)
		// A guest's copies (WP-11, route 5): the guest's own link adds. The remove
		// (route 6) is in the read group above, for the reason given there.
		r.Post("/ccs", s.handleGuestAddCC)
	})
	return r
}

// resolveGuestToken hashes and looks up a raw token, returning the id of the
// one ticket it names and the copy row a CC's own link belongs to (uuid.Nil for
// the guest's link), closed or not: for READ routes. A token that names nothing
// is found=false; any other error is a fault, which the middleware answers 500.
func (s *Server) resolveGuestToken(ctx context.Context, raw string) (string, uuid.UUID, bool, error) {
	l, err := s.tickets.GuestLinkForToken(ctx, raw)
	return guestLinkResult(l, err)
}

// resolveGuestTokenForWrite is resolveGuestToken for the routes that change
// something. A closed ticket is found=false here, as a bad token is, so the
// refusal is the generic 404 and does not reveal that the ticket exists.
func (s *Server) resolveGuestTokenForWrite(ctx context.Context, raw string) (string, uuid.UUID, bool, error) {
	l, err := s.tickets.GuestLinkForWrite(ctx, raw)
	return guestLinkResult(l, err)
}

// guestLinkResult is the resolver answer for one token lookup.
func guestLinkResult(l ticket.GuestLink, err error) (string, uuid.UUID, bool, error) {
	if errors.Is(err, ticket.ErrGuestTokenNotFound) {
		return "", uuid.Nil, false, nil
	}
	if err != nil {
		return "", uuid.Nil, false, fmt.Errorf("resolving guest token: %w", err)
	}
	return l.Ticket.ID.String(), l.CCID, true, nil
}
