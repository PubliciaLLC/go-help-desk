---
title: Personas and roles
type: note
area: overview
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/user/user.go
  - backend/internal/domain/viewer/viewer.go
  - backend/internal/domain/capability/capability.go
  - backend/internal/server/viewer.go
  - backend/internal/domain/auth/scope.go
  - backend/internal/domain/ticket/visibility.go
  - backend/internal/domain/ticket/requester_view.go
  - backend/internal/middleware/auth.go
  - backend/internal/middleware/guestauth.go
  - backend/internal/middleware/connection.go
  - backend/internal/middleware/credential.go
  - backend/internal/middleware/viewer.go
  - frontend/src/pages/admin/RolesPage.tsx
design_sections:
  - Users & Roles
  - Groups & Scope
  - What a requester sees of a ticket
  - OAuth Clients and Service Users
  - Ticket CC recipients
  - "One rule per question: the viewer layer (1.3.0)"
  - The capability table and the parity matrix (1.3.0)
migrations: ["000041", "000072", "000079"]
openapi_tags: []
aliases: [personas, roles, viewer kinds]
---

# Personas and roles

Every request to Go Help Desk is answered for one caller. This note names the kinds of caller
there are, how a stored account role becomes the caller's persona for a request, and what each
can see and do at a high level. It is the map a rebuilder reads before the detailed
authorisation chapters: the cell-by-cell answers are in [[capability-table]], and how one
request's caller is built is in [[viewer-layer]].

**Spec:** `DESIGN.md`, sections "Users & Roles", "Groups & Scope", "OAuth Clients and Service
Users", "Ticket CC recipients" and "One rule per question: the viewer layer (1.3.0)". This note
maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: account roles, service users, viewer kinds, capability-table personas, the CC party, and
a summary of what each can reach.

Out: the full capability table and its cells ([[capability-table]]); how a credential is
verified ([[authn-overview]]); group scope rules in detail ([[groups-and-scope]]); the
field-by-field requester view ([[requester-view-and-visibility]]); the copy-recipient feature
itself ([[copy-recipients]]); the guest link ([[guest-access]]).

See also [[copy-reach]] for what a copy recipient sees at each copy reach.

## Concepts

Three different words describe a caller. They are not synonyms.

| Word | What it is | Where it lives |
|---|---|---|
| **Role** | A column on the account: `admin`, `staff` or `user`. Fixed set, enforced by `CHECK (role IN ('admin', 'staff', 'user'))`. See [[glossary#Role]]. | `users.role`; `user.Role` |
| **Viewer kind** | Who is asking on this request: `anonymous`, `guest`, `requester`, `staff`, `admin`. Built once per request. See [[glossary#Viewer]]. | `viewer.Kind` |
| **Persona** | A column of the capability table: anonymous, guest, requester, CC, staff, administrator (six). See [[glossary#Persona]]. | `capability.Persona` |

The handbook says "requester" for the person who files and follows a ticket, and writes `user`
only for the stored role value. DESIGN.md's role table calls the same role **User**.

Other terms: [[glossary#Requester]], [[glossary#Staff]], [[glossary#Administrator]],
[[glossary#Guest]], [[glossary#Service user]], [[glossary#Machine credential]],
[[glossary#Group scope]], [[glossary#Ticket scope enforcement]], [[glossary#Capability table]],
[[glossary#Cell]].

### The viewer, field by field

The viewer is a value, built once per request, that every rule reads in place of a role string.
Its zero value is the anonymous caller, so a code path that forgot to build one fails closed.
(src: backend/internal/domain/viewer/viewer.go#Viewer)

| Field | Holds |
|---|---|
| `Kind` | `Anonymous` (zero), `Guest`, `Requester`, `Staff`, `Admin`. There is no CC kind: a copy is a per-ticket party. |
| `UserID` | The account; `uuid.Nil` for anonymous and guest. |
| `GuestTicketID`, `GuestCCID` | The one ticket a guest link opens; the copy row a copy's own link belongs to (`uuid.Nil` for the guest's own link). |
| `Levels` | What of the catalogue (types, items) this caller may see, from `catalogue.VisibleLevels` for the caller's `Who()`. |
| `Scope` | `Enforced`, the staff member's group ids and the Category/Type rules their groups cover. |
| `Via` | The door: `web`, `api`, `mcp`, `guest` (the viewer package also declares `system` and `cli`, which production code never sets on a viewer). |
| `Credential`, `CredentialID` | What the caller proved themselves with: none, `session`, `api_key`, `oauth_client`, `oauth_token`. |
| `Machine`, `Scopes` | Acting through a key, a client or a connection token rather than a web session; the credential's scopes. |
| `CC` | Set only on a request that reaches a ticket as a copy: the copy row and its tier. |
| `CopyReach`, `TicketCCAttachmentsEnabled` | How far a copy row reaches a ticket, built from `ticket_cc_enabled` and the guest position (`CopyReachNone`, `CopyReachAccountTickets`, `CopyReachAll`; the zero value reaches nothing), and the `ticket_cc_attachments_enabled` switch, both as the viewer was built. |

## Data

| Table | Role here | Data note |
|---|---|---|
| `users` | `role`, `service_account`, `disabled`, `deleted_at`: who an account is | [[data-identity-and-sessions]] |
| `group_members`, `group_scopes` | a staff member's groups and the Category/Type pairs they cover | [[data-catalogue-and-groups]] |
| `oauth_clients` | `user_id`: the service user a client acts as | [[data-credentials]] |
| `guest_access_tokens` | the one ticket a guest link opens (and, with `cc_id`, the copy it belongs to) | [[data-instance-and-misc]] |
| `ticket_ccs` | the copy row that gives a requester or a staff member the CC persona on one ticket | [[data-tickets]] |

## The roles

| Role | Stored as | High-level reach |
|---|---|---|
| Administrator | `admin` | Everything: settings, users, groups, catalogue, tags, SLA, webhooks, credentials, the audit view. Sees every ticket whatever the scope setting. With SAML required, still signs in with a password or OIDC (the failsafe). |
| Staff | `staff` | Files tickets (also for someone else), sees tickets in scope (all tickets while `ticket_scope_enforced` is off), replies, posts internal notes, assigns to any staff member or group, tags, transitions status. No administration. |
| User (requester) | `user` | Files tickets for themselves, sees their own tickets and the tickets they are copied on, and only the allowed fields. Replies and attaches on their own tickets until the ticket is Closed, reopens a Resolved ticket by replying inside the window, opens a follow-up from a Closed ticket. Holds no API key. |

(spec: DESIGN.md, section "Users & Roles") (spec: DESIGN.md, section "Groups & Scope")

## Rules

Roles and viewer kinds

1. There are exactly three roles, `admin`, `staff` and `user`; `Role.Valid` accepts only these, and `users.role` carries a CHECK of the same three. (src: backend/internal/domain/user/user.go#Role.Valid) (src: backend/internal/database/migrations/000001_init.up.sql:14) (test: backend/internal/domain/user/validate_before_write_test.go#TestRoleValid) (spec: DESIGN.md, section "Users & Roles")
2. A viewer's kind comes from the account's role only when the session is fully signed in (`MFAPassed && !MustChangePassword` on the actor, as `Server.buildViewer` passes it to `KindOfRole`): a session that owes a second factor or a password change is a `requester`, whatever its role. (src: backend/internal/domain/viewer/viewer.go#KindOfRole) (src: backend/internal/server/viewer.go#Server.buildViewer) (test: backend/internal/domain/viewer/viewer_test.go#TestKindOfRole)
3. A role the code does not recognise is a `requester` for the viewer and for ticket visibility, never staff. The router names its roles exactly (`RequireRole` admits only the roles it is given), so such an account also passes none of the groups that admit staff or administrators. (src: backend/internal/domain/viewer/viewer.go#KindOfRole) (src: backend/internal/middleware/auth.go#RequireRole) (test: backend/internal/domain/ticket/visibility_test.go#TestTicketVisibility_UnknownRoleIsReporter) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
4. The role a request through a session acts at is the account's role in the database at that request, not the role minted into the cookie: `sessionstore.Store.Get` overwrites it on every load, so a demotion or a promotion applies to a live session. (src: backend/internal/database/sessionstore/sessionstore.go#Store.Get) (test: backend/internal/server/stale_role_test.go#TestSession_TakesTheRoleFromTheDatabase) (test: backend/internal/server/stale_role_test.go#TestSession_APromotionAlsoTakesEffect)
5. A request with no credential is `anonymous`, the zero value, which sees least. A caller with no credential is a `guest` in two places only: the public catalogue group (`buildCatalogueViewer`), which is mounted behind `requireSignedInOrGuestsEnabled` and answers `401 unauthorized` to a caller with no actor while `guest_submission_enabled` is off, and `GET /guest/fields`, whose viewer is the guest form's viewer whoever the request is signed in as. (src: backend/internal/domain/viewer/viewer.go#Kind) (src: backend/internal/server/viewer.go#Server.buildCatalogueViewer) (src: backend/internal/server/server.go#Server.requireSignedInOrGuestsEnabled) (src: backend/internal/server/handler_custom_fields.go#Server.guestFormViewer) (test: backend/internal/server/viewer_test.go#TestBuildCatalogueViewer_NoActorIsTheGuestForm)
6. A request carrying `Authorization: Guest <token>` that resolves is a `guest` viewer bound to exactly one ticket (`GuestTicketID`), with no account (`UserID` is `uuid.Nil`) and the door `guest`. A copy's own link resolves the same way and also sets `GuestCCID`. Every refusal is one `404 not_found`; a fault looking the token up, or reading the catalogue levels, is `500 internal_error`. (src: backend/internal/middleware/guestauth.go#GuestAuth) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_BuildsAGuestViewer) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_CCLinkNamesItsCopyRow) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_LevelsAreReadOnlyForAGoodTokenAndAFaultIs500) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
7. The viewer is built once per request by `BuildViewer`, installed after the group's role and MFA checks, so a refused request pays nothing for it. A build that fails (the settings or the staff scope cannot be read) is `500 internal_error`, never a caller with less. (src: backend/internal/middleware/viewer.go#BuildViewer) (src: backend/internal/server/routes.go#Server.ticketRouter) (test: backend/internal/middleware/viewer_test.go#TestBuildViewer_ErrorIs500InternalError) (test: backend/internal/server/viewer_test.go#TestBuildViewer_NotBuiltForAHalfSignedInSession)

Personas

8. The capability table has six persona columns: anonymous, guest, requester, CC, staff, administrator. CC is a party on one ticket, not a viewer kind. (src: backend/internal/domain/capability/capability.go#Persona) (test: backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
9. A viewer kind nobody defined maps to the anonymous persona, so a forgotten case reads the least. `PersonaOf` takes a party and answers `CC` for a requester or a staff viewer when it is given `PartyCC`, never for an administrator or a guest. (src: backend/internal/domain/capability/capability.go#PersonaOf) (test: backend/internal/domain/capability/capability_test.go#TestPersonaOf)
10. For one ticket, `ticket.Service.Access` decides the persona, first rule that holds: (1) `CanView` (an administrator, a staff member in scope, the ticket's reporter): the viewer's own persona; (2) a viewer of kind requester or staff with an account, with a live linked copy row on the ticket, when the viewer's `CopyReach` reaches this ticket (`ticket_cc_enabled` on, and the guest position not Off: a ticket filed by a guest is reached only under the position Guest submission, any other ticket under Copy recipients only as well): the CC persona; (3) otherwise the ticket is out of reach, and the doors answer it as not found. Access writes the CC persona itself (`Persona: capability.CC`, `Party: capability.PartyCC`), and `capability.Require` then passes `PartyCC` to `PersonaOf` for any viewer whose `CC` is set (only `Access.AsCopy` sets it), so a copy's doors are answered from the CC column. (src: backend/internal/domain/ticket/visibility.go#Service.Access) (src: backend/internal/domain/capability/capability.go#Require) (test: backend/internal/domain/capability/capability_test.go#TestRequire_ACopyReadsTheCCColumn) (src: backend/internal/domain/viewer/viewer.go#CopyReach.Reaches) (src: backend/internal/domain/admin/service.go#CopyReachOf) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (test: backend/internal/domain/ticket/access_test.go#TestAccess_Table) (test: backend/internal/domain/admin/guest_switches_test.go#TestCopyReachOf)
11. A request that reaches a ticket as a CC is then reshaped as a requester: `requireTicketAccess` replaces the viewer with `CopyViewer` (kind `Requester`, no staff scope, the copy row on `CC`) and the actor with a copy whose role is `user`, whatever the account's role. Rules that read the role or the kind therefore see a requester, while `capability.Require` reads the CC column for a copy, because the viewer's `CC` is set. (src: backend/internal/domain/ticket/visibility.go#Access.AsCopy) (src: backend/internal/domain/capability/capability.go#Require) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (test: backend/internal/domain/ticket/access_test.go#TestAsCopy_IsRequesterShaped) (test: backend/internal/domain/capability/capability_test.go#TestRequire_ACopyAndTheCCColumnAgree) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

Machine credentials

12. A machine credential acts at its owner's current role: an API key at its owner's role, an OAuth client at its service user's role, a connection token at its owner's role now (not at consent). Its viewer has `Machine` set and its `Via` is `api` on the REST chain; a connection token is MCP-only. Whatever the credential, a request that goes through the MCP transport has the door `mcp` (`requestActor` sets it), a signed-in session on the MCP routes included. A machine credential always has `MFAPassed` set on the actor it attaches, so it is never the half-signed-in requester. (src: backend/internal/server/viewer.go#Server.buildViewer) (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/mcp/server.go#requestActor) (test: backend/internal/server/viewer_test.go#TestBuildViewer_CredentialViaAndScopes) (test: backend/internal/middleware/credential_test.go#TestCredentialOf) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
13. A requester holds no API key. `ScopesForRole` gives the `user` role nothing; an administrator issuing a key for a requester is refused `400 requester_cannot_own_key`; a role change deletes the keys the new role could not hold (all of them for a requester) and migration 000072 deleted the existing ones; and `APIKeyAuth` lets a key whose owner's role holds no scope authenticate nobody. (src: backend/internal/domain/auth/scope.go#ScopesForRole) (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey) (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql:19) (test: backend/internal/server/apikey_role_scopes_test.go#TestScopesForRole_RequesterGetsNone) (test: backend/internal/server/handler_apikey_owner_test.go#TestAdminIssueKey_OnlyStaffAndTheAdministratorThemselvesCanOwnOne)
14. A service user is a `users` row with `service_account = TRUE`; the CHECK `users_service_account_inert` keeps it from being an administrator or holding a password, a TOTP secret, an MFA flag, a SAML subject or an OIDC subject, so it can never sign in. (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:10) (spec: DESIGN.md, section "OAuth Clients and Service Users")
15. A service user's role is `staff` or `user`, never `admin`. A service user with the `user` role makes its OAuth client a requester-role machine credential: `BearerAuth` serves it, acting at the requester's reach, and a table cell that is session only refuses it with `session_required` (`Require` reads the persona's cell and refuses a machine credential on a session-only cell). (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/domain/capability/capability.go#Require) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/service_account_patch_test.go#TestServiceAccount_PatchAllowsStaffAndUserRoleButNeverAdmin) (test: backend/internal/mcp/envelope_test.go#TestToolsList_PerCaller) (test: backend/internal/domain/capability/capability_test.go#TestRequire_TheCellIsThePersonas) (spec: DESIGN.md, section "OAuth Clients and Service Users")

Scope and visibility

16. Staff see every ticket while `ticket_scope_enforced` is off. With it on, a staff member sees a ticket they reported, are assigned, one of their groups is assigned, or that falls in a Category/Type a group of theirs covers (a rule with no Type covers every Type of its Category); administrators always see every ticket. `ticket_scope_enforced` is off when it has no row, and on when the stored value is not a boolean. A value that cannot be read is not "off": the viewer reads it in its settings snapshot, and a read fault there is `500 internal_error` (rule 7). Only the two admin warnings (`scopeEnforcementWarning` and `handleGetSecurityWarnings`) read it through `Service.TicketScopeEnforced`, which answers false on a read error; no visibility decision does. (src: backend/internal/domain/ticket/visibility.go#CanView) (src: backend/internal/domain/ticket/visibility.go#covers) (src: backend/internal/domain/admin/service.go#Service.TicketScopeEnforced) (src: backend/internal/domain/admin/service.go#Service.Snapshot) (src: backend/internal/server/viewer.go#Server.finish) (test: backend/internal/domain/admin/snapshot_test.go#TestSnapshot_AFaultOnTheFallbackPathIsAnError) (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_Staff) (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_CategoryLevelScope) (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_EnforcementOffStaffSeesAll) (test: backend/internal/database/database_test.go#TestTicketStore_ScopedListsAndCounts) (spec: DESIGN.md, section "Groups & Scope")
17. The staff scope is loaded only for a viewer of kind staff, and only while `ticket_scope_enforced` is on, in one statement; a failure to load it is a `500`, not a lesser viewer. (src: backend/internal/server/viewer.go#Server.finish) (src: backend/internal/server/viewer.go#Server.loadScope) (test: backend/internal/server/viewer_test.go#TestBuildViewer_ScopeOnlyWhenEnforcedAndStaff) (test: backend/internal/server/viewer_test.go#TestBuildViewer_AFaultIsAnError) (test: backend/internal/database/groupstore_staff_scope_test.go#TestGroupStore_StaffScopeForUser_OneStatement)
18. A staff member's scope comes only from group membership; items do not factor into scope. The scope statement reads every group the user belongs to and does not read `groups.active`, so an archived group still gives its members its scope. (src: backend/internal/domain/viewer/viewer.go#Scope) (src: backend/internal/domain/ticket/visibility.go#covers) (src: backend/queries/groups.sql:85) (spec: DESIGN.md, section "Groups & Scope")
    > [!question] No test pins this.
19. A requester sees only an allowed list of a ticket's keys (13 ticket keys and 7 wrapper keys); a field added later is hidden from requesters until added on purpose. A guest sees 5 ticket keys, a strict subset of the requester's 13, and 3 wrapper keys: `status` (the status's name), `replies` and `has_follow_up`. Staff and administrators are sent the response as it is. (src: backend/internal/domain/ticket/requester_view.go#FilterForViewer) (src: backend/internal/domain/ticket/requester_view.go#FilterForGuest) (test: backend/internal/domain/ticket/requester_view_test.go#TestRequesterKeys_EveryTicketKeyIsClassified) (test: backend/internal/domain/ticket/requester_view_test.go#TestFilterForGuest_IsASubsetOfTheRequesterList) (spec: DESIGN.md, section "What a requester sees of a ticket")

Sign-in and copies

20. With `saml_enabled` on ("Require SAML for staff and users"), only an administrator may sign in with a password or through OIDC. A refused password sign-in answers as a wrong password does (`401 invalid_credentials`). (src: backend/internal/domain/user/user.go#MaySignInWithoutSAML) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/handler_auth_saml_required_test.go#TestLogin_SAMLRequired_RightPasswordAnswersLikeAWrongOne) (test: backend/internal/server/handler_auth_saml_required_test.go#TestLogin_SAMLRequired_AdministratorStillSignsIn) (test: backend/internal/server/handler_oidc_require_saml_test.go#TestOIDCCallback_RequireSAML) (spec: DESIGN.md, section "Local Auth (Default)")
21. A copy recipient (a CC) is a person on one ticket and never a role. A copy row may name an account of any role (a linked copy) or no account (an email-only copy), but the signed-in CC persona is reached only by a requester or a staff member (rule 10). A staff member who is copied keeps their staff access where it reaches (scope wins, rule 1 of `Access`), and outside it is a requester-shaped copy for that ticket only: a staff-only action there answers `403 forbidden`. An administrator is never a copy, because `CanView` admits every administrator. A copy's reply is labelled as the requester's side (`by_cc`), and a copy never adds copies. (src: backend/internal/domain/ticket/visibility.go#Service.Access) (src: backend/internal/domain/ticket/visibility.go#Access.AsCopy) (src: backend/internal/server/handler_ccs.go#Server.handleAddCCs) (test: backend/internal/server/ticket_cc_access_test.go#TestCCPersona_StaffCopyGetsTheCopyViewAndNoPower) (test: backend/internal/domain/ticket/access_test.go#TestAccess_Table) (spec: DESIGN.md, section "Ticket CC recipients")

Role changes

22. A role change that applies, in the one statement that writes it: raises the account's session epoch, ends every session of the account, deletes its MCP connections and pending connection approvals, and deletes the API keys whose scopes the new role cannot hold (all of them for a requester). Setting the role the account already holds raises no epoch, ends no session, connection or pending approval and writes no `user.role_changed` entry; the statement still deletes any key whose scopes fall outside that role's ceiling (and `api_keys_revoked` is written when there is one). The only caller, the administrator's user update, calls `SetRole` only when the role differs, so this path is reached only when two changes race. The last active administrator cannot be demoted. The same statement clears the account's allowed-domain exemption (`domain_exempt`), which only an administrator can hold, and the `user.role_changed` entry then also carries `domain_exempt` true before and false after. The change writes a `user.role_changed` audit entry with the role before and after. (src: backend/internal/domain/user/service.go#Service.SetRole) (src: backend/internal/database/userstore/userstore.go#Store.SetRoleUnlessLastAdmin) (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/queries/users.sql:453) (test: backend/internal/server/connection_lifecycle_http_test.go#TestDemote_DeletesConnectionsSameStatement) (test: backend/internal/database/userstore/domain_exempt_test.go#TestSetUserRoleUnlessLastAdmin_DemotionClearsExemption) (test: backend/internal/database/userstore/role_changed_audit_test.go#TestRoleChange_WritesOneEntryWithBeforeAndAfter) (test: backend/internal/database/userstore/connection_lifecycle_reverse_test.go#TestRoleChange_ToTheSameRoleIsANoOp) (test: backend/internal/domain/user/keyrevocation_test.go#TestSetRole_LastAdminRefusalRevokesNothing)
23. An administrator can be exempt from the allowed-domain list (`allowed_email_domains`) for single sign-on: `users.domain_exempt`, a column that migration 000089 added with the CHECK `users_domain_exempt_admin_only` (`NOT domain_exempt OR role = 'admin'`), so no other role can hold it. Administrators that existed at the upgrade were backfilled exempt; a fresh install's first administrator, and every administrator created or promoted afterwards, start not exempt. Only another administrator sets or clears it, never on the account itself (`PUT /admin/users/{id}/domain-exemption`, session only, fresh proof; the service answers `ErrOwnAccount` for the account's own id and a validation error for an account that is not an administrator). What it changes is one decision: at a single sign-in an exempt administrator's address is not compared with `allowed_email_domains` (`AdmitsDomain`); signup and copy conversion still ask the list, and the inactive-account refusal and every other check stand. A demotion clears it (rule 22). (src: backend/internal/domain/user/user.go#User) (src: backend/internal/domain/user/federation.go#AdmitsDomain) (src: backend/internal/domain/user/federation.go#Service.SetDomainExemption) (src: backend/internal/database/migrations/000089_admin_domain_exemption.up.sql:18) (src: backend/internal/database/migrations/000089_admin_domain_exemption.up.sql:20) (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/database/userstore/domain_exempt_test.go#TestDomainExempt_NewAndPromotedStartOff) (test: backend/internal/database/userstore/domain_exempt_test.go#TestSetDomainExemption_OnlyALiveAdministrator) (test: backend/internal/domain/user/domain_exempt_test.go#TestAdmitsDomain)

## Edge cases

1. A staff member or an administrator who has passed the password but not the second factor is a `requester` for `KindOfRole` (rule 2). The routes that serve data sit behind `RequireMFA`, which answers `403 mfa_required` before the viewer is built (a pending password change answers `403 password_change_required`), so the session reaches none of them. The account routes that stay outside `RequireMFA` are MFA and passkey enrolment and the password change (`meRouter`). (test: backend/internal/server/handler_auth_hardening_test.go#TestHalfAuthenticatedSession_CannotReadReferenceData) (test: backend/internal/server/viewer_test.go#TestBuildViewer_NotBuiltForAHalfSignedInSession) (test: backend/internal/domain/viewer/viewer_test.go#TestKindOfRole)
2. A restricted session (`Actor.CleanupOnly`: the account holds a second factor the session did not prove now) has `MFAPassed` set, so `RequireMFA` admits it and its viewer kind is the role's. `CleanupOnlyGate` is what confines it: any route not on its allow list answers `403 mfa_cleanup_required`. See [[sessions-and-jwt]]. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/domain/auth/session.go#Restricted) (test: backend/internal/middleware/cleanup_gate_test.go#TestCleanupOnlyGate_RestrictedSessionReachesOnlyTheAllowList)
3. A service user tries to sign in with a password: refused; no session for a service user loads. (test: backend/internal/server/service_account_signin_test.go#TestServiceAccount_CannotSignInWithAPassword) (test: backend/internal/server/service_account_signin_test.go#TestServiceAccount_NoSessionForItLoads)
4. An administrator tries to promote a service user to `admin`: `409 service_account`, and the CHECK is the backstop. (test: backend/internal/server/service_account_signin_test.go#TestServiceAccount_AdminCannotGiveItAPasswordOrMFAOrAdminRole) (test: backend/internal/server/service_account_signin_test.go#TestServiceAccount_SessionAdminCannotPromoteItEither)
5. The sole administrator has no second factor and MFA is enforced: enrolment stays outside `RequireMFA`, so they can sign in and recover. (test: backend/internal/server/sole_admin_self_recovery_test.go#TestSoleAdministrator_CanSelfRecoverWithNoSecondFactor)
6. The default branch of `KindOfRole` (an unrecognised role is a requester, rule 3) is reached by no stored value today, because the schema allows exactly three roles (rule 1); its test passes `auditor` and the empty role directly. (test: backend/internal/domain/viewer/viewer_test.go#TestKindOfRole)

## Flows

```mermaid
flowchart TD
    R[Request] --> C{Credential?}
    C -->|none| AN[anonymous kind]
    C -->|guest link| GU[guest kind, one ticket]
    C -->|session, key, client, connection token| A["Actor: account, role, MFAPassed, MustChangePassword"]
    A --> F{MFAPassed and no password change owed?}
    F -->|no| RQ[requester kind]
    F -->|yes| RO{Role}
    RO -->|admin| AD[admin kind]
    RO -->|staff| ST[staff kind]
    RO -->|user or unknown| RQ
    AD --> P[Persona: the kind's own column]
    ST --> P
    RQ --> P
    GU --> P
    AN --> P
    ST --> X{"On one ticket: CanView false, live copy row, copy reaches this ticket?"}
    RQ --> X
    X -->|yes| CC[CC persona, request reshaped as requester]
    X -->|no| P
```

How a request's caller becomes a viewer kind and then a capability persona. Drawn from
`KindOfRole`, `buildViewer`, `GuestAuth` and `Service.Access`. The diagram has two simplifications:
on the public catalogue with guest submission on, a request with no credential is a guest, not
anonymous (rule 5); and the CC decision is made per ticket, only for a ticket the viewer cannot
otherwise see (rule 10). (src: backend/internal/domain/viewer/viewer.go#KindOfRole) (src: backend/internal/domain/ticket/visibility.go#Service.Access)

## Viewer kinds against personas and credentials

| Viewer kind | Persona | Reached by | Account? |
|---|---|---|---|
| anonymous | Anonymous | no credential (public routes only) | no |
| guest | Guest | `Authorization: Guest <token>` on the guest routes; or no credential on the public catalogue | no |
| requester | Requester, or CC on a ticket where `Access` answers the party (a linked copy row) | `user` role, unknown role, or any half-signed-in session; also a `user`-role service user or a connection token of a requester | yes |
| staff | Staff, or CC on a ticket out of their scope where they hold a linked copy row | `staff` role, fully signed in | yes |
| admin | Administrator | `admin` role, fully signed in | yes |

A credential kind is recorded beside the viewer: `session`, `api_key`, `oauth_client` or
`oauth_token` (a connection token), or none (a guest, an anonymous caller, a machine the code
cannot name). The door is recorded as `web`, `api`, `mcp` or `guest`; a viewer built for somebody
who is not the caller (`viewerForUser`: a follower being added or mailed) carries no door and no
credential. The viewer package also declares `system` and `cli`; they are the provenance of an
audit entry (`audit.ViaSystem`, `audit.ViaCLI`) and production code sets neither on a viewer.
(src: backend/internal/domain/viewer/viewer.go#Viewer) (src: backend/internal/middleware/credential.go#CredentialOf) (src: backend/internal/server/viewer.go#Server.viewerForUser) (test: backend/internal/server/viewer_test.go#TestViewerForUser_NoCredentialRoleAndScope)

## What each persona can do, in outline

This is a summary for orientation. The capability table is the one statement of who may do what;
the router's role gates and the doors enforce it, and the parity matrix holds them to it. Read
[[capability-table]] for the 110 rows and their cells.

| Area | Anonymous | Guest | Requester | Staff | Administrator |
|---|---|---|---|---|---|
| Sign in, sign up, reset a password | sign in yes; sign up only while `self_signup_enabled` is on | n/a | own account | own account | own account |
| File a ticket | no | through the guest form, while guest submission is on | for themselves | for themselves or a requester | same as staff |
| Read a ticket | no | the one linked ticket, guest key subset, while guest submission is on | own tickets, allowed keys | in scope (or all when scope is off) | all |
| Reply | no | on the linked ticket until Closed, while guest submission is on | own ticket until Closed; public only | public reply or internal note | same as staff |
| Assign, change status, tag, link | no | no | no | yes, in scope | yes |
| Close a ticket (`ticket.close`) | no | no | no | no | yes |
| Administration and the audit view | no | no | no | no | yes |
| Hold an API key | no | no | never | yes when an administrator issues one; creates their own only if `staff_can_create_api_keys` | yes |
| Connect an AI assistant (MCP connection) | no | no | yes, while connections are effective | yes, while connections are effective | yes, while connections are effective |

"Connections are effective" means `mcp_connections_enabled` is on, `mcp_enabled` is on and
`BASE_URL` is usable; the approval is a signed-in session's act and is refused to every machine
credential. (src: backend/internal/server/mcp_challenge.go#Server.connectionsState)

The CC persona, which has no column above because it is a party on one ticket: a copy reads the
ticket it is copied on (`ticket.read`, own) at the tier its copy row gives, replies and attaches
when the tier allows it (`ticket.reply.public` and `ticket.attach` are `Yes` in the CC column;
an upload is also refused while `ticket_cc_attachments_enabled` is off), cannot open a
follow-up (`ticket.follow_up` is `Refused`), cannot add copies (`ticket.ccs.add` is `Refused`)
and may remove its own row. The tiers (`read`, `reply`, `reply_notes`) and the rest are in
[[copy-recipients]]. (src: backend/internal/domain/capability/table.go#buildTable) (src: backend/internal/server/handler_attachments.go#Server.handleUploadAttachment) (test: backend/internal/domain/capability/capability_test.go#TestCapability_CCColumnOnTicketKeysIsTheRequestersOrNarrower)

(spec: DESIGN.md, section "Users & Roles") (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

## Interfaces

### REST

The role decides which route groups admit a caller (`RequireRole` on each group); the
capability table decides the rest inside the domain. See [[route-map]] and [[capability-table]].

### MCP tools

A requester sees nine tools (every tool but `assign_ticket` and `update_ticket_status`); staff
and administrators see eleven; a credential that holds `tickets:read` only sees six. A guest and
an anonymous caller are listed none. (spec: DESIGN.md, section "MCP Interface") (src: backend/internal/mcp/envelope.go#Server.toolFilter) (test: backend/internal/mcp/envelope_test.go#TestToolsList_PerCaller) (test: backend/internal/domain/capability/capability_test.go#TestCapability_ToolsPerPersona)

### UI

Admin → Roles is a read-mostly page: it lists the three roles with a one-line description each,
under each the accounts that hold it, and a role dropdown per account; it does not define
permissions. It reads `GET /admin/users` 200 accounts a page and says "Showing a-b of N" past
200. The dropdown is disabled on administrator rows, and a service user's dropdown does not
offer `admin`. See [[users-and-user-management]]. (src: frontend/src/pages/admin/RolesPage.tsx#RolesPage) (test: frontend/src/pages/admin/RolesPage.test.tsx#"does not offer a service user the admin role") (the page's test file, `RolesPage.test.tsx`, also covers the paging)

## Configuration

- `ticket_scope_enforced` limits staff to their group scope. Default off. See [[settings-keys]].
- `saml_enabled` limits password and OIDC sign-in to administrators. Default off.
- `staff_can_create_api_keys` lets staff create API keys for themselves. Default off. An administrator can still issue a key for a staff member without it.
- `guest_submission_enabled` turns the guest persona on. Default off.
- `ticket_cc_enabled` gives a linked copy the CC persona on the tickets they are copied on; with it off, a copy has no access and the copy's row is kept. The guest position is the pair `guest_submission_enabled` and `guest_cc_enabled`: Off (both off) suspends every copy, even with `ticket_cc_enabled` on; Copy recipients only (`guest_cc_enabled` on, submission off) lets a copy reach tickets that have an account holder as reporter; Guest submission (submission on) also lets a copy reach a guest's tickets. All three default off. See [[settings-keys]] and [[copy-recipients]].
- `mfa_enforced_roles` and `passkey_required_roles` decide which roles owe a second factor, and both are inert while `mfa_enabled` is off. (src: backend/internal/domain/admin/service.go#Service.MFARequiredFor)

## Events and audit

A role change is audited (`user.role_changed`, with the role before and after) and also ends the
account's sessions, its MCP connections (a promotion included) and the keys its new role could
not hold, each with its own entry when anything ended (`api_keys_revoked`, a connections entry).
See rule 22, [[credential-lifecycle]] and [[audit]].

## Security notes

- Unknown means least: an unknown role is a requester, an unknown viewer kind is the
  anonymous persona, an unfilled capability cell refuses. [[adr-0014-fail-closed-defaults]].
- A half-signed-in administrator holds no authority. [[sessions-and-jwt]].
- A scope narrows a machine credential below its owner and never widens it. [[adr-0013-viewer-layer]].
- A viewer that cannot be built is a `500`, never a caller with less (rule 7).

## Tests that pin it

- `backend/internal/domain/viewer/viewer_test.go#TestKindOfRole`: role to kind, half-signed-in is requester.
- `backend/internal/domain/capability/capability_test.go#TestPersonaOf`: kind and party to persona.
- `backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal`: every row has a rule for every persona.
- `backend/internal/domain/ticket/access_test.go#TestAccess_Table`: who reaches a ticket as which persona.
- `backend/internal/domain/ticket/visibility_test.go#TestTicketVisibility_UnknownRoleIsReporter`: an unknown role is a requester for visibility.
- `backend/internal/server/viewer_test.go#TestBuildViewer_ScopeOnlyWhenEnforcedAndStaff`: the scope is loaded only for staff, only when enforced.
- `backend/internal/server/stale_role_test.go#TestSession_TakesTheRoleFromTheDatabase`: a session acts at the role in the database.
- `backend/internal/server/apikey_role_scopes_test.go#TestScopesForRole_RequesterGetsNone`: requesters hold no key scope.
- `backend/internal/server/service_account_signin_test.go#TestServiceAccount_NoSessionForItLoads`: service users never sign in.
- `backend/internal/mcp/envelope_test.go#TestToolsList_PerCaller`: nine, eleven and six tools.

## Rebuild checklist

- [x] C1 tables listed and linked
- [x] C2 routes: n/a, the role gates are in [[route-map]]
- [x] C3 MCP twins: tool counts per persona stated; detail in [[mcp-tools]]
- [x] C4 settings that change a persona's reach listed
- [x] C5 rules and edge cases numbered and cited
- [x] C6 events and audit: pointed to [[credential-lifecycle]] and [[audit]]
- [x] C7 UI: Admin → Roles named
- [x] C8 pinning tests named
- [x] C9 related ADRs linked (ADR-0013, ADR-0014, ADR-0015)
- [x] C10 open questions flagged
- [x] C11 role, kind and persona mapping stated here
- [x] Feature-specific: persona resolution order (flow diagram); service-user CHECK; the viewer's fields; what a role change ends

To reproduce: build `KindOfRole` and the viewer value first (rules 2, 3, 5, 6), then the six-column
persona mapping (rules 8, 9), then `Access` (rule 10) and the copy reshaping (rule 11); the
tests above are the proof.

## Open questions

> [!question] DESIGN.md "Users & Roles" gives the **User** role this capability text: "Create tickets. View their own tickets and the tickets they are copied on (see [Ticket CC recipients](#ticket-cc-recipients)). Reply to and attach files to their own tickets. On tickets they are copied on, reply until they are Closed, and attach files only while `ticket_cc_attachments_enabled` is on (default off; see the S8 note in [Ticket CC recipients](#ticket-cc-recipients)); a Closed ticket is read-only to them (see [Closed is terminal](#closed-is-terminal-and-read-only)). Reopen a Resolved ticket by replying within a configurable window (admin setting: "Users can reopen tickets for X days after resolution"); the ticket is flagged, raised one priority level the first time, and its SLA starts over (see the Ticket Lifecycle)." The Admin → Roles page in the code (`frontend/src/pages/admin/RolesPage.tsx`, constant `ROLES`) shows the **User** card this text: "Create tickets. View their own tickets. Reply to their own tickets until they are closed; a closed ticket is read-only to them. Reopen a Resolved ticket by replying within the configured reopen window." (src: frontend/src/pages/admin/RolesPage.tsx#RolesPage)

The CC persona's one residual disagreement (DESIGN says an administrator copied outside scope acts as a copy, while `CanView` admits every administrator) is recorded where it is decided: [[copy-recipients]] (rule 8).
