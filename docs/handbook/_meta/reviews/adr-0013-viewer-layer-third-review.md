---
title: "Review: adr-0013-viewer-layer (third pass)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0013-viewer-layer (third pass)

Third-pass accuracy review of [[adr-0013-viewer-layer]] at the pinned sha, after the note failed [[adr-0013-viewer-layer-review]] and [[adr-0013-viewer-layer-recheck-review]] and was rewritten. Reviewer: Fable. Zero-tolerance note (authorisation, viewer layer). Every rule the rewriter changed (4, 7, 8 and the new 9) was traced in code, the two newly cited test bodies were opened, and the unchanged rules were sampled again.

## Verdict

**PASS WITH FIXES.** 32 claims checked: 0 wrong, 1 imprecise, 0 unverifiable. All four recheck fixes are made and each is true. The one imprecise claim is a half sentence in rule 9 and does not change what a rebuilder would build.

## Recheck findings

| Recheck item | Fixed? | Is the new text true? | Evidence |
|---|---|---|---|
| Claim 4 (wrong): "the guest routes" call the doors | Yes | Yes | Rule 4 now says REST and MCP. Non-test callers of the five doors: `handler_tickets.go` lines 163, 264, 432, 531, 625 and `mcp/server.go` lines 961, 1134, 1282, 1464, 1625. Nothing in `handler_guest.go` |
| Claim 12 (wrong): "refuse or warn" stated of every caller | Yes | Yes | Rule 8 is now limited to a signed-in caller, and rule 9 records the guest form |
| Claim 11 (imprecise): rule 7 stated of every handler | Yes | Yes | DESIGN: "ticket, reply, link and custom-field handlers"; "The handlers outside this list (uploads, the guest form, administration) are unchanged" |
| Claim 21 (imprecise): "the three tests above" | Yes | Yes | Now "the five tests above"; five are listed |

## Claims

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | The five shared methods are `CreateTicket`, `AddReply`, `CreateFollowUp`, `ListTickets`, `TicketView` (rule 4) | TRUE | `backend/internal/server/doors.go` lines 49, 144, 203, 378, 275 |
| 2 | Outside tests the five have ten callers, five in `handler_tickets.go` and five in `mcp/server.go` (rule 4) | TRUE | Counted by search; ten. The two further matches in `doors.go` (lines 167, 235) are `s.tickets.AddReply` and `s.tickets.CreateFollowUp`, the ticket service, not the doors |
| 3 | MCP reaches them through its `doors` field (rule 4) | TRUE | `mcp/server.go`: field `doors Doors`; every call is `s.doors.X` |
| 4 | The guest routes do not call them (rule 4) | TRUE | No door call in `handler_guest.go` |
| 5 | The guest create handler builds its own `ticket.CreateInput` and calls the ticket service's `Create` (rule 4) | TRUE | `handleGuestCreateTicket`: `in := ticket.CreateInput{...}`, `s.tickets.Create(ctx, in)` |
| 6 | `GuestAuth` builds the guest viewer (rule 4, rule 6) | TRUE | `guestauth.go` line 88: `viewer.Viewer{Kind: viewer.Guest, GuestTicketID: tid, Via: viewer.ViaGuest}` |
| 7 | A ticket, reply, link or custom-field handler refuses only input it cannot parse; other refusals come from the service (rule 7) | TRUE | DESIGN, "Requester rules live in the service": "A handler refuses only what it cannot parse ... Every other `400`, `403` and `409` ... is now the service's error" |
| 8 | Uploads, the guest form and administration are outside the rule (rule 7) | TRUE | DESIGN, same bullet |
| 9 | The test reads two files, `handler_tickets.go` and `handler_custom_fields.go` (rule 7) | TRUE | `sweepFiles` in `handler_sweep_static_test.go` |
| 10 | A requester's value is refused, or left out with a `warnings` entry, reason `not_offered` (rule 8) | TRUE | `ShapeCreate`: `Warning{Field: field, Reason: ReasonNotOffered}`, appended only when `v.Kind == viewer.Requester` |
| 11 | A `priority` other than `medium` is dropped and the ticket is filed at `medium` (rule 8) | TRUE | `ShapeCreate` warns unless the value is empty or equals `medium` (case ignored) and clears `Priority`; `Server.CreateTicket` sets `PriorityMedium` when it is empty |
| 12 | A `type_id` or `item_id` for a level not shown is left off, with a warning (rule 8) | TRUE | The `switch` on `v.Levels.Types` and `v.Levels.Items` in `ShapeCreate` |
| 13 | A requester's `notify_customer: false` is sent as `true`, with a warning (rule 8) | TRUE | `ShapeReply`: `Notify: true` unless `capability.Allowed(v, TicketReplySilent)`; else the warning. `exceptions.go` records the same for the requester |
| 14 | Staff may set all of these and get no warning (rule 8) | TRUE | `ShapeCreate` returns before the cuts when `v.IsStaff()` |
| 15 | On `POST /guest/tickets` a guest's `priority` is accepted and ignored; the ticket is filed at `medium` (rule 9) | TRUE | Body member `Priority json.RawMessage`, never read; `Priority: ticket.PriorityMedium`. `TestCTIChoice_GuestOn_StillCannotSetPriority` posts `critical`, gets `201` and reads `medium` back |
| 16 | A `type_id` or `item_id` for a level not shown to guests is ignored, even a malformed one (rule 9) | TRUE | `guestPick` reads `rawType` only when `lv.Types`, and `rawItem` only when `lv.Types && lv.Items` |
| 17 | `TestCTIChoice_GuestOff_TypeAndItemAreIgnored` pins it (rule 9) | TRUE | Real ids and made-up ids: both `201`, and the stored type and item are nil. The test has no malformed id; that half rests on `guestPick` |
| 18 | "Neither case gives a warning: a successful answer holds only the tracking number." (rule 9) | IMPRECISE | The first half is true: no warning is written. The second half has one exception. When the custom-field values cannot be saved and the body sent some, the answer is still `201` and carries `tracking_number`, `custom_fields_saved: false` and a `notice` (`guestValuesNotSaved` in `handleGuestCreateTicket`). That notice is about custom fields, never about `priority`, `type_id` or `item_id` |
| 19 | DESIGN keeps this on purpose: the form is the application's own, a guest is never warned, a form left open while a setting is switched off must still file (rule 9) | TRUE | DESIGN per-case table, row "`type_id`, `item_id`, `priority` / a guest": "accepted and ignored, unchanged: the guest form is ours, a guest is never warned ..., and a form left open while a setting is switched off must still file" |
| 20 | Once a level is shown to guests, its id is parsed and checked, and a bad one is a `400` (rule 9) | TRUE | `optionalID` error gives `400 bad_request`; an id that is no type of the category is `ticket.ErrValidation` from `tickets.Create`, also `400` |
| 21 | Do not fix: no warning or refusal for the guest form's three members | TRUE | Agrees with rule 9 and DESIGN |
| 22 | "the five tests above" (What would reverse it) | TRUE | Five bullets under "Tests that pin it" |
| 23 | A nil actor is the zero value, Anonymous; on the public catalogue it is the guest form (rule 1) | TRUE | `buildViewer` returns `viewer.Viewer{}`; `buildCatalogueViewer` builds `Kind: viewer.Guest, Via: viewer.ViaGuest` |
| 24 | `admin` to Admin, `staff` to Staff, any other role a Requester, and so is a session that owes MFA or a password change (rule 2) | TRUE | `KindOfRole`; `buildViewer` passes `a.MFAPassed && !a.MustChangePassword` |
| 25 | Two checks build another person's viewer with `viewerForUser`; no credential (rule 5) | TRUE | Callers: `handler_followers.go` line 105 and `ticket_scope.go` line 67; the literal sets `Kind` and `UserID` only |
| 26 | Doors: `web`, `api` for a machine credential, `guest`, and `mcp` set by `requestActor` (rule 6) | TRUE | `buildViewer`; `GuestAuth`; `buildCatalogueViewer`; `requestActor`: `v.Via = viewer.ViaMCP` |
| 27 | Five settings in one statement; a staff viewer also reads groups when scope is enforced; a failed read stops the request (Consequences) | TRUE | `viewerSettings` has five keys; `finish`; `loadScope`; `BuildViewer` answers `500 internal_error` |
| 28 | Date 2026-11-29, commit 00e61550, with the quoted subject | TRUE | `git log -1 00e61550` |
| 29 | `TestBuildViewer_CredentialViaAndScopes` asserts door, credential, credential id, machine flag, scopes and account, not the kind | TRUE | Six `require.Equal` lines; none on `Kind` |
| 30 | `TestKindOfRole`: each role and a session not fully signed in | TRUE | Eight cases |
| 31 | `TestBuildViewer_LevelsAreTheCataloguePolicy`: the kind for seven callers | TRUE | `require.Equal(t, c.kind, v.Kind)` |
| 32 | A viewer literal or a `WithViewer` call outside the builders fails a test | TRUE | `mayMakeViewer` (two files), `mayPlantViewer` (three files) |

## Number recounts

- Five doors, ten callers (five and five): correct.
- Rules 1 to 9: nine. Rule 9 is new.
- Five settings; two `viewerForUser` callers; five tests listed and "five tests above": all correct.
- Two files in the sweep: correct. The allow-list has 21 entries; the note says "short" and gives no number.

## Gaps a rebuilder would have to guess

- A third builder exists, `guestFormViewer` in `handler_custom_fields.go`, for `GET /guest/fields` (carried over from the recheck; still not in the note).
- Rule 9 does not say that an item needs both levels shown (`lv.Types && lv.Items`). For a guest this follows from `catalogue.VisibleLevels`, which never shows items without types.
- The five tests under "Tests that pin it" are still named in inline code, not as test citations, so the checker does not resolve them. All five exist.
- "Sources" still lists the DESIGN section "API hardening (1.3.0): request policy and credential lifecycle"; nothing in the body uses it.

## Diagram check

No diagram in the note.

## Required fixes

1. Rule 9. Old: `Neither case gives a warning: a successful answer holds only the tracking number.` New: `Neither case gives a warning: the answer holds the tracking number and nothing about these members. (The one longer answer, when custom field values could not be saved, speaks only of those values.)`

## Open questions in the note

None, and none is needed.

## Not checked

- No Go test was run (the database is shared); test bodies were read.
- Rule 3's "every domain function": only the three cited signatures were read.
- The 21 entries of `sweepAllowed` were counted, not read one by one.
