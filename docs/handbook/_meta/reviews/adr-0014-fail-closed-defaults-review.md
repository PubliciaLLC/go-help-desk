---
title: "Review: adr-0014-fail-closed-defaults"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0014-fail-closed-defaults

Accuracy review of [[adr-0014-fail-closed-defaults]] at the pinned commit. Zero-tolerance area (authorisation). Every numbered rule was checked.

## Summary verdict

**FAIL.** One WRONG claim in a zero-tolerance note: the ADR says rule 5 has no test, and a test pins it by name. All nine rules themselves match the code.

Counts: 18 claims checked, 1 wrong, 1 imprecise, 0 unverifiable.

Method: read `KindOfRole`, `GetViewer`, `BuildViewer`, `Server.finish`, `scopeEnforcedFrom`, `Service.TicketScopeEnforced`, `Snapshot.TicketScopeEnforced`, `capability.go` (whole file), `ParseAllowList`, `scopeEnforcementWarning`, `handleGetSecurityWarnings`, the four cited test bodies and `backend/internal/domain/admin/snapshot_test.go`. DESIGN.md sections "One rule per question: the viewer layer (1.3.0)", "The capability table and the parity matrix (1.3.0)" and "Redirect URIs". `git log` for commits 00e61550 and 1725fb8e.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Rule 1: an unknown role is a requester | Decision 1 | TRUE | `KindOfRole` falls through to `Requester` | none |
| 2 | Rule 2: `fullySignedIn` is set only when MFA passed and no password change is owed | Decision 2 | TRUE | `buildViewer`: `a.MFAPassed && !a.MustChangePassword` | none |
| 3 | Rule 3: no viewer means Anonymous | Decision 3 | TRUE | `GetViewer` returns the zero value; `Anonymous` is `iota` 0 | none |
| 4 | Rule 4: a failed read answers `500 internal_error` and the handler does not run | Decision 4 | TRUE | `BuildViewer` writes 500 `internal_error` and returns; `finish` returns the error | none |
| 5 | Rule 5: a stored `ticket_scope_enforced` that is not a boolean reads as on | Decision 5 | TRUE | `scopeEnforcedFrom`: unmarshal error or null returns `true` | none |
| 6 | Rule 6: `Refused` is the zero value of `Cell` | Decision 6 | TRUE | `Refused Cell = iota` | none |
| 7 | Rule 7: a capability with no row is refused | Decision 7 | TRUE | `RequireWith`: `table[c]` miss returns a `Refusal` wrapping `ErrForbidden`; pinned by `TestRequire_Semantics` case "unknown capability is refused" | none |
| 8 | Rule 8: an unreadable allow-list answers "unavailable" | Decision 8 | TRUE | `ParseAllowList` returns `ErrAllowListUnreadable` with a list that admits nothing; the test requires the "unavailable" page | none |
| 9 | Rule 9: a rate counter that cannot be used refuses | Decision 9 | IMPRECISE | True, but the answer is `500 internal_error` with no `Retry-After`, not a rate-limit refusal. The test comment says so on purpose | "The request is answered `500 internal_error`, not allowed through and not `429`." |
| 10 | Route admission for machine credentials is the one default that is not deny | Decision, after rule 9 | TRUE | DESIGN "Routes: one table of who may call what"; `DenyMachineCredentials` is per route | none |
| 11 | Question callout: `Service.TicketScopeEnforced` returns false when the store read fails | callout | TRUE | `if err != nil { return false }` | none |
| 12 | Question callout: the PATCH warning treats a failed read as off and repeats the warning; the warnings list omits the unscoped-client list | callout | TRUE | `scopeEnforcementWarning` returns early only when the read says on; `handleGetSecurityWarnings` lists clients only inside `if s.adminSvc.TicketScopeEnforced(...)` | none |
| 13 | "Not pinned by a test: a stored `ticket_scope_enforced` that is not a boolean reads as on (rule 5)." | Tests that pin it | **WRONG** | `backend/internal/domain/admin/snapshot_test.go` `TestTicketScopeEnforced_ADamagedValueReadsAsEnforced` feeds `"yes"`, `1`, `null`, `{` and the empty string through the batch store and the fallback store, and requires on for the snapshot, the service and the read-through | Delete the sentence. Add the test to the list: "a damaged stored value reads as enforced, in the snapshot (both paths) and in the service". |
| 14 | `TestKindOfRole`: kind for each role and for a session not fully signed in | Tests | TRUE | eight cases, including "auditor", the empty role and three half-signed-in cases | none |
| 15 | `TestTicketVisibility_UnknownRoleIsReporter` | Tests | TRUE | role "auditor", enforcement on and off, expects `VisibilityReporter` | none |
| 16 | `TestAuthorize_AllowListUnreadableFailsClosed`: the "unavailable" page for each malformed value | Tests | TRUE | four malformed values, two requests each | none |
| 17 | The two rejected alternatives are in the specification | Alternatives rejected | TRUE | DESIGN "Failing closed": "before, a failed read ... read as off"; "before, with enforcement off, it saw every ticket" | none |
| 18 | Dates: 00e61550 and 1725fb8e, both 2026-11-29; decider not recorded | header | TRUE | `git log`; 1725fb8e subject includes "fail-closed scope setting" | none |

## Gaps

1. `Service.TicketScopeEnforced` and `Snapshot.TicketScopeEnforced` read an **absent** row as off. The ADR gives rule 5 without the absent case. A rebuilder could make absent fail closed too, which would turn enforcement on at upgrade.
2. `viewerForUser` passes `fullySignedIn = true` always. Rule 2 is about the request's own session only.
3. Other fail-closed readers in the same spirit are not listed: `mcp_enabled` and `mcp_connections_enabled` treat a stored non-boolean as an error (DESIGN "Settings: one table"). Not required, but a reader will ask.

## Diagram check

No diagram in the note.

## Required fixes

1. Remove "Not pinned by a test ... (rule 5)" and cite `TestTicketScopeEnforced_ADamagedValueReadsAsEnforced` (claim 13).
2. Rule 9: say the answer is `500 internal_error` (claim 9).
3. Add the absent-row case to rule 5 (gap 1).

## Could not check

- No Go test was run. Test bodies were read.
