---
title: Glossary
type: glossary
area: overview
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
unverified_terms:
  - "Restricted session (unverified)"
aliases: [glossary, terms]
---
# Glossary

The terms a rebuilder needs to read the rest of this notebook. Each term has a short definition, the
main place it lives in the code, the DESIGN.md section that specifies it, and the notes that treat it.
Link a term from another note with a glossary anchor wikilink, as in [[conventions#Citations]] for the
citation rules.

The code citations name a Go declaration at `verified_at`. The spec citations name a DESIGN.md heading by its
exact text. Where a word means something different in the code than in DESIGN.md, the entry says so under **Note**.

An entry marked **unverified** could not be found in the code or in DESIGN.md at `verified_at`.

## A

### Administrator

The `admin` role. An administrator is a staff member with the admin persona and with the routes that only
administrators may call. The system refuses to disable, demote or delete the only active administrator (`ErrLastAdmin`,
enforced by the `*UnlessLastAdmin` store statements). A settings change that would leave every active administrator
unable to sign in is refused by the SSO guard (`user.ErrWouldOrphanInstance`).
Code: (src: backend/internal/domain/user/user.go#RoleAdmin), (src: backend/internal/domain/user/service.go#ErrLastAdmin). Specified in (spec: DESIGN.md, section "Users & Roles")
and (spec: DESIGN.md, section "User Management (Admin)").
See [[personas-and-roles]], [[users-and-user-management]], [[capability-table]], [[glossary#Role]].

### API key

A secret a person creates to call the REST API as themselves. The server keeps only a hash of the key
(`HashToken`). A key acts with no more rights than its owner's role allows (`KeyCeiling`). A person may hold
at most 25 keys (`MaxKeysPerAccount`).
Code: (src: backend/internal/domain/auth/apikey.go#APIKey), (src: backend/internal/domain/auth/apikey.go#HashToken),
(src: backend/internal/domain/auth/apikey.go#MaxKeysPerAccount), (src: backend/internal/domain/auth/scope.go#KeyCeiling).
Specified in (spec: DESIGN.md, section "Credential Scopes").
See [[api-keys]], [[credential-lifecycle]], [[auth-methods-and-scopes]], [[glossary#Machine credential]].

### At-risk

The SLA state of a target that has used 80% of its allowed time and has not yet been reached. The event
`sla.at_risk` is announced only when the crossing is fresh, meaning within 15 minutes of the 80% line
(`AlertFreshness`).
Code: (src: backend/internal/domain/sla/crossing.go#AlertFreshness), (src: backend/internal/domain/sla/crossing.go#crossingsOf), (src: backend/internal/domain/sla/status.go#atRisk),
(src: backend/internal/domain/notification/notification.go#EventSLAAtRisk).
Specified in (spec: DESIGN.md, section "SLA Tracking (v1)").
See [[sla-tracking]], [[events-and-outbox]], [[glossary#Breach]], [[glossary#SLA]].

### Attachment

A file uploaded to a ticket. Uploads are scanned and checked by hash reputation. Attachments are
download-only: the system has no previewer. A download is sent as a blob with `Content-Disposition:
attachment`, and the download route refuses any request whose `Sec-Fetch-Dest` says the browser will render
the file.
Code: (src: backend/internal/domain/ticket/ticket.go#Attachment), (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment).
Specified in (spec: DESIGN.md, section "Attachment scanning") and (doc: .claude/CLAUDE.md, section "Recorded architecture decisions").
See [[attachment-upload-and-storage]], [[attachment-download-only]], [[attachment-scanning]], [[attachment-reputation]],
[[glossary#Scanner]], [[glossary#Reputation]].

### Audit entry

One row in the audit log. It records what changed, who changed it, and the provenance of the write (see
[[glossary#Provenance]]). The admin-wide audit view is for administrators only. Staff who can see a ticket see its entries in
that ticket's audit feed; the field-level diff of an entry is shown only while `staff_can_view_ticket_change_history` is on
(capability `TicketAuditDiff`).
Code: (src: backend/internal/domain/audit/audit.go#Entry).
Specified in (spec: DESIGN.md, section "Admin-Wide Audit View").
See [[audit]], [[data-audit]], [[glossary#Provenance]].

## B

### BASE_URL

The environment variable that gives the public origin of the instance. The config package requires it. The
server uses it to build links, as the WebAuthn relying-party identifier for passkeys, and as the origin of
the MCP connection issuer.
Code: (src: backend/internal/config/config.go#Config), (src: backend/cmd/server/main.go#main).
See [[env-vars]], [[configuration-loading]], [[passkeys]], [[mcp-connections]].

### Breach

The SLA state of a target whose allowed time has run out before the ticket was completed. `crossingsOf` reports a
`Crossing` with `Due` set once the elapsed time reaches the target. `Due` is also set for the at-risk threshold, so
`Due` alone does not say that a target was breached. The event `sla.breached` is announced only when the crossing is fresh.
Code: (src: backend/internal/domain/sla/crossing.go#crossingsOf), (src: backend/internal/domain/sla/crossing.go#Event),
(src: backend/internal/domain/sla/crossing.go#Crossings), (src: backend/internal/domain/sla/status.go#StatusFor).
Specified in (spec: DESIGN.md, section "SLA Tracking (v1)").
See [[sla-tracking]], [[glossary#At-risk]], [[data-sla]].

## C

### Canned response

A saved reply text that staff can insert into a ticket. Each one has a name, a body and a sort order, and may be bound
to one category, or to one category and type (`CategoryID`, `TypeID`).
Code: (src: backend/internal/domain/cannedresponse/cannedresponse.go#CannedResponse).
Specified in (spec: DESIGN.md, section "Canned Responses").
See [[canned-responses]].

### Capability table

The one table that says, for each capability (a route or tool action) and each persona, what the caller may
do. Each entry is a `Cell`. The routes, the MCP tools and the UI checks read this table rather than restating
a role rule.
Code: (src: backend/internal/domain/capability/table.go#buildTable), (src: backend/internal/domain/capability/capability.go#Rows),
(src: backend/internal/domain/capability/capability.go#Rule).
Specified in (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)").
See [[capability-table]], [[viewer-layer]], [[parity-matrix]], [[glossary#Persona]].

### Cell

The answer for one capability and one persona in the capability table. The values are `Refused` (also the zero
value, so an unfilled cell refuses), `Yes`, `Own` (the caller's own ticket, where the object check decides),
`InScope` (where the ticket visibility check decides), `SessionOnly` (a web session only), `Gated` (allowed
while a setting says so) and `NoSuchDoor` (no such route for this persona).
Code: (src: backend/internal/domain/capability/capability.go#Cell), (src: backend/internal/domain/capability/gates.go#GateOpen).
See [[capability-table]], [[viewer-layer]].

### Choice setting

A setting whose value must be one of a fixed list, such as `closed_reopen_policy` (`off`, `admin` or `staff_admin`).
The PATCH refuses any other value under the setting's own error code. The settings dump reports the value the setting's
reader would use, not the stored bytes, so a damaged stored value is shown as its fallback or as unset.
Code: (src: backend/internal/server/handler_admin_settings.go#choiceSettings).
Specified in (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)").
See [[settings-keys]].

### Connection token

A bearer token that an MCP client holds for one MCP connection. The access token starts with `ghd_at_` and the
refresh token starts with `ghd_rt_`. The middleware reads the access token from the `Authorization: Bearer`
header.
Code: (src: backend/internal/domain/connection/rules.go#AccessPrefix), (src: backend/internal/domain/connection/rules.go#RefreshPrefix),
(src: backend/internal/middleware/connection.go#ConnectionAuth), (src: backend/internal/middleware/connection.go#ConnectionToken).
Specified in (spec: DESIGN.md, section "MCP connections: OAuth authorization code with PKCE (1.3.0)").
See [[mcp-connections]], [[credential-lifecycle]], [[oauth-and-well-known]].

### CTI

Category, type and item: the three-level classification of a ticket. A category holds types, and a type holds
items. A group is linked to CTI pairs through its scope rows: a category, and optionally a type, where a nil type covers
every type of that category (`group.GroupScope`).
Code: (src: backend/internal/domain/category/category.go#Category), (src: backend/internal/domain/category/category.go#Type),
(src: backend/internal/domain/category/category.go#Item), (src: backend/internal/domain/category/category.go#CTI).
Specified in (spec: DESIGN.md, section "CTI-Linked Group Management").
See [[cti-classification]], [[cti-linked-groups]], [[groups-and-scope]].

### Custom field

A field an administrator defines and attaches to a category, a type or an item (`ScopeType`). The values are
stored on the ticket, and the follow-up service copies them to a new follow-up.
Code: (src: backend/internal/domain/customfield/customfield.go#FieldDef), (src: backend/internal/domain/customfield/customfield.go#ScopeType),
(src: backend/internal/domain/ticket/service.go#FollowUpValueCopier).
Specified in (spec: DESIGN.md, section "Custom Fields").
See [[custom-fields]], [[data-custom-fields]], [[follow-ups-and-linked-tickets]].

## D

### DenyMachineCredentials

Route middleware that refuses a request made with a machine credential (an API key or an OAuth client; a
connection token is accepted on no `/api` route, so there it counts as no credential and gets `401`). It guards the routes where a credential could take over the person's account, such as
changing the password or re-enrolling MFA. Scopes do not replace it, because even the narrowest key belongs to
its owner.
Code: (src: backend/internal/middleware/auth.go#DenyMachineCredentials).
See [[request-policy]], [[credential-lifecycle]], [[api-keys]], [[glossary#Machine credential]].

## E

### Door

The route a request came in by, recorded as `Via`: `web`, `api`, `mcp`, `guest`, `system` or `cli`. A door says how a request
arrived. The credential that opened it is recorded separately, as the credential kind and id of the [[glossary#Provenance]].
Code: (src: backend/internal/domain/viewer/viewer.go#Via), (src: backend/internal/domain/audit/provenance.go#Provenance).
See [[glossary#Provenance]], [[viewer-layer]].

### Event

A notification raised by a committed change to a ticket, such as `ticket.reopened` or `sla.breached`. The rule
is one event per ticket per committed transaction. The event is written to the outbox in the same transaction as
the change.
Code: (src: backend/internal/domain/notification/notification.go#Event), (src: backend/internal/domain/notification/notification.go#EventType).
Specified in (spec: DESIGN.md, section "Ticket Events: One Change, One Event").
See [[events-and-outbox]], [[glossary#Outbox]], [[webhooks]], [[webhook-payloads]].

## F

### Follow-up

A new ticket opened from a Closed ticket. The new ticket is linked to the closed one as its parent (`parent_child`),
and both are written in one transaction. Staff and administrators may open a follow-up of any closed ticket they
can see. A requester may open one only of their own closed ticket. A guest may open one only through the link for a
Closed ticket. A requester, or a guest, may open at most one follow-up of a given closed ticket; a second is refused
`409 follow_up_exists` (`ErrFollowUpExists`).
Code: (src: backend/internal/domain/ticket/service.go#Service.CreateFollowUp),
(src: backend/internal/domain/ticket/service.go#Service.CreateRequesterFollowUpKeeping),
(src: backend/internal/domain/ticket/service.go#Service.refuseSecondFollowUp).
`Service.CreateRequesterFollowUp` is deprecated since #711 (it keeps the older shape of the levels a follow-up carries);
callers use `CreateRequesterFollowUpKeeping`.
Specified in (spec: DESIGN.md, section "Ticket Lifecycle").
**Note:** A follow-up is not a follower. See [[glossary#Follower]].
See [[follow-ups-and-linked-tickets]], [[ticket-lifecycle]], [[glossary#Linked ticket]].

### Follower

A staff member or administrator who receives mail about one ticket. A requester or a guest cannot be a follower.
Code: (src: backend/internal/domain/ticket/followers.go#Follower), (src: backend/internal/domain/ticket/followers.go#Service.Follow),
(src: backend/internal/domain/ticket/followers.go#ErrFollowerNotEligible).
Specified in (spec: DESIGN.md, section "Ticket Followers").
**Note:** "Follower" and [[glossary#Follow-up]] are different features. The word "follow" appears in both.
See [[followers-and-activity]].

### Fresh proof

Proof that the person signed in recently. The session must have proved identity within `RecentAuthWindow`, which
is 15 minutes. A machine credential never has fresh proof. A handler that needs fresh proof refuses with a step-up
response (`RecentAuthOrRefuse`) when the proof is stale. "Step-up" and "reauth" name the same check.
Code: (src: backend/internal/middleware/reauth.go#RecentAuth), (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse),
(src: backend/internal/domain/auth/session.go#RecentAuthWindow).
Specified in (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)").
See [[fresh-proof-reauth]], [[credential-lifecycle]], [[mfa-totp]].

## G

### Golden file

A recorded expected answer that a test compares with the current output. The parity tests compare the route and tool
answers with the golden files under `testdata/parity`, so a change in who may call a route shows up as a diff.
Code: (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_GoldenAgreesWithCapabilityTable).
Golden data files: `backend/internal/server/testdata/parity/rest.golden` and `backend/internal/server/testdata/parity/mcp.golden`.
See [[parity-harness]], [[testing-strategy]], [[glossary#Parity matrix]].

### Group scope

The rule that limits a staff member's tickets to the category and type pairs their groups handle. A `ScopeRule` is
one category-level or category-and-type pair. The group scope comes only from group membership. The limit applies only
while `ticket_scope_enforced` is on; while it is off, staff see every ticket and the group scope is not loaded
(`viewer.Scope.Enforced`).
Code: (src: backend/internal/domain/viewer/viewer.go#Scope), (src: backend/internal/domain/viewer/viewer.go#ScopeRule),
(src: backend/internal/domain/group/group.go#GroupScope).
Specified in (spec: DESIGN.md, section "Groups & Scope").
**Note:** The word "scope" has three meanings in the code. See [[glossary#Scope]].
See [[groups-and-scope]], [[glossary#Ticket scope enforcement]].

### Guest

A person who opens a ticket with a link and has no account. A guest token opens exactly one ticket, and the token
lasts 30 days (`GuestTokenTTL`). The public guest form also has a guest caller.
Code: (src: backend/internal/domain/viewer/viewer.go#Kind), (src: backend/internal/domain/ticket/guesttoken.go#Service.TicketForGuestToken),
(src: backend/internal/domain/ticket/guesttoken.go#GuestTokenTTL).
Specified in (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)").
See [[guest-access]], [[viewer-layer]], [[glossary#Persona]].

## L

### Linked ticket

A relation between two tickets. The four link types are `related_to`, `parent_child` (the source is the parent),
`caused_by` and `duplicate_of`. A link may point at a Closed ticket.
Code: (src: backend/internal/domain/ticket/ticket.go#LinkType), (src: backend/internal/domain/ticket/ticket.go#TicketLink),
(src: backend/internal/domain/ticket/service.go#Service.AddLink).
Specified in (spec: DESIGN.md, section "Linked Tickets").
See [[follow-ups-and-linked-tickets]], [[glossary#Follow-up]].

## M

### Machine credential

A credential that acts for a person without a web session: an API key, an OAuth client or a connection token. The
viewer records this as `Machine`. A machine credential never has fresh proof.
Code: (src: backend/internal/domain/viewer/viewer.go#Viewer), (src: backend/internal/middleware/reauth.go#RecentAuth).
See [[credential-lifecycle]], [[viewer-layer]], [[glossary#DenyMachineCredentials]].

### MCP

The Model Context Protocol interface. Its tools mirror the REST routes, and the MCP server reaches the same services
through the `Doors` interface.
Code: (src: backend/internal/mcp/server.go#Server), (src: backend/internal/mcp/server.go#Doors).
Specified in (spec: DESIGN.md, section "MCP Interface").
See [[mcp-server]], [[mcp-tools]], [[parity-matrix]].

### MCP connection

The record of one MCP client's access to one person's account, granted through OAuth authorization code with PKCE.
In the code the package is `connection`, and the records are `Client` (a registered MCP client), `Request` (a pending
authorisation) and `Grant` (the connection a person approved).
Code: (src: backend/internal/domain/connection/service.go#Service), (src: backend/internal/domain/connection/store.go#Client),
(src: backend/internal/domain/connection/store.go#Request), (src: backend/internal/domain/connection/store.go#Grant).
Specified in (spec: DESIGN.md, section "MCP connections: OAuth authorization code with PKCE (1.3.0)").
**Note:** DESIGN.md says "connection" for the whole arrangement. The code uses `Grant` for the record a person approves.
See [[mcp-connections]], [[data-mcp-connections]], [[oauth-and-well-known]].

### MFA

Multi-factor authentication: a second factor required after the password. `RequireMFA` refuses a request whose actor
has not passed the TOTP challenge, or still owes a password change. `SecondStep` says which factors a sign-in still
owes.
Code: (src: backend/internal/middleware/auth.go#RequireMFA), (src: backend/internal/domain/auth/secondstep.go#SecondStep),
(src: backend/internal/domain/user/service.go#Service.ConfirmMFAEnrollmentWith).
Specified in (spec: DESIGN.md, section "Passkeys (WebAuthn)").
**Note:** DESIGN.md has no heading for MFA or TOTP. The cited section, Passkeys (WebAuthn), holds most of its TOTP text, so it is the nearest citation.
See [[mfa-totp]], [[passkeys]], [[authn-overview]], [[glossary#TOTP]].

### Migration

A numbered pair of SQL files (`NNNNNN_name.up.sql` and `.down.sql`) in the migrations folder. The migrate package
applies them in order. The handbook writes migration numbers as quoted six-digit strings. For example,
`000075_audit_provenance` adds the provenance columns to the audit log.
Code: (src: backend/internal/database/migrate.go#Migrate),
(src: backend/internal/database/migrations/000075_audit_provenance.up.sql:9).
See [[migration-history]], [[schema-changes]], [[schema-conventions]].

## O

### OAuth client

A registered application that obtains access tokens. Each access token lasts one hour (`accessTokenTTL`), and a
token acts as the client's service user.
Code: (src: backend/internal/domain/auth/oauth.go#OAuthClient), (src: backend/internal/domain/auth/oauth.go#IssueAccessToken).
Specified in (spec: DESIGN.md, section "OAuth Clients and Service Users").
See [[oauth-clients-and-service-users]], [[glossary#Service user]], [[oauth-and-well-known]].

### OIDC

OpenID Connect: a sign-in through an external identity provider. The server checks the nonce of the provider's ID
token. OIDC is optional and off by default.
Code: (src: backend/internal/domain/auth/oidc.go#OIDCProvider), (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider),
(src: backend/internal/domain/auth/oidc.go#ErrNonceMismatch).
Specified in (spec: DESIGN.md, section "OIDC (Optional, Off by Default)").
See [[oidc]], [[glossary#SSO]], [[idp-lockout-guard]].

### Outbox

The table `notification_outbox`, which holds events waiting to be delivered. A change writes its event to the outbox in
the same transaction as the change. Delivery reads the outbox afterwards and sends the email or the webhook.
Code: (src: backend/internal/domain/notification/outbox.go#Outbox), (src: backend/internal/domain/notification/outbox.go#OutboxRow),
(src: backend/internal/database/migrations/000031_notification_outbox.up.sql:14).
Specified in (spec: DESIGN.md, section "Ticket Events: One Change, One Event").
See [[events-and-outbox]], [[glossary#Event]], [[webhooks]].

## P

### Parity matrix

The table that lists every REST route and MCP tool and says who may call each one. A tool and its REST route are
twins. A test compares the golden files with the capability table.
Code: (src: backend/internal/domain/capability/twins.go#Twins), (src: backend/internal/domain/capability/twins.go#Twin).
Specified in (doc: CONTRIBUTING.md, section "The parity matrix (routes, tools, and who may call them)").
See [[parity-matrix]], [[parity-harness]], [[capability-table]], [[glossary#Golden file]].

### Passkey

A WebAuthn credential that a person registers on a device. A passkey signs in or serves as the second factor. Passkeys
need `BASE_URL` to be a domain name (or localhost).
Code: (src: backend/internal/domain/webauthn/service.go#Service), (src: backend/internal/domain/webauthn/credential.go#Credential).
Specified in (spec: DESIGN.md, section "Passkeys (WebAuthn)").
See [[passkeys]], [[passkey-required-roles]], [[mfa-totp]].

### Persona

The column a caller falls into in the capability table: `Anonymous`, `Guest`, `Requester`, `CC`, `Staff` or `Admin`.
`CC` is a party on one ticket, not a kind of viewer.
Code: (src: backend/internal/domain/capability/capability.go#Persona), (src: backend/internal/domain/capability/capability.go#PersonaOf).
Specified in (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)").
See [[personas-and-roles]], [[capability-table]], [[viewer-layer]].

### Provenance

Where a write came from. It has three parts: the door (`Via`: `web`, `api`, `mcp`, `guest`, `system` or `cli`), the
credential kind (`CredentialKind`: `api_key`, `oauth_client` or `oauth_token`, or empty for a session), and the
credential's id. A write whose context carries no provenance is stored as NULL, because "system" would be a claim
nobody made.
Code: (src: backend/internal/domain/audit/provenance.go#Provenance), (src: backend/internal/domain/audit/provenance.go#WithProvenance),
(src: backend/internal/domain/audit/provenance.go#CredentialKinds), (src: backend/internal/domain/viewer/viewer.go#Via),
(src: backend/internal/domain/viewer/viewer.go#CredentialKind).
See [[audit]], [[data-audit]], [[viewer-layer]].

## Q

### Queue

A named list of tickets that a staff member opens (`ticket.Queue`). Values include `QueueAny`, `QueueMine` (tickets
assigned to the actor, or to a group the actor is in) and `QueueUnassigned` (tickets with neither an assignee nor a group).
A queue is a filter that is still bounded by visibility: it never shows a ticket the viewer may not see.
Code: (src: backend/internal/domain/ticket/filter.go#Queue), (src: backend/internal/domain/ticket/scope.go#ResolveQueue).
See [[ticket-list-views-and-filters]], [[glossary#Ticket scope enforcement]].

## R

### Reputation

The lookup of a file's SHA-256 hash against outside providers. A lookup returns one state: `unseen`, `unscanned`,
`clean`, `detected`, `unavailable` or `known`. Only a completed lookup can return `clean`.
Code: (src: backend/internal/reputation/reputation.go#State), (src: backend/internal/reputation/reputation.go#Reputation),
(src: backend/internal/reputation/reputation.go#Provider).
Specified in (spec: DESIGN.md, section "Reputation lookup").
**Note:** Some planning notes name a state `known_good`. No state has that name; the state is `known`. The string
`known_good` is a field of the PolySwarm response, which `reputation/polyswarm.go` reads to name the catalogue feeds
behind a `known` answer.
See [[attachment-reputation]], [[glossary#Scanner]].

### Requester

A person with a `user` role account who files tickets and follows their own. The viewer kind is `Requester`. The same
kind also covers an unrecognised role and a session that is not fully signed in.
Code: (src: backend/internal/domain/viewer/viewer.go#KindOfRole), (src: backend/internal/domain/user/user.go#RoleUser).
Specified in (spec: DESIGN.md, section "What a requester sees of a ticket").
**Note:** DESIGN.md calls this person an "account holder (User role)" and also uses "requester". The code uses the role
value `user`, and the kind `Requester` also covers unrecognised roles.
See [[requester-view-and-visibility]], [[personas-and-roles]], [[glossary#Role]].

### Restricted session

**Unverified.** The brief describes a restricted or cleanup-only session as a planned design, which this handbook marks as
a 1.3.0 design in progress. Neither DESIGN.md nor the code at `verified_at` defines it, so this entry gives no citation.
Do not rebuild from this entry until the design is written down.
See [[sessions-and-jwt]].

### Role

One of three access tiers stored on the account: `admin`, `staff` or `user`. The rest of the system reads the viewer
kind rather than the role string.
Code: (src: backend/internal/domain/user/user.go#Role), (src: backend/internal/domain/user/user.go#RoleAdmin),
(src: backend/internal/domain/user/user.go#RoleStaff), (src: backend/internal/domain/user/user.go#RoleUser).
Specified in (spec: DESIGN.md, section "Users & Roles").
See [[personas-and-roles]], [[users-and-user-management]], [[glossary#Requester]].

## S

### SAML

Security Assertion Markup Language: a sign-in through an external identity provider that sends signed assertions. The
server fetches the identity provider's metadata (`fetchIdPMetadata`), unless the metadata was pasted as XML
(`saml_metadata_xml`), in which case nothing is fetched and the XML is parsed instead. SAML is optional and off by default.
Code: (src: backend/internal/domain/auth/saml.go#NewSAMLMiddleware), (src: backend/internal/domain/auth/saml.go#SAMLConfig),
(src: backend/internal/domain/auth/saml.go#fetchIdPMetadata).
Specified in (spec: DESIGN.md, section "SAML (Optional, Off by Default)").
See [[saml]], [[glossary#SSO]], [[idp-lockout-guard]].

### Scanner

The antivirus engine that checks an uploaded file. `Scan` returns a verdict. A scan that did not happen is
`Unavailable`, never clean, and the `Policy` decides whether an upload may proceed without a scan.
Code: (src: backend/internal/antivirus/antivirus.go#Scanner), (src: backend/internal/antivirus/antivirus.go#Scanner.Scan),
(src: backend/internal/antivirus/antivirus.go#Verdict), (src: backend/internal/antivirus/antivirus.go#Policy).
Specified in (spec: DESIGN.md, section "Attachment scanning").
See [[attachment-scanning]], [[glossary#Attachment]], [[glossary#Reputation]].

### Scope

The word has three meanings in the code.
1. **List scope:** the queue a staff member is viewing, such as `mine`, `assigned_to_me`, `my_groups`, `unassigned`,
   `all` or `visible` (`ticket.Scope`).
2. **Group scope:** the category and type pairs a staff member may handle (see [[glossary#Group scope]]).
3. **Credential scope:** a permission a key or token holds, written `resource:action`, such as `tickets:read`
   (`auth.Scope`).

Code: (src: backend/internal/domain/ticket/scope.go#Scope), (src: backend/internal/domain/viewer/viewer.go#Scope),
(src: backend/internal/domain/auth/scope.go#Scope), (src: backend/internal/domain/auth/scope.go#Scope.String).
Specified in (spec: DESIGN.md, section "Credential Scopes") and (spec: DESIGN.md, section "Groups & Scope").
**Note:** The field `viewer.Scope.Scopes` keeps the name of the older `ticket.StaffScope` type. It holds group scopes, not
credential scopes. It is the `Scopes` field of `viewer.Scope`, the group scope. The field `viewer.Viewer.Scopes` is a
different field on a different struct: it holds the credential scopes of the caller, copied from the actor in
`internal/server/viewer.go`. The two names differ only by the struct they sit in.
See [[auth-methods-and-scopes]], [[groups-and-scope]], [[ticket-list-views-and-filters]].

### Security epoch

A number on the account that rises on each change that DESIGN.md lists as ending sessions and connections. A session and a
connection carry the epoch they were issued under. A session with an older epoch no longer loads, so its next request
is not signed in. A write that was in flight when the epoch rose is answered `401 session_ended`.
Code: (src: backend/internal/domain/user/user.go#User), (src: backend/internal/database/sessionstore/sessionstore.go#epochFrom).
Specified in (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery").
**Note:** DESIGN.md calls this the security epoch. The code calls the same number `SessionEpoch`. See [[glossary#Session epoch]].
See [[credential-lifecycle]], [[sessions-and-jwt]], [[mcp-connections]].

### Service user

The account that an OAuth client acts as. A service user cannot sign in, hold a password or second factor, or be an
administrator. Its row is marked `ServiceAccount`.
Code: (src: backend/internal/domain/user/user.go#User), (src: backend/internal/domain/user/user.go#ErrServiceAccount).
Specified in (spec: DESIGN.md, section "OAuth Clients and Service Users").
See [[oauth-clients-and-service-users]], [[glossary#OAuth client]].

### Session epoch

The name the code uses for the security epoch. The field is `User.SessionEpoch`, the column is `users.session_epoch`, and
a session row stores the epoch it was issued under as `account_epoch`. The meaning is the same as the
[[glossary#Security epoch]].
Code: (src: backend/internal/domain/user/user.go#User), (src: backend/internal/database/sessionstore/sessionstore.go#epochFrom).
See [[sessions-and-jwt]], [[credential-lifecycle]].

### Setting

A key and value stored in the `settings` table and read through the admin store. The server checks each key against its
`SettingPolicy` before it writes the value, and the keys named by `StepUpKeys` need fresh proof.
Code: (src: backend/internal/domain/admin/settings.go#SettingPolicy), (src: backend/internal/domain/admin/settings.go#Store),
(src: backend/internal/domain/admin/settings.go#StepUpKeys).
Specified in (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)").
See [[settings]], [[settings-keys]], [[data-instance-and-misc]].

### SLA

Service level agreement: time limits on a ticket's response and resolution. A policy sets the minutes for each target
(response or resolution). A record keeps the clock for one ticket, including pauses.
Code: (src: backend/internal/domain/sla/sla.go#Policy), (src: backend/internal/domain/sla/sla.go#Record),
(src: backend/internal/domain/sla/crossing.go#Target).
Specified in (spec: DESIGN.md, section "SLA Tracking (v1)").
See [[sla-tracking]], [[data-sla]], [[glossary#At-risk]], [[glossary#Breach]].

### sqlc

The tool that generates Go code from the SQL in `queries/` and the schema in the migrations. The generated package is
`internal/dbgen`. The project's rule is that nobody edits it by hand.
Code: (src: backend/sqlc.yaml:4), (src: backend/internal/dbgen/models.go#Ticket).
Specified in (doc: .claude/CLAUDE.md, section "Go Conventions").
See [[schema-conventions]], [[schema-changes]], [[pkg-dbgen]].

### SSO

Single sign-on through an external identity provider. In this system the term covers SAML and OIDC. A local password
remains a separate sign-in. Both are configured through the settings table (`saml_*` and `oidc_*` keys; see [[settings-keys]]).
Code: (src: backend/internal/domain/auth/saml.go#NewSAMLMiddleware), (src: backend/internal/domain/auth/oidc.go#OIDCProvider).
Specified in (spec: DESIGN.md, section "SAML (Optional, Off by Default)") and (spec: DESIGN.md, section "OIDC (Optional, Off by Default)").
See [[saml]], [[oidc]], [[authn-overview]].

### SSRF guard

The outbound HTTP client that refuses to connect to loopback, private, link-local and unspecified addresses. `Client`
returns the guarded client, and `ValidateURL` checks a URL before it is used.
Code: (src: backend/internal/safehttp/safehttp.go#Client), (src: backend/internal/safehttp/safehttp.go#ValidateURL),
(src: backend/internal/safehttp/safehttp.go#checkIP).
Specified in (spec: DESIGN.md, section "Other protections").
**Note:** DESIGN.md says the SAML metadata and OIDC issuer URLs are deliberately not address-checked. The guard covers
the outbound calls that DESIGN.md names, such as webhook targets.
See [[ssrf-and-outbound]], [[webhooks]], [[saml]], [[oidc]].

### Staff

A member of the help desk team, with the `staff` role. The `IsStaff` test passes for staff and for administrators. A
staff member sees tickets within their group scope when ticket scope enforcement is on.
Code: (src: backend/internal/domain/user/user.go#RoleStaff), (src: backend/internal/domain/viewer/viewer.go#Viewer.IsStaff).
Specified in (spec: DESIGN.md, section "Users & Roles").
See [[personas-and-roles]], [[ticket-submission-by-role]], [[glossary#Role]].

### Status

A named state of a ticket, such as New, Resolved or Closed. Each status is either `system`, which cannot be changed
(`ErrSystemStatusImmutable`), or `custom`, which an administrator may add.
Code: (src: backend/internal/domain/ticket/ticket.go#Status), (src: backend/internal/domain/ticket/ticket.go#StatusKind),
(src: backend/internal/domain/ticket/ticket.go#StatusNameClosed), (src: backend/internal/domain/ticket/ticket.go#ErrSystemStatusImmutable).
Specified in (spec: DESIGN.md, section "Ticket Lifecycle").
See [[ticket-model-and-statuses]], [[ticket-lifecycle]], [[glossary#Status model]].

### Status model

The rules for moving a ticket from one status to another. `UpdateStatus` checks each move with `CanTransitionStatus`
against the role of the caller. The exception is `Service.Close`, which does not call `CanTransitionStatus`, because the
auto-close scheduler has no actor. The project records that decision in its CLAUDE.md. A Closed ticket is terminal and
read-only, unless the `closed_reopen_policy` setting allows a forced reopen: `off` (the default, and any unrecognised
value), `admin` (administrators only) or `staff_admin` (administrators and staff). A requester never may (`ticket.CanForceReopen`).
Code: (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus), (src: backend/internal/domain/ticket/ticket.go#CanForceReopen), (src: backend/internal/domain/ticket/service.go#Service.UpdateStatus),
(src: backend/internal/domain/ticket/service.go#Service.Close).
Specified in (spec: DESIGN.md, section "Closed is terminal and read-only").
See [[ticket-lifecycle]], [[ticket-model-and-statuses]], [[glossary#Status]].

## T

### Step-up

The name the settings and the API use for the same check as [[glossary#Fresh proof]]: a request must come from a session
that proved identity within `RecentAuthWindow`, 15 minutes. A settings PATCH that names a step-up key (`admin.StepUpKeys`)
is refused `403 reauth_required` when the session is older than that.
Code: (src: backend/internal/domain/admin/settings.go#StepUpKeys), (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse).
See [[fresh-proof-reauth]], [[settings-keys]].

### Ticket

The central record: a request for help, with a subject, a classification, a status, a requester, an assignee and a
guest name or email when no account is behind it. Replies and attachments are separate records that belong to the ticket.
Code: (src: backend/internal/domain/ticket/ticket.go#Ticket).
Specified in (spec: DESIGN.md, section "Ticket Lifecycle").
See [[ticket-model-and-statuses]], [[data-tickets]], [[ticket-lifecycle]].

### Ticket scope enforcement

The instance setting `ticket_scope_enforced`. When it is off, every staff member sees every ticket. When it is on, a staff
member sees only the tickets that their group scope admits. `CanView` checks one ticket against the viewer's scope.
`ResolveQueue` names the queue a request selects, and refuses a staff member held to their groups a group they are not in.
Code: (src: backend/internal/domain/ticket/visibility.go#CanView), (src: backend/internal/domain/ticket/scope.go#ResolveQueue),
(src: backend/internal/domain/capability/gates.go#GateOpen).
Specified in (spec: DESIGN.md, section "Groups & Scope").
See [[groups-and-scope]], [[viewer-layer]], [[glossary#Group scope]].

### TOTP

Time-based one-time password: the code from an authenticator app, used as the second factor. The secret is stored per
account. The server counts failed attempts and locks the account once the budget is spent (`RecordMFAFailure`).
Code: (src: backend/internal/database/userstore/userstore.go#Store.SetSessionMFA),
(src: backend/internal/database/userstore/userstore.go#Store.RecordMFAFailure).
Specified in (spec: DESIGN.md, section "Passkeys (WebAuthn)").
See [[mfa-totp]], [[glossary#MFA]].

### Trusted proxies

The list of reverse-proxy addresses (`TRUSTED_PROXIES`). The server reads the `X-Forwarded-For` header only when the
connection comes from an address in this list. Otherwise it uses the connection's own address.
Code: (src: backend/internal/config/config.go#Config), (src: backend/internal/middleware/ratelimit.go#ClientAddress),
(src: backend/internal/middleware/ratelimit.go#clientFor).
See [[env-vars]], [[configuration-loading]], [[request-lifecycle]], [[rate-limits]].

### Trusted networks

The `trusted_networks` setting: addresses and ranges an administrator lists, whose password sign-ins never wait for a turn. Not [[glossary#Trusted proxies]], which names reverse proxies.
See [[local-auth-and-passwords]], [[settings-keys]].

## V

### Viewer

The caller of one request, built once per request. It holds the kind (`Anonymous`, `Guest`, `Requester`, `Staff` or
`Admin`), the user id, the group scope, the way the request came in (`Via`), the credential kind, and whether the caller
is a machine. It also holds `GuestTicketID` (the one ticket a guest token opens), `Levels` (the catalogue levels below the
category that the caller sees, `catalogue.Levels`), `CredentialID` (the id of the key, OAuth client or token the request used)
and `Scopes` (the credential scopes of that request, as `resource:action` strings; see the Scope entry). The zero Viewer is
Anonymous and sees the least, so a caller that forgot to build one fails closed.
Code: (src: backend/internal/domain/viewer/viewer.go#Viewer), (src: backend/internal/domain/viewer/viewer.go#Kind).
Specified in (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)").
See [[viewer-layer]], [[capability-table]], [[glossary#Persona]].

## W

### Write-only secret

A setting whose value is stored but never returned. The settings dump reports only `<key>_set`, true or false, for it
(the policy's `DumpFlag`). The PATCH refuses a key ending in `_set`, because that suffix belongs to the flag.
Code: (src: backend/internal/domain/admin/settings.go#SecretKeys), (src: backend/internal/domain/admin/settings.go#DumpFlag).
See [[settings-keys]], [[secrets-and-crypto]].

### Webhook

An outbound HTTP request that sends an event to a URL an administrator configures. Each webhook may carry a filter
(`WebhookFilter`) that decides which tickets it receives. `WebhookEvents` lists the events a webhook can receive.
Code: (src: backend/internal/domain/notification/webhook_filter.go#WebhookFilter),
(src: backend/internal/domain/notification/channels.go#WebhookEvents).
Specified in (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)").
See [[webhooks]], [[webhook-payloads]], [[webhook-message-layouts]], [[events-and-outbox]], [[ssrf-and-outbound]].
