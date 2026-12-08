---
title: "Review: adr-0013-viewer-layer"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0013-viewer-layer

Accuracy review of [[adr-0013-viewer-layer]] at the pinned commit. Zero-tolerance area (authorisation, viewer layer). Every numbered rule was checked.

## Summary verdict

**FAIL.** Two WRONG claims in a zero-tolerance note. Both are small and both have an exact fix. The decision itself matches the code and DESIGN.md.

Counts: 19 claims checked, 2 wrong, 1 imprecise, 0 unverifiable.

Method: read `backend/internal/domain/viewer/viewer.go`, `backend/internal/middleware/viewer.go`, `backend/internal/server/viewer.go`, `backend/internal/server/doors.go` (function list), `backend/internal/mcp/server.go` (`requestActor`), the three cited test bodies, and DESIGN.md section "One rule per question: the viewer layer (1.3.0)" in full. `git log` for commit 00e61550. The handbook checker reports 0 errors, so every cited symbol is declared.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | The viewer records kind, account, guest ticket, levels, staff scope, door and credential | Decision, intro | TRUE | `viewer.go` `Viewer` struct: `Kind`, `UserID`, `GuestTicketID`, `Levels`, `Scope`, `Via`, `Credential`, `CredentialID`, `Machine`, `Scopes` | none (could name `Machine` and `Scopes`) |
| 2 | Rule 1: built once in `buildViewer`; a nil actor is the zero value, Anonymous | Decision 1 | TRUE | `server/viewer.go` `buildViewer` returns `viewer.Viewer{}` for nil | see gap 1 |
| 3 | Rule 1: `BuildViewer` runs the build and stores the result | Decision 1 | TRUE | `middleware/viewer.go` `BuildViewer` | none |
| 4 | Rule 2: `admin` to Admin, `staff` to Staff, any other role Requester, and a session not fully signed in is a Requester | Decision 2 | TRUE | `KindOfRole(role, fullySignedIn)`; `buildViewer` passes `a.MFAPassed && !a.MustChangePassword` | none |
| 5 | Rule 3: `CanView`, `ShapeCreate`, `ShapeReply` take the viewer | Decision 3 | TRUE | `CanView(t Ticket, v viewer.Viewer)`, `ShapeCreate(v, req)`, `ShapeReply(v, req)` | none |
| 6 | Rule 4: the shared methods are `CreateTicket`, `AddReply`, `CreateFollowUp`, `ListTickets`, `TicketView` | Decision 4 | TRUE | all five are methods on `*Server` in `doors.go` | none |
| 7 | Rule 4: "The specification names the other three." | Decision 4 | **WRONG** | Five methods are listed and one is cited, so four remain. DESIGN names all five | "The specification names the other four." |
| 8 | Rule 5: two checks use `viewerForUser`; kind from stored role, scope from the same loader, no credential | Decision 5 | TRUE | two non-test call sites: `handler_followers.go` and `ticket_scope.go`; `viewerForUser` calls `finish` with `KindOfRole(u.Role, true)` and no `Via` or credential | none |
| 9 | Rule 6: "The REST viewer carries `web`, or `api` for a machine credential." | Decision 6 | IMPRECISE | True for `buildViewer`. The guest routes and the public catalogue carry `guest`: `GuestAuth` (`middleware/guestauth.go`) and `buildCatalogueViewer` both set `ViaGuest`. DESIGN lists four doors for a request | Add: "A guest-token request, and a caller with no credential on the public catalogue, carry `guest`." |
| 10 | Rule 6: the MCP handler sets `mcp` whatever the credential | Decision 6 | TRUE | `requestActor` sets `v.Via = viewer.ViaMCP` on the viewer `ProtectMCP` built | none |
| 11 | Rule 7: authorisation before validation | Decision 7 | TRUE | DESIGN, same section, "Authorisation comes before validation" | none |
| 12 | Rule 8: refuse or warn, never drop | Decision 8 | TRUE | DESIGN, same section, with the per-case table | none |
| 13 | Five settings in one statement; staff scope read when enforcement is on; a failed read stops the request | Consequences | TRUE | `viewerSettings` has five keys; `finish` calls `Snapshot` once and `loadScope` only for `Kind == Staff` with enforcement on; errors return to `BuildViewer`, which answers 500 | none |
| 14 | A viewer literal or a `WithViewer` call outside the builders fails a test | Consequences | TRUE | `TestViewer_NoLiteralOutsideTheBuilder` walks non-test Go files; allow-lists `mayMakeViewer` and `mayPlantViewer` | none |
| 15 | `TestBuildViewer_CredentialViaAndScopes` pins "the viewer's kind, credential, door and scopes" | Tests that pin it | **WRONG** | The test asserts `Via`, `Credential`, `CredentialID`, `Machine`, `Scopes` and `UserID`. It never asserts `Kind` | "the viewer's door, credential, credential id, machine flag, scopes and account for a session, an API key and an OAuth client". Kind is pinned by `backend/internal/domain/viewer/viewer_test.go` `TestKindOfRole`; cite that for kind |
| 16 | `TestHandlers_RefuseOnlyMalformedInput` holds handlers to a short allow-list | Tests that pin it | TRUE | test body: every finding must be in `sweepAllowed`, every entry still needed, every entry has a reason | none |
| 17 | The three rejected alternatives are in the specification | Alternatives rejected | TRUE | DESIGN: "a REST handler (which MCP never passes through)"; "dropped without a word ... an agent reports success"; the `400` / `403` field-id example | none |
| 18 | Date 2026-11-29, commit 00e61550 with the quoted subject | header | TRUE | `git log -1 00e61550`: 2026-11-29, subject as quoted; it is the commit that adds `viewer.go` | none |
| 19 | Decided by the owner: "**The principle** (owner, 1.3.0)" | header | TRUE | DESIGN, first line of the section | none |

## Gaps (what a rebuilder would have to guess)

1. `buildCatalogueViewer`: on the public catalogue a nil actor is a `Guest` with door `guest`, not Anonymous. Rule 1 reads as if nil is always Anonymous. DESIGN states the catalogue case.
2. Which route groups build a viewer. DESIGN says not `/health`, `/site`, sign-in, `/tags` or `/staff`. The ADR says "the route groups whose handlers decide" and no more.
3. `GuestAuth` is a second builder (it makes the Guest viewer bound to one ticket). The ADR names only `buildViewer`.
4. A staff viewer reads scope; an Admin viewer never does (`finish` returns before `loadScope` unless `Kind == Staff`).
5. The 500 code is `internal_error`. It is in [[adr-0014-fail-closed-defaults]] but not here.

## Diagram check

No diagram in the note.

## Required fixes

1. Decision 4: "the other three" -> "the other four".
2. Tests that pin it, first bullet: drop "kind"; state what the test asserts (claim 15). Add `TestKindOfRole` for kind.
3. Decision 6: add the `guest` door (claim 9).

## Could not check

- Whether every domain function that decides takes the viewer (rule 3 says "every"). Three were checked. The specification's table lists fifteen questions; the others were not opened.
- No Go test was run. The cited tests were read, not executed.
