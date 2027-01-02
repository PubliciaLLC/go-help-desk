---
title: Viewer layer
type: chapter
area: features
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/viewer/viewer.go
  - backend/internal/middleware/viewer.go
  - backend/internal/middleware/guestauth.go
  - backend/internal/middleware/credential.go
  - backend/internal/middleware/auth.go
  - backend/internal/middleware/connection.go
  - backend/internal/server/viewer.go
  - backend/internal/server/doors.go
  - backend/internal/domain/ticket/idempotency.go
  - backend/internal/server/ticket_access.go
  - backend/internal/server/ticket_scope.go
  - backend/internal/server/server.go
  - backend/internal/server/routes.go
  - backend/internal/server/handler_me.go
  - backend/internal/server/handler_dashboard.go
  - backend/internal/mcp/server.go
  - backend/internal/mcp/envelope.go
  - backend/internal/domain/capability/capability.go
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/catalogue/catalogue.go
  - backend/internal/domain/ticket/visibility.go
  - backend/internal/domain/ticket/create_rules.go
  - backend/internal/domain/ticket/reply_rules.go
  - backend/internal/domain/ticket/requester_view.go
  - backend/internal/domain/ticket/actor.go
  - backend/internal/domain/ticket/cc.go
  - backend/internal/database/ticketstore/ccs.go
  - backend/queries/tickets.sql
  - backend/queries/groups.sql
  - backend/queries/ticket_ccs.sql
design_sections:
  - "One rule per question: the viewer layer (1.3.0)"
  - A request with a connection token becomes a viewer
  - MCP hardening (1.3.0)
migrations: ["000082", "000087"]
openapi_tags: []
aliases: [viewer layer, viewer, who is asking]
---



# Viewer layer

The viewer layer answers one question for every request: who is asking. The server builds one
`viewer.Viewer` value per request, from the credential the authentication layers found, and passes
it as an argument to every domain function that decides what the caller may see or do. The REST
handlers and the MCP tools call the same domain functions and the same five shared doors with the
same value, so a rule lives in one place. The owner's principle is that an API key, an OAuth client
or token, an MCP call or a script acting for a person never sees or does more than that person's own
web session could; a scope may narrow a credential and nothing widens it.

Since 1.3.0 a person who is copied on a ticket ([[copy-recipients]]) reaches that one ticket as a
requester, with a copy party attached. The viewer layer carries that party as well.

**Spec:** `DESIGN.md`, section "One rule per question: the viewer layer (1.3.0)". This note maps the
spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the `Viewer` type and each of its fields; the kinds of caller; how each door (session, API key,
OAuth client, MCP connection token, MCP session, guest link, public catalogue, guest form) builds a
viewer; the catalogue levels a viewer carries; the scope a staff viewer carries; the copy party a
viewer carries when a copy recipient reaches a ticket; the five shared doors that REST and MCP both
call; `ShapeCreate` and `ShapeReply` with their warnings; the shaping functions that read the viewer;
how a failed build fails closed; how `ticket.CanView` and the SQL list query agree; the rule that a
ticket the caller may not open answers `404`; which routes build a viewer and which do not.

Out: the persona-by-capability cells and the route and tool maps ([[capability-table]]); the test
harness that calls every route as every caller ([[parity-matrix]]); the field-by-field allowed and
never lists for a requester ([[requester-view-and-visibility]]); groups and their scope rows
([[groups-and-scope]]); how each credential is authenticated ([[authn-overview]]); the MCP transports
and tool list ([[mcp-server]]); who may file what ([[ticket-submission-by-role]]); the copy recipients
themselves, their rows and their links ([[copy-recipients]]).

See also [[idempotency-key]] for the Idempotency-Key header on ticket create and reply; [[copy-reach]] for what a copy recipient sees at each copy reach.

## Concepts

- **Viewer**: the caller of one request ([[glossary#Viewer]]).
- **Kind**: what sort of caller: anonymous, guest, requester, staff or admin. A copy recipient is
  never a kind (rule 4).
- **Persona**: the column of the capability table a viewer reads ([[glossary#Persona]]). `Require` reads the column of `PersonaOf(v, party)`, where `party` is `PartyCC` when `v.CC` is set and `PartyNone` otherwise; a copy is made a `Requester` kind with `CC` set by `AsCopy` (rule 49), so a door's `Require` reads the `CC` column for it, and the Requester column off a ticket, where `v.CC` is nil. `Access` (rule 48) and the reply path's `replyAccess` answer the `CC` persona for a copy, and `AsCopy`, `CopyViewer`, `requireTicketAccess`, `CanAccessUpdate` and the attachment upload read it. (src: backend/internal/domain/capability/capability.go#Require) (src: backend/internal/domain/ticket/service.go#replyAccess)
- **Party**: a viewer's relation to one ticket, `capability.Party`. `PartyNone` is the default;
  `PartyCC` means the viewer is copied on the ticket (rule 4).
- **Copy party**: the `CCParty` on a viewer: the `ticket_ccs` row the ticket is reached by and the
  tier that row gives (rule 49).
- **Door**: the way a request arrived, the viewer's `Via` ([[glossary#Door]]).
- **Machine credential**: an API key, an OAuth client or an MCP connection token, acting for a person ([[glossary#Machine credential]]).
- **Levels**: which levels of the Category > Type > Item tree, below the category, the caller sees (#711).
- **Scope**: the groups and Category/Type pairs that limit a staff member while `ticket_scope_enforced` is on ([[glossary#Ticket scope enforcement]]).
- **Shared door**: one of the five `Server` methods that REST and MCP both call to file, reply, follow up, list and view.
- **Warning**: an entry of a response's `warnings` array saying that a part of the request was not applied.

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `settings` | Read once per viewer build, and once per guest request, in one statement: eight keys (`guest_submission_enabled`, `guests_show_types`, `guests_show_items`, `users_show_items`, `ticket_scope_enforced`, `guest_cc_enabled`, `ticket_cc_enabled`, `ticket_cc_attachments_enabled`). Never written here. (src: backend/internal/server/viewer.go#viewerSettings) | [[data-instance-and-misc#settings]] |
| `group_members`, `group_scopes` | Read for a staff viewer while `ticket_scope_enforced` is on (`StaffScopeForUser`, one statement); read again at query time by `filterParams`, which feeds every query that takes the visibility parameters (rule 38). | [[data-catalogue-and-groups#group_members]], [[data-catalogue-and-groups#group_scopes]] |
| `tickets` | `reporter_user_id`, `assignee_user_id`, `assignee_group_id`, `category_id`, `type_id` decide visibility (`CanView` and the list query). | [[data-tickets#tickets]] |
| `ticket_ccs` | Read by `Access` (`LinkedCCFor`) for a signed-in requester or staff member the ticket does not otherwise open to them, and only while the viewer's `CopyReach` reaches the ticket (rule 48). Never written here. | [[data-tickets#ticket_ccs]] |
| `users` | Read by `viewerForUser` callers to get another person's stored role. | [[data-identity-and-sessions#users]] |
| `sessions`, `api_keys`, `oauth_clients`, `oauth_grants`, `guest_access_tokens` | Read by the authentication layers, not by the viewer builder; the builder reads the actor they attach. | [[data-identity-and-sessions#sessions]], [[data-credentials#api_keys]], [[data-credentials#oauth_clients]], [[data-mcp-connections#oauth_grants]], [[data-instance-and-misc#guest_access_tokens]] |

The viewer itself is a Go value. Nothing stores it.

### The `Viewer` value

`viewer.Viewer` has fourteen fields. It has two methods, `IsStaff` and `Who`, and neither reads a store
or a setting. (src: backend/internal/domain/viewer/viewer.go#Viewer) (src: backend/internal/domain/viewer/viewer.go#CopyReach.Reaches) (src: backend/internal/domain/admin/service.go#CopyReachOf) (src: backend/internal/domain/viewer/viewer.go#Viewer.IsStaff) (src: backend/internal/domain/viewer/viewer.go#Viewer.Who)

| Field | Type | Holds | Set by |
|---|---|---|---|
| `Kind` | `viewer.Kind` | `Anonymous` (0, the zero value), `Guest` (1), `Requester` (2), `Staff` (3), `Admin` (4). | `KindOfRole` for an account; the guest builders set `Guest`. |
| `UserID` | UUID | The account acted as. `uuid.Nil` for anonymous and guest. | `buildViewer`, `viewerForUser` |
| `GuestTicketID` | UUID | The one ticket a guest link opens. `uuid.Nil` for the guest form and every non-guest. | `GuestAuth` only |
| `GuestCCID` | UUID | The copy row a copy's own link belongs to. `uuid.Nil` for the guest's own link. Set only with `GuestTicketID`. | `GuestAuth`, from the token resolver |
| `Levels` | `catalogue.Levels{Types, Items}` | Which levels below the category the caller sees. | `finish`, `GuestAuth` (through `guestLevels`) |
| `Scope` | `viewer.Scope{Enforced, GroupIDs, Scopes}` | A staff member's groups and their Category/Type rules, when enforcement is on. The zero `Scope` otherwise. | `finish` via `loadScope` |
| `Via` | `viewer.Via` | The door: `web`, `api`, `mcp` or `guest` on a request. | `buildViewer`, `GuestAuth`, `buildCatalogueViewer`, `requestActor` (MCP) |
| `Credential` | `viewer.CredentialKind` | `""` (none), `session`, `api_key`, `oauth_client`, `oauth_token`. | `CredentialOf` |
| `CredentialID` | UUID | The API key id, the OAuth client's row id, or the MCP connection's (`oauth_grants`) id. `uuid.Nil` for a session. | `CredentialOf` |
| `Machine` | bool | True for an API key, an OAuth client or a connection token. | copied from the actor |
| `Scopes` | `[]string` | The credential's scopes; read only for a machine credential. | copied from the actor |
| `CC` | `*viewer.CCParty` | Nil unless the request reaches its ticket as a copy recipient: the `ticket_ccs` row (`RowID`) and the tier that row gives (`Access`). | `Access.AsCopy`, through `Service.CopyViewer` |
| `CopyReach` | `viewer.CopyReach` | How far a copy row reaches, as the viewer was built from `ticket_cc_enabled` and the guest position: `CopyReachNone` (the zero value: `ticket_cc_enabled` off, or the position Off, so a copy reaches no ticket), `CopyReachAccountTickets` (the position Copy recipients only: a copy reaches an account's ticket and not a guest's) or `CopyReachAll` (the position Guest submission). `Reaches(guestTicket)` is true for `CopyReachAll`, and for `CopyReachAccountTickets` when the ticket is not a guest's. | `finish`, through `Snapshot.CopyReach` |
| `TicketCCAttachmentsEnabled` | bool | The `ticket_cc_attachments_enabled` switch as the viewer was built. | `finish` |

`viewer.Via` also declares `system` and `cli`. No production code sets either on a viewer; they exist
for the audit provenance's vocabulary. (src: backend/internal/domain/viewer/viewer.go#ViaSystem)

A `ScopeRule` is one `CategoryID` with an optional `TypeID`; a nil `TypeID` covers every type of the
category. Items never enter scope. (src: backend/internal/domain/viewer/viewer.go#ScopeRule)

A `CCParty` is the copy party: `RowID` is the `ticket_ccs` row, and `Access` is a `CCAccess` tier.
The tiers are `CCRead` (reads the public replies and the files, no reply and no upload), `CCReply` (reads the
public replies and replies and attaches as a requester does) and `CCReplyNotes` (`CCReply`, and reads
the internal notes too). The tiers are ordered. (src: backend/internal/domain/viewer/viewer.go#CCParty) (src: backend/internal/domain/viewer/viewer.go#CCAccess)

## Rules

### Kinds

1. `KindOfRole(role, fullySignedIn)` returns `Requester` when `fullySignedIn` is false, `Admin` for role `admin`, `Staff` for role `staff`, and `Requester` for every other role, including a role the code does not recognise. (src: backend/internal/domain/viewer/viewer.go#KindOfRole) (test: backend/internal/domain/viewer/viewer_test.go#TestKindOfRole) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
2. `buildViewer` passes `fullySignedIn = MFAPassed && !MustChangePassword` from the actor. The API key, OAuth client (bearer) and connection-token authenticators set `MFAPassed` true, and none of the three sets `MustChangePassword`, so a machine credential's viewer takes the role its actor carries (the owner's role). (src: backend/internal/server/viewer.go#Server.buildViewer) (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/middleware/connection.go#ConnectionAuth) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_ValidKey_SetsActor) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_ValidJWT_SetsActor) (test: backend/internal/middleware/connection_test.go#TestConnectionAuth_AValidTokenIsAMachineActorAtTheOwnersRole)
3. The half-signed-in branch of rule 1 is a second line. Every route group that builds a viewer for a caller with an actor checks `RequireMFA` first, which refuses a session that owes a second factor with `403 mfa_required`. The groups are `ticketRouter` and its subtree, `GET /api/v1/statuses`, `GET /api/v1/dashboard`, `GET /api/v1/reports/kpi`, the admin router's `/statuses` mount, the public catalogue group (through `requireSignedInOrGuestsEnabled`, which runs `RequireMFA` when an actor is present), and the MCP chain in `ProtectMCP`. The public guest form (`GET /api/v1/guest/fields`) builds its viewer without an actor (rule 14). (src: backend/internal/middleware/auth.go#RequireMFA) (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.requireSignedInOrGuestsEnabled) (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/viewer_test.go#TestBuildViewer_NotBuiltForAHalfSignedInSession) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
4. There is no CC kind. A copy recipient is a party on one ticket, `capability.Party`, and the copy party is `PartyCC`. `ticket.Service.Access` gives a viewer that is copied on a ticket the party `PartyCC`, and sets the persona `capability.CC` itself; `Require` then takes `PartyCC` from the viewer's `CC` (set only by `Access.AsCopy`), so `PersonaOf` answers `CC` for a requester or staff member given `PartyCC`. A viewer's `Kind` is never `CC`. (src: backend/internal/domain/capability/capability.go#Party) (src: backend/internal/domain/capability/capability.go#PersonaOf) (src: backend/internal/domain/ticket/visibility.go#Service.Access) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
5. `Viewer.IsStaff` is true for `Staff` and `Admin` only. `Viewer.Who` maps `Staff` and `Admin` to `catalogue.Staff`, `Requester` to `catalogue.Requester`, `Guest` to `catalogue.Guest`, and anything else to `catalogue.Unknown`. (src: backend/internal/domain/viewer/viewer.go#Viewer.IsStaff) (src: backend/internal/domain/viewer/viewer.go#Viewer.Who) (test: backend/internal/domain/viewer/viewer_test.go#TestViewer_IsStaffAndWho)

### Building the viewer

6. `buildViewer` with a nil actor returns the zero `Viewer` (Anonymous) and reads nothing. (src: backend/internal/server/viewer.go#Server.buildViewer) (test: backend/internal/server/viewer_test.go#TestBuildCatalogueViewer_NoActorIsTheGuestForm)
7. With an actor, `buildViewer` sets `Kind` (rule 2), `UserID`, `Machine` and `Scopes` from the actor, `Via` to `web`, or to `api` when `Machine` is true, and `Credential` and `CredentialID` from `CredentialOf`; then it calls `finish`. (src: backend/internal/server/viewer.go#Server.buildViewer) (test: backend/internal/server/viewer_test.go#TestBuildViewer_CredentialViaAndScopes)
8. `CredentialOf` checks the actor in this order: nil is none; a non-zero `ConnectionGrantID` is `oauth_token` with the grant id; a non-zero `APIKeyID` is `api_key` with the key id; a non-zero `OAuthClientRowID` is `oauth_client` with the row id; a non-machine actor is `session` with `uuid.Nil`; a machine actor with none of the ids is none. (src: backend/internal/middleware/credential.go#CredentialOf) (test: backend/internal/middleware/credential_test.go#TestCredentialOf)
9. `finish` reads the eight viewer settings (listed in Data) with one `Snapshot` call. It sets `Levels = catalogue.VisibleLevels(ctx, snapshot, v.Who())`, copies `CopyReach` (`Snapshot.CopyReach`: `admin.CopyReachOf` of `ticket_cc_enabled` and the guest position that `guest_submission_enabled` and `guest_cc_enabled` give) and `TicketCCAttachmentsEnabled` from the snapshot, and, for a `Staff` viewer only, sets `Scope` from `loadScope`. A failure of the settings read or of the scope read returns the zero `Viewer` and an error. (src: backend/internal/server/viewer.go#Server.finish) (src: backend/internal/server/viewer.go#viewerSettings) (test: backend/internal/server/viewer_test.go#TestBuildViewer_OneSettingsRead)
10. `loadScope` returns the zero `Scope` without a query while enforcement is off. While it is on, it calls `groups.StaffScope`, which reads every group the person belongs to and the scope rows of those groups, in one statement (`StaffScopeForUser`, `backend/queries/groups.sql:85`) when the store supports it. It returns `Enforced: true`, every group id (a group with no scope rows included) and every Category/Type rule. An administrator's and a requester's viewer carry no scope. (src: backend/internal/server/viewer.go#Server.loadScope) (src: backend/internal/domain/group/service.go#Service.StaffScope) (src: backend/internal/database/groupstore/groupstore.go#Store.StaffScopeForUser) (src: backend/queries/groups.sql:85) (test: backend/internal/server/viewer_test.go#TestBuildViewer_ScopeOnlyWhenEnforcedAndStaff)
11. The snapshot reads `ticket_scope_enforced` with `Snapshot.TicketScopeEnforced`: no row is off, a stored JSON boolean (or the text `"true"` or `"false"`) is its value, and any other stored value (damaged, `null`, not JSON) is on, through `scopeEnforcedFrom`. Every other boolean the snapshot reads (the four catalogue keys and the three copy switches `guest_cc_enabled`, `ticket_cc_enabled` and `ticket_cc_attachments_enabled`) reads an absent or unparsable value as off. (src: backend/internal/domain/admin/service.go#Snapshot.TicketScopeEnforced) (src: backend/internal/domain/admin/service.go#scopeEnforcedFrom) (src: backend/internal/domain/admin/service.go#Snapshot.bool) (test: backend/internal/domain/admin/snapshot_test.go#TestTicketScopeEnforced_ADamagedValueReadsAsEnforced) (test: backend/internal/domain/admin/snapshot_test.go#TestSnapshot_OtherDamagedValuesStayOff)
12. On the public catalogue group (`GET /categories`, `GET /categories/{id}/types`, `GET /categories/{id}/types/{typeId}/items`) the builder is `buildCatalogueViewer`: a nil actor becomes `Kind: Guest, Via: guest` with the guest's levels and no `GuestTicketID`; an actor is built exactly as `buildViewer` builds it. (src: backend/internal/server/viewer.go#Server.buildCatalogueViewer) (test: backend/internal/server/viewer_test.go#TestBuildCatalogueViewer_NoActorIsTheGuestForm) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
13. `GuestAuth` builds the viewer of a guest link: `Kind: Guest`, `GuestTicketID` the ticket the token resolves to, `GuestCCID` the copy row the token belongs to (`uuid.Nil` for the guest's own link), `Via: guest`, and `Levels` from the `GuestLevels` function, which the server supplies as `guestLevels`: one `Snapshot` of the eight settings of rule 9, then `VisibleLevels(…, Guest)`. A fault reading the levels is `500`, and the handler does not run. With no `GuestLevels` function the levels stay zero. (src: backend/internal/middleware/guestauth.go#GuestAuth) (src: backend/internal/server/viewer.go#Server.guestLevels) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_BuildsAGuestViewer) (test: backend/internal/server/viewer_wiring_test.go#TestGuestRouter_EveryGuestAuthGetsTheLevels)
14. `GET /guest/fields` builds the guest form's viewer itself, after its own `404` (guest submission off) and its per-address throttle: `guestFormViewer` ignores the actor and returns `buildCatalogueViewer(ctx, nil)`, so every caller of that route, signed in or not, is answered as the guest form. (src: backend/internal/server/handler_guest.go#Server.handleGuestFields) (src: backend/internal/server/handler_custom_fields.go#Server.guestFormViewer) (src: backend/internal/domain/capability/exceptions.go#Quirks)
15. On MCP, `ProtectMCP` installs `BuildViewer(s.buildViewer)` innermost, so the viewer is built with `Via` `web` (a session) or `api` (a key, client or connection token); `requestActor` then copies it onto the tool context with `Via` set to `mcp`, whatever the credential. Tools read it with `viewerOf` and never rebuild it. (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/mcp/server.go#requestActor) (src: backend/internal/mcp/server.go#viewerOf) (test: backend/internal/mcp/request_actor_test.go#TestRequestActor_CopiesTheViewerWithViaMCP) (test: backend/internal/server/mcp_viewer_test.go#TestMCP_ToolContextCarriesTheViewerViaMCP)
16. An MCP connection token is accepted only on the MCP chain (`ConnectionAuth` is installed in `ProtectMCP` and not on the `/api` router); its viewer has `Machine` true, `Credential` `oauth_token`, `CredentialID` the connection's id, and `Via` `mcp`. (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/middleware/connection.go#ConnectionAuth) (test: backend/internal/server/mcp_connection_test.go#TestBuildViewer_ConnectionToken) (spec: DESIGN.md, section "A request with a connection token becomes a viewer")
17. `viewerForUser(ctx, u)` builds the viewer of a person who is not the caller: `Kind` from `KindOfRole(u.Role, true)`, `UserID` `u.ID`, no door, no credential, and levels and scope through the same `finish`. Its three callers are `handleAddFollower` (is the person being added able to see the ticket), `StillEntitled` (may a queued follower mail still be sent) and the copy check `OutsideScope` in the copy service's dependencies (`ccDeps`), which asks whether a person a copy is added for can see the ticket under scope. (src: backend/internal/server/viewer.go#Server.viewerForUser) (src: backend/internal/server/handler_followers.go#Server.handleAddFollower) (src: backend/internal/server/ticket_scope.go#Server.StillEntitled) (src: backend/internal/server/handler_ccs.go#Server.ccDeps) (test: backend/internal/server/viewer_test.go#TestViewerForUser_NoCredentialRoleAndScope) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
18. Only `server/viewer.go` and `middleware/guestauth.go` make a `viewer.Viewer` (literal, `var`, `new`, any import alias, dot import); no other production file does. Only `middleware/viewer.go`, `middleware/guestauth.go`, `mcp/server.go` (`requestActor`) and `server/ticket_access.go` (`requireTicketAccess`, for a copy) call `WithViewer`. A test parses every non-test Go file under `backend/internal` and `backend/cmd` to hold this, against two maps: who may make a viewer and who may plant one. (test: backend/internal/server/viewer_wiring_test.go#TestViewer_NoLiteralOutsideTheBuilder) (test: backend/internal/server/viewer_wiring_test.go#TestViewer_TheScanSeesEveryWayToMakeOne)

### Levels

19. `catalogue.VisibleLevels` is the one levels rule. It takes the settings through the `catalogue.Settings` interface, which both `admin.Service` and an `admin.Snapshot` satisfy. `Staff` (staff and administrators) see types and items; `Requester` sees types always and items while `users_show_items` is on; `Guest` sees nothing below the category unless `guest_submission_enabled` and `guests_show_types` are both on, then types, and items as well while `guests_show_items` is on; `Unknown` (anonymous and any undefined kind) sees nothing below the category. The three level switches (`users_show_items`, `guests_show_types`, `guests_show_items`) read off when absent, which is what a fresh install has; migration `000082` stores all three as `true` on an upgraded install (one where a person other than a service account already exists), so an upgrade keeps the levels 1.2 served, and a value already stored is an administrator's choice and wins. (src: backend/internal/domain/catalogue/catalogue.go#VisibleLevels) (src: backend/internal/domain/catalogue/catalogue.go#Settings) (src: backend/internal/database/migrations/000082_cti_levels_on_upgrade.up.sql:20) (test: backend/internal/server/viewer_test.go#TestBuildViewer_LevelsAreTheCataloguePolicy) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
20. Two call sites take levels from `Server.levelsOf` instead of a viewer's `Levels`: `GET /api/v1/site` (`handleGetSiteConfig`, which publishes the guest's `guests_show_types` and `guests_show_items`) and `meView` (`can_choose_item`), which answers `GET /me` (`handleGetMe`), `PATCH /me/email-preferences` (`handleUpdateEmailPreferences`) and `PATCH /me/appearance` (`handleUpdateAppearance`). `GET /api/v1/site` passes `catalogue.Guest`; `meView` passes `catalogue.WhoOfRole` of the account's role and publishes only `Items`. `levelsOf` passes the `admin.Service` itself to `VisibleLevels`, whose four getters (`GuestSubmissionEnabled`, `GuestsShowTypes`, `GuestsShowItems`, `UsersShowItems`) drop the error of `GetBool` and read a failed read as off, so a fault there narrows the levels; it does not answer `500` (edge case 16). The other guest-facing call sites do not use it: `POST /guest/tickets` reads the levels through `guestLevels` and answers a fault through `handleError` (rule 27), and a guest's follow-up reads the levels `GuestAuth` built (rule 24). (src: backend/internal/server/server.go#Server.levelsOf) (src: backend/internal/server/server.go#Server.handleGetSiteConfig) (src: backend/internal/server/handler_me.go#Server.meView) (src: backend/internal/server/handler_me.go#Server.handleGetMe) (src: backend/internal/server/handler_me.go#Server.handleUpdateEmailPreferences) (src: backend/internal/server/handler_me.go#Server.handleUpdateAppearance) (src: backend/internal/domain/admin/service.go#Service.UsersShowItems) (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_SiteReportsTheEffectiveGuestLevels) (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_MeReportsWhetherTheItemIsOffered) (test: backend/internal/server/handler_catalogue_policy_matrix_test.go#TestCataloguePolicy_MatrixOverTicketRoutes)

### The shared doors

21. REST and MCP call the same five `Server` methods: `CreateTicket`, `AddReply`, `CreateFollowUp`, `ListTickets` and `TicketView`. Outside tests they have ten call sites: the five REST handlers `handleCreateTicket`, `handleAddReply`, `handleCreateFollowUp`, `handleListTickets` and `handleGetTicket` in `server/handler_tickets.go`, and the five MCP tool handlers of the same names in `mcp/server.go`, which call them through the `Doors` interface. (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/mcp/server.go#Doors) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
22. `CreateTicket` runs in this order: `ShapeCreate`; refuse a viewer with no `UserID` (`ErrNoUserIdentity`, `403 user_identity_required`); the Idempotency-Key, when the request carries one (rule 53); `ValidateClassification`; `CheckCreation` of the custom fields; `ResolveOnBehalf` when a reporter id or email was sent, else the caller is the reporter; the tracking prefix and the routing; `tickets.Create` (with the key's claim, written in the create's own transaction); `SetCreationValues` (best effort, except that a failure for a ticket that was to hold a required value is `FiledIncompleteError`, `500 internal_error` naming the tracking number); `FilterForViewer`. The copy fields (`cc`, `cc_can_reply`) travel into the create input with the staff flag. (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#writeDoorError) (test: backend/internal/server/handler_create_door_test.go#TestCreate_DoorRefusesInOrder) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
23. `AddReply` and `CreateFollowUp` take the ticket the route already resolved and still refuse a ticket the viewer may not open. `AddReply` runs in this order: `tickets.Access` (rule 48), answering the store's own not-found error (`404 not_found`) when the access is not open (a `Guest` viewer is refused the same way, because a guest link has its own routes); a copy recipient is shaped as a copy (`CopyViewer`) before `ShapeReply` reads the viewer; `ShapeReply`; the Idempotency-Key, when the request carries one and the viewer has an account (rule 53), before any budget is charged, so a replay spends none; for a signed-in copy, the body rules and then the copy row's hourly reply charge (`cc-reply`, `429 rate_limited`); a viewer with no account behind it is refused (`ticket.ActorOf`, `403 user_identity_required`); for the ticket's own requester (not staff, not a copy), the body rules and then the ticket's hourly reply charge (`requester-reply`, 20 an hour a ticket, `requesterReplyPerHour`, `429 rate_limited` with `Retry-After`); the recipient, the reopen window and the reply (`AddReply`). A refused shape, body or identity spends nothing and stores nothing. `CreateFollowUp` asks `ticket.CanView` for the original ticket first (not `Access`, so a copy recipient's row does not open it here: a copy's follow-up is a `404`), then `capability.Require(v, TicketFollowUp)` (a copy's CC cell is `Refused`, but `CanView` has already answered), then `ActorOf`. (src: backend/internal/server/doors.go#Server.AddReply) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (src: backend/internal/server/doors.go#Server.chargeCopyReply) (src: backend/internal/server/doors.go#Server.chargeRequesterReply) (src: backend/internal/server/cc_mail.go#requesterReplyPerHour) (src: backend/internal/domain/ticket/actor.go#ActorOf) (test: backend/internal/server/handler_reply_door_test.go#TestDoors_RefuseATicketTheViewerMayNotOpen) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_IsBudgetedPerTicket) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_RefusedIsNotCharged) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_StaffAreNotCharged) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_ACopyIsChargedItsRowOnly)
24. `CreateFollowUp` sends a `Requester` viewer down `CreateRequesterFollowUpKeeping`, which keeps only what the requester's levels show of the original's classification (`followUpKeep`), and every other kind down `CreateFollowUp`. A staff or administrator follow-up of a guest's closed ticket spends one unit of the staff member's hourly on-behalf budget (`chargeGuestFollowUp`, `429 rate_limited`) before the create. The channel is worked out from the viewer (`ChannelFor`), never from the original ticket. The guest's own follow-up route (`POST /guest/follow-up`) reads its levels from the viewer `GuestAuth` built. (src: backend/internal/server/doors.go#Server.CreateFollowUp) (src: backend/internal/server/doors.go#Server.chargeGuestFollowUp) (src: backend/internal/server/handler_guest.go#Server.handleGuestFollowUp) (src: backend/internal/server/handler_tickets.go#Server.followUpKeep)
25. `ListTickets` runs: `ParseListFilter`; `Filter.AllowedForViewer`; the SLA setting, only when the request filters or sorts by SLA (a refusal `SLA tracking is off` when it is off); `TicketVisibility(v)`, and `Filter.Copies` set to the viewer's `CopyReach` when the listing is reporter-only, which lets the `cc` and `all` relations take the tickets the viewer is copied on (`Filter.TakesCopied`, `Filter.TakesReported`; a guest's tickets are among them only where the reach says so, `Copies.Reaches(true)` in the store's copied-ticket query); `ParseScope` with the surface's default (REST `mine`, MCP `visible`); `ResolveQueue`; paging by `pageLimitsFor(v)` and `pageValues` (REST default 100 and maximum 200, MCP default 20 and maximum 100, chosen by `v.Via == mcp`); `IncludeInternal = v.IsStaff()`; the store query (`ListFilteredWithMeta`); and, when the reply search ran to the end, the reply excerpts for the page (`ReplyMatches`). The answer is the tickets as stored; the surface shapes them. (src: backend/internal/server/doors.go#Server.ListTickets) (src: backend/internal/server/handler_tickets.go#pageLimitsFor) (src: backend/internal/server/handler_tickets.go#pageValues) (src: backend/internal/domain/ticket/filter.go#Filter.AllowedForViewer) (src: backend/internal/domain/ticket/filter.go#Filter.TakesCopied) (src: backend/internal/domain/ticket/filter.go#Filter.TakesReported) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
26. `TicketView` assumes the caller already decided the viewer may open the ticket. It builds the staff extras only for a staff or admin viewer (`actorOfViewer` returns nil for anybody else), and for a closed ticket the follow-up link only for the follow-up the viewer may open (`FollowUpOf` with `CanView`). It adds the conversation, links and custom field values only when `withThread` is true (REST `GET /tickets/{id}` passes false, MCP `get_ticket` passes true), and cuts the whole with `FilterForViewer`. (src: backend/internal/server/doors.go#Server.TicketView) (src: backend/internal/server/doors.go#actorOfViewer) (src: backend/internal/server/doors.go#Server.addThread)
27. The guest routes do not call the five doors. `POST /guest/tickets` builds its own `ticket.CreateInput` and calls the ticket service's `Create`, with levels from `guestLevels` and no viewer. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket)

### What a create and a reply may set

28. `ShapeCreate` runs in this order and is pure: `Require(TicketCreate)`; `Require(TicketCreateCC)` when `cc` or `cc_can_reply` was sent; `Require(TicketCreateOnBehalf)` when `reporter_user_id` or `reporter_email` was sent; `ChannelFor`; a `cc_can_reply` from anybody who is not staff is refused (`cc_can_reply is set by staff only`); a subject that is not blank after trimming (`subject is required`); a `category_id` that is not the nil UUID (`category_id is required`); then, for a viewer that is not staff, the cuts of rule 29. Authorisation comes before validation. (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
29. For a viewer that is not staff, `ShapeCreate` clears `priority` (the create door then files at `medium`), clears `type_id` and `item_id` when `Levels.Types` is false, and clears `item_id` when `Levels.Items` is false. A `Requester` gets one warning `{"field": <member>, "reason": "not_offered"}` per member that was sent and cut, in the order `priority`, `type_id`, `item_id`; a blank priority, or `medium` in any letter case after trimming spaces, is not a warning. Any other kind gets no warning. (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (src: backend/internal/domain/ticket/create_rules.go#ReasonNotOffered) (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate)
30. `ChannelFor` records `mcp` for an MCP viewer, `guest` for a guest or anonymous viewer, `api` for a machine credential, `web` otherwise. A sent `source_channel` is accepted only as `"phone"`, from a caller that is not an MCP, guest, anonymous or machine viewer, while filing on someone's behalf (`reporter_user_id` or `reporter_email`); anything else sent is refused `400` (over MCP and from a machine credential in words of their own). (src: backend/internal/domain/ticket/create_rules.go#ChannelFor) (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate)
31. The create answer is the ticket's own keys with a `warnings` array added only when there is a warning. Custom-field warnings follow the request-member warnings. The custom field package sorts its warnings by `field_id`, and each carries `"field": "custom_fields"` unless the field package named another member. (src: backend/internal/domain/ticket/create_rules.go#CreatedTicket.MarshalJSON) (src: backend/internal/server/doors.go#customFieldWarnings) (src: backend/internal/domain/customfield/service.go#Service.SetCreationValues) (test: backend/internal/domain/ticket/create_rules_test.go#TestCreatedTicket_MarshalJSON)
32. `ShapeReply` runs in this order and is pure: `Require(TicketReplyPublic)`; for a copy recipient, a read-only tier (`CCRead`) is refused with `403 forbidden`, `you were copied on this ticket to read it`, and an internal note from a copy is refused with `403 forbidden`, `only staff can post internal notes`; `Require(TicketReplyInternal)` when `internal` is true; a `notify_customer: false` from a caller for whom `Allowed(TicketReplySilent)` is false is sent with notify on and gets the warning `{"field": "notify_customer", "reason": "not_offered"}`; an internal note never notifies; a body that is blank after trimming is refused `400` (`body is required`). (src: backend/internal/domain/ticket/reply_rules.go#ShapeReply) (src: backend/internal/domain/ticket/reply_rules.go#copyReadOnly) (src: backend/internal/domain/ticket/reply_rules.go#copyNoInternal) (test: backend/internal/domain/ticket/reply_rules_test.go#TestShapeReply) (test: backend/internal/domain/ticket/cc_reply_test.go#TestReply_ReadOnlyCCRefused)

### Shaping the answer

33. `FilterForViewer(v, x)` returns `x` unchanged for staff and admin, applies the guest list for a `Guest`, and for every other kind (requester, anonymous, any undefined kind) keeps only the requester's allowed and wrapper keys, less `type_id` when `Levels.Types` is false and less `item_id` when either level is false. The requester's lists in `requester_view.go` hold 13 allowed ticket keys, 12 never keys and 7 wrapper keys; the guest's hold 5 ticket keys and 3 wrapper keys. [[requester-view-and-visibility]] lists every key. (src: backend/internal/domain/ticket/requester_view.go#FilterForViewer) (src: backend/internal/domain/ticket/requester_view.go#requesterTicketKeys) (test: backend/internal/domain/ticket/requester_view_test.go#TestRequesterKeys_EveryTicketKeyIsClassified) (test: backend/internal/domain/ticket/viewer_shapes_test.go#TestFilterForViewer_AnonymousFailsClosed)
34. `RepliesFor` gives staff and admin every reply as built, with a copy's address where a copy wrote one; a `Requester` gets no internal note and the six keys `id`, `body`, `body_format`, `created_at`, `author_name` and `copy_recipient` (four keys never: `author_id`, `ticket_id`, `internal`, `notify_customer`); a copy gets the requester's shape, and the internal notes only at the `CCReplyNotes` tier, where each reply also carries `internal` (`copyNotesReply`); every other kind gets no internal note and the guest shape `id`, `body`, `body_format`, `created_at`, `from_you`, `side`. (src: backend/internal/domain/ticket/requester_view.go#RepliesFor) (src: backend/internal/domain/ticket/requester_view.go#requesterReplyKeys) (src: backend/internal/domain/ticket/requester_view.go#seesNotes) (test: backend/internal/domain/ticket/viewer_shapes_test.go#TestRepliesFor_AnythingButARequesterFailsClosedToTheGuestShape) (test: backend/internal/domain/ticket/viewer_shapes_test.go#TestRepliesFor_RequesterDropsAuthorIDAndNotify)
35. `AttachmentsFor` gives staff and admin the row plus `quarantined`; anybody else gets the 11 keys of `requesterAttachmentKeys` (2 keys never). `LinksFor` gives anybody who is not staff an empty list, gives an administrator and a staff member with enforcement off every link, and gives a scoped staff member only the links whose two ends `CanView` admits. (src: backend/internal/domain/ticket/requester_view.go#AttachmentsFor) (src: backend/internal/domain/ticket/requester_view.go#LinksFor) (test: backend/internal/domain/ticket/viewer_shapes_test.go#TestLinksFor_StaffInScopeDropsInvisibleOtherEnd) (test: backend/internal/domain/ticket/viewer_shapes_test.go#TestLinksFor_NotStaffGetsNone) (test: backend/internal/domain/ticket/viewer_shapes_test.go#TestAttachmentsFor_RequesterNeverReputation)

### Visibility

36. `ticket.CanView(t, v)` answers: `Admin` always; `Requester` when `UserID` is not nil and equals `reporter_user_id`; `Staff` always while `Scope.Enforced` is false, else when `UserID` is not nil and the ticket is reported by them, assigned to them, assigned to a group in `Scope.GroupIDs`, or its category (and, for a typed rule, its type) is covered by a rule in `Scope.Scopes`; every other kind never. A copy's row does not enter `CanView`; a copy reaches the ticket through `Access` (rule 48). Items do not enter the rule. (src: backend/internal/domain/ticket/visibility.go#CanView) (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_Staff) (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_AnonymousAndGuestSeeNothing) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
37. `ticket.TicketVisibility(v)` is the list query's mode for the same rule: `VisibilityAll` for `Admin` and for `Staff` with enforcement off, `VisibilityScoped` for `Staff` with enforcement on, and `VisibilityReporter` for every other kind. (src: backend/internal/domain/ticket/visibility.go#TicketVisibility) (test: backend/internal/domain/ticket/visibility_test.go#TestTicketVisibility) (test: backend/internal/domain/ticket/visibility_test.go#TestTicketVisibility_AgreesWithCanView)
38. The store turns the mode into two flags of `ListTicketsFiltered`: `unrestricted` (all), `reporter_only` (reporter), and neither (scoped). In the scoped arm the SQL admits a ticket reported by the actor, assigned to the actor, assigned to one of the actor's groups, in a category a scope row with no type covers, or in a category and type pair a typed scope row covers. The scoped predicate is written 13 times in 9 queries of `backend/queries/tickets.sql`, all fed from the visibility parameters that `Store.filterParams` builds: twice in `ListTicketsFiltered` (lines 348 and 443), twice in `CountTicketsFiltered` (617 and 712), twice in `TicketVolumeByDay` (868 and 902), twice in `KPIPeriod` (961 and 1009), and once each in `KPICreatedByCategory` (1069), `KPICreatedByPriority` (1115), `KPIOpenByAge` (1157), `KPIOpenByAssignee` (1198) and `KPIOpenByGroup` (1237). A rebuilder who writes it in only some of these leaves the list, the count, the dashboard trend or the KPI reports unscoped for some callers. (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams) (src: backend/queries/tickets.sql:273) (src: backend/queries/tickets.sql:348) (src: backend/queries/tickets.sql:1237) (test: backend/internal/database/ticketstore_search_test.go#TestListFiltered_ScopedVisibility)
39. For the scoped arm the store reads the actor's groups and scope rows again at query time (`ListGroupsForUser`, `ListStaffScopeRows`, `ticketstore.go` in `filterParams`); it does not read the viewer's `Scope`. The rule is the same as `CanView`'s: the same five conditions, with a nil `type_id` on a scope row covering the whole category. (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams) (src: backend/queries/tickets.sql:265)

### A ticket the caller may not open

40. Every route under `/api/v1/tickets/{id}` passes `requireTicketAccess`, which resolves `{id}` (UUID or tracking number, any case) and answers a ticket the viewer may not open with exactly the error a missing ticket gets: `404 not_found`, the same message with the identifier in its canonical form (`ticket.CanonicalIdentifier`). (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (src: backend/internal/server/ticket_access.go#ticketNotFound) (test: backend/internal/server/handler_ticket_access_test.go#TestTicketNotFound_BodyMatchesAGenuinelyMissingTicket) (test: backend/internal/server/handler_ticket_access_test.go#TestTicketSubtree_RefusesAnUnrelatedReportingUser)
41. MCP's `resolveTicket` applies the same rule. The six tools that take a ticket (`get_ticket`, `list_attachments`, `add_reply`, `assign_ticket`, `update_ticket_status`, `create_follow_up`) call it: a ticket the viewer may not open (`Access` not open) gets `notFoundFor`, which equals the store's not-found text character for character when the identifier has identifier shape (letters and digits joined by single hyphens, at most 64 bytes). For any other text `notFoundFor` answers `not found: ticket` and echoes nothing. Text longer than 64 bytes after trimming is answered `invalid <argument>` (for example `invalid ticket_id`) before any lookup, so it is not a not-found answer at all. Capability checks come before the lookup in `add_reply` (for an internal note), and before and again after it (as a copy) in `assign_ticket` and `update_ticket_status`, and before and after it in `list_attachments` (`TicketAttachmentsRead`). `create_follow_up` asks `capability.Require` inside the door, not before the lookup. (src: backend/internal/mcp/server.go#Server.resolveTicket) (src: backend/internal/mcp/server.go#notFoundFor) (src: backend/internal/mcp/server.go#Server.handleAddReply) (src: backend/internal/mcp/server.go#Server.handleAssignTicket) (src: backend/internal/mcp/server.go#Server.handleUpdateTicketStatus) (src: backend/internal/mcp/server.go#Server.handleListAttachments) (test: backend/internal/mcp/error_text_test.go#TestNotFoundFor_HiddenAndMissingAreTheSameWords) (test: backend/internal/mcp/error_text_test.go#TestNotFoundFor_EchoesOnlyAnIdentifierShape)
42. A guest token that does not resolve, names a closed ticket on a write route, or resolves to an id that is not a non-nil UUID gets one byte-identical `404 not_found` (`not found`). Read routes (`GET /guest/ticket`, `GET /guest/ccs`, `DELETE /guest/ccs/{ccId}`, `POST /guest/follow-up`) resolve with `resolveGuestToken`, which admits a closed ticket. Write routes (`POST /guest/replies`, `POST /guest/attachments`, `POST /guest/ccs`) resolve with `resolveGuestTokenForWrite`, which answers a closed ticket as not found. (src: backend/internal/middleware/guestauth.go#GuestAuth) (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/server/routes.go#Server.resolveGuestTokenForWrite) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_ANonUUIDTicketIsRefusedLikeABadToken)
43. The `404` hides only whether the ticket exists. A caller who can open the ticket and lacks the capability for the action gets the capability's `403` (for example a requester's internal note: `403 forbidden`, "only staff can post internal notes"). (src: backend/internal/server/respond.go#handleError) (test: backend/internal/domain/ticket/reply_rules_test.go#TestShapeReply)

### Failing closed

44. A request no builder ran for reads the zero `Viewer` from `GetViewer`, which is Anonymous: `CanView` false, `TicketVisibility` reporter-only, persona Anonymous. (src: backend/internal/middleware/viewer.go#GetViewer) (test: backend/internal/middleware/viewer_test.go#TestGetViewer_AbsentIsAnonymous)
45. A build that fails answers `500 internal_error` in the API envelope, logs the cause, and does not run the handler; `GuestAuth` does the same when the guest levels cannot be read, and when the token lookup itself faults. (src: backend/internal/middleware/viewer.go#BuildViewer) (src: backend/internal/middleware/guestauth.go#GuestAuth) (test: backend/internal/middleware/viewer_test.go#TestBuildViewer_ErrorIs500InternalError) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_LevelsAreReadOnlyForAGoodTokenAndAFaultIs500) (test: backend/internal/server/viewer_test.go#TestBuildViewer_AFaultIsAnError)
46. MCP's `Doors` default, used when none is supplied, refuses every call with `ticket.ErrForbidden`, and its tool filter lists nothing to a viewer that is not a requester, staff or admin. (src: backend/internal/mcp/server.go#deniedDoors) (src: backend/internal/mcp/envelope.go#Server.toolFilter) (test: backend/internal/mcp/authz_test.go#TestNew_WithoutDoors_DeniesByDefault) (test: backend/internal/mcp/envelope_test.go#TestToolsList_PerCaller)
47. `GET /dashboard` reads the `tz` query first (`parseTZ`: absent or empty is `UTC`; a value that fails `validTZ` is `400 bad_request`, `invalid tz`), and then answers `401 unauthorized`, `authentication required`, to a viewer `ticket.ActorOf` cannot name (no account kind, or a nil `UserID`) instead of answering it as somebody with less (edge case 17). (src: backend/internal/server/handler_dashboard.go#Server.handleGetDashboard) (src: backend/internal/server/tz.go#parseTZ) (src: backend/internal/domain/ticket/actor.go#ActorOf) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_TZ) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")

### Copy recipients

These rules are the viewer's share of the copy feature. The copy rows, their lifecycle and the
copy routes are in [[copy-recipients]].

48. `ticket.Service.Access(v, t)` decides how a viewer reaches a ticket, first rule that holds: (a) `CanView` holds, and the viewer's persona is its own (`PartyNone`); (b) the viewer's `CopyReach` reaches the ticket (`CopyReach.Reaches(t.GuestEmail != nil)`: `ticket_cc_enabled` is on, the guest position is not Off, and a guest's ticket needs the position Guest submission), the viewer has a `UserID`, its kind is `Requester` or `Staff`, and a copy row for the ticket names that user and the account is not deleted, not disabled and not a service account (`LinkedCCFor`, query `GetLinkedTicketCC`): the `CC` persona, `PartyCC`, the row's id, and the tier `EffectiveCCAccess` gives that row for the viewer's kind; (c) otherwise the ticket is not open. The copy row is read only after `CanView` says no. (src: backend/internal/domain/ticket/visibility.go#Service.Access) (src: backend/internal/domain/viewer/viewer.go#CopyReach.Reaches) (src: backend/internal/domain/ticket/cc.go#EffectiveCCAccess) (src: backend/internal/database/ticketstore/ccs.go#Store.LinkedCCFor) (src: backend/queries/ticket_ccs.sql:62) (test: backend/internal/domain/ticket/access_test.go#TestAccess_Table) (test: backend/internal/domain/ticket/access_test.go#TestAccess_CopyFollowsReach) (test: backend/internal/domain/viewer/viewer_test.go#TestCopyReach_Reaches) (test: backend/internal/domain/ticket/access_test.go#TestAccess_NoCCQueryForReporterOrStaffInScope) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
49. `Access.AsCopy(v)` leaves `v` unchanged for any persona other than `CC`. For `CC` it sets `Kind` to `Requester`, clears `Scope`, and sets `CC` to the copy party (`RowID`, `Access`); the identity, credential and door are unchanged, so every requester rule applies to the copy. `Service.CopyViewer` does the same and, for the `CC` persona only, sets `Levels` to the requester's levels (`copyLevels` with `catalogue.Requester`). The server's `New` wires `copyLevels` (`SetCopyLevels`) to `VisibleLevels` over the `admin.Service`, not over a snapshot, so a settings fault there narrows as in rule 20 (edge case 16). (src: backend/internal/domain/ticket/visibility.go#Access.AsCopy) (src: backend/internal/domain/ticket/visibility.go#Service.CopyViewer) (src: backend/internal/domain/ticket/service.go#Service.SetCopyLevels) (src: backend/internal/server/server.go#New) (test: backend/internal/domain/ticket/access_test.go#TestAsCopy_IsRequesterShaped) (test: backend/internal/domain/ticket/access_test.go#TestCopyViewer_CarriesTheRequesterLevels) (test: backend/internal/domain/ticket/cc_reply_test.go#TestAsCopy_CarriesTheTier)
50. `requireTicketAccess` opens a ticket for a copy recipient with `Access`. When the persona is `CC`, it replaces the request's viewer with `CopyViewer` and, when there is an actor, replaces the actor's role with `user` for the rest of the request, so every staff-only rule below it reads the copy as a requester. (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (test: backend/internal/server/ticket_cc_access_test.go#TestCCPersona_StaffCopyGetsTheCopyViewAndNoPower)
51. `ticket.ActorOf` gives the copy's actor the copy row (`CCID`) and tier (`CCTier`) when the viewer carries a `CC` party, and `Actor.RequesterSide` is true for any actor with a copy row, whatever its role. (src: backend/internal/domain/ticket/actor.go#ActorOf) (src: backend/internal/domain/ticket/actor.go#Actor.RequesterSide) (test: backend/internal/domain/ticket/cc_reply_test.go#TestActorOf_CarriesTheCopyRowAndTier)
52. A copy's own guest link (`GuestAuth` with a non-nil `GuestCCID`) reaches its ticket through the guest routes, not through `Access`. The viewer it builds has `Kind` `Guest`, so `CanView` is false for it, and the copy's own words are labelled `you` by `guestSide` only on that link. (src: backend/internal/middleware/guestauth.go#GuestAuth) (src: backend/internal/domain/ticket/requester_view.go#guestSide) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_BuildsAGuestViewer) (test: backend/internal/domain/ticket/cc_reply_test.go#TestGuestReply_SideAndFromYouPerViewer)

### The Idempotency-Key

53. A create or a reply may carry an `Idempotency-Key` (1.3.0), on REST as a header and on MCP as the `idempotency_key` argument of `create_ticket` and `add_reply`. A key is 1 to 128 visible ASCII characters (0x21 to 0x7E, `ticket.ValidIdempotencyKey`); on REST an empty value, one longer, one with another character, or the header sent twice is `400 invalid_idempotency_key`, decided before the body is read; on MCP the same words refuse the call, and a value that is not a string is refused as any argument of the wrong type is. The key is the caller's own: the claim is held per account (`UserID`) and per scope (`tickets.create`, `tickets.reply` on REST; `mcp.create_ticket`, `mcp.add_reply` on MCP: REST and MCP do not share a key), so another account's identical key makes its own, and a session and an API key of one account share one. The request is hashed (SHA-256 of the scope, the ticket in the path, `uuid.Nil` for a create, and the decoded request encoded as JSON with map members in key order, not the key itself), so spacing and member order do not matter. (src: backend/internal/domain/ticket/idempotency.go#ValidIdempotencyKey) (src: backend/internal/domain/ticket/idempotency.go#NewRequestKey) (src: backend/internal/server/doors.go#readIdempotencyKey) (src: backend/internal/mcp/server.go#idempotencyKeyArg) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_MalformedIs400BeforeTheBody) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_KeyOrderAndSpacingAreTheSameRequest) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_OtherAccountSameKeyMakesItsOwn) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_SessionAndAPIKeyOfOneAccountShareTheKey)
54. The door looks the key up (`lookupKey`) after the identity check and before anything spends a budget or reads a setting. A key already used for this request replays: the answer is the ticket (or the reply) the first request made, read now, shaped for the caller now, with no warnings and nothing written, audited, announced or mailed, and no on-behalf, copy or requester-reply unit spent; REST marks it with the response header `Idempotent-Replayed: true`, MCP with `"replayed": true` among the result's members. A key already used for another request (a different hash) is refused `422 idempotency_key_reused` ("this Idempotency-Key was already used for a different request"). A new key is claimed as the first statement of the create's or the reply's own transaction, so the key exists exactly when the ticket or the reply does; a request refused or failed stores no key. When another request took the key between the lookup and the claim (`ErrIdempotencyKeyTaken`), the door looks it up again and replays or refuses the same way. A replay still needs the caller to be able to open the ticket (`Access`): a ticket the caller can no longer open, or that is gone, is `404`; a reply the caller cannot hold (an internal note, for somebody who may no longer read notes) is `404`. A credential with no account behind it is refused before its key is looked at. Keys are kept at least 24 hours (`IdempotencyKeyTTL`) and removed by the hourly housekeeping (`ticketSvc.SweepExpiredIdempotencyKeys`, in the same sweep as the sessions). (src: backend/internal/server/doors.go#Server.lookupKey) (src: backend/internal/server/doors.go#Server.replayCreate) (src: backend/internal/server/doors.go#Server.replayReply) (src: backend/internal/server/doors.go#idempotentReplayedHeader) (src: backend/internal/domain/ticket/idempotency.go#IdempotencyKeyTTL) (src: backend/internal/mcp/server.go#replayedAnswer) (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:1) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_CreateTwiceMakesOneTicketAndReplaysIt) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplyTwiceMakesOneReply) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_DifferentBodyIs422) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplaySpendsNoOnBehalfUnit) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayMailsNobody) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayOfATicketTheCallerCanNoLongerOpenIs404) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ConcurrentDuplicatesMakeOneTicket) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ARefusedRequestStoresNothing)

## Edge cases

1. A staff session that owes a second factor asks a route that builds a viewer: `403 mfa_required`, and no viewer is built. (test: backend/internal/server/viewer_test.go#TestBuildViewer_NotBuiltForAHalfSignedInSession)
2. A role nobody recognises (`auditor`) on a fully signed-in session: a `Requester` viewer with the requester's levels. (test: backend/internal/server/viewer_test.go#TestBuildViewer_LevelsAreTheCataloguePolicy)
3. A nil actor on `GET /categories` while guest submission is on: a `Guest` viewer with the guest's levels; the same nil actor anywhere else: the zero viewer. (test: backend/internal/server/viewer_test.go#TestBuildCatalogueViewer_NoActorIsTheGuestForm)
4. The settings read is cancelled: the builder returns an error and the middleware answers `500`. (test: backend/internal/server/viewer_test.go#TestBuildViewer_AFaultIsAnError) (test: backend/internal/middleware/viewer_test.go#TestBuildViewer_ErrorIs500InternalError)
5. A staff member in a group with no scope rows, enforcement on: the group id is still in `Scope.GroupIDs` (which is what lets `CanView` admit a ticket assigned to that group). (test: backend/internal/server/viewer_test.go#TestBuildViewer_ScopeOnlyWhenEnforcedAndStaff)
6. A stored `ticket_scope_enforced` of `"yes"`, `1`, `null`, `{` or the empty string: read as on. (test: backend/internal/domain/admin/snapshot_test.go#TestTicketScopeEnforced_ADamagedValueReadsAsEnforced)
7. A requester sends `"priority": "high"`: filed at `medium`, answer carries `{"field":"priority","reason":"not_offered"}`. A guest viewer sending the same is told nothing. (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate)
8. A requester sends `notify_customer: false`: the reply mails the requester and the answer carries the `notify_customer` warning. (test: backend/internal/domain/ticket/reply_rules_test.go#TestShapeReply)
9. A requester reads a ticket that is not theirs, by UUID or by tracking number: `404` whose body matches a missing ticket's for the same identifier. (test: backend/internal/server/handler_ticket_access_test.go#TestTicketNotFound_BodyMatchesAGenuinelyMissingTicket)
10. A staff member outside their scope (enforcement on) asks any read route of the ticket: `404`. (test: backend/internal/server/handler_ticket_access_test.go#TestTicketSubtree_RefusesStaffOutsideTheirScope)
11. The viewer `{Kind: Guest, GuestTicketID: t}` asks `CanView` for its own ticket: false; guest routes check the token's ticket themselves. (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_AnonymousAndGuestSeeNothing)
12. A follower is added who could not see the ticket under scope: `422 follower_cannot_view_ticket`, decided with `viewerForUser`. (test: backend/internal/server/handler_followers_add_test.go#TestAddFollower_TheTargetMustBeAbleToSeeTheTicketUnderScope)
13. The test sends `GET /health`, `GET /api/v1/site`, `GET /api/v1/logo`, `GET /api/v1/setup/status`, `POST /api/v1/auth/login`, `GET /api/v1/auth/providers` and `GET /api/v1/guest/ticket` with no credential, a staff session and an API key: none of them builds a viewer through `BuildViewer`. (test: backend/internal/server/viewer_test.go#TestBuildViewer_NotInstalledOnHealthSiteLogoAuth)
14. A staff member who is copied on a ticket outside their scope, while their copy reaches the ticket (`ticket_cc_enabled` on and the guest position not Off): they reach the ticket as a copy, a requester with the copy party, and their staff rights on it are not used. With `ticket_cc_enabled` off, or the position Off, `Access` finds the ticket not open. (test: backend/internal/domain/ticket/access_test.go#TestAccess_Table) (test: backend/internal/domain/ticket/access_test.go#TestAccess_CopyFollowsReach) (test: backend/internal/server/ticket_cc_access_test.go#TestCCPersona_StaffCopyGetsTheCopyViewAndNoPower)
15. A copy on a read-only (`CCRead`) row replies through its link: `403 forbidden`, and nothing is stored. (test: backend/internal/domain/ticket/cc_link_reply_test.go#TestAddCopyReplyByLink_ReadOnlyIsForbidden)
16. A settings read fails while `GET /api/v1/site`, `GET /api/v1/me`, `PATCH /api/v1/me/email-preferences` or `PATCH /api/v1/me/appearance` works out its levels, or while `CopyViewer` shapes a copy: each switch whose read failed reads as off, so the levels narrow (a staff or administrator `Who` reads no switch and keeps every level), and the answer is not `500` (rules 20 and 49). (src: backend/internal/server/server.go#Server.levelsOf) (src: backend/internal/domain/admin/service.go#Service.UsersShowItems) (src: backend/internal/domain/admin/service.go#Service.GuestSubmissionEnabled) (src: backend/internal/server/server.go#New)

> [!question] No test pins this.

17. A viewer `ticket.ActorOf` cannot name (no account kind, or a nil `UserID`) reaches `GET /api/v1/dashboard` with a valid `tz`: `401 unauthorized`, `authentication required` (rule 47). (src: backend/internal/server/handler_dashboard.go#Server.handleGetDashboard) (src: backend/internal/domain/ticket/actor.go#ActorOf)

> [!question] No test pins this.

## Flows

```mermaid
flowchart TD
    A[Request on /api] --> O[origin guard]
    O --> AU[SessionAuth, APIKeyAuth, BearerAuth: attach actor or nothing]
    AU --> CG[CleanupOnlyGate: restricted session refused 403 mfa_cleanup_required unless allow-listed]
    CG --> AL[ActorLimit, Provenance]
    AL --> G{Route group}
    G -->|/tickets, /statuses, /dashboard, /reports/kpi, /admin/statuses| RR[RequireRole, RequireMFA, RequireResource]
    RR --> BV[BuildViewer: buildViewer]
    G -->|/categories tree| CS[requireSignedInOrGuestsEnabled, catalogueScope]
    CS --> BC[BuildViewer: buildCatalogueViewer]
    G -->|/guest token routes| GA[GuestAuth: Guest viewer bound to one ticket]
    G -->|GET /guest/fields| GF[404 gate, throttle, then BuildViewer: guestFormViewer]
    G -->|every other group| NV[no viewer: GetViewer is Anonymous]
    BV --> TA{path under /tickets/id?}
    TA -->|yes| RTA[requireTicketAccess: Access, then CanView or copy party, or 404]
    TA -->|no| H[handler]
    RTA --> H
    BC --> H
    GA --> H
    GF --> H
    H --> D[shared door or domain rule, given the viewer]
```

Caption: where a REST request gets its viewer, and the gate a ticket route passes. The root chain
identifies the caller and, through the cleanup gate (`CleanupOnlyGate`), refuses a restricted session
every route outside its allow-list with `403 mfa_cleanup_required` (see [[mfa-totp]]). Before the origin
guard the root chain runs the client address, request id, recoverer, logger and security headers, and
between the guard and the authenticators the reputation deadline; none of them decides access. Each group
then adds its own checks and the builder. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/routes.go#Server.guestRouter)

```mermaid
sequenceDiagram
    participant MW as BuildViewer
    participant B as buildViewer
    participant C as CredentialOf
    participant F as finish
    participant S as admin Snapshot
    participant L as loadScope
    MW->>B: actor (or nil)
    alt actor is nil
        B-->>MW: zero Viewer (Anonymous)
    else actor present
        B->>B: Kind = KindOfRole(role, MFAPassed and not MustChangePassword)
        B->>B: Via = web, or api if Machine
        B->>C: actor
        C-->>B: Credential, CredentialID
        B->>F: viewer
        F->>S: eight keys, one statement
        alt read fails
            F-->>MW: error, then 500 internal_error
        else read ok
            F->>F: Levels = VisibleLevels(snapshot, Who)
            F->>F: CopyReach, TicketCCAttachmentsEnabled from snapshot
            opt Kind is Staff
                F->>L: UserID, TicketScopeEnforced
                L-->>F: zero Scope, or groups and rules (one statement)
            end
            F-->>MW: viewer, stored on the request
        end
    end
```

Caption: the order `buildViewer` and `finish` follow. A scope read that fails also returns an error and a `500`. (src: backend/internal/server/viewer.go#Server.buildViewer) (src: backend/internal/server/viewer.go#Server.finish) (src: backend/internal/middleware/viewer.go#BuildViewer)

```mermaid
flowchart LR
    M[Request on /mcp] --> OG[origin guard]
    OG --> EN[mcp_enabled: off is 404]
    EN --> SA[SessionAuth, APIKeyAuth, BearerAuth, ConnectionAuth]
    SA --> CH[mcpChallenge]
    CH --> CG[CleanupOnlyGate]
    CG --> RR[RequireRole admin, staff, user]
    RR --> MFA[RequireMFA]
    MFA --> AL[ActorLimit, Provenance]
    AL --> BV[BuildViewer: buildViewer]
    BV --> RA[requestActor: Via = mcp]
    RA --> T[tool: viewerOf, resolveTicket, shared door]
```

Caption: the MCP chain, outermost first, after the client address, security headers, request id,
recoverer and logger. (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/mcp/server.go#requestActor)

## Interfaces

### REST

Every route's viewer comes from the group it is in:

| Builder | Routes | Persona a nil actor gets |
|---|---|---|
| `BuildViewer(buildViewer)` | every route of `ticketRouter` (`/api/v1/tickets` and below), `GET /api/v1/statuses`, `GET /api/v1/dashboard`, `GET /api/v1/reports/kpi`, and the four routes of `/api/v1/admin/statuses` | none reaches it: `RequireRole` answers `401` first |
| `BuildViewer(buildCatalogueViewer)` | `GET /api/v1/categories`, `GET /api/v1/categories/{id}/types`, `GET /api/v1/categories/{id}/types/{typeId}/items` | Guest (only while guest submission is on; `401` otherwise) |
| `BuildViewer(guestFormViewer)`, called inside the handler | `GET /api/v1/guest/fields` | Guest, and so does every signed-in caller |
| `GuestAuth` | `GET /api/v1/guest/ticket`, `GET /api/v1/guest/ccs`, `DELETE /api/v1/guest/ccs/{ccId}`, `POST /api/v1/guest/follow-up`, `POST /api/v1/guest/replies`, `POST /api/v1/guest/attachments`, `POST /api/v1/guest/ccs` | none: no valid token is `404` |
| none | every other route, including `/health`, `/api/v1/site`, `/logo`, branding, setup, `/auth/*`, `/connect/*`, `/tags`, `/staff`, `/groups`, `/users/lookup`, `/me` and `/me/*`, the rest of `/admin/*`, `POST /guest/tickets`, `POST /guest/resend` | Anonymous, if a handler ever read one |

(src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/server/server.go#Server.buildRouter) (test: backend/internal/server/viewer_test.go#TestBuildViewer_BuiltOncePerRequestWhereInstalled)

A viewer is built at most once per request where installed: `requireTicketAccess` and the handlers read
the same value. (test: backend/internal/server/viewer_test.go#TestBuildViewer_BuiltOncePerRequestWhereInstalled)

The REST answers the viewer layer gives: `500 internal_error` for a failed build; `404 not_found` for a
ticket out of reach; `403 user_identity_required` for a door asked by a viewer with no account; the
capability refusals (`403 forbidden`, `403 session_required`) described in [[capability-table]]; `400`
for a refused `source_channel` or a blank body; `429 rate_limited` with a `Retry-After` header for a
spent copy-reply or on-behalf budget; `warnings` with reason `not_offered` on a `201`.

### MCP tools

The eleven tools read the viewer `ProtectMCP` built, with `Via` `mcp`. Five of them reach the shared
doors: `create_ticket` (`CreateTicket`), `add_reply` (`AddReply`), `create_follow_up` (`CreateFollowUp`),
`list_tickets` (`ListTickets`, default scope `visible`) and `get_ticket` (`TicketView`, with the
thread). [[mcp-server]] and [[mcp-tools]] describe the tools. (src: backend/internal/mcp/server.go#Doors)

### UI

Not applicable: the viewer is built on the server. The pages read what `/me` and the shaped answers
give them ([[requester-view-and-visibility]]).

## Configuration

| Setting | What it changes here |
|---|---|
| [[settings-keys#guest_submission_enabled]] | A guest's levels are empty while it is off; the public catalogue's nil actor is `401` while it is off. |
| [[settings-keys#guests_show_types]] | A guest sees types (with submission on). |
| [[settings-keys#guests_show_items]] | A guest sees items (with submission and types on). |
| [[settings-keys#users_show_items]] | A requester sees items. |
| [[settings-keys#ticket_scope_enforced]] | Staff viewers carry a scope and `CanView` and the list apply it. Absent is off; a damaged value is on. |
| `ticket_cc_enabled` | Off: a copy row reaches nothing (`CopyReachNone`, so `Access` finds no copy and `Filter.Copies` takes none). Part of what the viewer's `CopyReach` is built from. |
| `ticket_cc_attachments_enabled` | Carried on the viewer; a copy's upload is refused while it is off. |
| `guest_cc_enabled` | Read into the same snapshot (`viewerSettings`), and with `guest_submission_enabled` it gives the guest position: Off (neither: `CopyReachNone`), Copy recipients only (`CopyReachAccountTickets`) or Guest submission (`CopyReachAll`). No level depends on it. |

No environment variable changes the viewer.

## Events and audit

The viewer writes no event and no audit entry. Its door and credential match the audit provenance that
`Provenance` stamps: `CredentialOf` serves both, and a test holds them together.
(test: backend/internal/middleware/credential_test.go#TestProvenance_NamesTheCredentialTheViewerDoes)
See [[audit]].

## Security notes

- **No widening.** A machine credential's viewer has its owner's current role and its `Scopes` are only
  ever a further narrowing ([[adr-0013-viewer-layer]]).
- **Fail closed.** An unknown role is a requester, an unknown kind reads as Anonymous, a missing build
  is Anonymous, and a failed settings or scope read is `500`, not a lesser viewer ([[adr-0014-fail-closed-defaults]]).
- **No forged viewer.** Only the builder files and the two planting points named in rule 18 may make or
  plant a viewer on a context (rule 18).
- **No existence oracle.** A ticket out of reach is a `404` identical to a missing ticket on REST, on MCP
  and on the guest routes (rules 40 to 42).
- **A copy is a requester.** A copy reaches its ticket with the requester's rules and the requester's
  levels, and a staff member copied on a ticket outside their scope does not keep staff rights on it (rules 48 to 50).
- **Authorisation before validation.** The shaping functions ask the capability before they look at the
  input, so a refusal does not depend on what was sent (rules 28, 32). A static test reads
  `handler_tickets.go` and `handler_custom_fields.go` for refusals other than malformed input.
  (test: backend/internal/server/handler_sweep_static_test.go#TestHandlers_RefuseOnlyMalformedInput)
- The threat model's "caller to ticket" boundary is defended here ([[threat-model]]).

## Tests that pin it

- `backend/internal/domain/viewer/viewer_test.go#TestKindOfRole`: the kind for each role and for a session not fully signed in.
- `backend/internal/domain/viewer/viewer_test.go#TestViewer_ZeroValueIsAnonymous`: the zero value is Anonymous.
- `backend/internal/middleware/viewer_test.go#TestGetViewer_AbsentIsAnonymous`, `#TestBuildViewer_ErrorIs500InternalError`, `#TestBuildViewer_NilActorReachesTheBuilder`: the middleware.
- `backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_BuildsAGuestViewer` and `#TestGuestAuth_LevelsAreReadOnlyForAGoodTokenAndAFaultIs500`: the guest viewer.
- `backend/internal/middleware/credential_test.go#TestCredentialOf`: the credential order.
- `backend/internal/server/viewer_test.go#TestBuildViewer_LevelsAreTheCataloguePolicy`, `#TestBuildViewer_CredentialViaAndScopes`, `#TestBuildViewer_ScopeOnlyWhenEnforcedAndStaff`, `#TestBuildViewer_OneSettingsRead`, `#TestBuildViewer_BuiltOncePerRequestWhereInstalled`, `#TestBuildViewer_NotBuiltForAHalfSignedInSession`, `#TestBuildViewer_NotInstalledOnHealthSiteLogoAuth`, `#TestViewerForUser_NoCredentialRoleAndScope`, `#TestBuildCatalogueViewer_NoActorIsTheGuestForm`: the builder.
- `backend/internal/server/mcp_connection_test.go#TestBuildViewer_ConnectionToken`: a connection token's viewer.
- `backend/internal/mcp/request_actor_test.go#TestRequestActor_CopiesTheViewerWithViaMCP`: the MCP door.
- `backend/internal/server/viewer_wiring_test.go#TestViewer_NoLiteralOutsideTheBuilder`: who may make or plant a viewer.
- `backend/internal/domain/ticket/visibility_test.go#TestCanView_Staff`, `#TestTicketVisibility_AgreesWithCanView`, `#TestTicketVisibility_UnknownRoleIsReporter`: visibility.
- `backend/internal/domain/ticket/access_test.go#TestAccess_Table`, `#TestAsCopy_IsRequesterShaped`, `#TestCopyViewer_CarriesTheRequesterLevels`: the copy party and the copy viewer.
- `backend/internal/database/ticketstore_search_test.go#TestListFiltered_ScopedVisibility`: the SQL scoped arm against a hand-derived answer.
- `backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate`, `backend/internal/domain/ticket/reply_rules_test.go#TestShapeReply`: what a create and a reply may set.
- `backend/internal/server/handler_ticket_access_test.go#TestTicketNotFound_BodyMatchesAGenuinelyMissingTicket`: the `404` rule.
- `backend/internal/middleware/auth_test.go#TestAPIKeyAuth_ValidKey_SetsActor`, `#TestBearerAuth_ValidJWT_SetsActor`, `backend/internal/middleware/connection_test.go#TestConnectionAuth_AValidTokenIsAMachineActorAtTheOwnersRole`: a machine credential's actor is fully signed in at its owner's role.
- `backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_SiteReportsTheEffectiveGuestLevels`, `#TestCTIChoice_MeReportsWhetherTheItemIsOffered`: the levels `GET /site` and `GET /me` publish (not their fault path).

## Rebuild checklist

- [x] C1 tables listed and linked (settings, group tables, tickets, `ticket_ccs`; credentials only through the actor)
- [x] C2 routes listed by builder; per-route capability cells are in [[capability-table]]
- [x] C3 MCP twins: the five tools that call the shared doors are named
- [x] C4 the viewer's settings listed (the five catalogue and scope keys linked; the three copy switches named in Configuration, not linked); no environment variable
- [x] C5 rules and edge cases numbered and cited
- [x] C6 no events or audit entries of its own (stated)
- [x] C7 n/a: no UI of its own
- [x] C8 pinning tests named
- [x] C9 [[adr-0013-viewer-layer]], [[adr-0014-fail-closed-defaults]], [[adr-0020-mcp-mirrors-the-person]], [[adr-0001-concrete-service-pointers]] (the viewer is an argument, not an interface)
- [x] C10 open questions flagged
- [x] C11 every field, order and answer is stated here
- [ ] Feature-specific (persona resolution order): build `KindOfRole` (rule 1), `CredentialOf` in the order of rule 8, `finish` in the order of rule 9, `Access` in the order of rule 48, `PersonaOf` in [[capability-table]]; prove it with the builder tests above and the parity matrix.

## Open questions

> [!question] DESIGN.md says: "A test fails for a `viewer.Viewer{` literal outside the builder and tests, so no code can make itself an administrator by writing one." The test allows two files to make one (`server/viewer.go` and `middleware/guestauth.go`) and four to plant one (`middleware/viewer.go`, `middleware/guestauth.go`, `mcp/server.go`, `server/ticket_access.go`). (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)") (test: backend/internal/server/viewer_wiring_test.go#TestViewer_NoLiteralOutsideTheBuilder)
