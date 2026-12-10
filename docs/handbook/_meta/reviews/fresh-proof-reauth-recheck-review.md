---
title: Fresh proof and re-authentication recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Fresh proof and re-authentication recheck review

Second-pass accuracy review of [[fresh-proof-reauth]] at the pinned commit, after one of the two first-round records failed it ([[fresh-proof-reauth-second-review]]; [[fresh-proof-reauth-review]] passed it with fixes). Reviewer: Fable. Zero-tolerance note (authorization). Every finding of both records was traced to the code again, and a new sample was drawn that is weighted to the text the fixer added. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 29 claims checked: 28 true, 0 wrong, 1 imprecise, 0 unverifiable. The first-round wrong claim (who may call `/mcp`) is fixed and true. The one imprecise item is a pointer in "Open questions" to a callout that the fixer removed. Nothing about who may do what is wrong.

The note describes TOTP and passkey proofs as they are at the pinned commit. It says nothing of the S1 multi-factor work, which is not merged.

## First-round findings, re-verified

Paths are under `backend/internal/` unless shown in full.

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| X1, MCP tools: "every MCP caller is a machine credential or a connection token" | WRONG | No MCP tool is a twin of a step-up route (eleven tools); a browser session is admitted on `/mcp`; "this rests on the tool list, not on who may call" | FIXED, TRUE | `server/server.go#Server.ProtectMCP`: the comment lists "session, API key, OAuth client, then ConnectionAuth"; `domain/capability/tools.go#ToolCaps` holds eleven tools (recounted), all ticket and catalogue tools |
| Rule 11: "Most of them also carry `DenyMachineCredentials`" | IMPRECISE | "Every one of them ... (on the route line or on its group)" | FIXED, TRUE | `server/routes.go`, all 21 recounted: 14 carry it on the line or in the `With` (190 with 187; 217, 223, 229, 233, 234, 241, 391, 397, 426, 438, 439, 454, 461); `/email-templates` has `r.Use(authmw.DenyMachineCredentials)` (473) above line 476; the `/me` group has it at 526 above 541, 542, 563, 564, 565; the keys group has it at 600 above 612 |
| X4: the `x-ghd-step-up` callout | IMPRECISE | replaced by a statement with a `test:` citation: 21 `always` and 3 `conditional` operation-level marks | FIXED, TRUE | `docs/api/openapi.yaml`: 21 lines `x-ghd-step-up: always` and 3 `x-ghd-step-up: conditional` at operation indent (counted with grep; the other matches are prose) |
| X5: "five removal routes" | IMPRECISE | three routes that only remove access (the administrator's connection deletes); the two passkey deletes are inside DESIGN.md's rule | FIXED, TRUE | `routes.go` lines 233, 234, 241; 229 and 565 are the passkey deletes |
| F1 / G7, "Tests that pin it": "every always-ask route" | IMPRECISE | "seventeen of the twenty-one ... the other four have their own tests (rule 9)" | FIXED, TRUE | rule 9 names them |
| G1: the `session_required` message | gap | quoted in rule 4 | FIXED, TRUE | `middleware/auth.go#SessionRequiredMessage`: "this action requires a signed-in session, not an API key or OAuth client" |
| G2: the tests for the three connection deletes | gap | three tests named in rule 9 | FIXED, TRUE | `server/handler_admin_connections_test.go`: `TestAdminConnections_DisconnectEveryoneFromApp` (line 170), `_DisconnectAll` (200), `_DisconnectAPersonAndOne` (225), each with a `reauth_required` assertion (179, 208, 238). `handler_connect_test.go#TestConsent_StaleProofAsks` requires `403 reauth_required` from the approve route |
| G3: passkey proof mid-session | gap | "at sign-in or mid-session (the same `/auth/local/passkey/finish` route ...)" | FIXED, TRUE | `handler_passkeys.go#passkeyLoginSession` sets `sd.ProvedAt = now`; `routes.go` lines 30 and 31 keep the two passkey routes open to a session (`DenyMachineCredentials` only) |
| G4: `reauth_methods` never null; a failed count | gap | stated in rule 19 | FIXED, TRUE | `handler_reauth.go#Server.reauthMethods`: `methods = []string{}`; on a count error `passkeys` stays 0, so `passkey` is not appended |
| Rule 17 small gap: when the same-account check runs | gap | "only when the session that asked holds a user (`sd.UserID` is set); the freshness check runs under `sd.ReauthRequested` alone" | FIXED, TRUE | `handler_oidc.go` line 188 (`sd.ReauthRequested && !auth.SSOFresh(...)`) and line 198 (`sd.ReauthRequested && sd.UserID != uuid.Nil`) |
| G6: "no audit entry for a proof" was checked for one handler | gap | narrowed: "`POST /me/reauth` writes no audit entry (checked in its handler). The other proof paths were not checked" | FIXED, TRUE | no audit call in `handler_reauth.go` |
| X3: the diagram's `204` | unchecked | the sentence under the diagram says the `204` is `POST /me/reauth`'s and the others were not checked | FIXED (honest) | `handleReauth` answers 204 |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | Rule 9: 23 grep matches, two of them comments, 21 routes | TRUE | `routes.go`: comment lines 202 and 557; 21 route lines |
| 2 | Rule 9: the 21 paths, one by one | TRUE | compared with the route lines listed above; none missing, none extra |
| 3 | Rule 9: the four routes outside the seventeen-row probe | TRUE | `/connect/approve` and the three connection deletes, per the second record's recount of the test table |
| 4 | Rule 15: `POST /me/reauth` is session only and behind `RequireMFA` | TRUE | `routes.go`: the route sits in the group with `r.Use(authmw.RequireMFA)` inside the group with `r.Use(authmw.DenyMachineCredentials)` (526) |
| 5 | Rule 12: `PATCH /admin/users/{id}` carries no `RequireRecentAuth` on the route (it is conditional) | TRUE | line 221: `DenyMachineCredentials` only |
| 6 | Rule 13: `PATCH /admin/webhooks/{id}` is conditional; `POST /admin/webhooks` and `/reapprove` always ask | TRUE | lines 455, 454, 461 |
| 7 | Rule 14: `PATCH /admin/settings` is conditional | TRUE | line 371: `DenyMachineCredentials` only |
| 8 | Rule 19: order `password`, `totp`, `passkey`, `sso`; SAML preferred; OIDC only with `MaySignInWithoutSAML` | TRUE | `reauthMethods`, the appends in that order and the `switch` |
| 9 | Rule 20: `needs_backup_factor` is false when the passkeys could not be counted | TRUE | `reauthMethods` returns `counted && !u.MFAEnabled && passkeys == 0` |
| 10 | Rule 18: the SAML hand-over applies the freshness and same-account checks | TRUE | `handler_auth.go` lines 498 (`reauth_not_proved`), 503 to 507 (`held.UserID != uuid.Nil`, `reauth_wrong_account`) |
| 11 | Rule 5: the TOTP verify and passkey routes are open to a signed-in session | TRUE | `routes.go` lines 27, 30, 31 |
| 12 | REST: the three re-authentication rows and their operationIds | TRUE | the checker resolves `reauthenticate`, `oidcLogin`, `samlLogin` |
| 13 | Security-notes callout: disabling an account does not ask | TRUE | rule 12's condition list; `handleUpdateUser` asks for `reEnables`, not for a disable |
| 14 | Security notes: `POST /me/sessions/revoke` is not among the routes that ask (implied by rule 9's list) | TRUE | `routes.go`: "No step-up: a session that cannot prove itself must still be able to leave" |
| 15 | MCP tools: eleven tools | TRUE | `ToolCaps`: `get_ticket`, `list_tickets`, `list_attachments`, `list_categories`, `list_statuses`, `list_ticket_fields`, `create_ticket`, `add_reply`, `create_follow_up`, `assign_ticket`, `update_ticket_status` |
| 16 | Diagram | TRUE | unchanged since both first-round records confirmed it |

## Imprecise item

| # | Location | Text | Why | Fix |
|---|---|---|---|---|
| I1 | Open questions | "See the two callouts under Security notes and the REST table." | The callout under the REST table was replaced by a statement with a test citation (X4). Two callouts remain, both under Security notes | Old: "See the two callouts under Security notes and the REST table." New: "See the two callouts under Security notes." |

## Smaller points (no verdict change)

- Under the REST table two paragraphs now say the same thing. The first still ends "which `TestOpenAPISpec_AuthMatchesRouter` holds to the table, according to DESIGN.md"; the second states it from the test. The first can lose its last clause.
- "the eleven tools read and write tickets and read the catalogue": two of the eleven also assign a ticket and change its status, which are ticket writes. True as worded.

## Required fixes

1. I1.

## What I could not check

No database-backed test was run (another agent uses the shared database). The `stepup_*` and `handler_admin_connections_test.go` tests were read at the lines given, not run. The Playwright tests cited by rule 21 were not opened; the checker confirms their titles. The note makes no claim about CI.
