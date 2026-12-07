---
title: "Review: adr-0023-closed-is-terminal"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0023-closed-is-terminal

Accuracy review of [[adr-0023-closed-is-terminal]] at the pinned commit.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Two citation problems: one fact is cited to a section that does not hold it, and two rejected alternatives carry no citation.

Counts: 15 claims checked, 0 wrong, 2 imprecise, 0 unverifiable.

Method: read `CanForceReopen` and its comment, `Service.forceReopenGate`, `admin.Service.ClosedReopenPolicy`, the opening of both cited tests, DESIGN.md section "Closed is terminal and read-only" in full and the "Closed reopen policy" bullet of the ticket lifecycle section.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | "Decided in #349", no day | header | TRUE | DESIGN, first line of the section | none |
| 2 | The earlier incident GHSA-2x4f-j4jv-m2cm was two surfaces deciding one rule | Context | TRUE | DESIGN, and the comment on `CanForceReopen` | none |
| 3 | Requesters and guests can only read; the follow-up is their way forward | Decision | TRUE | DESIGN table, Guest and Account holder rows | none |
| 4 | Three values: `off` (default), `admin`, `staff_admin` | Decision | TRUE | `ReopenPolicyOff`, `ReopenPolicyAdmin`, `ReopenPolicyStaffAdmin` | none |
| 5 | "An unset, unreadable or unrecognised value is `off`", cited to "Closed is terminal and read-only" | Decision | IMPRECISE | The code agrees (`ClosedReopenPolicy` returns `off` on error or any other value). But the words are in DESIGN's ticket lifecycle section, "Closed reopen policy" bullet, not in the cited section | Cite the code symbol `admin.Service.ClosedReopenPolicy`, or the section that holds the bullet |
| 6 | Every way out of Closed asks one predicate on the locked row: reopen endpoint, status change, Resolve, Resolve as duplicate, and MCP `update_ticket_status` | Decision | TRUE | DESIGN "One rule, in the domain"; comment on `CanForceReopen` | none |
| 7 | `CanForceReopen` returns false for a requester in every mode | Decision | TRUE | switch: `admin` admits admin; `staff_admin` admits admin and staff; default false | none |
| 8 | The policy is read after the row lock, through `forceReopenGate` | Decision | TRUE | `forceReopenGate` reads `s.closedReopenPolicy(ctx)`; its comment says "on the row it has locked ... Read here, never earlier" | see "could not check" |
| 9 | Staff are refused by default with `409 ticket_closed` whose message says why | Consequences | TRUE | DESIGN table, Staff row; `ReopenRefusedError` comment | none |
| 10 | The policy is read on every request and never cached | Consequences | TRUE | `ClosedReopenPolicy` comment; DESIGN "no cache" | none |
| 11 | Reclassifying a Resolved or Closed ticket is refused in every mode | Consequences | TRUE | DESIGN: "Reclassification is refused (`409 ticket_closed`) on Resolved and Closed tickets alike" | none |
| 12 | Alternatives "Per-handler checks" and "A permissive default" | Alternatives rejected | IMPRECISE | Both are true to the sources (DESIGN: "The service decides it, not each handler"; code comment: "never a permissive value") but neither bullet has a citation, and neither source presents them as considered and rejected | Add the citations and mark both as inferred from the stated rule |
| 13 | A requester gets the 403 they always had and is never told about the setting | Alternatives rejected | TRUE | DESIGN: "refused earlier, by role ... (`403`), never told about the setting" | none |
| 14 | `TestClosedIsTerminalOverREST` | Tests | TRUE | staff, admin and reporter against status changes and the other ways out of a closed ticket | none |
| 15 | `TestMCP_ClosedIsReadOnlyForRequestersAndTerminalForEveryone` | Tests | TRUE | a requester's `add_reply`, `update_ticket_status` and `assign_ticket` on their own closed ticket are refused; the follow-up is allowed | none |

## Citation check

The Sources list ends with `.claude/CLAUDE.md`, section "Recorded architecture decisions". The bullet there about `ticket.Service.Close` is the subject of [[adr-0002-close-skips-transition-check]], not of this ADR. Remove the line or say it is for the related ADR.

The comment on `CanForceReopen` names `Service.forceReopenPolicy`; the method is `forceReopenGate`. The ADR uses the right name. Worth a note that the comment is stale.

## Gaps

1. The refusal a requester or guest meets is not one answer: guest writes get the generic 404, an account holder's reply or upload gets `409 ticket_closed`, staff actions get 403. The ADR says "can only read it".
2. A forced reopen targets the reopen target status (falling back to New), writes `forced_reopen: true` and the policy into the audit entry, and the ticket response carries `can_reopen`. None is in the ADR.
3. The race rule (`refuseRequesterOnClosed` on the locked row for replies and uploads) is the other half of "terminal" and is not mentioned.
4. Priority cannot be changed on a Resolved or Closed ticket either (DESIGN); the ADR names reclassification only.
5. An unrecognised value is refused when saved (`400 invalid_closed_reopen_policy`).

## Diagram check

No diagram in the note.

## Required fixes

1. Fix the citation for the unset, unreadable or unrecognised rule (claim 5).
2. Cite, and mark as inferred, the two uncited alternatives (claim 12).

## Could not check

- That each of the four service paths calls `forceReopenGate` after taking the row lock. The gate and its comment were read; `Reopen`, `updateStatusInTx` and `resolveInTx` were not read line by line.
- No Go test was run.
