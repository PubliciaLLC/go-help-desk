---
title: Personas and roles
type: note
area: overview
owner_area: security
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/domain/user/user.go
  - backend/internal/domain/viewer/viewer.go
  - backend/internal/domain/capability/capability.go
  - backend/internal/server/viewer.go
  - backend/internal/domain/auth/scope.go
design_sections:
  - Users & Roles
  - Groups & Scope
  - What a requester sees of a ticket
  - OAuth Clients and Service Users
  - "One rule per question: the viewer layer (1.3.0)"
  - The capability table and the parity matrix (1.3.0)
migrations: ["000041"]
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
Users" and "One rule per question: the viewer layer (1.3.0)". This note maps the spec to the
code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: account roles, service users, viewer kinds, capability-table personas, the CC party, and
a summary of what each can reach.

Out: the full capability table and its cells ([[capability-table]]); how a credential is
verified ([[authn-overview]]); group scope rules in detail ([[groups-and-scope]]); the
field-by-field requester view ([[requester-view-and-visibility]]).

## Concepts

Three different words describe a caller. They are not synonyms.

| Word | What it is | Where it lives |
|---|---|---|
| **Role** | A column on the account: `admin`, `staff` or `user`. Fixed set. See [[glossary#Role]]. | `users.role`; `user.Role` |
| **Viewer kind** | Who is asking on this request: `anonymous`, `guest`, `requester`, `staff`, `admin`. Built once per request. See [[glossary#Viewer]]. | `viewer.Kind` |
| **Persona** | A column of the capability table: anonymous, guest, requester, CC, staff, administrator. See [[glossary#Persona]]. | `capability.Persona` |

Other terms: [[glossary#Requester]], [[glossary#Staff]], [[glossary#Administrator]],
[[glossary#Guest]], [[glossary#Service user]], [[glossary#Machine credential]],
[[glossary#Group scope]], [[glossary#Ticket scope enforcement]], [[glossary#Capability table]],
[[glossary#Cell]].

## Data

| Table | Role here | Data note |
|---|---|---|
| `users` | `role`, `service_account`, `disabled`, `deleted_at`: who an account is | [[data-identity-and-sessions]] |
| `group_members`, `group_scopes` | a staff member's groups and the Category/Type pairs they cover | [[data-catalogue-and-groups]] |
| `oauth_clients` | `user_id`: the service user a client acts as | [[data-credentials]] |
| `guest_access_tokens` | the one ticket a guest link opens | [[data-instance-and-misc]] |

## The roles

| Role | Stored as | High-level reach |
|---|---|---|
| Administrator | `admin` | Everything: settings, users, groups, catalogue, tags, SLA, webhooks, credentials, the audit view. Sees every ticket whatever the scope setting. With SAML required, still signs in with a password or OIDC (the failsafe). |
| Staff | `staff` | Files tickets (also for someone else), sees tickets in scope (all tickets while `ticket_scope_enforced` is off), replies, posts internal notes, assigns to any staff member or group, tags, transitions status. No administration. |
| User (requester) | `user` | Files tickets for themselves, sees only their own tickets and only the allowed fields, replies and attaches until the ticket is Closed, reopens a Resolved ticket by replying inside the window, opens one follow-up from a Closed ticket. Holds no API key. |

(spec: DESIGN.md, section "Users & Roles") (spec: DESIGN.md, section "Groups & Scope")

## Rules

1. There are exactly three roles, `admin`, `staff` and `user`; `Role.Valid` accepts only these. (src: backend/internal/domain/user/user.go#Role.Valid) (spec: DESIGN.md, section "Users & Roles")
2. A viewer's kind comes from the account's role only when the session is fully signed in (`MFAPassed && !MustChangePassword` on the actor, as `Server.buildViewer` passes it to `KindOfRole`): a session that owes a second factor or a password change is a `requester`, whatever its role. (src: backend/internal/domain/viewer/viewer.go#KindOfRole) (src: backend/internal/server/viewer.go#Server.buildViewer) (test: backend/internal/domain/viewer/viewer_test.go#TestKindOfRole)
3. A role the code does not recognise is a `requester` everywhere, never staff. (src: backend/internal/domain/viewer/viewer.go#KindOfRole) (test: backend/internal/domain/ticket/visibility_test.go#TestTicketVisibility_UnknownRoleIsReporter) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
4. A request with no credential is `anonymous`, the zero value, which sees least; on the public catalogue (only while guest submission is on) the caller with no credential is a `guest`. (src: backend/internal/domain/viewer/viewer.go#Kind) (src: backend/internal/server/viewer.go#Server.buildCatalogueViewer)
5. A request carrying a valid guest link is a `guest` viewer bound to exactly one ticket (`GuestTicketID`), with no account (`UserID` is nil). (src: backend/internal/middleware/guestauth.go#GuestAuth) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
6. The capability table has six persona columns: anonymous, guest, requester, CC, staff, administrator. CC is a party on one ticket, not a viewer kind. A signed-in requester or staff member with a live, linked copy row on a ticket, while `ticket_cc_enabled` is on and the ticket is outside their own reach, is answered the CC persona for that ticket (`ticket.Service.Access`, step 2; `PersonaOf` with `PartyCC`). The handlers' `Require` still reads the Requester column for a copy (see [[capability-table]] rule 9). (src: backend/internal/domain/capability/capability.go#PersonaOf) (CC build, #696, not on beta yet: `backend/internal/domain/ticket/visibility.go#Service.Access`) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
7. A viewer kind nobody defined maps to the anonymous persona, so a forgotten case reads the least. (src: backend/internal/domain/capability/capability.go#PersonaOf) (test: backend/internal/domain/capability/capability_test.go#TestPersonaOf)
8. A machine credential acts at its owner's current role: an API key at its owner's role, an OAuth client at its service user's role, a connection token at the role of the person who approved it. Its viewer has `Machine` set and its `Via` is `api` (REST) or `mcp`. A signed-in session on the MCP routes also has the door `mcp`. A machine credential always has `MFAPassed` set on the actor it attaches, so it is never the half-signed-in requester. (src: backend/internal/server/viewer.go#Server.buildViewer) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
9. A requester can never own an API key: the scope ceiling for the `user` role is empty, and a key whose owner's role holds no scope authenticates nobody. (src: backend/internal/domain/auth/scope.go#ScopesForRole) (src: backend/internal/middleware/auth.go#APIKeyAuth) (test: backend/internal/server/apikey_role_scopes_test.go#TestScopesForRole_RequesterGetsNone)
10. A service user is a `users` row with `service_account = TRUE`; a CHECK constraint (`users_service_account_inert`) keeps it from being an administrator or holding a password, a TOTP secret, an MFA flag, a SAML subject or an OIDC subject, so it can never sign in. (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:10) (spec: DESIGN.md, section "OAuth Clients and Service Users")
11. A service user's role is `staff` or `user`; one with the `user` role makes its OAuth client a requester-role machine credential, held to everything a requester session is held to and refused what is session only. (src: backend/internal/middleware/auth.go#BearerAuth) (test: backend/internal/server/service_account_patch_test.go#TestServiceAccount_PatchAllowsStaffAndUserRoleButNeverAdmin) (spec: DESIGN.md, section "OAuth Clients and Service Users")
12. Staff see every ticket while `ticket_scope_enforced` is off (the default). With it on, a staff member sees a ticket they reported, are assigned, one of their groups is assigned, or that falls in a Category/Type a group of theirs covers; administrators always see every ticket. The staff scope is loaded only for a viewer of kind staff, and only while `ticket_scope_enforced` is on; a failure to load it is a `500`, not a lesser viewer. (src: backend/internal/domain/ticket/visibility.go#CanView) (src: backend/internal/server/viewer.go#Server.finish) (spec: DESIGN.md, section "Groups & Scope")
13. A staff member's scope comes only from group membership; items do not factor into scope. (src: backend/internal/domain/viewer/viewer.go#Scope) (spec: DESIGN.md, section "Groups & Scope")
14. A requester sees only an allowed list of a ticket's keys; a field added later is hidden from requesters until added on purpose. A guest sees a strict subset of that list. (src: backend/internal/domain/ticket/requester_view.go#FilterForViewer) (src: backend/internal/domain/ticket/requester_view.go#FilterForGuest) (test: backend/internal/domain/ticket/requester_view_test.go#TestRequesterKeys_EveryTicketKeyIsClassified) (spec: DESIGN.md, section "What a requester sees of a ticket")
15. With `saml_enabled` on ("Require SAML for staff and users"), only an administrator may sign in with a password or through OIDC. (src: backend/internal/domain/user/user.go#MaySignInWithoutSAML) (spec: DESIGN.md, section "Local Auth (Default)")
16. A copy recipient (a CC, 1.3.0) is a person on one ticket and never a role. Only an account with the `user` role is ever a CC party. A staff member or administrator who is copied keeps their staff access where it reaches (scope wins, rule 1 of `Access`), and outside it is a requester-shaped copy for that ticket only: a staff-only action there answers `403 forbidden`. A copy's reply is labelled as the requester's side (`by_cc`), and a copy never adds copies, opens a follow-up or changes status. (CC build, #696, not on beta yet: `backend/internal/domain/ticket/visibility.go#Service.Access`) (CC build, #696, not on beta yet: `backend/internal/domain/ticket/visibility.go#Access.AsCopy`) (CC build, #696: DESIGN.md, "Ticket CC recipients") (spec: DESIGN.md, section "Users & Roles")

## Edge cases

1. A staff member or an administrator who has passed the password but not the second factor: a `requester` for the viewer, and every route that would give it more sits behind `RequireMFA`, so it reaches none of them. The test signs in a staff member; the viewer kind is pinned by the `KindOfRole` test. (test: backend/internal/server/handler_auth_hardening_test.go#TestHalfAuthenticatedSession_CannotReadReferenceData) (test: backend/internal/domain/viewer/viewer_test.go#TestKindOfRole)
2. A service user tries to sign in with a password: refused; no session for a service user loads. (test: backend/internal/server/service_account_signin_test.go#TestServiceAccount_CannotSignInWithAPassword) (test: backend/internal/server/service_account_signin_test.go#TestServiceAccount_NoSessionForItLoads)
3. An administrator tries to promote a service user to `admin`: `409 service_account`, and the CHECK is the backstop. (test: backend/internal/server/service_account_signin_test.go#TestServiceAccount_AdminCannotGiveItAPasswordOrMFAOrAdminRole)
4. The sole administrator has no second factor and MFA is enforced: enrolment stays outside `RequireMFA`, so they can sign in and recover. (test: backend/internal/server/sole_admin_self_recovery_test.go#TestSoleAdministrator_CanSelfRecoverWithNoSecondFactor)

## Flows

```mermaid
flowchart TD
    R[Request] --> C{Credential?}
    C -->|none| AN[anonymous]
    C -->|guest link| GU[guest, one ticket]
    C -->|session, key, client, connection token| A[Actor: account and role]
    A --> F{Fully signed in?}
    F -->|no: MFA or password change owed| RQ[requester]
    F -->|yes| RO{Role}
    RO -->|admin| AD[admin]
    RO -->|staff| ST[staff]
    RO -->|user or unknown| RQ
    AD --> P[Capability persona]
    ST --> P
    RQ -->|party CC on this ticket| CC[CC persona]
    RQ --> P
    GU --> P
    AN --> P
```

How a request's caller becomes a viewer kind and then a capability persona. Drawn from
`KindOfRole`, `buildViewer`, `GuestAuth` and `PersonaOf`. The diagram has one simplification: on
the public catalogue with guest submission on, a request with no credential is a guest, not
anonymous (rule 4). (src: backend/internal/domain/viewer/viewer.go#KindOfRole) (src: backend/internal/domain/capability/capability.go#PersonaOf)

## Viewer kinds against personas and credentials

| Viewer kind | Persona | Reached by | Account? |
|---|---|---|---|
| anonymous | Anonymous | no credential (public routes only) | no |
| guest | Guest | `Authorization: Guest <token>` on the guest routes; or no credential on the public catalogue | no |
| requester | Requester, or CC on a ticket where the party is answered (a linked copy row, `Access` step 2) | `user` role, unknown role, or any half-signed-in session; also a `user`-role service user or a connection token of a requester | yes |
| staff | Staff | `staff` role, fully signed in | yes |
| admin | Administrator | `admin` role, fully signed in | yes |

A credential kind is recorded beside the viewer: `session`, `api_key`, `oauth_client` or
`oauth_token` (a connection token). The door is recorded as `web`, `api`, `mcp` or `guest`;
`system` and `cli` appear only as the provenance of an audit entry.
(src: backend/internal/domain/viewer/viewer.go#Viewer) (src: backend/internal/middleware/credential.go#CredentialOf)

## What each persona can do, in outline

This is a summary for orientation. The capability table is the one statement of who may do what;
the router's role gates and the doors enforce it, and the parity matrix holds them to it. Read
[[capability-table]] for the 109 rows and their cells.

| Area | Anonymous | Guest | Requester | Staff | Administrator |
|---|---|---|---|---|---|
| Sign in, sign up, reset a password | yes (public routes) | n/a | own account | own account | own account |
| File a ticket | only as a guest, while guest submission is on | through the guest form | for themselves | for themselves or a requester | same as staff |
| Read a ticket | no | the one linked ticket, guest key subset | own tickets, allowed keys | in scope (or all when scope is off) | all |
| Reply | no | on the linked ticket until Closed | own ticket until Closed; public only | public reply or internal note | same as staff |
| Assign, change status, tag, link | no | no | no | yes, in scope | yes |
| Administration and the audit view | no | no | no | no | yes |
| Hold an API key | no | no | never | yes when an administrator issues one; creates their own only if `staff_can_create_api_keys` | yes |
| Connect an AI assistant (MCP connection) | no | no | yes, while `mcp_connections_enabled` is on | yes, while `mcp_connections_enabled` is on | yes, while `mcp_connections_enabled` is on |

(spec: DESIGN.md, section "Users & Roles") (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

## Interfaces

### REST

The role decides which route groups admit a caller (`RequireRole` on each group); the
capability table decides the rest inside the domain. See [[route-map]] and [[capability-table]].

### MCP tools

A requester sees nine tools (every tool but `assign_ticket` and `update_ticket_status`); staff
and administrators see eleven; a read-only credential sees six. (spec: DESIGN.md, section "MCP Interface")

### UI

Admin → Roles is a read-mostly page listing the three roles with their holders and a role
dropdown; it does not define permissions. See [[users-and-user-management]].

## Configuration

- `ticket_scope_enforced` limits staff to their group scope. See [[settings-keys]].
- `saml_enabled` limits password and OIDC sign-in to administrators.
- `staff_can_create_api_keys` lets staff create API keys for themselves. An administrator can still issue a key for a staff member without it.
- `guest_submission_enabled` turns the guest persona on.
- `ticket_cc_enabled` gives a linked copy the CC persona on the tickets they are copied on; with it off, a copy has no access and the copy's row is kept. `guest_cc_enabled` ("Copy recipients only") lets a guest be copied without filing. See [[settings-keys]].
- `mfa_enforced_roles` and `passkey_required_roles` decide which roles owe a second factor.

## Events and audit

A role change is audited and also ends the account's sessions, its MCP connections (a promotion
included) and the keys its new role could not hold. See [[credential-lifecycle]] and [[audit]].

## Security notes

- Unknown means least: an unknown role is a requester, an unknown viewer kind is the
  anonymous persona, an unfilled capability cell refuses. [[adr-0014-fail-closed-defaults]].
- A half-signed-in administrator holds no authority. [[sessions-and-jwt]].
- A scope narrows a machine credential below its owner and never widens it. [[adr-0013-viewer-layer]].

## Tests that pin it

- `backend/internal/domain/viewer/viewer_test.go#TestKindOfRole`: role to kind, half-signed-in is requester.
- `backend/internal/domain/capability/capability_test.go#TestPersonaOf`: kind to persona.
- `backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal`: every row has a cell for every persona.
- `backend/internal/domain/ticket/visibility_test.go#TestTicketVisibility_UnknownRoleIsReporter`: an unknown role is a requester for visibility.
- `backend/internal/server/apikey_role_scopes_test.go#TestScopesForRole_RequesterGetsNone`: requesters hold no key scope.
- `backend/internal/server/service_account_signin_test.go#TestServiceAccount_NoSessionForItLoads`: service users never sign in.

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
- [x] Feature-specific: persona resolution order (flow diagram); service-user CHECK

## Open questions

> [!question] DESIGN.md "Users & Roles" names the third role **User**, the code calls it `user`, and the viewer, the capability table and most of DESIGN call that person a **requester**. The handbook uses "requester" for the person and `user` for the stored value. Confirm this is the intended vocabulary.

> [!question] The CC persona is live as of the 1.3.0 copy-recipients build (#696): `ticket.Access` sets the party for a linked copy and `PersonaOf` maps it. The residual that `Require` reads the Requester column for a copy is recorded in [[capability-table]] rule 9; the owner has not yet decided whether to make the CC column live in `Require`.
