---
title: "Review: adr-0014-fail-closed-defaults (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0014-fail-closed-defaults (recheck)

Second-pass accuracy review of [[adr-0014-fail-closed-defaults]] at the pinned commit, after the note failed its first review. Reviewer: Fable. Zero-tolerance area (authorisation). Every numbered rule was re-read against the code, every cited test body was opened, and every number was counted again.

## Verdict

**PASS WITH FIXES.** 25 new claims checked: 0 wrong, 2 imprecise, 0 unverifiable. Both first-round findings are fixed and all three first-round gaps are closed. Two sentences added or reworded by the fix say more than the code does: rule 9 states one answer for every rate counter, and the new paragraph under rule 5 counts "two other" readers where the code has four. Neither changes a decision, but both must be corrected before the note is marked reviewed.

Rule 9 is the borderline one. Read as a rule about every rate counter it is false in two places (the OAuth endpoints answer a different error code, and the sign-in tarpit does not refuse). It is scored imprecise and not wrong because the sentence is true of every route the cited test calls, and the note sends the reader to [[adr-0011-rate-limits-in-database]], which states both exceptions.

Method: read `KindOfRole` and the `Kind` constants in `backend/internal/domain/viewer/viewer.go`; `GetViewer` and `BuildViewer` in `backend/internal/middleware/viewer.go`; `buildViewer`, `buildCatalogueViewer`, `viewerForUser`, `finish` and `loadScope` in `backend/internal/server/viewer.go`; `GetBool`, `MCPEnabled`, `Snapshot`, `Snapshot.TicketScopeEnforced`, `scopeEnforcedFrom`, `Service.TicketScopeEnforced`, `MCPConnectionsEnabled`, `ReadMCPConnectionsEnabled`, `SLAEnabled` and `SLAAlertsEnabled` in `backend/internal/domain/admin/service.go`; `Cell`, `Require` and `RequireWith` in `backend/internal/domain/capability/capability.go`; the whole of `backend/internal/domain/connection/allowlist.go`; `scopeEnforcementWarning` and `handleGetSecurityWarnings` in `backend/internal/server/handler_admin_settings.go`; `tarpitIfExceeded` in `backend/internal/server/respond.go`; `oauthAllow` in `backend/internal/server/connections.go`; the six cited test bodies and `TestBuildViewer_ErrorIs500InternalError`; DESIGN.md sections "One rule per question: the viewer layer (1.3.0)" (paragraph "Failing closed"), "The capability table and the parity matrix (1.3.0)", "Redirect URIs", "Routes: one table of who may call what", "Settings: one table (C-04, DE-9, C-20)" and the "Fails closed" bullet of the rate-limit section; `git log` for commits 00e61550, bc7810d6 and 1725fb8e.

## First-round findings

| First-round item | Fixed? | Is the new text true? | Evidence |
|---|---|---|---|
| Claim 13 (WRONG): "Not pinned by a test ... (rule 5)" | Yes. The sentence is gone; rule 5 and "Tests that pin it" now name `TestTicketScopeEnforced_ADamagedValueReadsAsEnforced` | True | The test feeds `"yes"`, `1`, `null`, `{` and the empty string through a batch store and a per-key store and requires on from the snapshot, from the service, and from a snapshot that was not asked for the key |
| Claim 9 (IMPRECISE): rule 9 did not say the answer is `500 internal_error` | Yes, with the first reviewer's words | True of the routes the test calls; too wide as a rule. See new claim 10 | `TestRateLimits_FailClosedWhenTheCounterCannotBeUsed` requires 500 on three routes and `internal_error` with an empty `Retry-After` on the first |
| Gap 1: the absent row | Yes: "An absent row reads as off, which is the upgrade default", with `TestTicketScopeEnforced_ValidValuesAndAbsence` | True | `Snapshot.TicketScopeEnforced` returns false for a nil value; `Service.TicketScopeEnforced` returns false when the store read errs; the test case is named "absent is off (the upgrade default)" |
| Gap 2: `viewerForUser` | Yes | True | `viewerForUser` calls `KindOfRole(u.Role, true)` |
| Gap 3: the other readers | Yes, as a new paragraph under rule 5 | The two readers are described correctly; the count is not. See new claim 9 | `MCPEnabled`, `ReadMCPConnectionsEnabled` |

## New claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | The viewer type first appears in commit 00e61550 and the fail-closed read in 1725fb8e, both 2026-11-29 (header) | TRUE | `git log`: 00e61550 adds `viewer.go` (2026-11-29 17:35); `scopeEnforcedFrom` first appears in 1725fb8e (2026-11-29 18:24) | none |
| 2 | The specification gives the viewer principle to the owner (header) | TRUE | DESIGN: "**The principle** (owner, 1.3.0)" | none |
| 3 | Before 1.3.0 a failed read of `ticket_scope_enforced` read as off; an unrecognised role with enforcement off saw every ticket (Context) | TRUE | DESIGN paragraph "Failing closed" says both, each as "before" | none |
| 4 | "refused" is the value an unfilled cell has; the redirect allow-list fails closed (Context) | TRUE | DESIGN: "refused (also the value an unfilled cell has, so a forgotten cell refuses)"; "The list fails closed." | none |
| 5 | The server sets `fullySignedIn` only when MFA has passed and no password change is owed (rule 2) | TRUE | `buildViewer`: `a.MFAPassed && !a.MustChangePassword` | none |
| 6 | `viewerForUser` passes `true` (rule 2) | TRUE | `KindOfRole(u.Role, true)` | none |
| 7 | A stored non-boolean reads as on, on the snapshot path and on the service path; an absent row reads as off (rule 5) | TRUE | `scopeEnforcedFrom` returns true on an unmarshal error or `null`; both callers reach it; both treat no row as off | none |
| 8 | `Service.MCPEnabled`: absent is on, a non-boolean is an error. `Service.ReadMCPConnectionsEnabled`: absent is off, a non-boolean is an error (rule 5, second paragraph) | TRUE | Both map `ErrSettingNotFound` to their default and return `GetBool`'s parse error otherwise; DESIGN "Settings: one table" rows `mcp_enabled` and `mcp_connections_enabled` | none |
| 9 | "The two other boolean readers of the same kind differ." (rule 5, second paragraph) | IMPRECISE | "Of the same kind" is not defined and the count does not hold. Four readers on `admin.Service` return an error for a stored non-boolean: `MCPEnabled`, `ReadMCPConnectionsEnabled`, `SLAEnabled` and `SLAAlertsEnabled`. Every other `*Enabled` reader, and `Snapshot.bool`, reads a damaged value as off (`TestSnapshot_OtherDamagedValuesStayOff`) | See required fix 2 |
| 10 | "A rate counter that cannot be used refuses. The request is answered `500 internal_error` with no `Retry-After`. It is neither allowed through nor answered `429`." (rule 9) | IMPRECISE | True for the routes the test calls. Not true of every counter: `oauthAllow` answers `500` with the OAuth error `server_error`, and `tarpitIfExceeded` logs a count it cannot read and returns, so that attempt goes on to the password check. DESIGN names the tarpit as "the one exception" | See required fix 1 |
| 11 | The test pins rule 9 | TRUE | Three sub-tests: `reporter_email` (500, `internal_error`, empty `Retry-After`), guest submission (500), wrong password at sign-in (500) | none |
| 12 | A route admits a key or an OAuth client unless it carries `DenyMachineCredentials`; a test that records a class for every route closes the gap (paragraph after rule 9) | TRUE | DESIGN "Routes: one table of who may call what": "That runtime default stays ... no route can be added without a recorded decision, held by a test" | none |
| 13 | `Service.TicketScopeEnforced` returns false when its store read fails (callout) | TRUE | `if err != nil { return false }` | none |
| 14 | The PATCH warning treats a failed read as off and so repeats the warning (callout) | TRUE | `scopeEnforcementWarning` returns empty only when the body is not turning the setting on or the read says on | none |
| 15 | The security-warnings list omits the unscoped-client list on a failed read (callout) | TRUE | `handleGetSecurityWarnings` lists the clients only inside `if s.adminSvc.TicketScopeEnforced(...)` | none |
| 16 | The viewer path reads the setting through the snapshot, which fails with a 500 (callout) | TRUE | `finish` returns the `Snapshot` error; `BuildViewer` writes `500 internal_error` and does not call the handler; `TestBuildViewer_ErrorIs500InternalError` pins it | none |
| 17 | `Require` returns a refusal for a capability with no row (rule 7) | TRUE | `Require` is `RequireWith(v, c, nil)`; a miss in `table` returns `Refusal{Cap: c, Err: ErrForbidden}` | none |
| 18 | `ParseAllowList` returns an error the authorise page turns into "unavailable" (rule 8) | TRUE | `ErrAllowListUnreadable`, with a list whose `set` flag is true and which admits nothing; `TestAuthorize_AllowListUnreadableFailsClosed` requires the "unavailable" page | none |
| 19 | The damaged values are `"yes"`, `1`, `null`, `{` and the empty string, on both snapshot paths and in the service (Tests) | TRUE | The test's list has those five values and its map has the two stores | none |
| 20 | `TestTicketScopeEnforced_ValidValuesAndAbsence`: an absent row reads as off (Tests) | TRUE | First of three cases; snapshot and service both checked | none |
| 21 | `TestKindOfRole`: the kind for each role, and for a session not fully signed in (Tests) | TRUE | Eight cases: three roles, an unknown role, the empty role, three half-signed-in | none |
| 22 | `TestTicketVisibility_UnknownRoleIsReporter` (Tests) | TRUE | Role "auditor", enforcement off and on, `VisibilityReporter` both times | none |
| 23 | `TestAuthorize_AllowListUnreadableFailsClosed`: the "unavailable" page for each malformed value (Tests) | TRUE | Four malformed values, two requests each | none |
| 24 | A forgotten cell shows as `403` in the parity matrix (Consequences) | TRUE | `Refused` is `iota` 0; `RequireWith` falls through to a `Refusal` wrapping `ErrForbidden`, which `backend/internal/server/respond.go` answers as forbidden | none |
| 25 | A settings or scope read that fails makes every route that builds a viewer answer `500` (Consequences) | TRUE | `finish` reads the settings for every viewer that has an actor, and the scope for staff when enforcement is on. A request with no actor is Anonymous without a read, but every route that installs `buildViewer` sits behind `RequireRole`, so none is reached without one | none |

## Number recounts

- Rules in the Decision: nine. Counted nine.
- Damaged values in the scope test: five. Counted five.
- "both snapshot paths": two stores (batch and per-key). Counted two.
- "Two warning reads" in the callout: two callers of `Service.TicketScopeEnforced` in `handler_admin_settings.go`. Counted two.
- "The two other boolean readers": counted four that return the error. See claim 9.
- Tests listed: six. Each exists and each body was read.

## Gaps

1. Rules 3, 4, 6 and 7 name no test under "Tests that pin it", and tests exist: `TestBuildViewer_ErrorIs500InternalError` (middleware) and `TestBuildViewer_AFaultIsAnError` (server) for rule 4, and `TestRequire_Semantics` for rule 7.
2. Rule 8 names the authorise page only. DESIGN says register, authorize and approve all answer "unavailable".
3. The note does not say what a damaged value of any other boolean setting reads as. It reads as off, and `ticket_scope_enforced` is, in the code's words, "the one setting where a damaged value fails closed". A rebuilder who takes the ADR title as a rule for every setting would get this wrong.
4. The Sources list omits `RequireWith` and `TestTicketScopeEnforced_ValidValuesAndAbsence`, which the body cites.

## Diagram check

No diagram in the note.

## Required fixes

1. Rule 9. Old: "The request is answered `500 internal_error` with no `Retry-After`. It is neither allowed through nor answered `429`." New: "On the REST routes the request is answered `500 internal_error` with no `Retry-After`; the OAuth token and revoke endpoints answer `500` with the OAuth error `server_error`. Neither is allowed through and neither is answered `429`. The one exception is the sign-in tarpit, which only delays: a count it cannot read is logged and the delay is skipped."
2. Rule 5, second paragraph. Old: "The two other boolean readers of the same kind differ. `Service.MCPEnabled` (absent is on) and `Service.ReadMCPConnectionsEnabled` (absent is off) return an error for a stored value that is not a boolean, and the caller decides what the error answers." New: "Other boolean settings do not read a damaged value as on. `Service.MCPEnabled` (absent is on) and `Service.ReadMCPConnectionsEnabled` (absent is off) return an error for a stored value that is not a boolean, and the caller decides what the error answers; `Service.SLAEnabled` and `Service.SLAAlertsEnabled` return the error too. Every other boolean reader reads a damaged value as off."
3. Add the tests of gap 1 to "Tests that pin it".

## Could not check

- No Go test was run (the database is shared with other reviewers). Test bodies were read.
- No scratch database was built; the note makes no schema claim.
- That no authentication path reaches `buildViewer` with a nil actor was read from the router, not exercised.
