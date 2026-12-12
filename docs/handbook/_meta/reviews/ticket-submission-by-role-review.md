---
title: "Review: ticket-submission-by-role"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: ticket-submission-by-role

First accuracy review of [[ticket-submission-by-role]] at the pinned commit. Not a zero-tolerance
area; all 41 rules were checked anyway because the note decides who may file for whom.

## Summary verdict

**PASS WITH FIXES.** One WRONG statement: Rule 19 says a guest who names a reporter is refused
with 403. On the only route a guest has, the answer is 400 `unknown_field`. Four statements are
imprecise. The riskiest rules the writer named hold: Rule 22 (address checks and the
`guest_name` refusal), Rule 26 (the budget of 40, run) and Rule 29 (the one transaction).

Counts: 63 claims checked (41 rules, 14 edge cases, 8 others), 1 wrong, 4 imprecise,
0 unverifiable. 5 of 63 is 8 percent.

## Method

- Read `create_rules.go`, `doors.go` (`CreateTicket`, `writeDoorError`), `handler_tickets.go`
  (`handleCreateTicket`, `ResolveOnBehalf`), `handler_guest.go` (`handleGuestCreateTicket`,
  `guestPick`), `ticket/service.go` (`ValidateCreate`, `create`, `doorPick`, `CheckFreeText`,
  `filedForAddress`), `user/user.go` (`ValidateEmail`), `customfield/service.go`
  (`CheckCreation`, `checkRequired`, `CheckGuestValues`), `text_format.go`, `mcp/server.go`
  (`mcpTextFormat`, `handleCreateTicket`), `respond.go` (`decodeJSON`, `tooManyAttempts`),
  `handler_admin_users.go` (lookup), `capability/table.go`, and the DESIGN.md section.
- One probe test in a private copy of `backend/` (outside the worktree, deleted afterwards).
  It posted to `POST /api/v1/tickets` as the requester and as staff, and to
  `POST /api/v1/guest/tickets` with guest submission on. Results are quoted in the table.
- Limits were checked for their unit: see claims 11, 12 and 55.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | The 13 body members; `guest_email` declared and ignored | Rule 1 | TRUE | the body struct of `handleCreateTicket` | |
| 2 | Order: create capability, on-behalf capability, channel, subject, category; authorisation first | Rule 2 | TRUE | `ShapeCreate`; probe: a requester with `reporter_user_id` and no subject gets 403, not 400 | |
| 3 | Then identity, classification, custom fields, reporter, routing, write | Rule 3 | TRUE | `CreateTicket` | |
| 4 | Classification before custom fields for every caller | Rule 4 | TRUE | same | |
| 5 | Requester priority other than `medium` is dropped with `not_offered` | Rule 5 | TRUE | probe: `"priority":"medium"` and `"warnings":[{"field":"priority","reason":"not_offered"}]` | |
| 6 | Types off drops both; Items off drops the item | Rule 6 | TRUE | the `switch` in `ShapeCreate` | |
| 7 | Guest priority ignored, no warning | Rule 7 | TRUE | probe: guest create with `"priority":"critical"` answers 201; the input is built with `PriorityMedium` | |
| 8 | Staff keep everything; a non-priority is 400 | Rule 8 | TRUE | probe: 400 "priority must be one of critical, high, medium, low: validation failed" | |
| 9 | Channel rules | Rule 9 | TRUE | `ChannelFor`; probe: key with `phone` is 400 "source_channel cannot be set through the API ..." | |
| 10 | Subject trimmed and not blank; category required | Rule 10 | TRUE | `strings.TrimSpace(in.Subject)` when the row is built | |
| 11 | Subject at most 500 **bytes**; the message says "characters" | Rule 11 | TRUE | `len(in.Subject) > MaxSubjectLength`; probe: 167 three-byte characters (501 bytes) are 400 "subject must be 500 characters or fewer", 166 are filed | |
| 12 | Description at most 50,000 **bytes**, and the message says so | Rule 12 | TRUE | `len(in.Description) > MaxDescriptionLength`, "description must be at most 50000 bytes" | |
| 13 | Valid UTF-8, no NUL, four fields | Rule 13 | TRUE | `checkCreateText` | |
| 14 | Format defaults and refusals | Rule 14 | TRUE | `restTextFormat`, `mcpTextFormat`; probe: `"format":""` is 400 `invalid_format` | |
| 15 | Category rules per caller | Rule 15 | TRUE | `doorPick`, the guest handler's active list | |
| 16 | Type in category, item in type, nothing archived | Rule 16 | TRUE | `doorPick`, `validateClassification` | |
| 17 | "A value that is not accepted is dropped and listed under `warnings`" | Rule 17 | IMPRECISE | `checkRequired` refuses the ticket (400) for a value over the field's length limit on any offered active field, and for a value a **required** field does not accept. Only the rest are dropped with a warning | see Required fixes 2 |
| 18 | Form fields per viewer | Rule 18 | TRUE | `FormFieldsFor` | |
| 19 | "A requester **or a guest** who names a reporter is refused with 403 and the capability's own words" | Rule 19 | **WRONG** for the guest | probe: `POST /guest/tickets` with `reporter_user_id` answers `400 {"error":{"code":"unknown_field","message":"unknown field \"reporter_user_id\""}}`. The guest handler's body declares neither field and `decodeJSON` is strict. It never calls `ShapeCreate`; the 403 for a Guest viewer exists only in that function and its unit test. The requester half is true (probe: 403 "only staff can file a ticket for someone else"). DESIGN.md says "A guest (no credential) is refused the same way", so code and spec differ | see Required fixes 1 |
| 20 | Both fields is 400 with the quoted words | Rule 20 | TRUE | probe, exact words | |
| 21 | A picked id must be one the picker offers; own id is exempt | Rule 21 | TRUE | `ResolveOnBehalf` | |
| 22 | Address trimmed, ASCII, no display name, no needed quotes, lower-cased; blank `guest_name` is 400 | Rule 22 | TRUE | `ValidateEmail`; probe: "guest_name: name is required with reporter_email" | |
| 23 | An account's address files for the account, else a guest ticket | Rule 23 | TRUE | `LookupRequesterByEmail` arms | |
| 24 | No account and guest submission off is 400 | Rule 24 | TRUE | the `OnBehalfError` in the not-found arm | |
| 25 | A disabled account's address is filed as a guest ticket | Rule 25 | TRUE | the lookup does not return it. Only while guest submission is on; with it off Rule 24 applies | add the condition |
| 26 | One unit of 40 per hour before the lookup; never returned; the 41st is 429 `rate_limited` with `Retry-After`; shared with MCP | Rule 26 | TRUE | `onBehalfMailLimiter.Take` before `LookupRequesterByEmail`; probe: 40 filed, the 41st `429 rate_limited`, `Retry-After: 3600`, message "too many attempts; please wait and try again" | |
| 27 | A picked user costs nothing and is not stopped | Rule 27 | TRUE | probe: 201 after the budget was spent | |
| 28 | The key is the authenticated user | Rule 28 | TRUE | `key := actorID.String()` | |
| 29 | One transaction: number, row, audit, first history row, notification rows; SLA after commit | Rule 29 | TRUE | `Service.create`: `NextSeq`, `Create`, `CreateStatusHistoryEntry`, `au.Create`, `ch.Raise` inside `InTx`; `AttachPolicy` after, its error dropped | |
| 30 | Event payload and who is mailed | Rule 30 | TRUE | `createdPayload`, `filedForAddress` | |
| 31 | The mail carries no ticket content | Rule 31 | TRUE | `eventToEmail` builds from the tracking number and a link | |
| 32 | Guest create: 404 when off, throttled before the body is read | Rule 32 | TRUE | handler order | |
| 33 | `guest_email` and `guest_name` required; `source_channel` refused | Rule 33 | TRUE | probe: 400 for `source_channel` | |
| 34 | Guest levels | Rule 34 | TRUE | `guestPick`; probe: `"type_id":"garbage"` is ignored and the ticket is filed | |
| 35 | 201 with the tracking number only | Rule 35 | TRUE | probe: `{"tracking_number":"..."}` | |
| 36 | 201 with `custom_fields_saved` false when the values fail to save | Rule 36 | TRUE | only when the body sent custom fields; the answer also carries `tracking_number` | |
| 37 | MCP `create_ticket` arguments | Rule 37 | TRUE | the 12 names are read in `mcp/server.go` | |
| 38 | MCP typed address is REST's | Rule 38 | TRUE | both call `ResolveOnBehalf` through the door | |
| 39 | `warnings` only when something was dropped | Rule 39 | TRUE | `withWarnings` | |
| 40 | Requester form has no requester control; staff get three choices | Rule 40 | TRUE | `RequesterPicker.tsx`: Me, Another user, Email address | |
| 41 | The web app always sends `format: markdown` | Rule 41 | TRUE | `api/tickets.ts`, `api/guest.ts` | |
| 42 to 55 | Edge cases 1 to 8, 10 to 12, 15, 16 and 18 | Edge cases | TRUE | probe for 1, 3, 4, 5, 7, 16; code for the rest | |
| 56 | "The code gives both the same 403 from the capability table" | third question callout | same error as claim 19 | counted there | rewrite with Rule 19 |
| 57 | "Audit: one entry with action `created`" | Events and audit, Data table | IMPRECISE | when routing assigns the ticket, `create` writes a second entry in the same transaction: action `assigned`, no actor, before and after the assignee ids | see Required fixes 3 |
| 58 | The diagram's order inside `ResolveOnBehalf` | Flows | IMPRECISE | it shows "ValidateCreate, then picker lookup" and then "typed address takes one unit". For a typed address the unit is taken **before** the lookup, as Rule 26 says | see Diagram check |
| 59 | `guests_show_types`, `guests_show_items`, `users_show_items` cited to `guestPick` | Configuration | IMPRECISE (citation) | `guestPick` takes levels already worked out; it reads no setting | cite the function that reads the keys |
| 60 | Lookup: staff and administrators in a session, two characters, ten results | REST table | TRUE | `userLookupMinQuery = 2`, counted in runes; `LIMIT 10` in `queries/users.sql` | |
| 61 | The cap counts in the database | Security notes | TRUE | `ratelimit.New(s.rateStore, "on-behalf", 40, time.Hour)` | |
| 62 | The DESIGN.md sentence on MCP and typed addresses | first question callout | TRUE | the sentence is in the section; the code takes `reporter_email` over MCP | |
| 63 | Five operationIds and paths | REST table | TRUE | found in `docs/api/openapi.yaml` | |

## Gaps (what a rebuilder would have to guess)

1. **Strict bodies.** A member the handler does not declare is `400 unknown_field`. This is why
   `guest_email` is declared on `POST /tickets`, and what a guest gets for `reporter_user_id`.
2. **No user identity.** Rule 3 names the check and not its answer: 403
   `user_identity_required`.
3. **A ticket filed without its required values.** When the values fail to save and the
   classification has a required field, the door answers 500 `internal_error` with words that
   name the tracking number (`FiledIncompleteError`). The guest path is Rule 36; the door's is
   missing.
4. **The window.** Fixed, one hour, opening at that staff member's first use. The 429 message is
   the shared "too many attempts; please wait and try again", not the on-behalf words.
5. **Default priority** for staff who send none: `medium`.
6. **Guest throttle.** Rule 32 names it without its key ("guest-submit:" and the client address)
   or its budget (the login limiter's per-minute figure).
7. **Refusal words** a client sees for the category and classification ("category_id is not an
   active category", "type_id does not belong to category_id", "category_id is not a category
   open to guests") are not given.
8. **C4.** The ticket prefix setting is not named by key.
9. The reason codes a custom field warning can carry are left to another note; say which.

## Diagram check

The sequence is right from the caller to the shaped answer, with two faults. Inside
`ResolveOnBehalf` the unit is drawn after the lookup (claim 58): for a typed address the order is
`ValidateCreate`, address and name checks, the unit, then the lookup. And the diagram leaves out
the user-identity check between `ShapeCreate` and the classification, which Rule 3 lists.

## Required fixes

1. Rule 19, old: "A requester or a guest who names a reporter is refused with 403 and the
   capability's own words."
   New: "A requester who names a reporter is refused with 403 and the capability's own words
   (\"only staff can file a ticket for someone else\"). A guest cannot reach this check: the guest
   route declares neither field, so sending one is 400 `unknown_field`." Add a question callout
   that DESIGN.md says a guest "is refused the same way". Rewrite the third question callout to
   match.
2. Rule 17, old: "A value that is not accepted is dropped and listed under `warnings`, with the
   field id and a reason."
   New: "A value over the field's length limit on an offered field, and a value a required field
   does not accept, refuse the ticket with 400. Any other value that cannot be written is dropped
   after the ticket exists and listed under `warnings`, with the field id and a reason."
3. Events and audit: add "When routing assigns the ticket, a second entry with action `assigned`
   and no actor is written in the same transaction."
4. Diagram: move the unit before the lookup; add the identity check.
5. Rule 25: add "while guest submission is on".
6. Add Gaps 1 to 5.

## What I could not check

- The MCP surface was read, not run.
- Edge cases 9, 13, 14 and 17 were not individually traced beyond their cited tests' names.
- The frontend tests were located by title and not run.
