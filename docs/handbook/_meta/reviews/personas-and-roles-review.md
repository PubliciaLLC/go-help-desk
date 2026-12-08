---
title: Personas and roles review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Personas and roles review

Accuracy review of [[personas-and-roles]] at the pinned commit. Reviewer: Fable. Treated as zero tolerance (authorisation): every numbered rule and edge case, the roles, the viewer kinds and the capability personas were checked against the code. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 38 claims checked: 34 true, 0 wrong, 3 imprecise, 1 unverifiable. The three words (role, viewer kind, persona), their values and the mapping between them are exactly the code's. The fixes are one table cell about who may hold an API key, one sentence that contradicts another in the same note ("the only permission source"), and one edge-case citation.

## Roles, viewer kinds, personas against the code

| Thing | Note says | Code | Verdict |
|---|---|---|---|
| Roles | `admin`, `staff`, `user` | `backend/internal/domain/user/user.go#Role.Valid`: `RoleAdmin`, `RoleStaff`, `RoleUser` | TRUE |
| Viewer kinds | `anonymous`, `guest`, `requester`, `staff`, `admin`; anonymous is the zero value | `backend/internal/domain/viewer/viewer.go#Kind` and `Kind.String` | TRUE |
| Personas | anonymous, guest, requester, CC, staff, administrator; CC is a party, not a kind | `backend/internal/domain/capability/capability.go#Persona`, `#Party`, `#PersonaOf` | TRUE |
| Credential kinds | `session`, `api_key`, `oauth_client`, `oauth_token` | `viewer.go#CredentialKind`; `middleware/credential.go#CredentialOf` | TRUE |
| Doors | `web`, `api`, `mcp`, `guest` on a viewer; `system`, `cli` only as audit provenance | `viewer.go#Via` declares all six; only `ViaWeb`, `ViaAPI` (`server/viewer.go`), `ViaMCP` (`mcp/server.go`), `ViaGuest` (`guestauth.go`, `buildCatalogueViewer`) are ever put on a viewer; `ViaSystem` and `ViaCLI` are set through `audit.WithProvenance` in `cmd/server` | TRUE |
| Capability rows | 101 | 101 `row(` entries in `capability/table.go`, 101 constants in `caps.go`; DESIGN says 101 | TRUE |
| MCP tools | requester 9, staff and administrator 11, read-only credential 6 | `capability/tools.go#ToolCaps` (11), `#ToolScopes` (6 read, 5 write); `table.go` refuses `TicketAssign` and `TicketStatus` to the requester and CC | TRUE |

## Rules (15)

| # | Verdict | Evidence | Fix |
|---|---|---|---|
| 1 | TRUE | `user.go#Role.Valid` | none |
| 2 | TRUE | `viewer.go#KindOfRole(role, fullySignedIn)`; `server/viewer.go#Server.buildViewer` passes `a.MFAPassed && !a.MustChangePassword` | none |
| 3 | TRUE | `KindOfRole` default branch; `visibility_test.go#TestTicketVisibility_UnknownRoleIsReporter` exists | none |
| 4 | TRUE | `buildViewer` returns the zero viewer for a nil actor; `#Server.buildCatalogueViewer` returns `Kind: Guest, Via: ViaGuest` | none |
| 5 | TRUE | `middleware/guestauth.go#GuestAuth`: `viewer.Viewer{Kind: viewer.Guest, GuestTicketID: tid, Via: viewer.ViaGuest}`; a nil ticket id is refused | none |
| 6 | TRUE | `capability.go#Persona`, `#PersonaOf`; `RequireWith` always passes `PartyNone`, so no caller is ever CC | none |
| 7 | TRUE | `PersonaOf` falls through to `Anonymous`; `TestPersonaOf` exists | none |
| 8 | TRUE | `buildViewer` (`Machine`, `ViaAPI`); `mcp/server.go` sets `ViaMCP`; roles from `APIKeyAuth` (`u.Role`), `BearerAuth` (service user), `ConnectionAuth` (`tok.Role`, "the owner's role now") | The door is `mcp` for a session on MCP too; "its `Via` is `api` (REST) or `mcp`" is about machines only and could say so |
| 9 | TRUE | `domain/auth/scope.go#ScopesForRole` returns nil for anything but admin and staff; `middleware/auth.go#APIKeyAuth` | none |
| 10 | TRUE | `backend/internal/database/migrations/000041_oauth_client_service_users.up.sql` lines 10 to 17: `users_service_account_inert` (`role <> 'admin'`, empty `password_hash`, `mfa_secret`, `saml_subject`, `oidc_subject`, `mfa_enabled = FALSE`) | Add `mfa_enabled = FALSE` to the list |
| 11 | TRUE | `BearerAuth` comment "a service user set to the user role is a requester's integration"; both service-account tests read | none |
| 12 | TRUE | `domain/ticket/visibility.go#CanView`: four staff conditions in the order the rule gives | none |
| 13 | TRUE | `viewer.go#Scope`, `#ScopeRule` (category and optional type, no item) | none |
| 14 | TRUE | `requester_view.go#FilterForViewer`, `#FilterForGuest` exist (checker); test exists | body of the filters not traced |
| 15 | TRUE | `user.go#MaySignInWithoutSAML`; DESIGN "Local Auth (Default)": "With `saml_enabled` on, only administrators keep it" | none |

## Edge cases (4)

| # | Verdict | Evidence | Fix |
|---|---|---|---|
| 1 | IMPRECISE (citation) | `handler_auth_hardening_test.go#TestHalfAuthenticatedSession_CannotReadReferenceData` signs in a **staff** member and requires 403 on `/tags`, `/statuses`, `/categories`. It pins "reaches none of them", not "an administrator" and not "a requester for the viewer"; the viewer half is `viewer_test.go#TestKindOfRole` | Say "a staff member or administrator" and cite both tests |
| 2 | TRUE | both `service_account_signin_test.go` tests exist | none |
| 3 | TRUE | `#TestServiceAccount_AdminCannotGiveItAPasswordOrMFAOrAdminRole`: `409`, code `service_account` | none |
| 4 | TRUE | `routes.go#Server.meRouter` comment names the test; enrolment is outside `RequireMFA` | none |

## Other claims (12)

| Claim | Verdict | Evidence | Fix |
|---|---|---|---|
| Concepts table | TRUE | as above | none |
| Roles table, administrator and staff rows | TRUE | DESIGN "Users & Roles"; `routes.go` gates | none |
| Roles table, user row (reply until Closed, reopen in the window, one follow-up) | UNVERIFIABLE here | from DESIGN "Users & Roles"; the ticket service was not traced for this note | none |
| Viewer kinds table | TRUE | as above | none |
| "What each persona can do", row "Hold an API key": staff "if `staff_can_create_api_keys`" | IMPRECISE | The setting gates staff **creating** their own key (`table.go` `AccountAPIKeysCreate`: `sessSet(staffAPIKeys)`). An administrator can issue a key for a staff member whatever the setting: `server/handler_admin_credentials.go#Server.handleCreateAPIKey` accepts `user_id` for a staff target ("a key can be issued on behalf of a staff member, or for yourself"). DESIGN "Credential Scopes" relies on it ("issue a key for a staff member, then promote them") | "yes when an administrator issues one; creates their own only if `staff_can_create_api_keys`" |
| Same table, "Connect an AI assistant": yes for requester, staff, administrator | TRUE | `routes.go#Server.connectRouter` admits all three roles | Say "while MCP connections are on" (`mcp_connections_enabled`) |
| "The capability table is the only permission source" | IMPRECISE | The same note, under REST, says "The role decides which route groups admit a caller (`RequireRole` on each group); the capability table decides the rest inside the domain". Both cannot hold; the second is the code (`routes.go`; `capability.go` package comment: Own, InScope and Gated cells "leave the rest to the object check… and to the setting reader") | "The capability table is the one statement of who may do what; the router's role gates and the doors enforce it, and the parity matrix holds them to it" |
| MCP tool counts | TRUE | as above | none |
| UI: Admin → Roles | TRUE | DESIGN "Users & Roles" ("read-mostly page… It does not d[efine permissions]") | none |
| Configuration list | TRUE | all five keys are constants in `domain/admin/settings.go` | none |
| Events: a role change ends sessions and the keys the new role could not hold | TRUE | `key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole`; it also ends every MCP connection, promotion included (`connection_lifecycle_test.go`, case "role change that is a promotion") | Add connections |
| Security notes (three) | TRUE | `KindOfRole`, `PersonaOf`, `RequireScope` doc | none |

## Gaps a rebuilder would have to guess

1. What `fullySignedIn` is exactly: `MFAPassed && !MustChangePassword` on the actor. The rule says it in words; the expression belongs in the note.
2. That a machine actor always has `MFAPassed` true, so a machine credential is never the half-signed-in requester.
3. That the staff scope is loaded only for kind `staff` and only while `ticket_scope_enforced` is on (`server/viewer.go#Server.finish`), and that a failure there is a 500, not a lesser viewer.
4. `viewerForUser`: a viewer is also built for somebody who is not the caller (a follower), with no door and no credential.

## Diagram check

Flowchart: correct against `KindOfRole`, `buildViewer`, `GuestAuth` and `PersonaOf`. One omission: the "none" branch goes to anonymous only, while rule 4 says no credential on the public catalogue is a guest. Add that edge or a note in the caption.

## Required fixes

1. API key cell, as above.
2. "only permission source", as above (the same sentence is in [[threat-model]] rule 11).
3. Edge case 1: reword and add `backend/internal/domain/viewer/viewer_test.go#TestKindOfRole`.
4. Rule 10: add `mfa_enabled = FALSE`. Events: add connections.

## The note's open questions

Both are real. DESIGN names the role **User** and uses "requester" for the person nearly everywhere else; CC has cells and no caller (`RequireWith` passes `PartyNone`).

## What I could not check

- The requester and guest key allow-lists behind rule 14 (left to [[requester-view-and-visibility]]).
- The user row of the roles table against the ticket service.
- No test was run for this note beyond reading; the cited tests all exist in the cited files.
