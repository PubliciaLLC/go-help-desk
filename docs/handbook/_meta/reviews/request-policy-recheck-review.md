---
title: Request policy recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Request policy recheck review

Second-pass accuracy review of [[request-policy]] at the pinned commit, after the fixer applied the findings of [[request-policy-review]] and [[request-policy-second-review]] (both PASS WITH FIXES). Reviewer: Fable. Zero-tolerance note. Every finding of both records was traced to the code again, and a new sample was drawn that is weighted to the text the fixer added. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 30 claims checked: 29 true, 0 wrong, 1 imprecise, 0 unverifiable. Every first-round fix is in the note and matches the code. The one imprecise item is a cross-reference in the Data section that names the wrong rule numbers.

## First-round findings, re-verified

Paths are under `backend/internal/` unless shown in full.

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| X1, introduction: an MCP request meets the JSON reader | IMPRECISE | the origin check and the envelope apply to both; a REST handler reads JSON through one reader; an MCP body is capped at 1 MiB by `mcp.limitBody` and parsed by the MCP library | FIXED, TRUE | `mcp/server.go#limitBody`: `MaxRequestBody = 1 << 20`; it answers the 413 itself and hands the bytes on |
| F1 / G3, rule 18: a wrong type with no field; the sixth phrase | IMPRECISE | a named field gets one of six phrases; a body that is itself the wrong kind is "invalid JSON" | FIXED, TRUE | `server/respond.go#refuseJSON`: `errors.As(err, &typeErr) && typeErr.Field != ""`, else "invalid JSON"; `#wantedType` returns the five phrases and "a different kind of value" |
| Rule 26: two of three paging routes | IMPRECISE | `GET /tickets`, `GET /admin/audit` and `GET /admin/connections`; DESIGN.md names the first two only | FIXED, TRUE | `pageParams` callers: `handler_admin_connections.go` line 88 (`refusePaging` at 90), `handler_admin_audit.go` line 178 (`refusePaging` at 98); the ticket list reads `pageValues` in `doors.go` line 409 and answers through `refusePaging` in `handler_tickets.go` line 175 |
| X7, callout under rule 20 | IMPRECISE | adds that DESIGN.md's connections section gives `POST /me/sessions/revoke` an optional body, so two DESIGN.md sections disagree | FIXED, TRUE | as the second record quoted DESIGN.md; the doc comment on `decodeOptionalJSON` says "and only those four" |
| X8, callout under rule 22 | IMPRECISE | DESIGN.md's "REST API" section records the passkey cap; the registration body is JSON too | FIXED, TRUE | `oauth_register.go`: `readRegistration` reads the body itself (`maxRegisterBody = 16 << 10`) and refuses a body that "is not a JSON object" |
| G1: how the other readers answer an oversize body | gap | stated in rule 21 | FIXED, TRUE | `oauth_token.go` line 33: `400 invalid_request` "the request is too large or could not be read"; `oauth_register.go` line 166: `invalid_client_metadata` "the registration is too large or could not be read" |
| G2: the scan's reach | gap | stated in rule 21 | FIXED, TRUE | the scan lists selectors on a request inside `internal/server`; `mcp.limitBody` is in another package |
| G4: the kind of a remembered entry | gap | `origin` or `fetch_site` | FIXED, TRUE | `server/origin_guard.go`: `originKindOrigin = "origin"`, `originKindFetchSite = "fetch_site"`, set at lines 161 and 174 |
| G5: what `decodeOptionalJSON` returns for an empty body | gap | "it returns true and leaves the target untouched" | FIXED, TRUE | the function's doc comment, and `emptyJSON` under `optional` |
| Rule 9 small gap: invalid UTF-8 after the cut | gap | "can be up to 3 bytes shorter than 200" | FIXED, TRUE | `#sanitizeReceived`: cut to `originReceivedMax`, then `strings.ToValidUTF8(s, "")`; a cut UTF-8 sequence leaves at most 3 bytes |
| Rule 10 option: ties in the shown list | gap | "ties are broken by the most recent refusal" | FIXED, TRUE | `#originGuard.recentRefusals`: `b.Count - a.Count`, then `b.Last.Compare(a.Last)` |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | Rule 9: control bytes below `0x20` and `0x7f` are removed | TRUE | `sanitizeReceived`: `r < 0x20 \|\| r == 0x7f` |
| 2 | Rule 10: at most 5 entries from the last 24 hours | TRUE | `recentRefusals`: `now.Sub(e.Last) <= originRecentFor`, cut to `originRecentMax` |
| 3 | Rule 14: 1 MiB cap | TRUE | `readJSON`: `http.MaxBytesReader(w, r.Body, maxJSONBody)` |
| 4 | Rule 19: `decodeJSONOr` passes a route's own message | TRUE | `decodeJSONOr` calls `readJSON(w, r, dst, false, typeMsg)`; its comment names `PATCH /me/email-preferences` |
| 5 | Rule 20: four handlers | TRUE | the doc comment names the four; the first-round recount found four callers |
| 6 | Callout under rule 20: `TestJSONHygiene_EmptyBodyRoutes` probes only three | TRUE | the test's table has three rows: `PATCH /tickets/{id}`, `POST /tickets/{id}/resolve`, `POST /guest/resend` |
| 7 | Rule 21: `readTokenRequest`, 64 KiB | TRUE | `handler_oauth_token.go`: `maxTokenForm = 64 << 10` |
| 8 | Rule 21: the root OAuth form reader, 64 KiB, `invalid_request` | TRUE | `oauth_token.go`: `maxTokenBody = 64 << 10` |
| 9 | Rule 21: the registration reader, 16 KiB | TRUE | `oauth_register.go`: `maxRegisterBody = 16 << 10` |
| 10 | Rule 21: a body read in `internal/mcp` is outside the scan | TRUE | `limitBody` reads `r.Body` in `mcp/server.go` |
| 11 | Rule 26: `limit` below 1 and `offset` below 0 are refused; a `limit` above the maximum is clamped | TRUE | `pageValues` and `refusePaging`, as both first-round records traced; text unchanged but for the third route |
| 12 | Rule 1: the guard is before the authenticators on both stacks | TRUE | `server.go#Server.ProtectMCP`: `ConnectionAuth` and the other authenticators are built into `chain`, which the guard wraps |
| 13 | Rule 25: an explicit `ApiKey ` or `Bearer ` header beats the cookie | TRUE | both first-round records; text unchanged |
| 14 | Introduction: "every refusal it or the routing layer makes uses one error envelope" | TRUE | rule 23; `limitBody` also answers through `apierr.Write` |
| 15 | Interfaces, REST: the `origin_refused` warning reads the guard's memory | TRUE | the checker resolves `handler_admin_settings.go#originRefusedWarning`; `recentRefusals` is its source |
| 16 | Events and audit: "logged (rule 11) and remembered in memory (rule 10)" | TRUE | rules 10 and 11 are the memory and the log |
| 17 | Diagram | TRUE | unchanged since both first-round records confirmed it |
| 18 | Rule 13: MFA enrolment start is a `POST` | TRUE | `routes.go` line 541 |

## Imprecise item

| # | Location | Text | Why | Fix |
|---|---|---|---|---|
| I1 | Data | "The origin guard keeps its memory of refusals in process memory only (rules 9 and 10)." | Rule 9 is the refusal's message. The memory is rule 10 and the bounded record of logged values is rule 11. "Events and audit" in the same note has the numbers right | Old: "(rules 9 and 10)". New: "(rules 10 and 11)" |

## Smaller points (no verdict change)

- Rule 9: `strings.ToValidUTF8` drops invalid UTF-8 anywhere in the value, not only at the cut. The note's "left by the cut" names the case that matters.
- Rule 21 says the SAML assertion consumer's form is read by the SAML library. Not traced into the library here; the route is the guard's one exemption and no handler in `internal/server` parses that form.

## Disagreements between DESIGN.md and the code

The three the first-round records confirmed are all flagged in the note now (the empty-body routes, the passkey and registration readers, the third paging route).

## Required fixes

1. I1.

## What I could not check

No database-backed test was run (another agent uses the shared database). The DB-free tests the second record ran were not run again. The two frontend tests of edge case 4 were not opened; the checker confirms their titles. The note makes no claim about CI and none about the S1 multi-factor work, which is not merged.
