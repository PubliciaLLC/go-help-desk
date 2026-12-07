---
title: "Review: adr-0013-viewer-layer (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0013-viewer-layer (recheck)

Second-pass accuracy review of [[adr-0013-viewer-layer]] at the pinned sha, after the note failed its first review ([[adr-0013-viewer-layer-review]]). Reviewer: Fable. Zero-tolerance note (authorisation, viewer layer). Every first-round finding was re-traced in code, the five named test bodies were opened, and a new sample of 26 claims was drawn.

## Verdict

**FAIL.** All 3 first-round findings (2 wrong, 1 imprecise) are fixed, and the fixes are true. New sample: 26 claims checked, 2 wrong, 2 imprecise, 0 unverifiable. Both wrong claims are in text the first review passed without opening the callers:

- Rule 4 says the guest routes call the five shared doors. They do not; only REST and MCP do.
- Rule 8 states "refuse or warn" for every caller. A guest's `type_id`, `item_id` and `priority` are accepted and ignored with no warning, by decision, in code and in DESIGN.

## First-round findings

| First-round # | Finding | Fixed? | Is the fix true? | Evidence |
|---|---|---|---|---|
| 7 (wrong) | "The specification names the other three" | Yes | Yes | Five methods are listed, one is cited, four remain. DESIGN names all five |
| 15 (wrong) | `TestBuildViewer_CredentialViaAndScopes` said to pin the kind | Yes | Yes | The bullet now lists `Via`, `Credential`, `CredentialID`, `Machine`, `Scopes` and `UserID`, which are the six assertions in the test, for a session, an API key and an OAuth client, and says it does not assert the kind. `TestKindOfRole` and `TestBuildViewer_LevelsAreTheCataloguePolicy` were added for the kind, and both assert it |
| 9 (imprecise) | The `guest` door missing from rule 6 | Yes | Yes | `backend/internal/middleware/guestauth.go` `GuestAuth`: `viewer.Viewer{Kind: viewer.Guest, GuestTicketID: tid, Via: viewer.ViaGuest}`. `buildCatalogueViewer`: `viewer.Viewer{Kind: viewer.Guest, Via: viewer.ViaGuest}` for a nil actor |
| Gaps 1 and 2 | The catalogue case for a nil actor; which groups build no viewer | Yes | Yes | `buildCatalogueViewer`; DESIGN: "not on `/health`, `/site`, sign-in, `/tags` or `/staff`" |

## New claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | On the public catalogue a nil actor is the guest form, so the type and item pickers work for a guest (rule 1) | TRUE | `buildCatalogueViewer` and its comment; wired in `backend/internal/server/server.go` line 946 | none |
| 2 | DESIGN lists the groups that build no viewer: `/health`, `/site`, sign-in, `/tags`, `/staff` (rule 1) | TRUE | DESIGN, "The viewer" | none |
| 3 | "The specification names the other four" (rule 4) | TRUE | DESIGN, "Requester rules live in the service, not the handler" | none |
| 4 | "REST, the guest routes and MCP call the same shared methods: `Server.CreateTicket`, `AddReply`, `CreateFollowUp`, `ListTickets` and `TicketView`" (rule 4) | **WRONG** | The five doors have ten callers in non-test code: five in `backend/internal/server/handler_tickets.go` (REST) and five in `backend/internal/mcp/server.go` (through `s.doors`). None is in `handler_guest.go`. The guest create builds a `ticket.CreateInput` itself (`handler_guest.go` line 168) and never calls `Server.CreateTicket`. DESIGN says "which REST and MCP both call" and "the guest doors build the guest actor themselves". The note's own "Code that enforces it" bullet says "REST and MCP both call", which is right | Required fix 1 |
| 5 | A guest-token request carries `guest` (rule 6) | TRUE | `GuestAuth` | none |
| 6 | So does a caller with no credential on the public catalogue (rule 6) | TRUE | `buildCatalogueViewer` | none |
| 7 | The MCP handler sets `mcp`, whatever the credential (rule 6) | TRUE | `backend/internal/mcp/server.go` `requestActor`: `v.Via = viewer.ViaMCP` | none |
| 8 | The REST viewer carries `web`, or `api` for a machine credential (rule 6) | TRUE | `buildViewer`; asserted by `TestBuildViewer_CredentialViaAndScopes` | none |
| 9 | `admin` to Admin, `staff` to Staff, any other role a Requester, and so is a session that owes MFA or a password change (rule 2) | TRUE | `KindOfRole`; `buildViewer` passes `a.MFAPassed && !a.MustChangePassword` | none |
| 10 | Two checks build another person's viewer with `viewerForUser`: kind from the stored role, the same loader, no credential (rule 5) | TRUE | Two callers: `handler_followers.go` line 105 and `ticket_scope.go` line 67. `viewerForUser` sets `Kind` and `UserID` only | none |
| 11 | "A handler refuses only input it cannot parse. Every other refusal comes from the service." (rule 7) | IMPRECISE | DESIGN limits this to "the ticket, reply, link and custom-field handlers" and adds "The handlers outside this list (uploads, the guest form, administration) are unchanged". The test sweeps two files, `handler_tickets.go` and `handler_custom_fields.go` (`sweepFiles`). The note states it of every handler | Required fix 3 |
| 12 | "A value the caller may not set is refused, or it is applied with a warning ... A value silently dropped is not an answer." (rule 8), and "Do not drop a value silently." (Do not fix) | **WRONG** | Two rows of DESIGN's per-case table contradict the sentence. (a) A guest's `type_id`, `item_id` and `priority` on `POST /guest/tickets` are "accepted and ignored, unchanged ... a guest is never warned". The code does this: `handler_guest.go` declares `Priority json.RawMessage` with the comment "accepted and ignored since 1.3.0" and files at `ticket.PriorityMedium`; `guestPick` ignores an id for a level that is not shown. That is a silent drop, kept on purpose. (b) For a requester the value is not "applied with a warning": the ticket is filed at `medium`, or without the type or item, and the warning says so. A rebuilder following the note would refuse or warn a guest and break the guest form | Required fix 2 |
| 13 | Every route group that builds a viewer reads five settings in one statement (Consequences) | TRUE | `viewerSettings` has five keys; `finish` calls `Snapshot` once. A nil actor outside the catalogue reads nothing (`buildViewer` returns the zero value first), but only the catalogue group admits one | none |
| 14 | A staff viewer also reads the staff member's groups when scope enforcement is on | TRUE | `finish` returns before `loadScope` unless `Kind == Staff`; `loadScope` returns early when not enforced | none |
| 15 | A failed read stops the request | TRUE | `BuildViewer` answers `500 internal_error` and does not call the handler | none |
| 16 | A viewer literal, or a `WithViewer` call, outside the builders fails a test | TRUE | `TestViewer_NoLiteralOutsideTheBuilder`; allow-lists `mayMakeViewer` (two files) and `mayPlantViewer` (three files); test files are exempt | none |
| 17 | `TestHandlers_RefuseOnlyMalformedInput`: only malformed input, apart from a short allow-list | TRUE | Four subtests. `sweepAllowed` has 21 entries, each with a reason | none (say 21) |
| 18 | `TestBuildViewer_CredentialViaAndScopes` (Tests, first bullet) | TRUE | Six assertions per case, three cases, no `Kind` assertion | none |
| 19 | `TestBuildViewer_LevelsAreTheCataloguePolicy`: the kind for a nil actor, a requester, staff, an admin, an unknown role, a half-signed-in admin and a staff member who owes a password change | TRUE | Seven callers in that order; `require.Equal(t, c.kind, v.Kind)` for each, over 16 settings masks | none |
| 20 | `TestKindOfRole`: each role and a session not fully signed in | TRUE | Eight cases | none |
| 21 | "the three tests above would have to change with it" (What would reverse it) | IMPRECISE | Five tests are listed above it. The number is left over from before the fix added two | Required fix 4 |
| 22 | Context: the list of questions the five audits found answered in more than one place | TRUE | DESIGN, first paragraph of the section, same list | none |
| 23 | The principle: a credential never sees or does more than the person's own web session; a scope narrows, nothing widens | TRUE | DESIGN, same paragraph | none |
| 24 | Alternative 3: `400` for one field id and `403` for another tells which fields the ticket has | TRUE | DESIGN, "Authorisation comes before validation" | none |
| 25 | Date: commit 00e61550, 2026-11-29, with the quoted subject | TRUE | `git log -1 00e61550` | none |
| 26 | The viewer is an argument, not an interface (Consequences) | TRUE | DESIGN: "the viewer is an argument, not an interface"; `CanView(t Ticket, v viewer.Viewer)`, `ShapeCreate(v, req)`, `ShapeReply(v, req)` | none |

## Number recounts

- Five shared doors; one cited, four left to the specification. Correct.
- Five settings in `viewerSettings`. Correct.
- Two checks use `viewerForUser`. Correct.
- "the three tests above": five are listed (new claim 21).
- Rules 1 to 8: eight. Three alternatives.

## Gaps a rebuilder would have to guess

- What the guest routes do call, since they do not use the doors: `GuestAuth` builds the viewer, and the guest handlers build their own inputs (the guest read does call `ticket.RepliesFor`). The note should say so in one sentence.
- A third builder function exists: `guestFormViewer` in `backend/internal/server/handler_custom_fields.go`, for `GET /guest/fields`.
- `TestBuildViewer_CredentialViaAndScopes` has no case for a connection token (`oauth_token`).
- The five tests are named in inline code, not as test citations, so the checker does not resolve them. All five exist at the named paths.
- "Sources" cites the DESIGN section "API hardening (1.3.0): request policy and credential lifecycle"; nothing in the body uses it.

## Required fixes

1. Rule 4. Old: `REST, the guest routes and MCP call the same shared methods: `Server.CreateTicket`, `AddReply`, `CreateFollowUp`, `ListTickets` and `TicketView`.` New: `REST and MCP call the same shared methods: `Server.CreateTicket`, `AddReply`, `CreateFollowUp`, `ListTickets` and `TicketView`. The guest routes do not call them: they build the guest actor and the create input themselves, and get the viewer from `GuestAuth`.` Change the heading of the rule from "One door for every surface" to "One door for REST and MCP".
2. Rule 8. Old: `A value the caller may not set is refused, or it is applied with a warning. The specification gives the per-case table. A value silently dropped is not an answer.` New: `A value a signed-in caller may not set is refused, or the request goes ahead without it and the answer carries a warning: a requester's `priority` other than `medium` is filed at `medium` with a warning; a `type_id` or `item_id` for a level not shown to them is left off with a warning; `notify_customer: false` on a requester's reply is sent as `true` with a warning. One exception is kept on purpose: on `POST /guest/tickets` a guest's `type_id`, `item_id` and `priority` are accepted and ignored with no warning, because the form is the application's own and must still file while a setting is switched off.` In "Do not fix", old: `Do not drop a value silently.` New: `Do not drop a signed-in caller's value silently; the guest form's ignored members are the one recorded exception.`
3. Rule 7. Old: `A handler refuses only input it cannot parse.` New: `A ticket, reply, link or custom-field handler refuses only input it cannot parse.` Add: `The handlers for uploads, the guest form and administration are outside this rule.`
4. What would reverse it. Old: `the three tests above`. New: `the tests above`.

## Open questions in the note

The note has none. None is needed after the fixes.

## Not checked

- No Go test was run (shared database); the five test bodies were read.
- Rule 3's "every domain function": the three cited signatures were read; the other rows of DESIGN's table were not opened.
- Whether the guest reply and guest read handlers use every shared shaping function DESIGN lists for them.
