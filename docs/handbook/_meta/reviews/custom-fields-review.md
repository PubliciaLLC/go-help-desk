---
title: "Review: custom-fields"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: custom-fields

Accuracy review of [[custom-fields]] at the pinned commit. Every numbered rule and edge case was read against the code except Rules 17, 47 and 59 (see "Not checked"). No Go test was run this round (the shared database was in use); test bodies were read where a verdict depends on one.

## Summary verdict

**PASS WITH FIXES.** Two WRONG statements, both small and both easy to fix (an edge case that says a value is "stored as an empty string" when the row is deleted, and a cross-reference to the wrong rule). Four IMPRECISE statements. One material omission: the length refusal at creation applies to every offered field, required or not.

Counts: 64 claims checked, 2 wrong, 4 imprecise, 0 unverifiable. That is 9.4% wrong or imprecise, just under the 10% line.

The writer's riskiest claims held: Rule 14 (`refuseOverlap`), Rule 36 (the per-door answer), Rules 54 to 58 (the guest offer set and `CheckGuestValues`).

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Four types; any other refused | Rule 1 | TRUE | `validateFieldType` | none |
| 2 | Name trimmed, not empty; duplicate is a conflict | Rule 2 | TRUE | `CreateFieldDefLimited`; `mapWriteError` maps 23505 to `Conflict(nameTaken)` | none |
| 3 | A select needs one option on create and after any change | Rule 3 | TRUE | `CreateFieldDefLimited`, `checkChange` | none |
| 4 | An option is refused when blank, repeated across both lists, or over 255 characters | Rule 4 | IMPRECISE | `checkOptionLength` checks only the options in use, and only an option the field did not already have as a select (`had`). A retired option of any length is accepted, and an old long option in use is left | Say: "or, for an option in use that the field did not already have, over 255 characters. A retired option is not checked for length." |
| 5 | Retire only from the options in use; a value in both lists refused | Rule 5 | TRUE | `checkChange`: must be in `cur.Options` or already in `cur.RetiredOptions` | none |
| 6 | Delete refused with 409 while a ticket holds the value, under the definition's row lock | Rule 6 | TRUE | `checkChange` with `held.OneOf`; `Store.UpdateFieldDef` takes `LockCustomFieldDefForUpdate` | none |
| 7 | Type change refused while any value is held | Rule 7 | TRUE | `held.Any()` then `Conflict` | none |
| 8 | Options on a non-select are stored as sent and never read | Rule 8 | TRUE | the option checks sit inside `if next.FieldType == FieldTypeSelect` | none |
| 9 | No delete route for a definition | Rule 9 | TRUE | `/custom-fields` route group has GET, POST, PATCH, PUT order, two GETs | none |
| 10 | Reorder: repeated id 400, stale list 409, nothing written | Rule 10 | TRUE | `ReorderFieldDefs` | none |
| 11 | Own `max_length` 1 to 254, or 9,999 for textarea; other types refuse | Rule 11 | TRUE | `checkMaxLength`: `*own < 1 \|\| *own >= cap` | none |
| 12 | Effective limit is the smaller of own and cap | Rule 12 | TRUE | `effectiveMax` | none |
| 13 | Category attachment reaches types and items | Rule 13 | TRUE | `attachedAt` | none |
| 14 | Overlap refused with 409 that names where the field already is; siblings allowed; under a row lock | Rule 14 | IMPRECISE | `refuseOverlap` is as described for an attachment above or below. For the **same place** the 409 says only "this field is already assigned here" and names nothing | Add: "A same-place attach is `409` with 'this field is already assigned here'." |
| 15 | Existing overlaps left alone; most specific decides | Rule 15 | TRUE | `mostSpecific`; `refuseOverlap` comment | none |
| 16 | Category delete removes its, its types' and its items' attachments in one statement | Rule 16 | TRUE | `queries/categories.sql:26` | none |
| 17 | Offered once; settings from the most specific | Rule 18 | TRUE | `ResolveFieldsForCTI` | none |
| 18 | Order: level, field number, name | Rule 19 | TRUE | `queries/custom_fields.sql:124` is `ORDER BY d.sort_order, d.name`; levels appended in order | none |
| 19 | Attachment `sort_order` stored, never ordered by | Rule 20 | TRUE | same query | none |
| 20 | Three flags | Rule 21 | TRUE | `Assignment` | none |
| 21 | `visible_to_guests` only on a category attachment, else 400 | Rule 22 | TRUE | `checkGuestScope`, called from `Attach` and `UpdateAssignment` | none |
| 22 | Staff form rows: every resolved attachment, active or not | Rule 23 | TRUE | `FormFieldsFor` (at the levels the viewer sees, `CutLevels`) | none |
| 23 | Requester rows: `visible_on_new` on an active field; none when archived | Rule 24 | TRUE | `shownOnForm`; `if !archived` | none |
| 24 | Guest rows are "the offered fields (Rule 41)" | Rule 25 | WRONG | Rule 41 is the length check. The offered set is Rule 54 | Change "(Rule 41)" to "(Rule 54)" |
| 25 | Required: shown, required, active, most specific | Rule 26 | TRUE | `checkRequired` | none |
| 26 | Missing, empty and spaces all missing; 400 naming each | Rule 27 | TRUE | `strings.TrimSpace(v) == ""`; message lists every name | none |
| 27 | A required value must be one the field accepts | Rule 28 | TRUE | `checkValue` inside `checkRequired` | none |
| 28 | Check runs before create, for every caller; not one transaction | Rule 29 | TRUE | `Server.CreateTicket` in `doors.go` calls `CheckCreation` before `tickets.Create` | none |
| 29 | A requester is judged over the form's fields | Rule 30 | TRUE | `creationFields` | none |
| 30 | Ten warning reasons | Rule 32 | TRUE | `Reason` constants, exactly these ten | none |
| 31 | Two spellings of one id: both dropped as `duplicate_field_id` | Rule 33 | TRUE | `setCreationValues`, `spelled` | none |
| 32 | Requester's hidden field is `not_offered` | Rule 34 | TRUE | `!isOffered[id]` | none |
| 33 | An empty value is not written and not a warning | Rule 35 | TRUE | `if value != ""` when collecting keys | none |
| 34 | Failed write: 500 on REST and an error on MCP when a field is required, naming the ticket; guest 201 with `custom_fields_saved: false`; otherwise 201 with `not_saved` | Rule 36 | TRUE | `doors.go`: `FiledIncompleteError` when `hasRequired`; `writeDoorError` maps it to `500 internal_error` with the tracking number; `handler_guest.go`: `guestValuesNotSaved` only when the body had `custom_fields` | Optional: say the guest notice is sent only when the request carried `custom_fields` |
| 35 | Follow-up copy: a refused value "becomes a warning" | Rule 37 | IMPRECISE | `CopyValues` returns warnings, but the only caller (`SetFollowUpValueCopier` in `server.go`) logs a count and returns nothing to the client | Say: "a refused value is left out and logged; the follow-up's answer carries no warning for it." |
| 36 | PUT order of refusals; all or nothing | Rule 38 | TRUE | `Service.SetValues` | none |
| 37 | Requester 403 before the body is read | Rule 39 | TRUE | `handlePutTicketCustomFields` calls `RequireWrite` before decoding | none |
| 38 | A deactivated field takes no write, a clear included | Rule 40 | TRUE | `checkValue` checks `Active` first | none |
| 39 | Every write runs `checkValue` | Rule 41 | TRUE | `decideWrite`, `setCreationValues`, `checkRequired`, `CheckGuestValues` | none |
| 40 | 255, 10,000, characters not bytes | Rule 42 | TRUE | `MaxTextChars`, `MaxLongTextChars`, `tooLong` | none |
| 41 | An unchanged over-limit value is not rechecked | Rule 43 | TRUE | `decideWrite`: `held[id] == values[id]` and `checkRest` passes, then `continue` | none |
| 42 | The store knows only the type's cap | Rule 44 | TRUE | `checkTypeCap`; migration 000065 adds `max_length INTEGER` with no value constraint | none |
| 43 | Number: trimmed, decimal, no hex, underscore, NaN, Inf | Rule 45 | TRUE | `IsNumber`, `hasHexPrefix` | none |
| 44 | Select: retired refused with its own reason; a guest hears "not a valid option" | Rule 46 | TRUE | `checkRest`, `refusalFor` | none |
| 45 | "A write locks the ticket, then the definitions in id order" | Rule 48 | IMPRECISE | `Store.setValues` locks the ticket only when `readHeld` is true, which is `SetValuesAudited` (the PUT). Creation writes and `WriteValues` go through `Store.SetValues` and take no ticket lock. The definition lock is `FOR SHARE` (`LockCustomFieldDefsForShare`, `ORDER BY id`); the ticket lock is `FOR NO KEY UPDATE` | Say which write locks the ticket, and name the two lock strengths |
| 46 | Definition changes audited in the same transaction, entity `custom_field`, id the definition | Rule 49 | TRUE | `newEntry`, `writeEntries` inside `inTx` | none |
| 47 | One `custom_field_changed` per changed field on entity `ticket`, `value_set` only | Rule 50 | TRUE | `entriesForValueChange` | none |
| 48 | Creation values write no entry | Rule 51 | TRUE | `Store.SetValues` passes no entries | none |
| 49 | Fifteen field actions | Rule 52 | TRUE | recounted in `audit.go`: 15 distinct action strings, all listed | none |
| 50 | Max-length change audited | Rule 53 | TRUE | `custom_field_max_length_changed` | none |
| 51 | Guest offer: category's own, `visible_to_guests`, `visible_on_new`, active | Rule 54 | TRUE | `GuestFields` | none |
| 52 | Guest create refuses any key not offered, without saying whether it exists; every value checked; required needed | Rule 55 | TRUE | `CheckGuestValues`: a key that is not a UUID or not offered gets the same message, an empty value included | Optional: add "an empty value for a field that is not offered is refused too" |
| 53 | Guest ticket view carries no custom fields | Rule 56 | TRUE | `ValuesFor` returns `Forbidden` for a guest viewer | none |
| 54 | `GET /guest/fields`: 404 when off, 429, 400 for a closed category | Rule 57 | TRUE | `handleGuestFields`, `serveGuestFields`; own limiter key `guest-fields:` | Optional: a missing or bad `category_id` is also 400 |
| 55 | Guest values held to the offered set again after create | Rule 58 | TRUE | `SetGuestCreationValues` | none |
| 56 | Retiring the only option in use is 400 | Edge 1 | TRUE | `len(next.Options) == 0` | none |
| 57 | "A number value that is only spaces is a clear ... The trimmed value is stored as an empty string." | Edge 2 | WRONG | Nothing is stored. On the PUT, `checkValue` returns `""` and `Store.setValues` runs `DeleteCustomFieldValue` for an empty write. At creation `setCreationValues` skips it (`if stored != ""`) | Replace the second sentence: "On a `PUT` the stored row is deleted; at creation nothing is written and no warning is given." |
| 58 | 255 accepted, 256 refused | Edge 3 | TRUE | `tooLong` is `>` | none |
| 59 | 10,000 four-byte characters accepted | Edge 4 | TRUE | rune count | none |
| 60 | Category then type: 409 naming the category; siblings accepted | Edges 5, 6 | TRUE | `refuseOverlap`, `GetAssignmentScopePath` | none |
| 61 | Deactivated field: write refused, held value still shown | Edge 7 | TRUE | `ValuesFor` does not filter on `Active` | none |
| 62 | Staff value for a field not on the ticket: `not_on_ticket` | Edge 9 | TRUE | `setCreationValues` | none |
| 63 | Requester's value for a deactivated field the form once showed is `inactive` | Edge 10 | TRUE | `creationFields` offers `visible_on_new` rows whatever `Active` is; `checkValue` then says `inactive` | none |
| 64 | Route table: session-only for `/order`, `/{id}/assignments`, `/{id}/usage`; operationIds | Interfaces | TRUE | `routes.go` `DenyMachineCredentials` on those three; all 15 operationIds are in `docs/api/openapi.yaml` | none |

## Gaps

1. **Material.** `checkRequired` also refuses, for every offered active field, a value over the field's limit, **required or not**, with 400 before the ticket is created. The note states the pre-create check only for required fields (Rules 26 to 29) and lists `too_long` only as a creation warning (Rule 32). A rebuilder would file the ticket and warn. Add a rule after Rule 28.
2. `checkRequired` answers 400 "field ... is listed twice" when a required field's id is spelled by two keys. Not stated.
3. The 400 texts differ for one missing field ("custom field "X" is required") and several ("custom fields are required: ..."). Rule 27 says only that each is named.
4. Rule 38 does not say that a `PUT` with an empty object is accepted and writes nothing, or that the first bad key is the first in sorted order.
5. A requester's `ValuesFor` drops empty values and values on fields supplied only by a level the viewer cannot see, and orders by level. The note points to "the value-view rule in `ValueView`" without stating it as a rule. "Rule 39" in that sentence is the write rule; the read shape has no rule number.
6. `GET /guest/fields` answers a narrow shape (`id`, `name`, `field_type`, `options`, `required`, `max_length`). The keys are not listed.
7. Rule 36 cites `Service.CheckCreation`. The behaviour is in `Server.CreateTicket` and `writeDoorError` in `backend/internal/server/doors.go`, and in the guest handler. Cite those.
8. Text or textarea values of spaces only are stored as sent on a `PUT` (only numbers are trimmed). Worth one line next to Edge 2.

## Diagram check

- Sequence diagram (PUT): matches `Service.SetValues`. The step "lock ticket, lock defs, decideWrite" is right for this path. The final line says "a 400 naming the first refused field"; a field not on the ticket is named by id, and `CanEditValue` can also answer here.
- Option state diagram: matches `checkChange`. A retired value can also be deleted directly, as drawn.

## Citations

- Rule 25: wrong rule number (see claim 24).
- Rule 36: citation points at the domain check, not the doors (gap 7).
- Rule 51 has a `> [!question]` on the same line as the rule text, after the citations. It should be its own indented callout line like the others.

## Open questions in the note

All four are real. The first ("stays and shows") is not a question; it could be a plain sentence.

## Required fixes

1. Edge case 2: "The trimmed value is stored as an empty string." -> "On a `PUT` the stored row is deleted; at creation nothing is written and no warning is given."
2. Rule 25: "(Rule 41)" -> "(Rule 54)".
3. Rule 4: limit the 255 check to new options in use (claim 4).
4. Rule 14: add the same-place answer (claim 14).
5. Rule 37: the copy's warnings are logged, not returned (claim 35).
6. Rule 48: say which write locks the ticket (claim 45).
7. Add the rule in gap 1.

## Not checked

- Rule 17 (`resolveCTIPath` 404): `verifyCTIPath` was not read to the end.
- Rule 47 and Rule 59: the cited tests were not read; the MCP tool list was checked only by name (`list_ticket_fields`, `custom_fields` on `create_ticket`, no value-writing tool found by search).
- No test was run. No schema probe was needed beyond reading migrations 000009 and 000065.
- Frontend paths in "UI" were not opened.
